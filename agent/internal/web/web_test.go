package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// A function that nothing calls is mostly a button or a switch that does nothing.
func TestEveryFunctionOfThePageIsUsed(t *testing.T) {
	names, err := fs.Glob(static, "static/*.js")
	if err != nil || len(names) == 0 {
		t.Fatal("no scripts", err)
	}
	var all strings.Builder
	for _, name := range names {
		body, err := static.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(body), "\n") {
			if l := strings.TrimSpace(line); !strings.HasPrefix(l, "//") && !strings.HasPrefix(l, "/*") {
				all.WriteString(line + "\n")
			}
		}
	}
	page := all.String()
	for _, m := range regexp.MustCompile(`(?m)^(?:async )?function (\w+)\(`).FindAllStringSubmatch(page, -1) {
		if n := len(regexp.MustCompile(`\b`+m[1]+`\b`).FindAllString(page, -1)); n < 2 {
			t.Errorf("nothing uses %s", m[1])
		}
	}
}
