package pause

import (
	"errors"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

func open(t *testing.T) (*Keeper, *time.Time) {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	list := &services.List{
		Hosts: []services.Host{{ID: "h1", Name: "The box", Addresses: []services.Address{{Address: "192.0.2.5"}}}, {ID: "h2", Name: "elsewhere"}},
		Services: []services.Public{
			{Service: services.Service{ID: "a", Name: "Sonarr", Host: "h1"}}, {Service: services.Service{ID: "b", Name: "Radarr", Host: "h1"}},
			{Service: services.Service{ID: "c", Name: "Blog", Host: "h2"}},
		},
	}
	k, err := New(db, []services.Place{{Name: "pc", Local: true}, {Name: "nas", Address: "192.0.2.5"}}, func() *services.List { return list })
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	k.now = func() time.Time { return now }
	return k, &now
}

var all = []health.Problem{
	{Key: "nas:down", Host: "nas", Text: "nas not reporting"},
	{Key: "service:a", Host: "The box", Text: "Sonarr is down"},
	{Key: "service:b", Host: "The box", Text: "Radarr is down"},
	{Key: "service:c", Host: "elsewhere", Text: "Blog is down"},
}

func texts(p []health.Problem) (out string) {
	for _, x := range p {
		out += x.Text + ". "
	}
	return out
}

func TestOneProblemForAMachine(t *testing.T) {
	k, _ := open(t)
	got := k.Quiet(all)
	if texts(got) != "nas not reporting, and so Sonarr and Radarr are down. Blog is down. " || len(got[0].Covers) != 2 {
		t.Errorf("got %+v", got)
	}
	if got := k.Quiet(all[1:]); texts(got) != texts(all[1:]) {
		t.Errorf("got %+v", got)
	}
	var none *Keeper
	if got := none.Quiet(all); len(got) != len(all) {
		t.Errorf("got %+v", got)
	}
}

func TestPause(t *testing.T) {
	k, now := open(t)
	if err := errors.Join(k.Set("machine:nas", time.Hour), k.Set("service:c", 2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := k.Quiet(all); len(got) != 0 || !k.Paused("a") || !k.Paused("c") {
		t.Errorf("got %+v", got)
	}
	if p := k.Pauses(); len(p) != 2 || p[0].Name != "nas" || len(p[0].Covers) != 2 || p[1].Name != "Blog" {
		t.Errorf("got %+v", p)
	}
	*now = now.Add(61 * time.Minute)
	if got := k.Quiet(all); len(got) != 1 || k.Paused("a") {
		t.Errorf("after an hour: %+v", got)
	}
	if err := k.Set("service:c", 0); err != nil || k.Paused("c") {
		t.Errorf("ended: %v", err)
	}
	if !errors.Is(k.Set("service:x", time.Hour), ErrUnknown) || !errors.Is(k.Set("machine:x", time.Hour), ErrUnknown) || k.Set("service:c", 48*time.Hour) == nil {
		t.Error("took nonsense")
	}
}

func TestMachinesAndTheirHosts(t *testing.T) {
	k := &Keeper{places: []services.Place{{Name: "pc", Local: true}, {Name: "server", Address: "192.0.2.9"}, {Name: "nas", Address: "nas.lan"}, {Name: "vps", Address: "192.0.2.20"}}, here: []string{"localhost", "192.0.2.7"}}
	host := func(id, name, address string) services.Host {
		return services.Host{ID: id, Name: name, Addresses: []services.Address{{Address: address}}}
	}
	got := k.Machines([]services.Host{host("a", "My computer", "192.0.2.7"), host("b", "Box", "192.0.2.9"), host("c", "NAS", "198.51.100.4"), host("d", "Router", "192.0.2.1")})
	want := []string{"a", "b", "c", ""} // by address, by address, by name, and not at all
	for i, m := range got {
		if m.Host != want[i] || m.Local != (i == 0) || len(m.Addresses) != min(i, 1) {
			t.Errorf("%+v, want host %q", m, want[i])
		}
	}
	if none := (*Keeper)(nil).Machines(nil); none == nil || len(none) != 0 {
		t.Errorf("without a keeper: %v", none)
	}
}
