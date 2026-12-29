// Package winservice runs the agent as a Windows service.
package winservice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const name = "argus-agent"

// Running reports whether Windows started this process as a service.
func Running() bool {
	is, err := svc.IsWindowsService()
	return err == nil && is
}

// Run answers Windows and runs serve until the service is stopped.
func Run(serve func(ctx context.Context) error) error {
	h := &handler{serve: serve}
	if err := svc.Run(name, h); err != nil {
		return err
	}
	return h.err
}

type handler struct {
	serve func(ctx context.Context) error
	err   error
}

// Execute is called by svc.Run.
func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.serve(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case h.err = <-done:
			if h.err != nil {
				return true, 1 // a failure, so Windows restarts it
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 10_000}
				cancel()
			}
		}
	}
}

// Install registers this program as a service that starts with Windows and is
// restarted when it fails, and starts it. It needs an administrator.
func Install(configPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.CreateService(name, exe, mgr.Config{
		DisplayName: "Argus Agent",
		Description: "Reports the health of machines and service uptime to the Argus app.",
		StartType:   mgr.StartAutomatic,
		// The addresses in listen, such as WireGuard's, come up late.
		DelayedAutoStart: true,
	}, "-config", configPath)
	if err != nil {
		return fmt.Errorf("create the service: %w", err)
	}
	defer func() { _ = s.Close() }()
	again := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 30 * time.Second}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{again, again, again}, 24*60*60); err != nil {
		return err
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	return s.Start()
}

// Remove stops and removes the service.
func Remove() error {
	m, err := connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return errors.New("the service is not installed")
	}
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if _, err := s.Control(svc.Stop); err == nil {
		for range 40 {
			st, err := s.Query()
			if err != nil || st.State == svc.Stopped {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	return s.Delete()
}

func connect() (*mgr.Mgr, error) {
	m, err := mgr.Connect()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return nil, errors.New("this needs an administrator's terminal")
	}
	return m, err
}
