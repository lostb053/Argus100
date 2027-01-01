package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/drivereader"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/tray"
	"github.com/lostb053/Argus100/agent/internal/window"
	"github.com/lostb053/Argus100/agent/internal/winservice"
)

// installedConfig is where install-linux.sh puts the config.
const installedConfig = "/etc/argus-agent/config.yaml"

// ConfigPath defaults to config.yaml beside the executable, so a
// double-clicked tray build finds its config whatever the working folder is. The
// tray app makes a missing one there too.
func ConfigPath(flagValue string, forTray bool) string {
	if flagValue != "" {
		return flagValue
	}
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "config.yaml"); config.Exists(p) || forTray && !config.Exists("config.yaml") {
			return p
		}
	}
	if !config.Exists("config.yaml") && config.Exists(installedConfig) {
		return installedConfig
	}
	return "config.yaml"
}

// RunConsole runs the agent in a terminal, or for systemd.
func RunConsole(cfgPath string) error {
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

// RunOnce reads every machine once and prints what it found.
func RunOnce(cfgPath string) error {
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

// ReadDrivesOnce gives up after a while, since a broken drive may never answer.
func ReadDrivesOnce() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return drivereader.Read(ctx)
}

// InstallService checks the config first, since a service can't show what is
// wrong with it.
func InstallService(cfgPath string) error {
	abs, err := filepath.Abs(cfgPath) // services start in System32
	if err != nil {
		return err
	}
	if err := checkConfig(abs, slog.Default()); err != nil {
		return err
	}
	return winservice.Install(abs)
}

// Serve runs the agent until ctx is cancelled.
func Serve(ctx context.Context, cfgPath string, log *slog.Logger) error {
	a, err := newAgent(cfgPath, log, serving)
	if err != nil {
		return err
	}
	return a.serve(ctx)
}

// RunService runs the agent as a Windows service.
func RunService(cfgPath string) error {
	log, _, closeLog := fileLog(filepath.Dir(cfgPath))
	defer closeLog()
	err := winservice.Run(func(ctx context.Context) error {
		return Serve(ctx, cfgPath, log)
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

// RunTray logs to a file beside the config, since the tray build has no
// console, and hands the agent to the tray.
func RunTray(cfgPath string, background bool) error {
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
		Version:   Build.Version,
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
	c := client.New(cfg)
	c.HTTP.Timeout = 2 * time.Second
	_, err := c.Status()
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
	if (Build.Tray || slices.Contains(args, "-tray")) && !slices.Contains(args, "-background") {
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
