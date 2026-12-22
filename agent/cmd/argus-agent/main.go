// Command argus-agent reports host health (CPU, memory, disks) for the Argus app.
// It reads the machine it runs on directly and other Linux hosts over SSH, and
// serves the results as JSON and as a status page. On Windows, -tray adds a
// notification-area icon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/drivereader"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/licences"
	"github.com/lostb053/Argus100/agent/internal/poller"
	"github.com/lostb053/Argus100/agent/internal/reliability"
	"github.com/lostb053/Argus100/agent/internal/services"
	"github.com/lostb053/Argus100/agent/internal/tray"
	"github.com/lostb053/Argus100/agent/internal/update"
	"github.com/lostb053/Argus100/agent/internal/winservice"
)

// Set at build time with -ldflags "-X main.version=... -X main.defaultTray=true".
// The tray build (argus-agent-tray.exe, a GUI program with no console) sets
// defaultTray so a double-click starts it in the tray.
var (
	version     = "dev"
	defaultTray = "false"
	// asset is this build's file name in a release, for updating.
	asset = ""
)

var errRestart = errors.New("restarting after an update")

func main() {
	cfgPath := flag.String("config", "", "path to the config file (default: config.yaml next to the program)")
	once := flag.Bool("once", false, "collect every host once, print the JSON and exit")
	trayMode := flag.Bool("tray", defaultTray == "true", "show an icon in the Windows notification area")
	install := flag.Bool("install-service", false, "register as a Windows service with this -config, and start it (administrator)")
	remove := flag.Bool("remove-service", false, "stop and remove the Windows service (administrator)")
	installReader := flag.Bool("install-drive-reader", false, "let a scheduled task read external drives (Windows, administrator)")
	removeReader := flag.Bool("remove-drive-reader", false, "remove that task (administrator)")
	readDrives := flag.Bool("read-drives", false, "what that task runs: read the drives once and save the result")
	updateNow := flag.Bool("update", false, "install the latest release; restart the agent afterwards")
	showLicences := flag.Bool("licences", false, "print the licences of the libraries used and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	if *showLicences {
		fmt.Print(licences.Text)
		return
	}
	path := resolveConfig(*cfgPath)

	var err error
	switch {
	case *install:
		err = installService(path)
	case *remove:
		err = winservice.Remove()
	case *installReader:
		err = drivereader.Install()
	case *removeReader:
		err = drivereader.Remove()
	case *readDrives:
		err = readDrivesOnce()
	case *updateNow:
		err = updateProgram()
	case winservice.Running():
		err = runService(path)
	case *once:
		err = runOnce(path)
	case *trayMode:
		err = runTray(path)
	default:
		err = runConsole(path)
	}
	if err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// resolveConfig defaults to config.yaml beside the executable, so a
// double-clicked tray build finds its config whatever the working folder is.
func resolveConfig(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "config.yaml")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "config.yaml"
}

// agent is a loaded config with its poller and HTTP server, not yet running.
type agent struct {
	cfg     *config.Config
	targets []poller.Target
	poller  *poller.Poller
	dataDir string
	log     *slog.Logger
	// services is empty until serve opens it.
	services atomic.Pointer[services.Monitor]
	docker   dockerSwitches
	// restart gets a value when an update was installed.
	restart chan struct{}
}

func newAgent(cfgPath string, log *slog.Logger) (*agent, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	docker := dockerSwitches{}
	targets, err := buildTargets(cfg, docker)
	if err != nil {
		return nil, err
	}
	dataDir := cfg.DataDir
	if dataDir == "" {
		dataDir = filepath.Dir(cfgPath)
	}
	return &agent{
		cfg: cfg, docker: docker, targets: targets, dataDir: dataDir, log: log,
		poller:  poller.New(targets, cfg.Interval, cfg.Timeout, log),
		restart: make(chan struct{}, 1),
	}, nil
}

// serve polls and serves HTTP until ctx is cancelled or a listener fails. It
// returns errRestart after an update.
func (a *agent) serve(ctx context.Context) error {
	rel, closeLog := a.openReliability()
	defer closeLog()
	svc, closeServices := a.openServices()
	defer closeServices()
	srv := &http.Server{
		Handler:           api.Handler(a.poller, rel, svc, a.cfg.Token, version, time.Now()),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	var listeners []net.Listener
	for _, addr := range a.cfg.Listen {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			for _, open := range listeners {
				_ = open.Close()
			}
			for _, t := range a.targets {
				t.Close()
			}
			return fmt.Errorf("listen %s: %w", addr, err)
		}
		listeners = append(listeners, l)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errc := make(chan error, len(listeners))
	for _, l := range listeners {
		a.log.Info("listening", "addr", l.Addr().String(), "version", version)
		go func() {
			if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		var wg sync.WaitGroup
		if svc.Monitor != nil {
			wg.Go(func() { svc.Monitor.Run(ctx) })
		}
		a.poller.Run(ctx)
		wg.Wait()
	}()

	var err error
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

// openReliability starts logging every poll. Host health matters more than its
// history, so if the log can't be opened the agent runs without it.
func (a *agent) openReliability() (api.ReliabilitySource, func()) {
	path := filepath.Join(a.dataDir, "reliability.db")
	names := make([]string, len(a.targets))
	for i, t := range a.targets {
		names[i] = t.Name
	}
	store, err := reliability.Open(path, names, a.cfg.Interval)
	if err != nil {
		a.log.Error("no reliability log", "path", path, "err", err)
		return nil, func() {}
	}
	a.poller.OnResult(func(r poller.Result) {
		e := reliability.Poll{
			Host: r.Host, Source: r.Source, At: r.At, Took: r.Took,
			Kind: collect.FailureKind(r.Err), Reconnected: r.Reconnected,
		}
		if r.Err != nil {
			e.Error = r.Err.Error()
		}
		if err := store.Add(e); err != nil {
			a.log.Error("reliability log write", "err", err)
		}
	})
	return store, func() { _ = store.Close() }
}

// openServices opens the list of services and their history. Like the
// reliability log, the agent runs without them if that fails.
func (a *agent) openServices() (api.Services, func()) {
	svc := api.Services{Listen: a.cfg.Listen, Drives: api.DriveReader{State: drivereader.Now, Set: a.setDriveReader}, Updates: a.updates()}
	for _, h := range a.cfg.Hosts {
		if h.SSH != nil {
			svc.Logins = append(svc.Logins, services.Login{Name: h.Name, Address: h.SSH.Address, User: h.SSH.User, KeyFile: h.SSH.Key})
		}
	}
	path := filepath.Join(a.dataDir, "services.json")
	store, err := services.OpenStore(path)
	if err != nil {
		a.log.Error("no services", "path", path, "err", err)
		return svc, func() {}
	}
	a.loadDocker(store)
	svc.Docker = api.Docker{
		Hosts: a.dockerHosts,
		Set:   func(ctx context.Context, host string, on bool) error { return a.setDocker(ctx, store, host, on) },
	}
	path = filepath.Join(a.dataDir, "uptime.db")
	mon, err := services.NewMonitor(store, path, a.log)
	if err != nil {
		a.log.Error("no services", "path", path, "err", err)
		return svc, func() {}
	}
	svc.Store, svc.Monitor = store, mon
	a.services.Store(mon)
	return svc, func() { a.services.Store(nil); _ = mon.Close() }
}

// setDriveReader asks for administrator rights, then reads the drives again so
// the page shows the difference.
func (a *agent) setDriveReader(on bool) error {
	if err := drivereader.Ask(on); err != nil {
		a.log.Warn("drive reader", "on", on, "err", err)
		return err
	}
	a.log.Info("drive reader", "on", on)
	for _, t := range a.targets {
		if t.Local() {
			a.poller.PollDrives(context.Background(), t)
		}
	}
	return nil
}

// serviceProblems lists services that are down, for the tray.
func (a *agent) serviceProblems() []health.Problem {
	if m := a.services.Load(); m != nil {
		return m.Problems()
	}
	return nil
}

// updates offers updating from the page.
func (a *agent) updates() api.Updates {
	u, err := update.New(version, asset)
	if err != nil {
		a.log.Error("no updates", "err", err)
		return api.Updates{}
	}
	u.CleanUp()
	return api.Updates{Check: u.Check, Install: u.Apply, Restart: func() {
		select {
		case a.restart <- struct{}{}:
		default: // already restarting
		}
	}}
}

func updateProgram() error {
	u, err := update.New(version, asset)
	if err != nil {
		return err
	}
	v, err := u.Apply(context.Background())
	if errors.Is(err, update.ErrCurrent) {
		fmt.Println("Already the latest version:", version)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println("Updated to", v+". Restart the agent to use it.")
	return nil
}

func runConsole(cfgPath string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	a, err := newAgent(cfgPath, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := a.serve(ctx); !errors.Is(err, errRestart) {
		return err
	}
	return replace()
}

func runOnce(cfgPath string) error {
	a, err := newAgent(cfgPath, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return err
	}
	if store, err := services.OpenStore(filepath.Join(a.dataDir, "services.json")); err == nil {
		a.loadDocker(store)
	}
	ctx := context.Background()
	for _, t := range a.targets {
		a.poller.PollOnce(ctx, t)
		a.poller.PollDrives(ctx, t)
		a.poller.PollUnits(ctx, t)
		t.Close()
	}
	return printJSON(a.poller)
}

// readDrivesOnce gives up after a while, since a broken drive may never answer.
func readDrivesOnce() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return drivereader.Read(ctx)
}

// installService checks the config first, since a service can't show what is
// wrong with it.
func installService(cfgPath string) error {
	abs, err := filepath.Abs(cfgPath) // services start in System32
	if err != nil {
		return err
	}
	if err := checkConfig(abs, slog.Default()); err != nil {
		return err
	}
	return winservice.Install(abs)
}

func runService(cfgPath string) error {
	log, _, closeLog := fileLog(filepath.Dir(cfgPath))
	defer closeLog()
	err := winservice.Run(func(ctx context.Context) error {
		a, err := newAgent(cfgPath, log)
		if err != nil {
			return err
		}
		return a.serve(ctx)
	})
	if err != nil {
		log.Error("stopped", "err", err)
	}
	return err
}

// fileLog logs to a file in dir, for programs without a console.
func fileLog(dir string) (log *slog.Logger, path string, done func()) {
	path, done = filepath.Join(dir, "argus-agent.log"), func() {}
	var out io.Writer = os.Stderr
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil { //nolint:gosec // a fixed name in the config's folder
		out, done = f, func() { _ = f.Close() }
	}
	log = slog.New(slog.NewTextHandler(out, nil))
	slog.SetDefault(log)
	return log, path, done
}

// runTray logs to a file beside the config, since the tray build has no
// console, and hands the agent to the tray.
func runTray(cfgPath string) error {
	if !tray.Supported {
		return tray.Run(tray.Options{})
	}
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		abs = cfgPath
	}
	dir := filepath.Dir(abs)
	log, logPath, closeLog := fileLog(dir)
	defer closeLog()

	a, err := newAgent(abs, log)
	if err != nil {
		log.Error("cannot start", "err", err)
		return err
	}
	names := make([]string, len(a.targets))
	for i, t := range a.targets {
		names[i] = t.Name
	}
	err = tray.Run(tray.Options{
		Version:   version,
		PageURL:   pageURL(a.cfg),
		ConfigDir: dir,
		LogFile:   logPath,
		HostNames: names,
		Snapshots: a.poller.Snapshots,
		Services:  a.serviceProblems,
		Serve: func(ctx context.Context) error {
			err := a.serve(ctx)
			if errors.Is(err, errRestart) {
				return tray.ErrRestart
			}
			return err
		},
		Check: func() error { return checkConfig(abs, log) },
		Log:   log,
	})
	if errors.Is(err, tray.ErrRestart) {
		return relaunch()
	}
	return err
}

// checkConfig loads the config the way a start would, without connecting to
// any host or opening a port.
func checkConfig(path string, log *slog.Logger) error {
	a, err := newAgent(path, log)
	if err != nil {
		return err
	}
	for _, t := range a.targets {
		t.Close()
	}
	return nil
}

// relaunch starts a new copy of this program with the same arguments. A new
// process, rather than a reload in place, also picks up a replaced program file.
func relaunch() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	cmd := exec.Command(exe, os.Args[1:]...) //nolint:gosec // this program, with the arguments it was started with
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	return cmd.Process.Release()
}

// pageURL is the first listen address as a link to the status page, with the
// token in the fragment: the page saves it, and fragments never reach the server.
func pageURL(cfg *config.Config) string {
	host, port, err := net.SplitHostPort(cfg.Listen[0])
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort(host, port), Path: "/"}
	// Encode the fragment by hand: url.URL would escape it a second time, and
	// the page decodes it with decodeURIComponent, which does not read "+" as a space.
	return u.String() + "#token=" + strings.ReplaceAll(url.QueryEscape(cfg.Token), "+", "%20")
}

// buildTargets also adds a switch to docker for each host it can list.
func buildTargets(cfg *config.Config, docker dockerSwitches) ([]poller.Target, error) {
	var targets []poller.Target
	for _, h := range cfg.Hosts {
		var routes []collect.Collector
		sw := &atomic.Bool{}
		sw.Store(h.Docker)
		if h.Mode == config.ModeLocal || h.UsesSSH() {
			docker[h.Name] = sw
		}
		if h.Mode == config.ModeLocal {
			routes = append(routes, collect.NewLocal(h.Watch, sw))
		}
		if h.UsesSSH() {
			s, err := collect.NewSSH(collect.SSHConfig{
				Address:        h.SSH.Address,
				User:           h.SSH.User,
				KeyFile:        h.SSH.Key,
				KnownHostsFile: h.SSH.KnownHosts,
				Watch:          h.Watch,
				Docker:         sw,
			})
			if err != nil {
				return nil, fmt.Errorf("host %s: %w", h.Name, err)
			}
			routes = append(routes, s)
		}
		if h.UsesAgent() {
			routes = append(routes, collect.NewAgent(h.Agent.URL, h.Agent.Token))
		}
		t := poller.Target{Name: h.Name, Collector: routes[0]}
		if len(routes) > 1 {
			t.Second = routes[1]
		}
		targets = append(targets, t)
	}
	return targets, nil
}
