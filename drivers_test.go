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

// ask sends a request to one car and returns the answer.
func (a *api) ask(t *testing.T, h func(*api, http.ResponseWriter, *http.Request), method, url, body string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h(a, rec, httptest.NewRequest(method, url, strings.NewReader(body)))
	if rec.Code >= 300 {
		t.Fatalf("%s %s %s: %d %s", method, url, body, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// Two cars can set off at the same moment, and each can have its own usual
// driver.
func TestEachCarHasItsOwnDriversAndLabels(t *testing.T) {
	g := testCars(t, "CARA", "CARB")
	now := time.Now().Truncate(time.Microsecond)
	start := now.Add(-3 * time.Hour)
	for _, a := range g {
		a.put(t, trip(start, 47, 20, true)...)
	}
	check := func(when string, a *api, driver, label string) {
		t.Helper()
		drives := a.same(t, when, now.Add(-24*time.Hour), now)
		if len(drives) != 1 || drives[0].Driver != driver || drives[0].Label != label {
			t.Errorf("%s: %s has %+v, want driver %q and label %q", when, a.vin, drives, driver, label)
		}
	}
	names := func(a *api, list string) {
		t.Helper()
		a.ask(t, (*api).handleDriverNames, "PUT", "/api/driver-names", `{"drivers":`+list+`}`)
	}
	names(g[0], `["Alex","Robin"]`)
	check("one default", g[0], "Alex", "")
	check("one default", g[1], "Alex", "")

	names(g[1], `["Robin","Alex"]`)
	check("its own default", g[0], "Alex", "")
	check("its own default", g[1], "Robin", "")
	names(g[0], `["Alex","Robin","Sam"]`)
	check("a name added at the first car", g[1], "Robin", "")
	if got := g[1].ask(t, (*api).handleDriverNames, "GET", "/api/driver-names", ""); strings.TrimSpace(got) != `{"drivers":["Robin","Alex","Sam"]}` {
		t.Errorf("the second car lists %s", got)
	}

	at, _ := json.Marshal(start)
	g[1].ask(t, (*api).handleDriver, "POST", "/api/driver", `{"start":`+string(at)+`,"driver":"Sam"}`)
	g[1].ask(t, (*api).handleLabel, "POST", "/api/labels", `{"start":`+string(at)+`,"label":"Work"}`)
	check("set on the second car", g[0], "Alex", "")
	check("set on the second car", g[1], "Sam", "Work")
	g[0].ask(t, (*api).handleLabel, "POST", "/api/labels", `{"start":`+string(at)+`,"label":"Fun"}`)
	g[0].ask(t, (*api).handleLabel, "POST", "/api/labels", `{"start":`+string(at)+`,"label":""}`)
	check("removed on the first car", g[1], "Sam", "Work")
}

// Labels and drivers were first stored by the drive's start alone. They go to
// the car that made the drive, both when such a database is opened and when a
// backup of one is brought in.
func TestLabelsAndDriversFromBeforeTheyHadACar(t *testing.T) {
	ctx := context.Background()
	now := time.Now().Truncate(time.Microsecond)
	one, two, gone := now.Add(-5*time.Hour), now.Add(-3*time.Hour), now.Add(-90*24*time.Hour)
	check := func(a *api) {
		t.Helper()
		for _, table := range perDriveTables {
			for start, want := range map[time.Time]string{one: "CARA", two: "CARB", gone: "CARA"} {
				var vin string
				if err := a.pool.QueryRow(ctx, `SELECT vin FROM `+table+` WHERE start = $1`, start).Scan(&vin); err != nil || vin != want {
					t.Errorf("%s: the one from %s belongs to %q, want %s (%v)", table, now.Sub(start), vin, want, err)
				}
			}
		}
	}

	g := testCars(t, "CARA", "CARB")
	g[0].put(t, trip(one, 47, 20, true)...)
	g[1].put(t, trip(two, 47, 20, true)...)
	if _, err := g[0].pool.Exec(ctx, `DROP TABLE labels, drive_drivers CASCADE;
		CREATE TABLE labels (start timestamptz PRIMARY KEY, label text NOT NULL);
		CREATE TABLE drive_drivers (start timestamptz PRIMARY KEY, driver text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, start := range []time.Time{one, two, gone} {
		if _, err := g[0].pool.Exec(ctx, `WITH l AS (INSERT INTO labels VALUES ($1, 'Work')) INSERT INTO drive_drivers VALUES ($1, 'Robin')`, start); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // every start of the site does this
		if _, err := g[0].pool.Exec(ctx, schema); err != nil {
			t.Fatal(err)
		}
		if err := carViews(ctx, g[0].pool, []string{"CARA", "CARB"}); err != nil {
			t.Fatal(err)
		}
	}
	check(g[0])

	var backup strings.Builder
	for i, start := range []time.Time{one, two, gone} {
		at, _ := json.Marshal(start)
		backup.WriteString(`{"table":"labels","row":{"start":` + string(at) + `,"label":"Work"}}` + "\n")
		backup.WriteString(`{"table":"drive_drivers","row":{"start":` + string(at) + `,"driver":"Robin"}}` + "\n")
		if i < 2 {
			for _, r := range trip(start, 47, 20, true) {
				r.VIN = []string{"CARA", "CARB"}[i]
				row, _ := json.Marshal(r)
				backup.WriteString(`{"table":"readings","row":` + string(row) + "}\n")
			}
		}
	}
	fresh := testCars(t, "CARA", "CARB")
	for range 2 {
		fresh[0].ask(t, (*api).handleRestore, "POST", "/api/backup", backup.String())
	}
	check(fresh[0])
}
