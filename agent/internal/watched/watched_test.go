package watched

import (
	"strings"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/services"
)

func TestLook(t *testing.T) {
	yes := true
	snaps := []collect.Snapshot{
		{
			Name: "server", OK: true, Memory: &collect.Memory{UsedPercent: 84},
			Disks:  []collect.Disk{{Mount: "/", UsedPercent: 34}, {Mount: "/media", UsedPercent: 93}},
			Drives: []collect.Drive{{Device: "sda", Model: "Big one", Passed: &yes, Pending: 3}, {Device: "sdb", Asleep: true}},
			Units: []collect.Unit{
				{Kind: collect.UnitDocker, Name: "jellyfin", State: "running", Up: true},
				{Kind: collect.UnitDocker, Name: "old", State: "exited"},
				{Kind: collect.UnitSystemd, Name: "wpa", State: "failed", Trouble: true}, // nobody watches it
				{Kind: collect.UnitSystemd, Name: "nginx", State: "failed", Trouble: true, Watched: true},
			},
		},
		{Name: "nas", Disks: []collect.Disk{{Mount: "/", UsedPercent: 99}}}, // not reporting: old numbers
	}
	list := &services.List{
		Hosts: []services.Host{{ID: "h1", Name: "Server"}},
		Services: []services.Public{
			{Service: services.Service{ID: "a", Name: "Sonarr", Host: "h1"}, Status: &services.Status{Online: true}},
			{Service: services.Service{ID: "b", Name: "Radarr"}, Status: &services.Status{Down: true, Error: "connection refused"}},
			{Service: services.Service{ID: "c", Name: "New"}},
		},
	}
	want := []string{
		"service:a service Sonarr Server ok up",
		"service:b service Radarr  crit down: connection refused",
		"service:c service New  unknown not checked yet",
		"server:machine machine server server warn memory 84% full",
		"server:disk:/ disk / server ok 34% full",
		"server:disk:/media disk /media server crit 93% full",
		"server:drive:sda drive Big one server warn has 3 unreadable sectors",
		"server:drive:sdb drive sdb server unknown asleep",
		"nas:machine machine nas nas down not reporting",
		"nas:disk:/ disk / nas unknown no news",
		"server:unit:jellyfin container jellyfin server ok running",
		"server:unit:old container old server unknown not running (exited)",
		"server:unit:nginx unit nginx server crit is not running (failed)",
	}
	var got []string
	for _, e := range Look(snaps, list, nil) {
		got = append(got, strings.Join([]string{e.Key, e.Kind, e.Name, e.Host, e.Level.String(), e.Note}, " "))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("eyes are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if Look(nil, nil, nil) == nil {
		t.Error("no eyes should be an empty list, not null")
	}
}
