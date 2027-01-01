package client

import (
	"strings"
	"testing"
)

func TestLocalAddress(t *testing.T) {
	for listen, want := range map[string]string{
		"192.168.1.10:7780 127.0.0.1:7781": "127.0.0.1:7781", ":7780": "127.0.0.1:7780", "[::]:7780": "127.0.0.1:7780", "[::1]:7780": "[::1]:7780", "192.168.1.10:7780": "192.168.1.10:7780",
	} {
		if got := localAddress(strings.Fields(listen)); got != want {
			t.Errorf("%s: %s", listen, got)
		}
	}
}

func TestByNameWantsAnIDForDoubles(t *testing.T) {
	names := func(s string) (string, string) { return s, strings.ToLower(s[:1]) }
	if _, err := ByName([]string{"A1", "A2"}, "a", names); err == nil || !strings.Contains(err.Error(), "A1, A2") {
		t.Errorf("err = %v", err)
	}
	if got, err := ByName([]string{"A1", "A2"}, "A2", names); err != nil || got != "A2" {
		t.Errorf("got %s, %v", got, err)
	}
}
