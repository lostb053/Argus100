package services

import (
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// isThisMachine reports whether one of h's addresses belongs to this machine.
func isThisMachine(h Host) bool {
	mine, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range h.Addresses {
		ip := net.ParseIP(a.Address)
		if ip == nil {
			continue
		}
		if ip.IsLoopback() {
			return true
		}
		for _, m := range mine {
			if n, ok := m.(*net.IPNet); ok && n.IP.Equal(ip) {
				return true
			}
		}
	}
	return false
}

// configFile is where an app installed without Docker keeps its port and key.
type configFile struct {
	paths     []string
	port, key *regexp.Regexp
}

var (
	arrPort    = regexp.MustCompile(`<Port>(\d+)</Port>`)
	arrFileKey = regexp.MustCompile(`<ApiKey>([A-Za-z0-9]+)</ApiKey>`)
	sabPort    = regexp.MustCompile(`(?m)^port\s*=\s*"?(\d+)`)
	sabFileKey = regexp.MustCompile(`(?m)^api_key\s*=\s*"?([a-f0-9]{32})`)
)

func configFiles(kind string) configFile {
	programData, home := os.Getenv("ProgramData"), os.Getenv("LOCALAPPDATA")
	userHome, _ := os.UserHomeDir()
	arr := func(name string) configFile {
		return configFile{
			paths: []string{filepath.Join(programData, name, "config.xml"), filepath.Join("/var/lib", kind, "config.xml"), filepath.Join(userHome, ".config", name, "config.xml")},
			port:  arrPort, key: arrFileKey,
		}
	}
	switch kind {
	case "sonarr":
		return arr("Sonarr")
	case "radarr":
		return arr("Radarr")
	case "prowlarr":
		return arr("Prowlarr")
	case "sabnzbd":
		return configFile{
			paths: []string{filepath.Join(home, "sabnzbd", "sabnzbd.ini"), filepath.Join(userHome, ".sabnzbd", "sabnzbd.ini")},
			port:  sabPort, key: sabFileKey,
		}
	}
	return configFile{}
}

// localKey reads s's key from its config file on this machine. The port has to
// match, so two copies of an app are not mixed up.
func localKey(s Service) string { return configFiles(s.Type).read(s.Port) }

func (c configFile) read(port int) string {
	for _, p := range c.paths {
		if !filepath.IsAbs(p) {
			continue // an environment variable was missing
		}
		b, err := os.ReadFile(p) //nolint:gosec // the fixed places these apps use
		if err != nil {
			continue
		}
		pm, km := c.port.FindSubmatch(b), c.key.FindSubmatch(b)
		if pm != nil && km != nil && string(pm[1]) == strconv.Itoa(port) {
			return string(km[1])
		}
	}
	return ""
}
