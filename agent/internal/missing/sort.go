package missing

import (
	"slices"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

func sorted(n []collect.Note) []collect.Note {
	slices.SortFunc(n, func(a, b collect.Note) int { return strings.Compare(a.Key, b.Key) })
	return n
}

// trim returns s without prefix, or nothing if it doesn't start with it.
func trim(s, prefix string) string {
	rest, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return ""
	}
	return rest
}
