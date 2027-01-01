package agent

import (
	"context"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/update"
)

const (
	newsAfter = time.Minute // once the network is there after a start
	newsEvery = 24 * time.Hour
)

// lookForNews asks GitHub once a day whether there is a new version, if somebody
// has switched that on.
func (a *agent) lookForNews(ctx context.Context, check func(context.Context) (update.Release, error)) {
	timer := time.NewTimer(newsAfter)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-a.lookNow:
		}
		timer.Reset(newsEvery)
		if !a.daily() {
			a.latest.Store(nil)
			continue
		}
		r, err := check(ctx)
		switch {
		case err != nil:
			a.log.Warn("looking for a new version", "err", err)
		case r.Newer:
			a.latest.Store(&r.Latest)
		default:
			a.latest.Store(nil)
		}
	}
}

func (a *agent) daily() bool {
	on := false
	if a.db != nil {
		_ = data.Setting(a.db, data.SettingNews, &on) // off if it can't be read
	}
	return on
}

func (a *agent) setDaily(on bool) error {
	if err := data.SetSetting(a.db, data.SettingNews, on); err != nil {
		return err
	}
	if !on {
		a.latest.Store(nil)
	}
	select {
	case a.lookNow <- struct{}{}:
	default: // already due
	}
	return nil
}

// news returns the version that is out, if it is newer than this one.
func (a *agent) news() string {
	if v := a.latest.Load(); v != nil {
		return *v
	}
	return ""
}
