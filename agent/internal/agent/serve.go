package agent

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/poller"
	"github.com/lostb053/Argus100/agent/internal/reliability"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

var errRestart = errors.New("restarting after an update")

// serve polls and serves HTTP until ctx is cancelled or a listener fails. It
// returns errRestart after an update.
func (a *agent) serve(ctx context.Context) error {
	defer a.close()
	svc, err := a.openServices()
	if err != nil {
		return err
	}
	defer a.services.Store(nil)
	defer svc.Access.Flush()
	var logs api.Logs
	remember := func(context.Context) {}
	if a.db != nil {
		past := watched.NewLog(a.db)
		logs = api.Logs{Reliability: a.openReliability(), Past: past}
		remember = func(ctx context.Context) { a.remember(ctx, past, svc) }
	}
	srv := &http.Server{
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelDebug), // such as scanners that hang up
		Handler:           api.Handler(a.poller, logs, svc, Build.Version, time.Now()),
		ConnContext:       access.Connected,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second, // with the body, so that a slow one can't hold a connection open
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errc := make(chan error, len(a.cfg.Listen))
	err = a.listen(ctx, func(l net.Listener) {
		a.log.Info("listening", "addr", l.Addr().String(), "version", Build.Version)
		go func() {
			if err := srv.Serve(svc.Access.Listener(l)); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	})
	if err != nil {
		return err
	}
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		var wg sync.WaitGroup
		if svc.Monitor != nil {
			wg.Go(func() { svc.Monitor.Run(ctx) })
		}
		if svc.Checks != nil {
			wg.Go(func() { svc.Checks.Run(ctx) })
		}
		if svc.Fixes != nil {
			wg.Go(func() { svc.Fixes.Run(ctx) })
		}
		if svc.SSHAccess != nil {
			wg.Go(func() { svc.SSHAccess.Run(ctx) })
		}
		if svc.Alerts != nil {
			wg.Go(func() { svc.Alerts.Run(ctx) })
		}
		if svc.Updates.Check != nil {
			wg.Go(func() { a.lookForNews(ctx, svc.Updates.Check) })
		}
		wg.Go(func() { remember(ctx) })
		a.poller.Run(ctx)
		wg.Wait()
	}()

	select {
	case <-ctx.Done():
		a.log.Info("shutting down")
	case err = <-errc:
		cancel()
	case <-a.restart:
		err = errRestart
		cancel()
	}
	// ctx is usually cancelled by now; shutdown still needs its own few seconds.
	shutCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	_ = srv.Shutdown(shutCtx)
	<-pollDone
	return err
}

// machines returns their names.
func (a *agent) machines() []string {
	names := make([]string, len(a.targets))
	for i, t := range a.targets {
		names[i] = t.Name
	}
	return names
}

// lookEvery is how often it is noted how everything is. A service that goes down
// or comes back is noted right away.
const lookEvery = time.Minute

// remember notes how everything is, for looking back at it.
func (a *agent) remember(ctx context.Context, l *watched.Log, svc api.Services) {
	scene := func() watched.Scene {
		s := watched.Scene{Snaps: a.poller.Snapshots(), Agent: Build.Version}
		svc.Look(&s)
		return s
	}
	var changed <-chan struct{} // without services there is nothing to hear
	if svc.Monitor != nil {
		changed = svc.Monitor.Changed()
	}
	err := l.Learn(ctx, scene().Services, a.machines())
	ticker := time.NewTicker(lookEvery)
	defer ticker.Stop()
	for failed := false; ; {
		if err != nil && ctx.Err() == nil && !failed { // once is enough in the log
			a.log.Error("remembering how things are", "err", err)
		}
		failed = err != nil
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-changed:
		}
		err = l.Note(ctx, scene())
	}
}

// openReliability starts logging every poll.
func (a *agent) openReliability() api.ReliabilitySource {
	store := reliability.New(a.db, a.machines(), a.cfg.Interval)
	a.poller.OnResult(func(r poller.Result) {
		e := reliability.Poll{
			Host: r.Host, Source: r.Source, At: r.At, Took: r.Took,
			Kind: collect.FailureKind(r.Err), Reconnected: r.Reconnected,
		}
		if r.Err != nil {
			e.Error = r.Err.Error()
		} else if r.Snapshot.CPU != nil && r.Snapshot.Memory != nil {
			e.CPU, e.Memory = &r.Snapshot.CPU.Percent, &r.Snapshot.Memory.UsedPercent
		}
		if err := store.Add(e); err != nil {
			a.log.Error("reliability log write", "err", err)
		}
	})
	return store
}

func (a *agent) requestRestart() {
	select {
	case a.restart <- struct{}{}:
	default: // already restarting
	}
}

// now returns the services, or none before they are opened.
func (a *agent) now() api.Services {
	if s := a.services.Load(); s != nil {
		return *s
	}
	return api.Services{}
}
