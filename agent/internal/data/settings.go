package data

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Names of settings.
const (
	SettingShareKeys   = "share-keys"       // bool: paired phones may read the keys
	SettingDocker      = "docker"           // []string: hosts whose containers are listed
	SettingChecks      = "checks"           // []guard.Check: addresses and backups to look after
	SettingFixes       = "fixes"            // bool: what stopped may be started again
	SettingTold        = "alerts-told"      // which problems were sent where; see package alert
	SettingRoll        = "roll"             // what each machine had; see package roll
	SettingPauses      = "pauses"           // what is left alone, and until when; see package calm
	SettingArmed       = "armed"            // []string: services that were well, and are started again
	SettingRenames     = "renames"          // []Rename: for the next start
	SettingNews        = "look-for-updates" // bool: look for a new version once a day
	SettingAccess      = "access"           // who may read the agent; see package access
	SettingCertificate = "certificate"      // []byte: the one that the agent made itself
	SettingDoors       = "doors"            // which phones each machine lets in, with which SSH key
	SettingListen      = "listen"           // []string: where the agent listened before that was switched off
	SettingAnyAnswer   = "any-answer"       // []string: services for which an error of the server counts as up
)

// Setting reads a setting into v, which stays as it is when there is none.
func Setting(q Queryer, name string, v any) error {
	var raw []byte
	err := q.QueryRow(`SELECT value FROM settings WHERE name = ?`, name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// SetSetting saves a setting.
func SetSetting(q Queryer, name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT OR REPLACE INTO settings (name, value) VALUES (?, ?)`, name, raw)
	return err
}
