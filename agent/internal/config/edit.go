package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ForThisComputer takes over a config from another one, or from an earlier
// time: where to listen and where the data is stays as in current, since those
// belong to the computer.
func ForThisComputer(saved, current []byte) ([]byte, error) {
	var s, c yaml.Node
	if err := errors.Join(yaml.Unmarshal(saved, &s), yaml.Unmarshal(current, &c)); err != nil {
		return nil, err
	}
	for _, key := range []string{"listen", "data_dir"} {
		if err := setTop(&s, key, getKey(top(&c), key)); err != nil {
			return nil, err
		}
	}
	return check(&s)
}

// check returns the document as text if it is a valid config.
func check(doc *yaml.Node) ([]byte, error) {
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if _, err := Parse(out); err != nil {
		return nil, err
	}
	return out, nil
}

// top returns the settings of a document, or nil if it holds something else.
func top(doc *yaml.Node) *yaml.Node {
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	return doc.Content[0]
}

func setTop(doc *yaml.Node, key string, value *yaml.Node) error {
	m := top(doc)
	if m == nil {
		return errors.New("not a list of settings")
	}
	setKey(m, key, value)
	return nil
}

func getKey(m *yaml.Node, key string) *yaml.Node {
	if m == nil {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// setKey changes one setting and leaves the others, with their comments. A nil
// value removes it.
func setKey(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		if value == nil {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
		} else {
			m.Content[i+1] = value
		}
		return
	}
	if value != nil {
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, value)
	}
}

// node turns v into YAML, or nil if it is empty.
func node(v any, empty bool) (*yaml.Node, error) {
	if empty {
		return nil, nil //nolint:nilnil // no value removes the setting
	}
	n := &yaml.Node{}
	return n, n.Encode(v)
}

// SetListen changes the addresses to listen on.
func SetListen(raw []byte, listen []string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	n, err := node(listen, false)
	if err != nil {
		return nil, err
	}
	if err := setTop(&doc, "listen", n); err != nil {
		return nil, err
	}
	return check(&doc)
}

// PutHost adds h, or changes the host of that name.
func PutHost(raw []byte, h Host) ([]byte, error) {
	return editHosts(raw, func(hosts *yaml.Node, at int) error {
		m := &yaml.Node{Kind: yaml.MappingNode}
		if at >= 0 {
			m = hosts.Content[at]
		} else {
			hosts.Content = append(hosts.Content, m)
		}
		for _, s := range []struct {
			key   string
			value any
			empty bool
		}{
			{"name", h.Name, false}, {"mode", h.Mode, false}, {"ssh", h.SSH, h.SSH == nil}, {"agent", h.Agent, h.Agent == nil},
			{"watch", h.Watch, len(h.Watch) == 0}, {"docker", true, !h.Docker},
		} {
			n, err := node(s.value, s.empty)
			if err != nil {
				return err
			}
			setKey(m, s.key, n)
		}
		return nil
	}, h.Name)
}

// RenameHost gives a host another name.
func RenameHost(raw []byte, from, to string) ([]byte, error) {
	return editHosts(raw, func(hosts *yaml.Node, at int) error {
		if at < 0 {
			return ErrNoHost
		}
		n, err := node(to, false)
		if err != nil {
			return err
		}
		setKey(hosts.Content[at], "name", n)
		return nil
	}, from)
}

// ErrNoHost means the config has no host of that name.
var ErrNoHost = errors.New("there is no such machine")

// DeleteHost removes a host.
func DeleteHost(raw []byte, name string) ([]byte, error) {
	return editHosts(raw, func(hosts *yaml.Node, at int) error {
		if at < 0 {
			return ErrNoHost
		}
		hosts.Content = append(hosts.Content[:at], hosts.Content[at+1:]...)
		return nil
	}, name)
}

func editHosts(raw []byte, edit func(hosts *yaml.Node, at int) error, name string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	hosts := getKey(top(&doc), "hosts")
	if hosts == nil || hosts.Kind != yaml.SequenceNode {
		return nil, errors.New("the config has no list of hosts")
	}
	at := -1
	for i, h := range hosts.Content {
		if n := getKey(h, "name"); n != nil && n.Value == name {
			at = i
		}
	}
	if err := edit(hosts, at); err != nil {
		return nil, err
	}
	return check(&doc)
}

// CreateMissing writes a config for this computer alone if there is none. It
// listens on this computer only, until someone decides otherwise.
func CreateMissing(path string) (created bool, err error) {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "this-computer"
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails
	raw := fmt.Sprintf("# Made by Argus Agent. See docs/agent.md for what else can be set.\nlisten:\n  - %q\ntoken: %q\nhosts:\n  - name: %q\n    mode: local\n",
		fmt.Sprintf("127.0.0.1:%d", DefaultPort), hex.EncodeToString(secret), strings.ToLower(name))
	if _, err := Parse([]byte(raw)); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(raw), 0o600)
}
