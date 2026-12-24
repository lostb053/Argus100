package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Notes is what a release says about itself.
type Notes struct {
	Version   string    `json:"version"`
	Published time.Time `json:"published"`
	// Notes is Markdown, as it was written on GitHub.
	Notes string `json:"notes"`
	// Newer means that it comes after the running program.
	Newer bool `json:"newer"`
}

// Changelog has the latest releases, the newest first.
type Changelog struct {
	Current  string  `json:"current"`
	Releases []Notes `json:"releases"`
}

// Changelog asks GitHub what changed in the latest releases.
func (u *Updater) Changelog(ctx context.Context) (Changelog, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	body, err := u.get(ctx, u.releases, 8<<20)
	if err != nil {
		return Changelog{}, fmt.Errorf("looking for the changelog: %w", err)
	}
	var in []struct {
		Tag        string    `json:"tag_name"`
		Body       string    `json:"body"`
		Prerelease bool      `json:"prerelease"`
		Published  time.Time `json:"published_at"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Changelog{}, errors.New("the changelog was not understood")
	}
	c := Changelog{Current: u.Version, Releases: []Notes{}}
	for _, r := range in {
		if r.Prerelease || !semver.MatchString(r.Tag) {
			continue
		}
		c.Releases = append(c.Releases, Notes{
			Version: strings.TrimPrefix(r.Tag, "v"), Published: r.Published, Notes: r.Body, Newer: u.newer(r.Tag, r.Published),
		})
	}
	return c, nil
}
