package config

import (
	"errors"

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
		if err := setKey(&s, key, getKey(&c, key)); err != nil {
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

func getKey(doc *yaml.Node, key string) *yaml.Node {
	if len(doc.Content) == 0 {
		return nil
	}
	m := doc.Content[0]
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// setKey changes one top-level setting and leaves the rest, with its comments.
// A nil value removes it.
func setKey(doc *yaml.Node, key string, value *yaml.Node) error {
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("not a list of settings")
	}
	m := doc.Content[0]
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		if value == nil {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
		} else {
			m.Content[i+1] = value
		}
		return nil
	}
	if value != nil {
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, value)
	}
	return nil
}
