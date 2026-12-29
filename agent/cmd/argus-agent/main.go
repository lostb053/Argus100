// Command argus-agent reports host health (CPU, memory, disks) for the Argus app.
// It reads the machine it runs on directly and other Linux hosts over SSH, and
// serves the results as JSON and as a status page. On Windows, -tray adds a
// notification-area icon.
package main

import (
	"cmp"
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/alert"
	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/backup"
	"github.com/lostb053/Argus100/agent/internal/calm"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/doors"
	"github.com/lostb053/Argus100/agent/internal/drivereader"
	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/guard"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/licences"
	"github.com/lostb053/Argus100/agent/internal/poller"
	"github.com/lostb053/Argus100/agent/internal/reliability"
	"github.com/lostb053/Argus100/agent/internal/roll"
	"github.com/lostb053/Argus100/agent/internal/services"
	"github.com/lostb053/Argus100/agent/internal/tray"
	"github.com/lostb053/Argus100/agent/internal/trend"
	"github.com/lostb053/Argus100/agent/internal/update"
	"github.com/lostb053/Argus100/agent/internal/window"
	"github.com/lostb053/Argus100/agent/internal/winservice"
)

// Set at build time with -ldflags "-X main.version=... -X main.defaultTray=true".
// The Windows build is a GUI program, which gets no console of its own. It sets
// defaultTray so a double-click starts it in the tray.
var (
	version     = "dev"
	defaultTray = "false"
	// asset is this build's file name in a release, for updating.
	asset = ""
	// built is when a build that is no release was made, in seconds since 1970.
	built = "0"
)

var errRestart = errors.New("restarting after an update")

func newUpdater() (*update.Updater, error) {
	u, err := update.New(version, asset)
	if err != nil {
		return nil, err
	}
	if sec, err := strconv.ParseInt(built, 10, 64); err == nil {
		u.Built = time.Unix(sec, 0)
	}
	return u, nil
}

func main() {
	attachConsole()
	cfgPath := flag.String("config", "", "path to the config file (default: config.yaml next to the program, then /etc/argus-agent/config.yaml)")
	once := flag.Bool("once", false, "collect every host once, print the JSON and exit")
	trayMode := flag.Bool("tray", defaultTray == "true", "show an icon in the Windows notification area")
	background := flag.Bool("background", false, "with -tray: start without opening the window, as when signing in")
	install := flag.Bool("install-service", false, "register as a Windows service with this -config, and start it (administrator)")
	remove := flag.Bool("remove-service", false, "stop and remove the Windows service (administrator)")
	installReader := flag.Bool("install-drive-reader", false, "let a scheduled task read external drives (Windows, administrator)")
	removeReader := flag.Bool("remove-drive-reader", false, "remove that task (administrator)")
	readDrives := flag.Bool("read-drives", false, "what that task runs: read the drives once and save the result")
	updateNow := flag.Bool("update", false, "install the latest release; restart the agent afterwards")
	showLicences := flag.Bool("licences", false, "print the licences of the libraries used and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	asAdmin := flag.Bool(strings.TrimPrefix(collect.AdminFlag, "-"), false, "what the agent starts itself to be allowed something, once Windows asked (administrator)")
	flag.Usage = func() {
		_, _ = fmt.Fprint(flag.CommandLine.Output(), usage, "\nOptions of the agent itself:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	if *showLicences {
		fmt.Print(licences.Text)
		return
	}
	if *asAdmin {
		if err := collect.AsAdmin(context.Background(), flag.Args()); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "argus-agent:", err)
			os.Exit(1)
		}
		return
	}
	path := resolveConfig(*cfgPath, *trayMode)
	if p, err := filepath.Abs(path); err == nil { // it is shown, and Windows starts it from elsewhere
		path = p
	}
	if flag.NArg() > 0 {
		if err := runCommand(path, flag.Args()); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "argus-agent:", err)
			os.Exit(1)
		}
		return
	}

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
		err = runTray(path, *background)
	default:
		err = runConsole(path)
	}
	if err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// installedConfig is where install-linux.sh puts the config.
const installedConfig = "/etc/argus-agent/config.yaml"

// resolveConfig defaults to config.yaml beside the executable, so a
// double-clicked tray build finds its config whatever the working folder is. The
// tray app makes a missing one there too.
func resolveConfig(flagValue string, forTray bool) string {
	if flagValue != "" {
		return flagValue
	}
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "config.yaml"); exists(p) || forTray && !exists("config.yaml") {
			return p
		}
	}
	if !exists("config.yaml") && exists(installedConfig) {
		return installedConfig
	}
	return "config.yaml"
}

// agent is a loaded config with its poller and HTTP server, not yet running.
type agent struct {
	cfg     *config.Config
	cfgPath string
	// db is nil when it could not be opened.
	db      *data.DB
	targets []poller.Target
	poller  *poller.Poller
	dataDir string
	log     *slog.Logger
	// services is empty until serve opens them.
	services atomic.Pointer[api.Services]
	docker   dockerSwitches
	// roll may be nil.
	roll *roll.Book
	// latest is a version that is out and newer, and lookNow asks for a look.
	latest  atomic.Pointer[string]
	lookNow chan struct{}
	// dbErr is why db is nil.
	dbErr error
	// canAutostart is set for the tray app.
	canAutostart bool
	// restart gets a value when the agent should start again.
	restart chan struct{}
}

// purpose is what an agent is loaded for.
type purpose int

const (
	serving  purpose = iota
	once             // to read every host once, beside a running agent
	checking         // to see whether the config works; any host that doesn't is an error
)

func newAgent(cfgPath string, log *slog.Logger, use purpose) (*agent, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	a := &agent{cfg: cfg, cfgPath: cfgPath, dataDir: dataDir(cfg, cfgPath), log: log, docker: dockerSwitches{}, restart: make(chan struct{}, 1), lookNow: make(chan struct{}, 1)}
	if err := a.open(use); err != nil {
		return nil, err
	}
	if a.targets, err = a.buildTargets(use == checking); err != nil {
		a.close()
		return nil, err
	}
	a.poller = poller.New(a.targets, cfg.Interval, cfg.Timeout, log)
	if use == serving && a.db != nil {
		ahead := trend.New(a.db, log)
		if a.roll, err = roll.Open(a.db, log); err != nil {
			log.Error("what the machines had before is not known", "err", err)
			a.roll = nil
		}
		a.poller.OnRead(func(snaps []collect.Snapshot) {
			ahead.Look(snaps)
			if a.roll != nil {
				a.roll.Look(snaps)
			}
		})
	}
	return a, nil
}

func dataDir(cfg *config.Config, cfgPath string) string {
	if cfg.DataDir != "" {
		return cfg.DataDir
	}
	return filepath.Dir(cfgPath)
}

// open opens the database. Host health matters more than its history, so if
// that fails the agent runs without it.
func (a *agent) open(use purpose) error {
	if use != serving {
		var err error
		a.db, err = data.OpenExisting(a.dataDir)
		if err != nil {
			a.log.Warn("no saved data", "err", err)
		}
		return nil
	}
	done, configKept, err := backup.Apply(a.dataDir, a.cfgPath)
	if err != nil {
		return fmt.Errorf("restoring the backup: %w", err)
	}
	if done {
		a.log.Info("backup restored", "configKept", configKept)
		if a.cfg, err = config.Load(a.cfgPath); err != nil {
			return err
		}
	}
	if a.db, err = data.Open(a.dataDir); err != nil {
		a.log.Error("no services and no history", "folder", a.dataDir, "err", err)
		a.dbErr = err
		return nil
	}
	if err := a.db.ApplyRenames(a.machineNames()); err != nil {
		a.log.Error("a renamed machine has lost its history", "err", err)
	}
	return nil
}

// machineNames returns those in the config.
func (a *agent) machineNames() []string {
	names := make([]string, len(a.cfg.Hosts))
	for i, h := range a.cfg.Hosts {
		names[i] = h.Name
	}
	return names
}

func (a *agent) close() {
	for _, t := range a.targets {
		t.Close()
	}
	if a.db != nil {
		_ = a.db.Close()
	}
}

// saved returns a secret from the database, or nil.
func (a *agent) saved(name string) []byte {
	if a.db == nil {
		return nil
	}
	b, err := a.db.Secret(a.db, name)
	if err != nil && !errors.Is(err, data.ErrNoSecret) {
		a.log.Warn("a saved key can't be used", "err", err)
	}
	return b
}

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
		past := eyes.NewLog(a.db)
		logs = api.Logs{Reliability: a.openReliability(), Past: past}
		remember = func(ctx context.Context) { a.remember(ctx, past, svc) }
	}
	srv := &http.Server{
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelDebug), // such as scanners that hang up
		Handler:           api.Handler(a.poller, logs, svc, version, time.Now()),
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
		a.log.Info("listening", "addr", l.Addr().String(), "version", version)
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
		if svc.Guard != nil {
			wg.Go(func() { svc.Guard.Run(ctx) })
		}
		if svc.Fixes != nil {
			wg.Go(func() { svc.Fixes.Run(ctx) })
		}
		if svc.Doors != nil {
			wg.Go(func() { svc.Doors.Run(ctx) })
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
func (a *agent) remember(ctx context.Context, l *eyes.Log, svc api.Services) {
	scene := func() eyes.Scene {
		s := eyes.Scene{Snaps: a.poller.Snapshots(), Agent: version}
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

// openServices opens the list of services and starts their checks.
func (a *agent) openServices() (api.Services, error) {
	svc := api.Services{Listen: a.cfg.Listen, Drives: api.DriveReader{State: drivereader.Now, Set: a.setDriveReader}, Updates: a.updates(), Setup: a.setup(), News: a.news}
	for _, h := range a.cfg.Hosts {
		if h.SSH != nil {
			svc.Logins = append(svc.Logins, services.Login{Name: h.Name, Address: h.SSH.Address, User: h.SSH.User})
		}
	}
	defer func() { a.services.Store(&svc) }()
	var err error
	if svc.Access, err = access.Open(a.db, a.cfg.Token, a.log); err != nil {
		return svc, fmt.Errorf("who may read the agent: %w", err)
	}
	broken := func(what string, err error) {
		a.log.Error(what, "err", err)
		svc.Broken = append(svc.Broken, what+": "+err.Error())
	}
	if a.db == nil {
		svc.Broken = append(svc.Broken, fmt.Sprintf("can't open its data, so it doesn't look after services, logins or backups and sends no alerts: %v", a.dbErr))
		return svc, nil
	}
	store, err := services.OpenStore(a.db)
	if err != nil {
		broken("can't read its list of services, so it doesn't look after them and sends no alerts", err)
		return svc, nil
	}
	a.loadDocker(store.Docker())
	svc.Docker = api.Docker{
		Hosts: a.dockerHosts,
		Set:   func(ctx context.Context, host string, on bool) error { return a.setDocker(ctx, store, host, on) },
	}
	svc.Backups = api.Backups{Write: a.writeBackup, Restore: a.stageRestore, Restart: a.requestRestart}
	svc.Store, svc.Monitor, svc.Roll = store, services.NewMonitor(store, a.db, a.log), a.roll
	if svc.Calm, err = calm.New(a.db, a.places(), svc.Monitor.Now); err != nil {
		broken("can't tell what is paused", err)
	}
	if svc.Guard, err = guard.New(a.db, a.folders(), a.log); err != nil {
		broken("doesn't look after logins and backups", err)
	}
	if svc.Fixes, err = fix.New(a.db, a.startable(), svc.Monitor, a.poller.Snapshots, a.log); err != nil {
		broken("can't start anything again", err)
	} else {
		svc.Fixes.Paused = svc.Calm.Paused
		if a.roll != nil {
			svc.Fixes.Stopped = a.roll.Stopped
		}
	}
	if svc.Doors, err = doors.Open(a.db, a.doors(), phones(store, svc.Access), func(id string, machines []string) {
		if err := svc.Access.SetKeyed(id, machines); err != nil && !errors.Is(err, access.ErrUnknown) {
			a.log.Error("noting which machines let a phone in", "err", err)
		}
	}, a.log); err != nil {
		broken("can't let phones in on machines over SSH", err)
	} else {
		svc.Access.Removed = func(access.Login) { svc.Doors.Changed() }
	}
	seen := svc // what is looked at, which doesn't include the alerts themselves
	if svc.Alerts, err = alert.New(a.db, cmp.Or(hostname(), "this computer"), a.cfg.Interval, func() alert.Scene { return a.scene(seen) }, a.log); err != nil {
		broken("sends no alerts", err)
	}
	return svc, nil
}

// scene is what alerts are sent about.
func (a *agent) scene(svc api.Services) alert.Scene {
	s := eyes.Scene{Snaps: a.poller.Snapshots()}
	svc.Look(&s)
	return alert.Scene{
		Problems: svc.AllProblems(s.Snaps), Doubtful: svc.Calm.Doubtful(s.Snaps),
		Eyes: eyes.Look(s.Snaps, s.Services, s.Checks), Machines: a.machines(),
	}
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}

// places returns every machine and where it is.
func (a *agent) places() []calm.Place {
	var out []calm.Place
	for _, h := range a.cfg.Hosts {
		p := calm.Place{Name: h.Name, Local: h.Mode == config.ModeLocal}
		if h.SSH != nil {
			p.Address, _, _ = net.SplitHostPort(h.SSH.Address)
		} else if h.Agent != nil {
			if u, err := url.Parse(h.Agent.URL); err == nil {
				p.Address = u.Hostname()
			}
		}
		out = append(out, p)
	}
	return out
}

// folders returns the machines whose folders can be looked into.
func (a *agent) folders() []guard.Machine {
	out := []guard.Machine{}
	for _, t := range a.targets {
		if f := t.Folders(); f != nil {
			out = append(out, guard.Machine{Name: t.Name, Local: t.Local(), Folders: f})
		}
	}
	return out
}

// phones returns those that may log in over SSH, each with its own key.
func phones(store *services.Store, who *access.Keeper) func() []doors.Phone {
	return func() []doors.Phone {
		var out []doors.Phone
		if !store.Sharing() {
			return nil
		}
		for _, l := range who.List() {
			if l.Kind == access.Phone && l.Key != "" {
				out = append(out, doors.Phone{ID: l.ID, Name: l.Name, Key: l.Key})
			}
		}
		return out
	}
}

// doors returns the machines that the agent logs in to over SSH.
func (a *agent) doors() []doors.Machine {
	var out []doors.Machine
	for _, t := range a.targets {
		if k := t.Keys(); k != nil {
			out = append(out, doors.Machine{Name: t.Name, Keys: k})
		}
	}
	return out
}

// startable returns the machines where things can be started again.
func (a *agent) startable() []fix.Machine {
	var out []fix.Machine
	for _, t := range a.targets {
		s := t.Starter()
		if s == nil {
			continue
		}
		m := fix.Machine{Name: t.Name, Local: t.Local(), Starter: s, Look: func(ctx context.Context) { a.poller.PollUnits(ctx, t) }}
		for _, h := range a.cfg.Hosts {
			if h.Name == t.Name && h.SSH != nil {
				m.Address, _, _ = net.SplitHostPort(h.SSH.Address)
			}
		}
		out = append(out, m)
	}
	return out
}

// writeBackup adds the SSH keys and host keys that are in files, so the backup
// also works on another computer.
func (a *agent) writeBackup(w io.Writer, password string) error {
	cfg, err := os.ReadFile(a.cfgPath)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, h := range a.cfg.Hosts {
		if h.SSH == nil {
			continue
		}
		if key, err := collect.ReadSSHKey(h.SSH.Key, nil); err == nil {
			files[data.SecretMachineKey+h.Name] = key
		}
		if lines := collect.KnownHostLines(h.SSH.KnownHosts, h.SSH.Address); lines != nil {
			files[data.SecretHostKey+h.Name] = lines
		}
	}
	return backup.Write(w, a.db, a.dataDir, cfg, files, version, password)
}

func (a *agent) stageRestore(r io.ReaderAt, size int64, password string) error {
	return backup.Stage(r, size, a.dataDir, password, func(saved []byte) ([]byte, error) {
		current, err := os.ReadFile(a.cfgPath)
		if err != nil {
			return nil, err
		}
		return config.ForThisComputer(saved, current)
	})
}

func (a *agent) requestRestart() {
	select {
	case a.restart <- struct{}{}:
	default: // already restarting
	}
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

// now returns the services, or none before they are opened.
func (a *agent) now() api.Services {
	if s := a.services.Load(); s != nil {
		return *s
	}
	return api.Services{}
}

// updates offers updating from the page.
func (a *agent) updates() api.Updates {
	u, err := newUpdater()
	if err != nil {
		a.log.Error("no updates", "err", err)
		return api.Updates{}
	}
	u.CleanUp()
	out := api.Updates{Check: u.Check, Changelog: u.Changelog, Install: u.Apply, Restart: a.requestRestart}
	if a.db != nil {
		out.Daily, out.SetDaily = a.daily, a.setDaily
	}
	return out
}

func updateProgram() error {
	u, err := newUpdater()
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
	a, err := newAgent(cfgPath, log, serving)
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
	a, err := newAgent(cfgPath, slog.New(slog.NewTextHandler(os.Stderr, nil)), once)
	if err != nil {
		return err
	}
	defer a.close()
	if a.db != nil {
		var on []string
		if err := data.Setting(a.db, data.SettingDocker, &on); err != nil {
			return err
		}
		a.loadDocker(on)
	}
	ctx := context.Background()
	for _, t := range a.targets {
		a.poller.PollOnce(ctx, t)
		a.poller.PollDrives(ctx, t)
		a.poller.PollUnits(ctx, t)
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
		a, err := newAgent(cfgPath, log, serving)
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

const logName = "argus-agent.log"

// fileLog logs to a file in dir, for programs without a console.
func fileLog(dir string) (log *slog.Logger, path string, done func()) {
	path, done = filepath.Join(dir, logName), func() {}
	var out io.Writer = os.Stderr
	if f, err := openLog(path, maxLog); err == nil {
		out, done = f, func() { _ = f.Close() }
	}
	log = slog.New(slog.NewTextHandler(out, nil))
	slog.SetDefault(log)
	return log, path, done
}

// runTray logs to a file beside the config, since the tray build has no
// console, and hands the agent to the tray.
func runTray(cfgPath string, background bool) error {
	if !tray.Supported {
		return tray.Run(tray.Options{})
	}
	leaveConsole()
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		abs = cfgPath
	}
	dir := filepath.Dir(abs)
	first, err := config.CreateMissing(abs)
	if err != nil {
		return err
	}
	open := func() {}
	if cfg, err := config.Load(abs); err == nil {
		open = func() { window.Open(dir, pageURL(cfg), filepath.Join(dir, logName)) }
		if alreadyRunning(cfg) {
			if !background {
				open()
			}
			return nil
		}
	}
	log, logPath, closeLog := fileLog(dir)
	defer closeLog()
	if first {
		log.Info("made a new config", "path", abs)
	}

	a, err := newAgent(abs, log, serving)
	if err != nil {
		log.Error("cannot start", "err", err)
		return err
	}
	a.canAutostart = true
	err = tray.Run(tray.Options{
		Version:   version,
		PageURL:   pageURL(a.cfg),
		ConfigDir: dir,
		LogFile:   logPath,
		HostNames: a.machines(),
		Snapshots: a.poller.Snapshots,
		Problems:  func(s []collect.Snapshot) []health.Problem { return a.now().AllProblems(s) },
		Level:     func(s []collect.Snapshot) health.Level { return a.now().Level(s) },
		Worth:     func(s []collect.Snapshot) []string { return a.now().WorthALook(s) },
		Serve: func(ctx context.Context) error {
			err := a.serve(ctx)
			if errors.Is(err, errRestart) {
				return tray.ErrRestart
			}
			return err
		},
		Check: func() error { return checkConfig(abs, log) },
		Open:  open,
		// Whoever starts it by hand wants to see it.
		OpenNow: !background,
		Log:     log,
	})
	if errors.Is(err, tray.ErrRestart) {
		return relaunch()
	}
	return err
}

// alreadyRunning reports whether an agent answers where this one would listen.
func alreadyRunning(cfg *config.Config) bool {
	c := newClient(cfg)
	c.http.Timeout = 2 * time.Second
	_, err := c.status()
	return err == nil
}

// checkConfig loads the config the way a start would, without connecting to
// any host or opening a port.
func checkConfig(path string, log *slog.Logger) error {
	a, err := newAgent(path, log, checking)
	if err != nil {
		return err
	}
	a.close()
	return nil
}

// relaunch starts a new copy of this program with the same arguments. A new
// process, rather than a reload in place, also picks up a replaced program file.
func relaunch() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	args := os.Args[1:]
	if (defaultTray == "true" || slices.Contains(args, "-tray")) && !slices.Contains(args, "-background") {
		args = append(slices.Clone(args), "-background") // its window is still there
	}
	cmd := exec.Command(exe, args...) //nolint:gosec // this program, with the arguments it was started with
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
	return u.String() + "#" + strings.ReplaceAll(url.Values{"token": {cfg.Token}}.Encode(), "+", "%20")
}

// buildTargets also adds a switch to a.docker for each host it can list. A host
// that can't be set up is shown as not reporting, unless strict.
func (a *agent) buildTargets(strict bool) ([]poller.Target, error) {
	var targets []poller.Target
	for _, h := range a.cfg.Hosts {
		var routes []collect.Collector
		sw := &atomic.Bool{}
		sw.Store(h.Docker)
		if h.Mode == config.ModeLocal || h.UsesSSH() {
			a.docker[h.Name] = sw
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
				Key:            a.saved(data.SecretMachineKey + h.Name),
				HostKey:        a.saved(data.SecretHostKey + h.Name),
				Watch:          h.Watch,
				Docker:         sw,
			})
			switch {
			case err == nil:
				routes = append(routes, s)
			case strict:
				return nil, fmt.Errorf("host %s: %w", h.Name, err)
			default:
				a.log.Error("host can't be read", "host", h.Name, "err", err)
				routes = append(routes, collect.Broken{Route: collect.SourceSSH, Err: err})
			}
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
