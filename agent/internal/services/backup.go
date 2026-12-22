package services

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
)

// ParseBackup reads a backup made by the Argus app (Settings > Export backup)
// and returns its hosts and services. SSH logins in it are ignored.
func ParseBackup(raw []byte, password string) ([]Host, []Service, error) {
	var b struct {
		Format     string `json:"format"`
		Encrypted  bool   `json:"encrypted"`
		Iterations int    `json:"iterations"`
		Salt       []byte `json:"salt"`
		IV         []byte `json:"iv"`
		Data       []byte `json:"data"`
	}
	if err := json.Unmarshal(raw, &b); err != nil || !b.Encrypted || b.Format != "argus-backup" {
		return nil, nil, errors.New("not an Argus backup")
	}
	if b.Iterations < 1 || b.Iterations > 5_000_000 || len(b.IV) != 12 {
		return nil, nil, errors.New("the backup is damaged")
	}
	key, err := pbkdf2.Key(sha256.New, password, b.Salt, b.Iterations, 32)
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	plain, err := gcm.Open(nil, b.IV, b.Data, nil)
	if err != nil {
		return nil, nil, errors.New("wrong password, or the file is damaged")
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
