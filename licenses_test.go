package main

import (
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// Each bundled library and font has its license beside it, and every module
// compiled in is named in THIRD_PARTY.md.
func TestThirdPartyLicenses(t *testing.T) {
	for _, file := range []string{"web/vendor/*.js", "web/uifonts/*.woff2"} {
		found, _ := filepath.Glob(file)
		if len(found) == 0 {
			t.Errorf("nothing in %s", file)
		}
		for _, name := range found {
			base := strings.TrimSuffix(name, path.Ext(name))
			if texts, _ := filepath.Glob(base + ".*.[tm][xd]*"); len(texts) == 0 {
				t.Errorf("%s has no license text beside it", name)
			}
		}
	}
	listed := read(t, "THIRD_PARTY.md")
	out, err := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}", ".").Output()
	if err != nil {
		t.Skip("go list does not run here: ", err)
	}
	for _, module := range strings.Fields(string(out)) {
		if !strings.Contains(listed, "`"+module+"`") {
			t.Errorf("%s is compiled in and not in THIRD_PARTY.md", module)
		}
	}
}
