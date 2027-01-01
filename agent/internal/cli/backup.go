package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/term"

	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/config"
)

func (c *cli) backup(args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	if _, err := os.Stat(args[0]); err == nil {
		return fmt.Errorf("%s already exists", args[0])
	}
	password, err := c.secret("Choose a password for the keys in it: ")
	if err != nil {
		return err
	}
	if term.IsTerminal(int(os.Stdin.Fd())) { //nolint:gosec // a file descriptor fits
		again, err := c.secret("Once more: ")
		if err != nil {
			return err
		}
		if again != password {
			return errors.New("the passwords differ")
		}
	}
	n, err := c.c.Download("/v1/backup", map[string]string{"password": password}, args[0])
	if err != nil {
		return err
	}
	c.say("Saved %s (%d KB). Without the password the keys in it are lost, so keep both.", args[0], (n+1023)/1024)
	return nil
}

func (c *cli) restore(args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	password, err := c.secret("The backup's password: ")
	if err != nil {
		return err
	}
	before, err := c.c.Status()
	if err != nil {
		return err
	}
	if err := c.c.Upload("/v1/restore", f, password); err != nil {
		return err
	}
	c.say("The backup is fine. Restarting the agent with it…")
	if err := c.waitForRestart(before.Agent.StartedAt); err != nil {
		return err
	}
	dir := c.cfg.Folder(c.cfgPath)
	c.say("Restored. What was there before is in %s.", filepath.Join(dir, "before-restore"))
	if left := filepath.Join(dir, "config-from-backup.yaml"); config.Exists(left) {
		c.say("The agent may not change %s here. To use the one from the backup:\n  sudo cp %s %s && sudo systemctl restart argus-agent", c.cfgPath, left, c.cfgPath)
	}
	return nil
}

func (c *cli) waitForRestart(before time.Time) error {
	for range 60 {
		time.Sleep(time.Second)
		// The restored config can have another token.
		if cfg, err := config.Load(c.cfgPath); err == nil {
			c.c = client.New(cfg)
		}
		if st, err := c.c.Status(); err == nil && st.Agent.StartedAt.After(before) {
			return nil
		}
	}
	return errors.New("the agent has not come back yet; see its log")
}
