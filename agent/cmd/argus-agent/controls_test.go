package main

import (
	"strings"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/fix"
)

func TestOwnFixByName(t *testing.T) {
	one := fix.Control{Fixes: []fix.PublicOwn{{ID: "a", Name: "Clear it"}}}
	two := fix.Control{Fixes: append(one.Fixes, fix.PublicOwn{ID: "b", Name: "Unlock it"})}
	for _, c := range []struct {
		now        fix.Control
		name, want string // an ID, or the error after "!"
	}{
		{one, "", "a"}, {two, "unlock IT", "b"}, {two, "", "!Clear it, Unlock it"}, {two, "Other", "!there is no"}, {fix.Control{}, "", "!has no fix"},
	} {
		got, err := ownFix(c.now, c.name)
		if want, fails := strings.CutPrefix(c.want, "!"); fails && (err == nil || !strings.Contains(err.Error(), want)) || !fails && (err != nil || got.ID != want) {
			t.Errorf("%q: got %q, %v", c.name, got.ID, err)
		}
	}
}
