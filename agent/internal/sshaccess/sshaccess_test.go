package sshaccess

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/data"
)

const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMwBm7nXiPuqaVOY7ew3JM9DFJJ+pO9iDi2ohFtiXpEs"

type fake struct {
	marks, lines []string
	err          error
	calls        int
}

func (f *fake) WriteKeys(_ context.Context, marks, lines []string) error {
	f.calls++
	f.marks, f.lines = marks, lines
	return f.err
}

func TestClean(t *testing.T) {
	if got, err := Clean(key + " me@phone\n"); err != nil || got != key {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "hello", `command="x" ` + key, key + "\n" + key, "ssh-ed25519 AAAA"} {
		if got, err := Clean(bad); err == nil {
			t.Errorf("%q became %q", bad, got)
		}
	}
}

func TestPhonesComeAndGo(t *testing.T) {
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	server, nas := &fake{}, &fake{err: errors.New("no route")}
	phones := []Phone{{"a", "Pixel\n8", key}}
	told := map[string][]string{}
	open := func() *Keeper {
		k, err := Open(db, []Machine{{"server", server}, {"nas", nas}}, func() []Phone { return phones }, func(id string, m []string) { told[id] = m }, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	k := open()
	k.look(t.Context())
	if !reflect.DeepEqual(server.lines, []string{key + " argus-phone:a Pixel 8"}) || !reflect.DeepEqual(told["a"], []string{"server"}) {
		t.Errorf("lines %q, told %v", server.lines, told)
	}
	if tr := k.Trouble(); len(tr) != 1 || tr[0].Machine != "nas" || tr[0].Phone != "a" || !strings.HasPrefix(tr[0].Line, key) {
		t.Errorf("got %+v", tr)
	}
	nas.err = nil
	k = open()
	k.look(t.Context())
	if server.calls != 1 || len(told["a"]) != 2 || len(k.Trouble()) != 0 {
		t.Errorf("%d calls, told %v, %v", server.calls, told, k.Trouble())
	}

	// Removed while one is off: it is told once it is back.
	phones, nas.err = nil, errors.New("off")
	k.look(t.Context())
	if !reflect.DeepEqual(server.marks, []string{"argus-phone:a "}) || server.lines != nil {
		t.Errorf("took out %q", server.marks)
	}
	nas.err = nil
	k = open()
	k.look(t.Context())
	k.look(t.Context())
	if nas.calls != 4 || server.calls != 2 || !reflect.DeepEqual(nas.marks, []string{"argus-phone:a "}) {
		t.Errorf("nas %d calls, server %d, %q", nas.calls, server.calls, nas.marks)
	}
}
