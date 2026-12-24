package collect

import (
	"context"
	"os/user"
)

// Do implements Controller.
func (*Local) Do(ctx context.Context, w Way, what string) error {
	script, err := linuxControlScript(w, what)
	if err != nil {
		return err
	}
	return startError(sh(ctx, script))
}

// Runs implements Controller.
func (*Local) Runs(ctx context.Context, w Way) (bool, error) {
	script, err := linuxRunsScript(w)
	if err != nil {
		return false, err
	}
	out, err := sh(ctx, script)
	if err != nil {
		return false, startError(out, err)
	}
	return parseRuns(out)
}

// Options implements Controller.
func (*Local) Options(ctx context.Context, names []string, _ Way) (*Options, error) {
	out, err := sh(ctx, linuxOptionsScript(names))
	if err != nil {
		return nil, err
	}
	return parseLinuxOptions(out, names)
}

// Log implements Controller.
func (*Local) Log(ctx context.Context, l Log) (string, error) {
	if l.Kind == "" {
		return fileLog(l.Path)
	}
	script, err := linuxLogScript(l)
	if err != nil {
		return "", err
	}
	text, err := parseLog(sh(ctx, script))
	login := ""
	if u, wrong := user.Current(); wrong == nil {
		login = u.Username
	}
	return journalHelp(text, err, login, "restart the agent")
}

// Composes implements Controller.
func (*Local) Composes(ctx context.Context) ([]string, error) {
	out, err := sh(ctx, linuxComposesScript)
	if err != nil {
		return nil, err
	}
	return parseComposes(out), nil
}
