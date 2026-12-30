package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

func placeholders(text string) []string {
	found := placeholder.FindAllString(text, -1)
	slices.Sort(found)
	return slices.Compact(found)
}

func TestLanguagesHaveTheSameTexts(t *testing.T) {
	english := catalogs["en"].text
	for code, c := range catalogs {
		for key, text := range english {
			got, ok := c.text[key]
			if !ok {
				// Some languages have one form for every count.
				if !strings.HasSuffix(key, ".one") {
					t.Errorf("%s.json has no %q", code, key)
				}
				continue
			}
			if want, has := placeholders(text), placeholders(got); !slices.Equal(want, has) {
				t.Errorf("%s.json %q has placeholders %v, English has %v", code, key, has, want)
			}
		}
		for key, text := range c.text {
			if _, ok := english[key]; !ok {
				t.Errorf("%s.json has %q, which English lacks", code, key)
			}
			if strings.TrimSpace(text) == "" {
				t.Errorf("%s.json %q is empty", code, key)
			}
		}
		if !c.car.MatchString(c.text["alert.unlocked"]) {
			t.Errorf("%s.json: car.pattern does not find the car in alert.unlocked", code)
		}
	}
}

// Every key the code names is in the catalog, and every key in the catalog is
// named in the code.
func TestTextsAreUsedAndExist(t *testing.T) {
	english := catalogs["en"].text
	used := regexp.MustCompile("(?:\\b(?:t|say)\\(|data-(?:t|aria-label|title|placeholder)=)\"([\\w.]+)\"")
	files, _ := filepath.Glob("*.go")
	if err := fs.WalkDir(web, "web", func(path string, d fs.DirEntry, err error) error {
		if strings.HasPrefix(path, "web/js/") || path == "web/index.html" {
			files = append(files, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		all.Write(raw)
		for _, m := range used.FindAllStringSubmatch(string(raw), -1) {
			_, one := english[m[1]]
			_, many := english[m[1]+".other"]
			if !one && !many {
				t.Errorf("%s uses %q, which en.json lacks", name, m[1])
			}
		}
	}
	for key := range english {
		base := strings.TrimSuffix(strings.TrimSuffix(key, ".one"), ".other")
		if !strings.Contains(all.String(), `"`+base+`"`) {
			t.Errorf("en.json has %q, which nothing uses", key)
		}
	}
}

func TestSenderRefusalIsTranslated(t *testing.T) {
	rec := httptest.NewRecorder()
	senderRefuse(rec, http.StatusBadGateway, say("sender.refused", "reason", "door open"))
	if got := strings.TrimSpace(rec.Body.String()); got != "The car refused: door open" {
		t.Errorf("sender says %q", got)
	}
	if got := refusal(rec.Result()).in("de"); got != "Das Auto hat abgelehnt: door open" {
		t.Errorf("in German: %q", got)
	}
	// An older sender sends only its text.
	rec = httptest.NewRecorder()
	http.Error(rec, "The car refused", http.StatusBadGateway)
	if got := refusal(rec.Result()).in("de"); got != "The car refused" {
		t.Errorf("without the header: %q", got)
	}
}
