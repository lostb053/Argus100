package fix

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

// takeOver has a program run as the agent's own user. It is not among what Do
// does: only somebody at the computer can agree to it.
const takeOver = "take-over"

// allowing is what is busy while Windows asks about services.
const allowing = "allow"

// elevator returns the way to ask Windows for an administrator, or nil.
func (m *Machine) elevator() collect.Elevator {
	if m == nil || !m.Local {
		return nil
	}
	if e, ok := m.Starter.(collect.Elevator); ok && e.CanAsk() {
		return e
	}
	return nil
}

func (m *Machine) allow(command string) Allow {
	windows := strings.HasPrefix(command, "sc.exe")
	return Allow{Host: m.Name, Command: command, Windows: windows, Ask: windows && m.elevator() != nil}
}

// Allow has Windows ask for an administrator, so that the agent may do more on
// its own computer: start and stop the service behind key, or take over the
// program there. Without a key it is about all services that it may not yet.
func (f *Fixer) Allow(ctx context.Context, key string) (string, error) {
	f.mu.Lock()
	on, k := f.on, f.saved.Ways[key]
	var names []string
	i := slices.IndexFunc(f.machines, func(m Machine) bool { return m.Local })
	for its, w := range f.saved.Ways {
		if (key == "" || its == key) && i >= 0 && w.Machine == f.machines[i].Name && w.Way.Denied && w.Way.Kind == collect.UnitWindows && !slices.Contains(names, w.Way.Name) {
			names = append(names, w.Way.Name)
		}
	}
	f.mu.Unlock()
	switch {
	case !on:
		return "", ErrOff
	case i < 0 || f.machines[i].elevator() == nil:
		return "", errors.New("there is no way to ask Windows for an administrator here")
	case k.Way.Denied && k.Way.Kind == collect.WayProgram && k.Machine == f.machines[i].Name:
		text, err := f.do(ctx, key, takeOver, "")
		f.refresh(context.WithoutCancel(ctx), key)
		return text, err
	case len(names) == 0:
		return "", ErrUnknown
	}
	slices.Sort(names)
	f.mu.Lock()
	busy := f.busy[allowing]
	f.busy[allowing] = true
	f.mu.Unlock()
	if busy {
		return "", errors.New("it is being asked already")
	}
	return inTime(ctx, fixTimeout, func(ctx context.Context) (string, error) {
		err := f.machines[i].elevator().Let(ctx, names)
		f.mu.Lock()
		delete(f.busy, allowing)
		f.mu.Unlock()
		f.log.Info("allow", "services", names, "err", err)
		if err != nil {
			return "", err
		}
		f.find(ctx, false) // what was denied is always due
		return fmt.Sprintf("Argus may start and stop %s now", strings.Join(names, ", ")), nil
	})
}
