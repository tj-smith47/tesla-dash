package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// A variable the documentation lists does nothing in the Compose example
// unless that hands it to the container.
func TestComposePassesEveryDocumentedVariable(t *testing.T) {
	docs := read(t, "docs/configuration.md")
	compose := read(t, "deploy/compose/compose.yaml")
	example := read(t, "deploy/compose/.env.example")
	between := func(text, from, to string) string {
		_, rest, ok := strings.Cut(text, from)
		part, _, found := strings.Cut(rest, to)
		if !ok || !found {
			t.Fatalf("no part from %q to %q", from, to)
		}
		return part
	}
	name := regexp.MustCompile("`([A-Z_]{2,})`")
	for _, part := range []struct{ docs, service string }{
		{between(docs, "The site and recorder", "The sender ("), between(compose, "\n  site:\n", "\n  db:\n")},
		{between(docs, "The sender (", "| Region |"), between(compose, "\n  sender:\n", "\n  signer:\n")},
	} {
		for line := range strings.Lines(part.docs) {
			cells := strings.Split(line, "|")
			if len(cells) < 3 {
				continue
			}
			for _, m := range name.FindAllStringSubmatch(cells[1], -1) {
				v := m[1]
				if v == "LISTEN" || v == "DEMO" { // the image's port, and a file of its own
					continue
				}
				if !strings.Contains(part.service, "\n      "+v+": ") {
					t.Errorf("%s is documented and not in compose.yaml", v)
				}
				if strings.Contains(part.service, "${"+v) && !regexp.MustCompile(`(?m)^#?`+v+`=`).MatchString(example) {
					t.Errorf("%s is not in .env.example", v)
				}
			}
		}
	}
}

// The script takes any region Geofabrik has, and the short form for North
// America it took first.
func TestRouterDataRegions(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "asked")
	// docker fails, which ends the script once the downloads are done.
	for name, text := range map[string]string{"curl": "echo \"$@\" >> '" + log + "'", "docker": "exit 1", "kubectl": "exit 1"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bash, "deploy/router-data.sh", "us/georgia", "europe/georgia", "europe/germany/berlin", "russia")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "ROUTER_WORK="+filepath.Join(bin, "work"))
	_ = cmd.Run()
	asked := read(t, log)
	for _, want := range []string{
		"/north-america-us-georgia.osm.pbf https://download.geofabrik.de/north-america/us/georgia-latest.osm.pbf",
		"/europe-georgia.osm.pbf https://download.geofabrik.de/europe/georgia-latest.osm.pbf",
		"/europe-germany-berlin.osm.pbf https://download.geofabrik.de/europe/germany/berlin-latest.osm.pbf",
		"/russia.osm.pbf https://download.geofabrik.de/russia-latest.osm.pbf",
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("no download of %q in:\n%s", want, asked)
		}
	}
}
