package main

import (
	"net/http/httptest"
	"testing"
)

func TestCarDBPointsQueriesAtTheCarsViews(t *testing.T) {
	d := carDB{vin: "VIN2"}
	for in, want := range map[string]string{
		"SELECT value FROM readings WHERE field = $1":           `SELECT value FROM "readings_VIN2" WHERE field = $1`,
		"INSERT INTO readings (field, value) VALUES ($1, $2)":   `INSERT INTO "readings_VIN2" (field, value) VALUES ($1, $2)`,
		"SELECT 1 FROM readings s LEFT JOIN readings l ON true": `SELECT 1 FROM "readings_VIN2" s LEFT JOIN "readings_VIN2" l ON true`,
		"UPDATE plan_stops SET sent_at = now() WHERE id = $1":   `UPDATE "plan_stops_VIN2" SET sent_at = now() WHERE id = $1`,
		"DELETE FROM shares WHERE token = $1":                   `DELETE FROM "shares_VIN2" WHERE token = $1`,
		"SELECT name FROM places":                               "SELECT name FROM places",
		"SELECT value FROM settings WHERE key = 'readings'":     "SELECT value FROM settings WHERE key = 'readings'",
		"SELECT count(*) FROM readings_archive":                 "SELECT count(*) FROM readings_archive",
	} {
		if got := d.own(in); got != want {
			t.Errorf("own(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestGaragePicksTheCarARequestNames(t *testing.T) {
	g := garage{{vin: "A"}, {vin: "B"}}
	for _, a := range g {
		a.cars = g
	}
	for which, want := range map[string]string{"": "A", "0": "A", "1": "B", "2": "A", "-1": "A", "x": "A"} {
		r := httptest.NewRequest("GET", "/api/now", nil)
		r.Header.Set("X-Car", which)
		if got := g.pick(r).vin; got != want {
			t.Errorf("X-Car %q picked %s, want %s", which, got, want)
		}
	}
	if got := g.pick(httptest.NewRequest("GET", "/api/export?car=1", nil)).vin; got != "B" {
		t.Errorf("car=1 picked %s", got)
	}
	if g[0].key("lastSent") != "lastSent" || g[1].key("lastSent") != "lastSent.B" {
		t.Errorf("keys: %s %s", g[0].key("lastSent"), g[1].key("lastSent"))
	}
}
