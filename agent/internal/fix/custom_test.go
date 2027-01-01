package fix

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

// bench is a home where scripts can be run.
type bench struct {
	*home
	ran []string
	out string
	err error
	// wait holds a script up until it is closed.
	wait chan struct{}
}

func (b *bench) Script(ctx context.Context, script string) (string, error) {
	b.mu.Lock()
	b.ran = append(b.ran, script)
	b.mu.Unlock()
	if b.wait != nil {
		select {
		case <-b.wait:
		case <-ctx.Done():
			return b.out, ctx.Err()
		}
	}
	return b.out, b.err
}

func (b *bench) fixer(t *testing.T) *Fixer {
	t.Helper()
	f := b.home.fixer(t, open(t))
	for i := range f.machines {
		f.machines[i].Starter = b
	}
	return f
}

func TestCustomFixesAreKept(t *testing.T) {
	b := &bench{home: newHome()}
	f := b.fixer(t)
	for _, c := range []struct {
		c    Custom
		want string
	}{
		{Custom{ID: "a", Script: "x"}, "name"},
		{Custom{ID: "a", Name: "two\nlines", Script: "x"}, "one line"},
		{Custom{ID: "a", Name: "Mount", Script: " \n"}, "what it should run"},
		{Custom{ID: "a", Name: "Mount", Script: strings.Repeat("x", maxScript+1)}, "too long"},
		{Custom{ID: "a", Name: "Mount", Script: "x", Host: "moon"}, "moon"},
		{Custom{ID: "../a", Name: "Mount", Script: "x"}, "ID"},
	} {
		if err := f.PutCustom(c.c); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: got %v, want something about %q", c.c.Name, err, c.want)
		}
	}
	if err := errors.Join(f.PutCustom(Custom{ID: "a", Name: " Mount ", Script: "mount /films\r\necho ok\n"}), f.PutCustom(Custom{ID: "b", Name: "Clean", Script: "rm -rf /tmp/x", Host: "server"})); err != nil {
		t.Fatal(err)
	}
	if err := f.PutCustom(Custom{ID: "c", Name: "mount", Script: "x"}); err == nil {
		t.Error("two have the same name")
	}
	if err := f.PutCustom(Custom{ID: "b", Name: "Clean up", Script: "true", Host: "server"}); err != nil {
		t.Fatal(err)
	}
	again, err := New(f.db, f.machines, b, b.latest, f.log)
	if err != nil {
		t.Fatal(err)
	}
	want := []Custom{{ID: "a", Name: "Mount", Host: "pc", Script: "mount /films\necho ok"}, {ID: "b", Name: "Clean up", Host: "server", Script: "true"}}
	if !slices.Equal(again.custom, want) {
		t.Errorf("got %+v", again.custom)
	}
	if err := again.DeleteCustom("a"); err != nil {
		t.Fatal(err)
	}
	if err := again.DeleteCustom("a"); !errors.Is(err, ErrNoCustom) {
		t.Errorf("got %v", err)
	}
	if l := again.List(); len(l.Custom) != 1 || !slices.Equal(l.Machines, []string{"pc", "server"}) {
		t.Errorf("got %+v", l)
	}
	// Ones that can't be read are not replaced by the next.
	if err := f.db.SetSecret(f.db, "custom-fixes", []byte("{")); err != nil {
		t.Fatal(err)
	}
	broken, err := New(f.db, f.machines, b, b.latest, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if err := broken.PutCustom(want[0]); err == nil {
		t.Error("it replaced fixes that it couldn't read")
	}
}

func TestCustomFixesRun(t *testing.T) {
	b := &bench{home: newHome(), out: "one\nsecret two\n"}
	f := b.fixer(t)
	if err := f.PutCustom(Custom{ID: "a", Name: "Mount", Script: "mount /films"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Do(t.Context(), "custom:a", "", ""); !errors.Is(err, ErrOff) || len(b.ran) != 0 || len(f.Offers()) != 0 {
		t.Errorf("fixes are off, but it ran %v: %v", b.ran, err)
	}
	if err := f.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if o := f.Offers(); len(o) != 1 || o[0] != (Offer{Key: "custom:a", Name: "Mount", Host: "pc"}) {
		t.Errorf("got %+v", o)
	}
	text, err := f.Do(t.Context(), "custom:a", "", "")
	if err != nil || !strings.HasPrefix(text, "Mount is done after ") || !strings.HasSuffix(text, ": secret two") || !slices.Equal(b.ran, []string{"mount /films"}) {
		t.Errorf("got %q, %v after %v", text, err, b.ran)
	}
	if text, err := f.Do(t.Context(), "custom:a", "", FromPhone); err != nil || strings.Contains(text, "secret") {
		t.Errorf("a phone gets %q, %v", text, err)
	}
	b.err = collect.ErrScript
	if _, err := f.Do(t.Context(), "custom:a", "", FromPhone); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("a phone gets %v", err)
	}
	if _, err := f.Do(t.Context(), "custom:a", "", ""); err == nil || !strings.Contains(err.Error(), "secret two") {
		t.Errorf("got %v", err)
	}
	if l := f.List().Custom; l[0].Last == nil || l[0].Last.Well || !strings.Contains(l[0].Last.Output, "one") {
		t.Errorf("got %+v", l[0].Last)
	}
	for _, key := range []string{"custom:b", "custom:"} {
		if _, err := f.Do(t.Context(), key, "", ""); !errors.Is(err, ErrUnknown) {
			t.Errorf("%s: got %v", key, err)
		}
	}
	if _, err := f.Do(t.Context(), "custom:a", collect.DoStop, ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("got %v", err)
	}
	var kinds string
	rows, err := f.db.Query(`SELECT kind, text FROM events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, text string
		if err := rows.Scan(&kind, &text); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "secret") {
			t.Errorf("an event says %q", text)
		}
		kinds += kind + " "
	}
	if err := rows.Err(); err != nil || kinds != "fix fix unfixed unfixed " {
		t.Errorf("got the events %q, %v", kinds, err)
	}
}

func TestCustomFixesTakeTheirTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &bench{home: newHome(), wait: make(chan struct{})}
		f := b.fixer(t)
		if err := errors.Join(f.PutCustom(Custom{ID: "a", Name: "Mount", Script: "x"}), f.Switch(t.Context(), true)); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err := f.Do(ctx, "custom:a", "", ""); !errors.Is(err, ErrStillRuns) {
			t.Errorf("got %v", err)
		}
		if _, err := f.Do(t.Context(), "custom:a", "", ""); err == nil || !strings.Contains(err.Error(), "already") || !f.Offers()[0].Busy {
			t.Errorf("got %v", err)
		}
		time.Sleep(fixTimeout)
		synctest.Wait()
		if l := f.List().Custom[0]; l.Busy || l.Last == nil || l.Last.Well || !strings.Contains(l.Last.Output, "3 minutes") {
			t.Errorf("got %+v", l)
		}
	})
}
