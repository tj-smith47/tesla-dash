package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDriverList(t *testing.T) {
	long := strings.Repeat("é", 40)
	for _, names := range [][]string{{}, {" Alex ", "Robin"}, {long}, {"a", "b", "c", "d", "e", "f", "g", "h"}} {
		if !cleanDrivers(names) {
			t.Errorf("%q is refused", names)
		}
	}
	for _, names := range [][]string{nil, {""}, {"  "}, {long + "é"}, {"Alex", " alex"}, {"a", "b", "c", "d", "e", "f", "g", "h", "i"}} {
		if cleanDrivers(names) {
			t.Errorf("%q is accepted", names)
		}
	}
}

func TestSearchMatchesTheDriver(t *testing.T) {
	if !(Drive{Driver: "Robin"}).matches("rob") {
		t.Error("the driver is not searched")
	}
}

func TestDrivers(t *testing.T) {
	g := testCars(t, "CARA")
	a := g[0]
	now := time.Now().Truncate(time.Microsecond)
	a.put(t, trip(now.Add(-3*time.Hour), 47, 20, true)...)
	a.put(t, trip(now.Add(-time.Hour), 48, 20, true)...)
	send := func(h http.HandlerFunc, method, url, body string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(method, url, strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s %s: %d %s", method, url, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	name := func(list string) string {
		return send(a.handleDriverNames, "PUT", "/api/driver-names", list, 200)
	}
	who := func(want ...string) []Drive {
		t.Helper()
		drives := a.same(t, "drivers", now.Add(-24*time.Hour), now)
		var got []string
		for _, d := range drives {
			got = append(got, d.Driver)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("drivers are %q, want %q", got, want)
		}
		return drives
	}
	first := who("", "")[0]
	set := func(driver string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"start": first.Start, "driver": driver})
		send(a.handleDriver, "POST", "/api/driver", string(body), want)
	}
	set("Alex", 400)
	send(a.handleDriverNames, "PUT", "/api/driver-names", `{}`, 400)
	send(a.handleDriverNames, "PUT", "/api/driver-names", `{"drivers":["A","a"]}`, 400)
	if got := name(`{"drivers":[" Alex "]}`); strings.TrimSpace(got) != `{"drivers":["Alex"]}` {
		t.Errorf("stored %s", got)
	}
	who("Alex", "Alex")
	name(`{"drivers":["Alex","=Robin"]}`)
	set("Sam", 400)
	set("=Robin", 204)
	who("=Robin", "Alex")

	rows, err := csv.NewReader(strings.NewReader(send(a.handleExport, "GET", "/api/export", "", 200))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if last := len(rows[0]) - 1; rows[0][last] != "driver" || rows[1][last] != "'=Robin" || rows[2][last] != "Alex" {
		t.Errorf("CSV %q", rows)
	}
	found := send(a.handleDrives, "GET", "/api/drives?brief=1&q=robin", "", 200)
	if strings.Count(found, `"start"`) != 1 {
		t.Errorf("search found %s", found)
	}

	var link struct{ Token string }
	body, _ := json.Marshal(map[string]any{"from": now.Add(-24 * time.Hour), "to": now, "days": 1})
	if err := json.Unmarshal([]byte(send(a.handleShare, "POST", "/api/shares", string(body), 200)), &link); err != nil {
		t.Fatal(err)
	}
	pages, _ := fs.Sub(web, "web")
	shared := send(g.shared(pages, nil).ServeHTTP, "GET", "/s/"+link.Token+"/api/drives", "", 200)
	if strings.Count(shared, `"driver":""`) != 2 {
		t.Errorf("the shared view names drivers: %s", shared)
	}

	// A name taken off the list stays on the drive it was set on.
	name(`{"drivers":["Alex"]}`)
	who("=Robin", "Alex")

	backup := send(a.handleBackup, "GET", "/api/backup", "", 200)
	if _, err := a.pool.Exec(context.Background(), `DELETE FROM drive_drivers; DELETE FROM settings`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.handleRestore(rec, httptest.NewRequest("POST", "/api/backup", bytes.NewReader([]byte(backup))))
	who("=Robin", "Alex")

	set("", 204)
	who("Alex", "Alex")
	name(`{"drivers":[]}`)
	who("", "")
}

// Every correction the demo makes lands on a drive.
func TestDemoDrivers(t *testing.T) {
	a := testCars(t, demoVIN)[0]
	ctx := context.Background()
	if err := seedDemo(ctx, a.pool); err != nil {
		t.Fatal(err)
	}
	drives, err := a.drives(ctx, time.Now().AddDate(0, 0, -60), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]int{}
	for _, d := range drives {
		by[d.Driver]++
	}
	var corrections int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM drive_drivers`).Scan(&corrections); err != nil {
		t.Fatal(err)
	}
	if corrections == 0 || by["Robin"] != corrections || by["Alex"] == 0 {
		t.Errorf("%d corrections, drives by driver %v", corrections, by)
	}
}
