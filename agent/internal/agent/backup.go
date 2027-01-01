package agent

import (
	"io"
	"os"

	"github.com/lostb053/Argus100/agent/internal/backup"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/data"
)

// writeBackup adds the SSH keys and host keys that are in files, so the backup
// also works on another computer.
func (a *agent) writeBackup(w io.Writer, password string) error {
	cfg, err := os.ReadFile(a.cfgPath)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, h := range a.cfg.Hosts {
		if h.SSH == nil {
			continue
		}
		if key, err := collect.ReadSSHKey(h.SSH.Key, nil); err == nil {
			files[data.SecretMachineKey+h.Name] = key
		}
		if lines := collect.KnownHostLines(h.SSH.KnownHosts, h.SSH.Address); lines != nil {
			files[data.SecretHostKey+h.Name] = lines
		}
	}
	return backup.Write(w, a.db, a.dataDir, cfg, files, Build.Version, password)
}

func (a *agent) stageRestore(r io.ReaderAt, size int64, password string) error {
	return backup.Stage(r, size, a.dataDir, password, func(saved []byte) ([]byte, error) {
		current, err := os.ReadFile(a.cfgPath)
		if err != nil {
			return nil, err
		}
		return config.ForThisComputer(saved, current)
	})
}
