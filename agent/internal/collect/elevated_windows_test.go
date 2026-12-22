package collect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFillFromReport(t *testing.T) {
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "drives.json")
	yes := true
	blocked := func() []Drive {
		return []Drive{{Device: "sda", Model: "inside", Passed: &yes}, {Device: "sdd", Error: errNeedsAdmin}, {Device: "sde", Error: errNeedsAdmin}}
	}
	save := func(r driveReport) {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	d := blocked()
	fillFromReport(d, path, now)
	if d[1].Error != needsAdminHint || d[0].Error != "" {
		t.Errorf("without a drive reader: %+v", d)
	}

	save(driveReport{At: now.Add(-20 * time.Minute), Drives: []Drive{{Device: "sda", Model: "wrong"}, {Device: "sdd", Model: "Elements", Passed: &yes}}})
	d = blocked()
	fillFromReport(d, path, now)
	if d[0].Model != "inside" || d[1].Model != "Elements" || d[1].Error != "" || d[1].Passed == nil {
		t.Errorf("with a report: %+v", d)
	}
	if !strings.Contains(d[2].Error, "plugged in after") {
		t.Errorf("a drive missing from the report: %+v", d[2])
	}

	save(driveReport{At: now.Add(-3 * time.Hour), Drives: []Drive{{Device: "sdd", Passed: &yes}}})
	d = blocked()
	fillFromReport(d, path, now)
	if d[1].Passed != nil || !strings.Contains(d[1].Error, "has not run since") {
		t.Errorf("an old report: %+v", d[1])
	}
}
