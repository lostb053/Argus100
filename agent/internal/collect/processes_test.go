package collect

import "testing"

func TestBehind(t *testing.T) {
	p := &processes{
		listeners: map[int]uint32{8989: 100, 9797: 111, 8080: 121, 1337: 130, 5000: 140, 443: 4, 3306: 150, 8020: 160, 7000: 171, 9000: 999},
		all: map[uint32]process{
			4: {0, 0, "System"}, 10: {4, 1, "wininit.exe"}, 11: {10, 2, "services.exe"}, 12: {11, 3, "svchost.exe"}, 20: {19, 5, "explorer.exe"},
			100: {12, 50, "Films.exe"},                              // a task started it
			110: {20, 50, "Stats.exe"}, 111: {110, 51, "stats.exe"}, // it starts itself again
			120: {11, 50, "nssm.exe"}, 122: {120, 51, "cmd.exe"}, 121: {122, 52, "java.exe"}, // a service looks after it
			130: {11, 50, "Buttons.exe"}, 140: {130, 60, "node.exe"}, // one service started it by the way
			150: {120, 40, "old.exe"}, // older than what has its parent's number now
			160: {20, 50, "com.docker.backend.exe"},
			170: {20, 50, "node.exe"}, 172: {170, 51, "cmd.exe"}, 171: {172, 52, "node.exe"},
		},
		services: map[uint32]string{120: "Web shop", 130: "Buttons"},
	}
	for port, want := range map[int]struct {
		service string
		pid     uint32
	}{8989: {"", 100}, 9797: {"", 110}, 8080: {"Web shop", 120}, 1337: {"Buttons", 130}, 5000: {"", 140}, 3306: {"", 150}, 7000: {"", 171}, 443: {}, 8020: {}, 9000: {}, 1: {}} {
		service, pid, ok := p.behind(port)
		if service != want.service || pid != want.pid || ok != (want.pid != 0) {
			t.Errorf("port %d: got %q, %d, %v", port, service, pid, ok)
		}
	}
	// A broken list has an end, too.
	p = &processes{listeners: map[int]uint32{1: 1}, all: map[uint32]process{1: {2, 0, "a"}, 2: {1, 0, "b"}}}
	if _, pid, ok := p.behind(1); !ok || pid != 1 {
		t.Errorf("got %d, %v", pid, ok)
	}
}
