package collect

import (
	"errors"
	"strings"
	"testing"
)

// waysOutput is a server as an ordinary user sees it: only the process on port
// 3000 is their own.
const waysOutput = `@@id
1000
@@listen
00000000:1FA0 111
00000000000000000000000000000000:2328 112
00000000:0BB8 1000
00000000:0035 0
0100007F:1F90 0
00000000:0050 0
00000000:24E3 1000
00000000:1A0B 113
@@own
LISTEN 0      511    0.0.0.0:3000 0.0.0.0:* users:(("node",pid=77,fd=19))
LISTEN 0      4096      [::]:9443    [::]:* users:(("dashboard",pid=78,fd=7))
@@users
0 /proc/1
0 /proc/20
0 /proc/21
0 /proc/22
111 /proc/40
112 /proc/50
112 /proc/51
1000 /proc/77
1000 /proc/78
1000 /proc/79
113 /proc/90
113 /proc/91
@@groups
/proc/20/cgroup:0::/system.slice/AdGuardHome.service
/proc/21/cgroup:0::/system.slice/nginx.service
/proc/22/cgroup:0::/system.slice/docker.service
/proc/40/cgroup:0::/system.slice/jellyfin.service
/proc/50/cgroup:0::/system.slice/thelounge.service
/proc/51/cgroup:0::/user.slice/user-112.slice/user@112.service/init.scope
/proc/77/cgroup:0::/system.slice/board-web.service
/proc/78/cgroup:0::/user.slice/user-1000.slice/user@1000.service/app.slice/dashboard.service
/proc/79/cgroup:0::/user.slice/user-1000.slice/session-3.scope
/proc/90/cgroup:0::/system.slice/one.service
/proc/91/cgroup:0::/system.slice/two.service
/proc/95/cgroup:12:pids:/docker/0123456789abcdef0123
@@sudo
Matching Defaults entries for me on server:
    env_reset, secure_path=/usr/local/sbin\:/usr/local/bin\:/usr/sbin\:/usr/bin

User me may run the following commands on server:
    (ALL : ALL) ALL
    (www-data) NOPASSWD: ALL
    (root) NOPASSWD: /usr/bin/systemctl restart jellyfin.service, /usr/bin/systemctl
        restart AdGuardHome, /usr/sbin/smartctl
@@end
`

func TestLinuxWays(t *testing.T) {
	f, err := parseLinuxFacts(waysOutput)
	if err != nil {
		t.Fatal(err)
	}
	byPort, byUnit := f.ways([]Served{
		{8096, []string{"Films"}}, {9000, []string{"Chat"}}, {3000, []string{"Board"}}, {9443, nil},
		{53, []string{"AdGuard Home"}}, {8080, []string{"Caddy"}}, {80, []string{"nginx"}}, {6667, []string{"Three"}}, {1234, []string{"Nobody"}},
	}, []string{"jellyfin.service", "cron.service", "--now"})
	for port, want := range map[int]Way{
		8096: {Kind: UnitSystemd, Name: "jellyfin.service"},                // the only one of its user, and allowed
		9000: {Kind: UnitSystemd, Name: "thelounge.service", Denied: true}, // not allowed
		3000: {Kind: UnitSystemd, Name: "board-web.service", Denied: true}, // the process is known
		9443: {Kind: UnitSystemd, Name: "dashboard.service", Own: true},    // needs no permission
		53:   {Kind: UnitSystemd, Name: "AdGuardHome"},                     // one of many of root, by its name; allowed without the suffix
		80:   {Kind: UnitSystemd, Name: "nginx.service", Denied: true},     // likewise
	} {
		if got := byPort[port]; got != want {
			t.Errorf("port %d: got %+v, want %+v", port, got, want)
		}
	}
	if len(byPort) != 6 { // 8080 and 6667 could be any of several, and nothing is on 1234
		t.Errorf("got %+v", byPort)
	}
	if len(byUnit) != 2 || byUnit["jellyfin.service"].Denied || !byUnit["cron.service"].Denied {
		t.Errorf("got %+v", byUnit)
	}

	f.uid = "0"
	if w, ok := f.way(Served{Port: 9000}); !ok || w.Denied {
		t.Errorf("root may do anything: got %+v", w)
	}
	if _, err := parseLinuxFacts("@@id\n0\n"); !errors.Is(err, ErrTruncated) {
		t.Errorf("cut off: got %v", err)
	}
}

func TestCgroups(t *testing.T) {
	for group, want := range map[string]string{
		"1:name=systemd:/system.slice/sonarr.service": "sonarr.service", "0::/system.slice/web@8080.service/payload": "web@8080.service",
		"0::/system.slice/docker-0123456789abcdef.scope": "0123456789abcdef", "0::/system.slice/docker.service": "", "0::/user.slice/user@1000.service/init.scope": "",
		"0::/system.slice/$(reboot).service": "",
	} {
		w, ok := cgroupWay(group)
		if ok != (want != "") || ok && w.Name != want {
			t.Errorf("%s: got %+v, %v", group, w, ok)
		}
	}
}

func TestSudoRules(t *testing.T) {
	for listing, want := range map[string]bool{
		"    (ALL : ALL) ALL":                                              false,
		"    (ALL : ALL) NOPASSWD: ALL":                                    true,
		"    (root) NOPASSWD: /usr/bin/systemctl":                          true,
		"    (root) NOPASSWD: /bin/systemctl restart web.service":          true,
		"    (root) NOPASSWD: /bin/systemctl restart web*":                 true,
		"    (root) NOPASSWD: /bin/systemctl ^restart (web|db)\\.service$": true,
		"    (root) NOPASSWD: /bin/systemctl ^restart (web$":               false,
		"    (root) NOPASSWD: /bin/systemctl stop web.service":             false,
		"    (root) NOPASSWD: ALL, !/bin/systemctl restart web.service":    false,
		"    (root) SETENV: NOPASSWD: ALL\n    (ALL) PASSWD: ALL":          false,
		"    (backup) NOPASSWD: ALL":                                       false,
		"Sorry, user me may not run sudo on server.":                       false,
	} {
		if got := allowed(parseSudo(listing), "restart web.service"); got != want {
			t.Errorf("%s: got %v", listing, got)
		}
	}
}

func TestStartScripts(t *testing.T) {
	for want, w := range map[string]Way{
		"docker restart 'web'":                     {Kind: UnitDocker, Name: "web"},
		"$sudo systemctl restart 'web.service'":    {Kind: UnitSystemd, Name: "web.service"},
		"systemctl --user restart 'web@1.service'": {Kind: UnitSystemd, Name: "web@1.service", Own: true},
	} {
		if got, err := linuxStartScript(w); err != nil || !strings.Contains(got, want) {
			t.Errorf("got %q, %v", got, err)
		}
	}
	for _, w := range []Way{{Kind: UnitDocker, Name: "-f"}, {Kind: UnitSystemd, Name: "a b"}, {Kind: UnitSystemd, Name: "x'; reboot #"}, {Kind: WayProgram, Name: "x"}, {}} {
		if _, err := linuxStartScript(w); err == nil {
			t.Errorf("%+v can be started", w)
		}
	}
	failed := errors.New("exit status 1")
	if err := startError("Stopping\nsudo: a password is required\n", failed); err == nil || err.Error() != "sudo: a password is required" {
		t.Errorf("got %v", err)
	}
	if err := startError(" ", failed); !errors.Is(err, failed) {
		t.Errorf("got %v", err)
	}
	if err := startError("web\n", nil); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestAllowing(t *testing.T) {
	got, err := allowCommand("me\n/usr/bin/systemctl\n", []string{"a.service", `dev-b\x2dc:1.service`})
	want := `printf '%s\n' 'me ALL=(root) NOPASSWD: /usr/bin/systemctl restart a.service, /usr/bin/systemctl stop a.service, /usr/bin/systemctl restart dev-b\\x2dc\:1.service, /usr/bin/systemctl stop dev-b\\x2dc\:1.service' | sudo sh -c 'f=/etc/sudoers.d/argus-agent-fixes; cat >$f.new && chmod 440 $f.new && visudo -cf $f.new && mv $f.new $f'`
	if err != nil || got != want {
		t.Errorf("got %s, %v", got, err)
	}
	// What sudo then lists allows it.
	listed := parseSudo("    (root) NOPASSWD: /usr/bin/systemctl restart a.service, /usr/bin/systemctl restart dev-b\\\\x2dc\\:1.service")
	if !allowed(listed, "restart a.service") || !allowed(listed, `restart dev-b\x2dc:1.service`) || allowed(listed, "restart c.service") {
		t.Errorf("got %+v", listed)
	}
	for _, c := range []struct {
		out      string
		services []string
	}{{"me\n", []string{"a.service"}}, {"me\n/usr/bin/systemctl", nil}, {"me\n/usr/bin/systemctl", []string{"a, ALL"}}} {
		if got, err := allowCommand(c.out, c.services); err == nil {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func TestSameName(t *testing.T) {
	for service, want := range map[string]bool{
		"jellyfin": true, "Jellyfin-Server": true, "jellyfind": true, "jellyfin-backup": false, "my-jellyfin": false, "jelly": false,
	} {
		if sameName(service, "Jellyfin") != want {
			t.Errorf("%s: got %v", service, !want)
		}
	}
	if sameName("server", "") {
		t.Error("no name is a name")
	}
}
