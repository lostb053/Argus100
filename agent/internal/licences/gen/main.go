// Command gen writes licences.txt from the modules the agent is built from.
package main

import (
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const program = "github.com/lostb053/Argus100/agent/cmd/argus-agent"

var licenceFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)`)

func main() {
	dirs := map[string]string{} // by "module version"
	for _, goos := range []string{"linux", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}", program)
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			log.Fatal(err)
		}
		for line := range strings.Lines(string(out)) {
			if name, dir, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				dirs[name] = dir
			}
		}
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		log.Fatal(err)
	}
	// Without its version, which differs between the computers this runs on.
	dirs["Go standard library"] = strings.TrimSpace(string(root))

	var b strings.Builder
	b.WriteString("Argus Agent is built with these libraries.\n")
	for _, name := range slices.Sorted(maps.Keys(dirs)) {
		texts := licencesIn(dirs[name])
		if len(texts) == 0 {
			log.Fatalf("%s has no licence file", name)
		}
		fmt.Fprintf(&b, "\n\n%s\n%s\n", strings.Repeat("=", 72), name)
		for _, t := range texts {
			fmt.Fprintf(&b, "%s\n\n%s\n", strings.Repeat("-", 72), t)
		}
	}
	if err := os.WriteFile("licences.txt", []byte(b.String()), 0o600); err != nil {
		log.Fatal(err)
	}
}

func licencesIn(dir string) []string {
	files, err := os.ReadDir(dir)
	if err != nil {
		log.Fatal(err)
	}
	var texts []string
	for _, f := range files {
		if f.IsDir() || !licenceFile.MatchString(f.Name()) {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, f.Name())) //nolint:gosec // a module in Go's own cache
		if err != nil {
			log.Fatal(err)
		}
		var lines []string
		for line := range strings.Lines(string(text)) {
			lines = append(lines, strings.TrimRight(line, " \t\r\n"))
		}
		texts = append(texts, strings.Trim(strings.Join(lines, "\n"), "\n"))
	}
	return texts
}
