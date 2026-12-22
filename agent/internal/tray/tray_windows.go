//go:build windows

// Package tray shows the agent in the Windows notification area: an icon
// coloured by overall health, one menu line per host, and shortcuts to the
// status page, the config folder and the log.
package tray

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/trayicon"
)

// Options configures the tray.
type Options struct {
	Version   string
	PageURL   string // opened by "Open status page"; may carry #token=
	ConfigDir string
	LogFile   string
	HostNames []string
	// Snapshots returns the latest host data.
	Snapshots func() []collect.Snapshot
	// Services returns the services that are down.
	Services func() []health.Problem
	// Serve runs the agent until ctx is cancelled. ErrRestart restarts it.
	Serve func(ctx context.Context) error
	// Check reports whether the config on disk can be loaded. Restart is
	// refused when it fails, so a typo never takes a running agent down.
	Check func() error
	Log   *slog.Logger
}

// Supported reports whether this build can show a tray icon.
const Supported = true

// Run shows the tray and runs the agent until Quit is chosen or the agent
// stops with an error, which it returns. It returns ErrRestart if Restart was
// chosen.
func Run(o Options) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveErr := make(chan error, 1)
	var restart atomic.Bool

	onReady := func() {
		icons := map[health.Level][]byte{}
		for _, l := range []health.Level{health.Unknown, health.OK, health.Warn, health.Crit, health.Down} {
			icons[l] = trayicon.ForLevel(l)
		}
		systray.SetIcon(icons[health.Unknown])
		systray.SetTooltip("Argus Agent: starting")

		head := systray.AddMenuItem("Argus Agent "+o.Version, "")
		head.Disable()
		hostItems := make([]*systray.MenuItem, len(o.HostNames))
		for i, name := range o.HostNames {
			hostItems[i] = systray.AddMenuItem(name+": collecting…", "")
			hostItems[i].Disable()
		}
		systray.AddSeparator()
		openWindow := systray.AddMenuItem("Open Argus Agent", "Status, services and settings")
		openPage := systray.AddMenuItem("Open in browser", "The same page in your browser")
		openConfig := systray.AddMenuItem("Open config folder", o.ConfigDir)
		openLog := systray.AddMenuItem("Open log", o.LogFile)
		systray.AddSeparator()
		systray.SetOnTapped(func() { openAppWindow(o.PageURL, o.Log) })
		restartItem := systray.AddMenuItem("Restart (reload config)", "Read config.yaml again and restart the agent")
		quit := systray.AddMenuItem("Quit", "Stop the agent")

		go func() {
			err := o.Serve(ctx)
			serveErr <- err
			if errors.Is(err, ErrRestart) {
				systray.Quit()
				return
			}
			if err != nil {
				systray.SetIcon(icons[health.Down])
				systray.SetTooltip(trim("Argus Agent stopped: " + err.Error()))
				head.SetTitle(trim("Stopped: " + err.Error()))
			}
		}()

		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			last := health.Level(-1)
			for {
				snaps := o.Snapshots()
				down := o.Services()
				lvl := health.Overall(snaps)
				for _, p := range down {
					lvl = max(lvl, p.Level)
				}
				if lvl != last {
					systray.SetIcon(icons[lvl])
					last = lvl
				}
				systray.SetTooltip(tooltip(append(health.Problems(snaps), down...), len(snaps), lvl))
				byName := map[string]collect.Snapshot{}
				for _, s := range snaps {
					byName[s.Name] = s
				}
				for i, name := range o.HostNames {
					if s, ok := byName[name]; ok {
						hostItems[i].SetTitle(HostLine(s))
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()

		go func() {
			for {
				select {
				case <-openWindow.ClickedCh:
					openAppWindow(o.PageURL, o.Log)
				case <-openPage.ClickedCh:
					shellOpen(o.PageURL, o.Log)
				case <-openConfig.ClickedCh:
					shellOpen(o.ConfigDir, o.Log)
				case <-openLog.ClickedCh:
					shellOpen(o.LogFile, o.Log)
				case <-restartItem.ClickedCh:
					if err := o.Check(); err != nil {
						o.Log.Error("restart refused: config is not valid", "err", err)
						// On its own goroutine: the box waits for OK, and the menu must keep working.
						go showError("Argus Agent was not restarted. It keeps running with the previous config.\n\n" + err.Error())
						continue
					}
					o.Log.Info("restarting")
					restart.Store(true)
					systray.Quit()
					return
				case <-quit.ClickedCh:
					systray.Quit()
					return
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	systray.Run(onReady, cancel)
	cancel()
	select {
	case err := <-serveErr:
		if restart.Load() {
			return ErrRestart // also after a failed start: a fixed config is why it was chosen
		}
		return err
	case <-time.After(6 * time.Second):
		if restart.Load() {
			return ErrRestart
		}
		return nil
	}
}

func showError(text string) {
	body, err1 := windows.UTF16PtrFromString(text)
	title, err2 := windows.UTF16PtrFromString("Argus Agent")
	if err1 != nil || err2 != nil {
		return
	}
	_, _ = windows.MessageBox(0, body, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

// HostLine is one host's menu entry, e.g. "server · CPU 10% · RAM 27% · disk / 21%".
func HostLine(s collect.Snapshot) string {
	if !s.OK {
		return trim(s.Name + ": not reporting (" + s.Error + ")")
	}
	parts := []string{s.Name}
	if s.CPU != nil {
		parts = append(parts, fmt.Sprintf("CPU %.0f%%", s.CPU.Percent))
	}
	if s.Memory != nil {
		parts = append(parts, fmt.Sprintf("RAM %.0f%%", s.Memory.UsedPercent))
	}
	if d := health.FullestDisk(s); d != nil {
		parts = append(parts, fmt.Sprintf("disk %s %.0f%%", d.Mount, d.UsedPercent))
	}
	return strings.Join(parts, " · ")
}

func tooltip(problems []health.Problem, hosts int, lvl health.Level) string {
	if lvl == health.Unknown {
		return "Argus Agent: collecting…"
	}
	if len(problems) == 0 {
		return fmt.Sprintf("Argus Agent: %d host(s) healthy", hosts)
	}
	texts := make([]string, len(problems))
	for i, p := range problems {
		texts[i] = p.Text
	}
	return trim("Argus Agent: " + strings.Join(texts, ", "))
}

// trim keeps text within the tray's 127-character tooltip limit.
func trim(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[:119]) + "…"
	}
	return s
}

// openAppWindow shows the page in a window of its own, without tabs or an
// address bar. Edge is part of Windows; if it is gone, the browser will do.
func openAppWindow(url string, log *slog.Logger) {
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		exe := filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(exe); root == "" || err != nil { //nolint:gosec // Windows sets these folders
			continue
		}
		cmd := exec.Command(exe, "--app="+url, "--window-size=1180,860") //nolint:gosec // Edge, with our own page
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return
		}
	}
	shellOpen(url, log)
}

func shellOpen(target string, log *slog.Logger) {
	verb, err1 := windows.UTF16PtrFromString("open")
	file, err2 := windows.UTF16PtrFromString(target)
	if err1 != nil || err2 != nil {
		return
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		log.Warn("open failed", "target", target, "err", err)
	}
}
