package services

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTerminals(t *testing.T) {
	known := []Host{{ID: "server", Name: "Server", Addresses: []Address{{Address: "192.0.2.2", Priority: 1}, {Address: "10.0.0.2", Priority: 2}}}}
	hosts, terms := Terminals(known, []Login{
		{Name: "n", Address: "10.0.0.2:22", User: "me"},
		{Name: "pi", Address: "pi.lan:2222", User: "admin"},
		{Name: "pi root", Address: "PI.lan:2222", User: "root"},
		{Name: "broken", Address: "nowhere", User: "x"},
	})
	want := []Terminal{
		{ID: "ssh-1", Name: "Server", Host: "server", Port: 22, Username: "me"},
		{ID: "ssh-2", Name: "pi", Host: "ssh-2", Port: 2222, Username: "admin"},
		{ID: "ssh-3", Name: "pi", Host: "ssh-2", Port: 2222, Username: "root"},
	}
	if !reflect.DeepEqual(terms, want) {
		t.Errorf("terminals %+v", terms)
	}
	if len(hosts) != 2 || hosts[1].ID != "ssh-2" || hosts[1].Addresses[0].Address != "pi.lan" {
		t.Errorf("hosts %+v", hosts)
	}
	if len(known) != 1 {
		t.Error("the input changed")
	}
	if _, none := Terminals(nil, nil); none == nil {
		t.Error("no logins should give an empty list, not null")
	}
}

func TestLoginKeys(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loginKeys([]Login{{Name: "none"}, {Name: "ok", KeyFile: file}, {Name: "gone", KeyFile: file + "x"}})
	if want := map[string]string{"ssh:ssh-2": "PRIVATE"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}
