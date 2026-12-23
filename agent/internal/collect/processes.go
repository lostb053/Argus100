package collect

import "strings"

// processes is what runs on a Windows machine, and who listens there.
type processes struct {
	listeners map[int]uint32 // the process behind each port
	all       map[uint32]process
	// services has the names of those that are one. The ones that share a
	// svchost.exe are missing.
	services map[uint32]string
}

type process struct {
	parent  uint32
	started int64
	file    string // its name, without the folder
}

// passesOn has programs that listen for something else, which starting them
// again would not bring back.
var passesOn = map[string]bool{
	"system": true, "svchost.exe": true, "com.docker.backend.exe": true, "com.docker.proxy.exe": true, "vpnkit.exe": true, "wslrelay.exe": true, "wslhost.exe": true,
}

// deepest is how far up behind looks. It only matters if the list is broken.
const deepest = 32

// behind finds what listens on a port: a service by its name, or else the first
// process of a program, which is the one to start.
func (p *processes) behind(port int) (service string, first uint32, ok bool) {
	at, ok := p.listeners[port]
	file := p.all[at].file
	if !ok || file == "" || passesOn[strings.ToLower(file)] {
		return "", 0, false
	}
	if name := p.services[at]; name != "" {
		return name, at, true
	}
	first = at
	same := true
	for range deepest {
		up := p.all[at].parent
		parent, known := p.all[up]
		if !known || parent.started > p.all[at].started { // another one has its number now
			break
		}
		// Some services only look after a program. One that serves something
		// itself merely happened to start this.
		if name := p.services[up]; name != "" && !p.listens(up) {
			return name, up, true
		}
		if same = same && strings.EqualFold(parent.file, file); same {
			first = up
		}
		at = up
	}
	return "", first, true
}

func (p *processes) listens(pid uint32) bool {
	for _, l := range p.listeners {
		if l == pid {
			return true
		}
	}
	return false
}
