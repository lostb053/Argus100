package agent

import (
	"encoding/json"
	"os"

	"github.com/lostb053/Argus100/agent/internal/poller"
)

func printJSON(p *poller.Poller) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(p.Snapshots())
}
