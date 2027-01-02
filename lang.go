package main

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// catalog is one language's texts, from web/lang/<code>.json.
type catalog struct {
	text map[string]string
	// car matches the words for the car, which give way to its name.
	car *regexp.Regexp
}

// catalogs are the shipped languages by code. English is the source: every
// key exists in it.
var catalogs = readCatalogs()

func readCatalogs() map[string]catalog {
	out := map[string]catalog{}
	files, _ := web.ReadDir("web/lang")
	for _, f := range files {
		raw, _ := web.ReadFile("web/lang/" + f.Name())
		var c catalog
		if err := json.Unmarshal(raw, &c.text); err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		c.car = regexp.MustCompile(c.text["car.pattern"])
		out[strings.TrimSuffix(f.Name(), path.Ext(f.Name()))] = c
	}
	return out
}

// words is a text for a person: a key of the catalogs and what goes in its
// placeholders. It takes a language when it is shown, and is English in logs
// and as an error.
type words struct {
	Key  string            `json:"key"`
	Vars map[string]string `json:"vars,omitempty"`
}

// say makes a text from a key and pairs of placeholder and value.
func say(key string, pairs ...string) *words {
	w := &words{Key: key, Vars: map[string]string{}}
	for i := 0; i+1 < len(pairs); i += 2 {
		w.Vars[pairs[i]] = pairs[i+1]
	}
	return w
}

// in is the text in a language. A key no catalog has reads as itself.
func (w *words) in(lang string) string {
	text, ok := catalogs[lang].text[w.Key]
	if !ok {
		return w.Key
	}
	var fill []string
	for name, value := range w.Vars {
		fill = append(fill, "{"+name+"}", value)
	}
	return strings.NewReplacer(fill...).Replace(text)
}

func (w *words) Error() string { return w.in("en") }

// sentences joins several texts into one message.
func sentences(lang string, texts []*words) string {
	var out []string
	for _, w := range texts {
		out = append(out, w.in(lang))
	}
	return strings.Join(out, " ")
}

// keys names several texts without what fills them, which can be a place.
func keys(texts []*words) string {
	var out []string
	for _, w := range texts {
		out = append(out, w.Key)
	}
	return strings.Join(out, " ")
}

// lang is the language the owner picked, English until then.
func (a *api) lang(ctx context.Context) string {
	return pickedLang(a.db.QueryRow(ctx, langQuery))
}

const langQuery = `SELECT value FROM settings WHERE key = 'pref.lang'`

func pickedLang(row pgx.Row) string {
	var lang string
	_ = row.Scan(&lang)
	if _, ok := catalogs[lang]; !ok {
		return "en"
	}
	return lang
}

// refuse answers a request with an error the page shows as it is.
func (a *api) refuse(w http.ResponseWriter, r *http.Request, status int, why *words) {
	http.Error(w, why.in(a.lang(r.Context())), status)
}

// The sender has no database and so no language: it answers in English, and
// names the text in this header for the site to translate.
const wordsHeader = "X-Words"

func senderRefuse(w http.ResponseWriter, status int, why *words) {
	key, _ := json.Marshal(why)
	w.Header().Set(wordsHeader, string(key))
	http.Error(w, why.Error(), status)
}

// refusal reads why the sender refused.
func refusal(res *http.Response) *words {
	var why words
	if json.Unmarshal([]byte(res.Header.Get(wordsHeader)), &why) == nil && why.Key != "" {
		return &why
	}
	text, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	return say(strings.TrimSpace(string(text)))
}

// handleLanguages serves GET /lang/index.json: each language by its code,
// under its own name.
func handleLanguages(w http.ResponseWriter, r *http.Request) {
	names := map[string]string{}
	for code, c := range catalogs {
		names[code] = c.text["lang.name"]
	}
	writeJSON(w, names)
}

// langCodes is a pattern that takes the shipped languages.
func langCodes() *regexp.Regexp {
	return regexp.MustCompile(`^(` + strings.Join(slices.Sorted(maps.Keys(catalogs)), "|") + `)$`)
}
