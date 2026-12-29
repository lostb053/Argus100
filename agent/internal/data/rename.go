package data

import (
	"encoding/json"
	"errors"
	"strings"
)

// Rename is a machine that got another name.
type Rename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Planned adds a rename to the list for the next start: what runs now would write
// the old name again.
func (d *DB) Planned(r Rename) error {
	var all []Rename
	if err := Setting(d, SettingRenames, &all); err != nil {
		return err
	}
	return SetSetting(d, SettingRenames, append(all, r))
}

// ApplyRenames gives everything that is known about a machine to its new name.
// machines are those in the config: a rename that didn't get there is left out.
func (d *DB) ApplyRenames(machines []string) error {
	var all []Rename
	if err := Setting(d, SettingRenames, &all); err != nil || len(all) == 0 {
		return err
	}
	in := map[string]bool{}
	for _, m := range machines {
		in[m] = true
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after Commit
	for _, r := range all {
		if in[r.From] || !in[r.To] {
			continue
		}
		if err := d.rename(tx, r); err != nil {
			return err
		}
	}
	if err := SetSetting(tx, SettingRenames, []Rename{}); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) rename(q Queryer, r Rename) error {
	for _, table := range []string{"polls", "disk_use", "eye_log", "events"} {
		if _, err := q.Exec(`UPDATE OR REPLACE `+table+` SET host = ? WHERE host = ?`, r.To, r.From); err != nil { //nolint:gosec // one of these tables
			return err
		}
	}
	for _, k := range []struct{ table, column, after string }{
		{"eye_log", "key", ":"}, {"events", "key", ":"}, {"facts", "name", ":"}, {"drive_wear", "drive", "/"},
	} {
		// substr counts characters, as length does.
		if _, err := q.Exec(`UPDATE OR REPLACE `+k.table+` SET `+k.column+` = ?1 || substr(`+k.column+`, length(?2) + 1) WHERE substr(`+k.column+`, 1, length(?2)) = ?2`, //nolint:gosec // likewise
			r.To+k.after, r.From+k.after); err != nil {
			return err
		}
	}
	for _, prefix := range []string{SecretMachineKey, SecretHostKey} {
		v, err := d.Secret(q, prefix+r.From)
		if errors.Is(err, ErrNoSecret) {
			continue
		}
		if err != nil {
			return err
		}
		if err := errors.Join(d.SetSecret(q, prefix+r.To, v), d.DeleteSecret(q, prefix+r.From)); err != nil {
			return err
		}
	}
	for _, name := range []string{SettingChecks, SettingDocker, SettingTold, SettingRoll, SettingPauses} {
		var v any
		if err := Setting(q, name, &v); err != nil {
			return err
		}
		if v == nil {
			continue
		}
		if err := SetSetting(q, name, r.in(v, name == SettingDocker)); err != nil {
			return err
		}
	}
	for _, name := range []string{SecretWays, SecretChoices, SecretCustom} {
		raw, err := d.Secret(q, name)
		if errors.Is(err, ErrNoSecret) {
			continue
		}
		var v any
		if err != nil || json.Unmarshal(raw, &v) != nil {
			continue // it can't be read anyway, and must not be lost
		}
		if raw, err = json.Marshal(r.in(v, false)); err != nil {
			return err
		}
		if err := d.SetSecret(q, name, raw); err != nil {
			return err
		}
	}
	return nil
}

// in returns v with the new name, where the old one stands for a machine: in a
// field called host or machine, and at the start of a key. named means that v is a
// machine itself, or a list of them.
func (r Rename) in(v any, named bool) any {
	switch v := v.(type) {
	case string:
		if named && v == r.From {
			return r.To
		}
	case []any:
		for i := range v {
			v[i] = r.in(v[i], named)
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[r.key(k)] = r.in(x, k == "host" || k == "machine")
		}
		return out
	}
	return v
}

func (r Rename) key(k string) string {
	if k == r.From {
		return r.To
	}
	if rest, ok := strings.CutPrefix(k, r.From+":"); ok && r.From != "service" && r.From != "check" && r.From != "machine" {
		return r.To + ":" + rest
	}
	if k == "machine:"+r.From {
		return "machine:" + r.To
	}
	return k
}
