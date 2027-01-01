// Command argus-agent reports host health (CPU, memory, disks) for the Argus app.
// It reads the machine it runs on directly and other Linux hosts over SSH, and
// serves the results as JSON and as a status page. On Windows, -tray adds a
// notification-area icon.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/agent"
	"github.com/lostb053/Argus100/agent/internal/cli"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/drivereader"
	"github.com/lostb053/Argus100/agent/internal/licences"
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

func main() {
	agent.Build = agent.BuildInfo{Version: version, Asset: asset, Made: built, Tray: defaultTray == "true"}
	agent.AttachConsole()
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
		_, _ = fmt.Fprint(flag.CommandLine.Output(), cli.Usage, "\nOptions of the agent itself:\n")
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
	path := agent.ConfigPath(*cfgPath, *trayMode)
	if p, err := filepath.Abs(path); err == nil { // it is shown, and Windows starts it from elsewhere
		path = p
	}
	if flag.NArg() > 0 {
		if err := cli.Run(path, flag.Args()); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "argus-agent:", err)
			os.Exit(1)
		}
		return
	}

	var err error
	switch {
	case *install:
		err = agent.InstallService(path)
	case *remove:
		err = winservice.Remove()
	case *installReader:
		err = drivereader.Install()
	case *removeReader:
		err = drivereader.Remove()
	case *readDrives:
		err = agent.ReadDrivesOnce()
	case *updateNow:
		err = agent.UpdateProgram()
	case winservice.Running():
		err = agent.RunService(path)
	case *once:
		err = agent.RunOnce(path)
	case *trayMode:
		err = agent.RunTray(path, *background)
	default:
		err = agent.RunConsole(path)
	}
	if err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}
