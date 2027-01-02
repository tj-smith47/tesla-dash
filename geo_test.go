package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Addresses are asked for in the site's language. Photon refuses a lang
// parameter it has no names for, so none may be sent.
func TestGeocoderAsksInTheSitesLanguage(t *testing.T) {
	ctx := context.Background()
	var asked []string
	photon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("lang") {
			t.Errorf("%s names a language", r.URL)
		}
		asked = append(asked, r.Header.Get("Accept-Language"))
		_, _ = w.Write([]byte(`{"features":[]}`))
	}))
	defer photon.Close()
	a := testCars(t, "CARA")[0]
	a.geo = newGeocoder(photon.URL, a.pool)
	every := func(want string) {
		t.Helper()
		asked = nil
		if _, err := a.geo.reverse(ctx, 47, -100); err != nil {
			t.Fatal(err)
		}
		if _, err := a.geo.search(ctx, "museum", &[2]float64{47, -100}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := a.chargersIn(ctx, [4]float64{-101, 46, -99, 48}); err != nil {
			t.Fatal(err)
		}
		if len(asked) < 3 {
			t.Errorf("only %d requests", len(asked))
		}
		for _, got := range asked {
			if got != want {
				t.Errorf("asked for %q, want %q", got, want)
			}
		}
	}
	every("en, en;q=0.5")
	a.ask(t, (*api).handlePrefs, "PUT", "/api/prefs", `{"lang":"de"}`)
	every("de, en;q=0.5")
}
