package data

import (
	"strings"
	"testing"
)

func TestRename(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	for _, q := range []string{
		`INSERT INTO disk_use VALUES ('nas', '/', 1, 1, 2), ('nas2', '/', 1, 1, 2)`,
		`INSERT INTO eye_log VALUES ('nas:disk:/', 1, 'disk', '/', 'nas', 'ok', ''), ('nas2:machine', 1, 'machine', 'nas2', 'nas2', 'ok', '')`,
		`INSERT INTO drive_wear VALUES ('nas/dev/sda', 1, 0)`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	must(t, d.SetSecret(d, SecretMachineKey+"nas", []byte("key")))
	must(t, d.SetSecret(d, SecretChoices, []byte(`{"a":{"machine":"nas","name":"nas"}}`)))
	must(t, SetSetting(d, SettingDocker, []string{"nas", "pc"}))
	must(t, SetSetting(d, SettingTold, map[string]map[string]int64{"ntfy": {"nas:down": 0, "service:x": 0}}))
	must(t, d.Planned(Rename{"nas", "box"}))

	must(t, d.ApplyRenames([]string{"nas"})) // the config was not changed after all
	if _, err := d.Secret(d, SecretMachineKey+"nas"); err != nil {
		t.Fatal(err)
	}
	must(t, d.Planned(Rename{"nas", "box"}))
	must(t, d.ApplyRenames([]string{"box"}))
	for q, want := range map[string]string{
		`SELECT group_concat(host) FROM (SELECT host FROM disk_use ORDER BY host)`: "box,nas2",
		`SELECT group_concat(key) FROM (SELECT key FROM eye_log ORDER BY key)`:     "box:disk:/,nas2:machine",
		`SELECT drive FROM drive_wear`:                                             "box/dev/sda",
		`SELECT CAST(value AS TEXT) FROM settings WHERE name = 'docker'`:           `["box","pc"]`,
		`SELECT CAST(value AS TEXT) FROM settings WHERE name = 'alerts-told'`:      `{"ntfy":{"box:down":0,"service:x":0}}`,
	} {
		var got string
		if err := d.QueryRow(q).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", q, got, err, want)
		}
	}
	if v, err := d.Secret(d, SecretMachineKey+"box"); err != nil || string(v) != "key" {
		t.Errorf("its key: %q, %v", v, err)
	}
	if v, _ := d.Secret(d, SecretChoices); !strings.Contains(string(v), `"machine":"box"`) || !strings.Contains(string(v), `"name":"nas"`) {
		t.Errorf("choices: %s", v)
	}
}
