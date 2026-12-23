package collect

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

const unitsOutput = `@@docker
{"Names":"vaultwarden","Image":"vaultwarden/server:latest","State":"running","Status":"Up 10 hours (healthy)","Ports":"0.0.0.0:8080-\u003e80/tcp, [::]:8080-\u003e80/tcp, 127.0.0.1:9000-\u003e9000/tcp, 443/tcp","Labels":"a=b,com.docker.compose.project=vault,c=d"}
{"Names":"auth","Image":"authelia/authelia","State":"running","Status":"Up 2 minutes (unhealthy)"}
{"Names":"old","Image":"x","State":"exited","Status":"Exited (0) 3 days ago"}
@@stats
{"Name":"vaultwarden","CPUPerc":"0.15%","MemUsage":"12.5MiB / 7.7GiB"}
{"Name":"auth","CPUPerc":"--","MemUsage":"-- / --"}
@@failed
wpa_supplicant@wlp2s0.service loaded failed failed WPA supplicant daemon (interface-specific version)
nginx.service loaded failed failed A web server
@@watched
Id=auth.service
LoadState=not-found
ActiveState=inactive
SubState=dead

Id=cloudflared.service
LoadState=loaded
ActiveState=active
SubState=running
InvocationID=0f3c

Id=nginx.service
LoadState=loaded
ActiveState=failed
SubState=failed

Id=typo.service
LoadState=not-found
ActiveState=inactive
SubState=dead
@@end
`

func TestParseLinuxUnits(t *testing.T) {
	units, err := parseLinuxUnits(unitsOutput, []string{"auth", "cloudflared", "nginx", "typo"})
	if err != nil {
		t.Fatal(err)
	}
	cpu := 0.15
	want := []Unit{
		{Kind: UnitDocker, Name: "auth", State: "running", Detail: "Up 2 minutes (unhealthy)", Image: "authelia/authelia", Up: true, Trouble: true, Watched: true},
		{Kind: UnitDocker, Name: "old", State: "exited", Detail: "Exited (0) 3 days ago", Image: "x"},
		{Kind: UnitDocker, Name: "vaultwarden", State: "running", Detail: "Up 10 hours (healthy)", Image: "vaultwarden/server:latest", Up: true, Project: "vault", Ports: []string{"8080→80/tcp", "localhost:9000→9000/tcp"}, CPUPercent: &cpu, Memory: 13107200},
		{Kind: UnitSystemd, Name: "cloudflared", State: "active", Detail: "running", Up: true, Watched: true, Run: "0f3c"},
		{Kind: UnitSystemd, Name: "nginx", State: "failed", Detail: "failed", Trouble: true, Watched: true},
		{Kind: UnitSystemd, Name: "typo", State: "not found", Watched: true},
		{Kind: UnitSystemd, Name: "wpa_supplicant@wlp2s0", State: "failed", Trouble: true},
	}
	if len(units) != len(want) {
		t.Fatalf("units = %+v", units)
	}
	for i := range want {
		if !reflect.DeepEqual(units[i], want[i]) {
			t.Errorf("unit %d = %+v, want %+v", i, units[i], want[i])
		}
	}
}

func TestStarted(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for status, want := range map[string][2]time.Duration{
		"Up Less than a second":      {2 * time.Second, time.Second},
		"Up 40 seconds (healthy)":    {41 * time.Second, 40 * time.Second},
		"Up About a minute (Paused)": {2 * time.Minute, time.Minute},
		"Up About an hour":           {2 * time.Hour, 30 * time.Minute},
		"Up 3 days":                  {4 * 24 * time.Hour, 3*24*time.Hour - 30*time.Minute},
	} {
		from, to, ok := Unit{Kind: UnitDocker, Detail: status}.Started(now)
		if !ok || now.Sub(from) != want[0] || now.Sub(to) != want[1] {
			t.Errorf("%q: started %v to %v ago, want %v", status, now.Sub(from), now.Sub(to), want)
		}
	}
	for _, status := range []string{"Exited (0) 3 days ago", "Created", "Restarting (1) 5 seconds ago", ""} {
		if _, _, ok := (Unit{Kind: UnitDocker, Detail: status}).Started(now); ok {
			t.Errorf("%q is taken to be up", status)
		}
	}
}

func TestDockerDownKeepsServices(t *testing.T) {
	units, err := parseLinuxUnits("@@docker\n@@dockerdown\n@@failed\nx.service loaded failed failed X\n@@end\n", nil)
	if !errors.Is(err, errDockerDown) || len(units) != 1 {
		t.Errorf("units = %+v, err %v", units, err)
	}
}

func TestDockerOnlyWhenAsked(t *testing.T) {
	if s := linuxUnitsScript([]string{"nginx"}, false); strings.Contains(s, "docker") || !strings.Contains(s, "nginx") {
		t.Errorf("switched off, the script is\n%s", s)
	}
	if s := linuxUnitsScript(nil, true); !strings.Contains(s, "docker ps -a") {
		t.Errorf("switched on, the script is\n%s", s)
	}
	if units, err := parseLinuxUnits("@@nodocker\n@@failed\nx.service loaded failed failed X\n@@end\n", nil); !errors.Is(err, errNoDocker) || len(units) != 1 {
		t.Errorf("without Docker: %+v, err %v", units, err)
	}
}
