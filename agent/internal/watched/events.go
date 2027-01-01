package watched

import (
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// Kinds of events.
const (
	EventRestart = "restart"
	EventUpdate  = "update"
	EventWorse   = "worse"
	EventBetter  = "better"
	// The agent started it because someone asked for that, or could not.
	EventFix     = "fix"
	EventUnfixed = "unfixed"
	EventStopped = "stopped"
	// The agent itself stopped looking, or started again.
	EventAsleep = "asleep"
	EventAwake  = "awake"
)

const (
	// booting is how long after its machine something may start without that
	// being an event of its own.
	booting = 10 * time.Minute
	// jitter is how far the computed time of a start may be off.
	jitter = 2 * time.Minute
)

// Event is something that happened to what is watched.
type Event struct {
	At   int64  `json:"at"`  // Unix seconds
	Key  string `json:"key"` // of the item
	Kind string `json:"kind"`
	// Level is what it became, if that is what happened.
	Level health.Level `json:"level"`
	Name  string       `json:"name"`
	Host  string       `json:"host,omitempty"`
	Text  string       `json:"text"` // e.g. "updated to 10.11.1"
}

const (
	agentKey  = "agent"
	agentName = "Argus Agent"
)

// fact is what tells an update or a restart when it changes. Whatever is not
// known is left empty.
type fact struct {
	ID      string `json:"id,omitempty"` // of the container, or the name of the system
	Version string `json:"version,omitempty"`
	Run     string `json:"run,omitempty"`
	// It was started somewhere between From and To, in Unix seconds.
	From int64 `json:"from,omitempty"`
	To   int64 `json:"to,omitempty"`
}

func other(was, is string) bool { return was != "" && is != "" && was != is }

func (is fact) restartedSince(was fact) bool {
	return other(was.Run, is.Run) || was.To > 0 && is.From > was.To+int64(jitter.Seconds())
}

// after returns what is known now, and whether that is worth saving.
func (is fact) after(was fact) (fact, bool) {
	if is.To > 0 && was.To > 0 && !is.restartedSince(was) && is.To > was.To-int64(jitter.Seconds()) {
		is.From, is.To = was.From, was.To // what was known is more exact
	}
	for _, f := range []struct{ was, is *string }{{&was.ID, &is.ID}, {&was.Version, &is.Version}, {&was.Run, &is.Run}} {
		if *f.is == "" {
			*f.is = *f.was // it may just not be running
		}
	}
	return is, is != was
}

// thing is something with facts.
type thing struct {
	key, name, host string
	fact
	// booted is when its machine was started; 0 when that isn't known.
	booted int64
}

// things lists everything in the scene that may be restarted or updated.
func (s Scene) things(now time.Time) []thing {
	var out []thing
	if s.Agent != "" {
		out = append(out, thing{key: agentKey, name: agentName, fact: fact{Version: s.Agent}})
	}
	var boots []int64
	for _, m := range s.Snaps {
		if !m.OK || m.Host == nil || m.Host.UptimeSec == 0 {
			continue
		}
		boot := m.CollectedAt.Unix() - int64(m.Host.UptimeSec) //nolint:gosec // no machine is up that long
		boots = append(boots, boot)
		out = append(out, thing{
			key: m.Name + ":" + KindMachine, name: m.Name,
			fact: fact{ID: systemName(m.Host), Version: kernelName(m.Host), From: boot, To: boot},
		})
		for _, u := range m.Units {
			if !isEye(u) {
				continue
			}
			f := fact{ID: u.ID, Version: u.Version, Run: u.Run}
			if from, to, ok := u.Started(now); ok {
				f.From, f.To = from.Unix(), to.Unix()
			}
			out = append(out, thing{key: unitKey(m.Name, u), name: u.Name, host: m.Name, fact: f, booted: boot})
		}
	}
	if s.Services == nil {
		return out
	}
	for _, v := range s.Services.Services {
		a, ok := s.About[v.ID]
		if !ok {
			continue
		}
		t := thing{key: serviceKey(v.ID), name: v.Name, host: hostName(s.Services.Hosts, v.Host), fact: fact{Version: a.Version}}
		if !a.Started.IsZero() {
			t.From, t.To = a.Started.Unix(), a.Started.Unix()
			for _, b := range boots { // its host may go by another name than the machine
				if t.From >= b && t.From-b < int64(booting.Seconds()) {
					t.booted = b
				}
			}
		}
		out = append(out, t)
	}
	return out
}

// event says what happened to t, if anything did.
func (t thing) event(was fact, now time.Time) (Event, bool) {
	e := Event{At: now.Unix(), Key: t.key, Name: t.name, Host: t.host}
	restarted := t.restartedSince(was)
	if restarted && t.To > 0 {
		e.At = min(t.To, e.At)
	}
	container := t.host != ""
	switch {
	case !container && other(was.ID, t.ID):
		e.Kind, e.Text = EventUpdate, "updated to "+t.ID
	case other(was.Version, t.Version):
		e.Kind, e.Text = EventUpdate, "updated to "+t.Version
	case other(was.ID, t.ID):
		e.Kind, e.Text = EventUpdate, "replaced by a new container"
	case restarted && (t.booted == 0 || e.At-t.booted > int64(booting.Seconds())):
		e.Kind, e.Text = EventRestart, "restarted"
	default:
		return e, false
	}
	return e, true
}

// systemName is the name of the system, without the version numbers that
// Windows adds to it.
func systemName(h *collect.HostInfo) string {
	return strings.TrimSpace(strings.TrimSuffix(h.Platform, h.Kernel))
}

func kernelName(h *collect.HostInfo) string {
	if _, build, ok := strings.Cut(h.Kernel, "Build "); ok {
		return "build " + build
	}
	if h.Kernel == "" {
		return ""
	}
	return "kernel " + h.Kernel
}

func hostName(hosts []services.Host, id string) string {
	for _, h := range hosts {
		if h.ID == id {
			return h.Name
		}
	}
	return ""
}
