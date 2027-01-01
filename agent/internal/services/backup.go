package services

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/lostb053/Argus100/agent/internal/encryption"
)

// ParseBackup reads a backup made by the Argus app (Settings > Export backup)
// and returns its hosts and services. SSH logins in it are ignored.
func ParseBackup(raw []byte, password string) ([]Host, []Service, error) {
	var b struct {
		Format    string `json:"format"`
		Encrypted bool   `json:"encrypted"`
		encryption.Box
	}
	if err := json.Unmarshal(raw, &b); err != nil || !b.Encrypted || b.Format != "argus-backup" {
		return nil, nil, errors.New("not an Argus backup")
	}
	plain, err := b.Open(password)
	if err != nil {
		return nil, nil, err
	}
	var c struct {
		Hosts    []Host    `json:"hosts"`
		Services []Service `json:"services"`
	}
	if err := json.Unmarshal(plain, &c); err != nil {
		return nil, nil, errors.New("the backup is damaged")
	}
	// The app's own link to an agent is not a service to watch.
	c.Services = slices.DeleteFunc(c.Services, func(s Service) bool { return s.Type == "agent" })
	used := func(h Host) bool {
		return slices.ContainsFunc(c.Services, func(s Service) bool { return s.Host == h.ID })
	}
	c.Hosts = slices.DeleteFunc(c.Hosts, func(h Host) bool { return !used(h) })
	return c.Hosts, c.Services, nil
}
