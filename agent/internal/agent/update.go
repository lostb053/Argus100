package agent

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/update"
)

func newUpdater() (*update.Updater, error) {
	u, err := update.New(Build.Version, Build.Asset)
	if err != nil {
		return nil, err
	}
	if sec, err := strconv.ParseInt(Build.Made, 10, 64); err == nil {
		u.Built = time.Unix(sec, 0)
	}
	return u, nil
}

// updates offers updating from the page.
func (a *agent) updates() api.Updates {
	u, err := newUpdater()
	if err != nil {
		a.log.Error("no updates", "err", err)
		return api.Updates{}
	}
	u.CleanUp()
	out := api.Updates{Check: u.Check, Changelog: u.Changelog, Install: u.Apply, Restart: a.requestRestart}
	if a.db != nil {
		out.Daily, out.SetDaily = a.daily, a.setDaily
	}
	return out
}

// UpdateProgram installs the latest release over this program.
func UpdateProgram() error {
	u, err := newUpdater()
	if err != nil {
		return err
	}
	v, err := u.Apply(context.Background())
	if errors.Is(err, update.ErrCurrent) {
		fmt.Println("Already the latest version:", Build.Version)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println("Updated to", v+". Restart the agent to use it.")
	return nil
}
