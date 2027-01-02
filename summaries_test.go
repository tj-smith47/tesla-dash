package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// testCars gives cars on a database of their own, in the Postgres that
// TEST_DATABASE_URL names (task test-db starts one).
func testCars(t *testing.T, vins ...string) garage {
	t.Helper()
	address := os.Getenv("TEST_DATABASE_URL")
	if address == "" {
		t.Skip("TEST_DATABASE_URL is not set: run task test-db")
	}
	// An address without a host makes the client fall back to PGHOST, which
	// can be a real server.
	if u, err := url.Parse(address); err != nil || u.Hostname() == "" {
		t.Fatal("TEST_DATABASE_URL names no host")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	config.ConnConfig.RuntimeParams["search_path"] = name
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(ctx, `DROP SCHEMA `+name+` CASCADE`)
		db.Close()
	})
	for _, sql := range []string{`CREATE SCHEMA ` + name, schema} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := timeIndex(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := carViews(ctx, db, vins); err != nil {
		t.Fatal(err)
	}
	var g garage
	for _, vin := range vins {
		g = append(g, &api{vin: vin, db: carDB{db, vin}, pool: db})
	}
	for _, a := range g {
		a.cars = g
	}
	return g
}

func (a *api) put(t *testing.T, rows ...reading) {
	t.Helper()
	if _, err := a.pool.CopyFrom(context.Background(), pgx.Identifier{"readings"}, []string{"vin", "ts", "field", "value"}, pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
		return []any{a.vin, rows[i].TS, rows[i].Field, []byte(rows[i].Value)}, nil
	})); err != nil {
		t.Fatal(err)
	}
}

func at(ts time.Time, field, value string) reading {
	return reading{TS: ts, Field: field, Value: json.RawMessage(value)}
}

// trip is a drive north from lat with its shifts, ending now or parked.
func trip(start time.Time, lat float64, points int, parks bool) []reading {
	out := []reading{at(start.Add(-time.Second), "Gear", `"ShiftStateD"`), at(start.Add(-2*time.Second), "BatteryLevel", "70")}
	for i := range points {
		out = append(out, at(start.Add(time.Duration(i)*10*time.Second), "Location", fmt.Sprintf(`{"latitude":%.4f,"longitude":-100}`, lat+float64(i)*0.001)))
	}
	if parks {
		out = append(out, at(start.Add(time.Duration(points)*10*time.Second), "Gear", `"ShiftStateP"`))
	}
	return out
}

// same checks that what the stored drives and days answer is what the
// readings alone say.
func (a *api) same(t *testing.T, when string, from, to time.Time) []Drive {
	t.Helper()
	ctx := context.Background()
	got, err := a.summaries(ctx, from, to)
	if err != nil {
		t.Fatalf("%s: %v", when, err)
	}
	want, err := a.drives(ctx, from, to)
	if err != nil {
		t.Fatalf("%s: %v", when, err)
	}
	if len(got) != len(want) {
		t.Fatalf("%s: %d drives from the summaries, %d from the readings", when, len(got), len(want))
	}
	for i := range want {
		want[i].Track = [][4]float64{}
		a, _ := json.Marshal(got[i])
		b, _ := json.Marshal(want[i])
		if string(a) != string(b) || got[i].Estimated != want[i].Estimated {
			t.Errorf("%s: drive %d\n got %s\nwant %s", when, i, a, b)
		}
	}
	return got
}

// days gives the battery estimates as insights would.
func (a *api) days(t *testing.T) string {
	t.Helper()
	rec := httptest.NewRecorder()
	a.handleInsights(rec, httptest.NewRequest("GET", "/api/insights", nil))
	var in Insights
	if err := json.Unmarshal(rec.Body.Bytes(), &in); err != nil {
		t.Fatal(rec.Body.String())
	}
	out, _ := json.Marshal(in.Health)
	return string(out)
}

// fresh forgets everything stored, so that the next answer is worked out
// from the readings alone.
func (a *api) fresh(t *testing.T) {
	t.Helper()
	if _, err := a.db.Exec(context.Background(), `DELETE FROM summarized`); err != nil {
		t.Fatal(err)
	}
}

func (a *api) sameDays(t *testing.T, when string) {
	t.Helper()
	got := a.days(t)
	a.fresh(t)
	if want := a.days(t); got != want {
		t.Errorf("%s: battery by day\n got %s\nwant %s", when, got, want)
	}
}

func (a *api) stored(t *testing.T) (n int) {
	t.Helper()
	if err := a.db.QueryRow(context.Background(), `SELECT count(*) FROM drive_summaries`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSummariesSayWhatTheReadingsSay(t *testing.T) {
	g := testCars(t, "CARA", "CARB")
	a, other := g[0], g[1]
	ctx := context.Background()
	now := time.Now().Truncate(time.Microsecond)
	all := func(when string) []Drive { return a.same(t, when, time.Unix(0, 0), now.Add(time.Hour)) }

	rows, err := demoReadings(now.Add(-3 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		rows[i].TS = rows[i].TS.Truncate(time.Microsecond)
	}
	a.put(t, rows...)
	// A drive long before the rest, across months with none, and one with a
	// destination whose position arrives after the car is in park.
	old := now.AddDate(0, -7, 0)
	a.put(t, trip(old, 46, 30, true)...)
	a.put(t, at(old.Add(289*time.Second), "DestinationName", `"1 Far Rd"`), at(old.Add(293*time.Second), "DestinationLocation", `{"latitude":46.2,"longitude":-100}`))
	other.put(t, trip(now.AddDate(0, -2, 0), 40, 25, true)...)
	for _, p := range demoPlaces {
		if _, err := a.db.Exec(ctx, `INSERT INTO places (name, lat, lon, home) VALUES ($1, $2, $3, $4)`, p.Name, p.Lat, p.Lon, p.Home); err != nil {
			t.Fatal(err)
		}
	}

	first := all("first build")
	if n := a.stored(t); n != len(first)-1 {
		t.Fatalf("%d of %d drives stored, want all but the newest", n, len(first))
	}
	if n := other.stored(t); n != 0 {
		t.Errorf("building one car's drives stored %d of the other's", n)
	}
	if got := other.same(t, "the other car", time.Unix(0, 0), now); len(got) != 1 {
		t.Errorf("the other car has %d drives", len(got))
	}
	a.sameDays(t, "first build")
	middle := first[len(first)/2]
	for name, r := range map[string][2]time.Time{
		"a range that cuts two drives": {middle.Start.Add(30 * time.Second), first[len(first)-3].End.Add(-30 * time.Second)},
		"a range inside one drive":     {middle.Start.Add(20 * time.Second), middle.End.Add(-20 * time.Second)},
		"a range with no drives":       {now.AddDate(0, -5, 0), now.AddDate(0, -4, 0)},
		"a range from a drive's start": {middle.Start, now},
	} {
		a.same(t, name, r[0], r[1])
	}

	a.put(t, trip(now.Add(-2*time.Minute), 47.7, 12, false)...)
	if n := len(all("a drive under way")); n != len(first)+1 {
		t.Errorf("%d drives with one under way, want %d", n, len(first)+1)
	}
	a.put(t, at(now, "Location", `{"latitude":47.75,"longitude":-100}`), at(now.Add(time.Millisecond), "Gear", `"ShiftStateP"`))
	all("the drive over")

	if _, err := a.db.Exec(ctx, `INSERT INTO labels VALUES ($1, 'Work')`, middle.Start); err != nil {
		t.Fatal(err)
	}
	if got := all("a label added")[len(first)/2]; got.Label != "Work" {
		t.Errorf("label is %q", got.Label)
	}
	if _, err := a.db.Exec(ctx, `UPDATE labels SET label = 'Fun'`); err != nil {
		t.Fatal(err)
	}
	if got := all("a label changed")[len(first)/2]; got.Label != "Fun" {
		t.Errorf("label is %q", got.Label)
	}
	if _, err := a.db.Exec(ctx, `UPDATE places SET name = name || ' 2', home = NOT home`); err != nil {
		t.Fatal(err)
	}
	renamed := 0
	for _, d := range all("places renamed") {
		if strings.HasSuffix(d.To.Name, " 2") {
			renamed++
		}
	}
	if renamed == 0 {
		t.Error("no drive ends at a renamed place")
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO places (name, lat, lon) VALUES ('Far', 46.2, -100)`); err != nil {
		t.Fatal(err)
	}
	if got := all("a place at a destination")[0].To.Name; got != "Far" {
		t.Errorf("the first drive ends at %q, want the place its navigation pointed at", got)
	}

	// Readings that come in late: one that joins a drive to the next, a whole
	// drive between two others, and a battery level that later drives go by.
	before := len(all("before late readings"))
	a.put(t, trip(now.AddDate(0, -3, 0), 45, 20, true)...)
	if n := len(all("a late drive")); n != before+1 {
		t.Errorf("%d drives after a late one, want %d", n, before+1)
	}
	a.put(t, at(middle.End.Add(4*time.Minute), "Location", fmt.Sprintf(`{"latitude":%v,"longitude":%v}`, middle.To.Lat+0.01, middle.To.Lon)))
	all("a late position after a drive")
	a.put(t, at(middle.Start.Add(-time.Second), "BatteryLevel", "91"))
	all("a late battery level")
	a.sameDays(t, "late readings")

	// A restore of an older history, and the same file again.
	var file strings.Builder
	for _, rd := range trip(now.AddDate(-1, 0, 0), 44, 40, true) {
		rd.VIN = a.vin
		row, _ := json.Marshal(rd)
		fmt.Fprintf(&file, `{"table":"readings","row":%s}`+"\n", row)
	}
	before = len(all("before a restore"))
	for i, want := range []int{before + 1, before + 1} {
		rec := httptest.NewRecorder()
		a.handleRestore(rec, httptest.NewRequest("POST", "/api/backup", strings.NewReader(file.String())))
		if rec.Code != http.StatusOK {
			t.Fatal(rec.Body.String())
		}
		if i == 1 && a.stored(t) < before-2 {
			t.Error("a restore that added nothing dropped stored drives")
		}
		if n := len(all("a restore")); n != want {
			t.Errorf("%d drives after restore %d, want %d", n, i+1, want)
		}
	}
	a.sameDays(t, "a restore")

	// Rows of an older format are made again.
	if _, err := a.db.Exec(ctx, `UPDATE summarized SET format = '0'`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE drive_summaries SET drive = '{}'`); err != nil {
		t.Fatal(err)
	}
	all("another format")
}

func TestNothingIsWorkedOutTwice(t *testing.T) {
	a := testCars(t, "CARA")[0]
	ctx := context.Background()
	now := time.Now()
	for i := range 5 {
		a.put(t, trip(now.AddDate(0, 0, -5+i), 47, 20, true)...)
	}
	version := func() (out string) {
		if err := a.db.QueryRow(ctx, `SELECT string_agg(start::text || drive::text, ',' ORDER BY start) FROM drive_summaries`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := a.summarize(ctx); err != nil {
		t.Fatal(err)
	}
	// A mark that would not survive being worked out again.
	if _, err := a.db.Exec(ctx, `UPDATE drive_summaries SET drive = drive || '{"meters": 1}'`); err != nil {
		t.Fatal(err)
	}
	marked := version()
	a.put(t, at(now, "Location", `{"latitude":47,"longitude":-100}`))
	if err := a.summarize(ctx); err != nil {
		t.Fatal(err)
	}
	if version() != marked {
		t.Error("a new reading made stored drives be worked out again")
	}
}

func TestLongRangesAndExports(t *testing.T) {
	a := testCars(t, "CARA")[0]
	now := time.Now().Truncate(time.Microsecond)
	for i := range 12 {
		a.put(t, trip(now.AddDate(0, 0, -10*i-1), 47, 200, true)...)
	}
	a.put(t, trip(now.Add(-time.Minute), 47, 6, false)...)
	get := func(h http.HandlerFunc, url string) string {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", url, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", url, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	var long []Drive
	if err := json.Unmarshal([]byte(get(a.handleDrives, "/api/drives")), &long); err != nil {
		t.Fatal(err)
	}
	if len(long) != 13 {
		t.Fatalf("%d drives, want 13", len(long))
	}
	for i, d := range long {
		if n := len(d.Track); n < 2 || n > 5 {
			t.Errorf("drive %d along a straight road has %d points", i, n)
		}
		if d.Track[0][0] != float64(d.Start.Unix()) || d.Track[len(d.Track)-1][0] != float64(d.End.Unix()) {
			t.Errorf("drive %d: the track misses an end", i)
		}
	}
	if gpx := get(a.handleExport, "/api/export?format=gpx"); strings.Count(gpx, "<trkpt") != 12*200+6 || !strings.HasSuffix(gpx, "</gpx>\n") {
		t.Errorf("the GPX file has %d points", strings.Count(gpx, "<trkpt"))
	}
	if n := strings.Count(get(a.handleExport, "/api/export"), "\n"); n != 14 {
		t.Errorf("the CSV file has %d lines", n)
	}
	var found []Drive
	if err := json.Unmarshal([]byte(get(a.handleDrives, "/api/drives?brief=1&limit=3")), &found); err != nil || len(found) != 3 || !found[2].Start.Equal(long[12].Start) {
		t.Errorf("limit=3 gave %d drives, %v", len(found), err)
	}

	var events []reading
	for i := range 1500 {
		events = append(events, at(now.Add(-time.Duration(i)*time.Hour), "SentryMode", `"SentryModeStateAware"`))
	}
	a.put(t, events...)
	if n := strings.Count(get(a.handleSentry, "/api/sentry?format=csv"), "\n"); n != 1501 {
		t.Errorf("the sentry file has %d lines, want every event", n)
	}
	var shown []SentryEvent
	if err := json.Unmarshal([]byte(get(a.handleSentry, "/api/sentry")), &shown); err != nil || len(shown) != 1000 {
		t.Errorf("the map gets %d sentry events", len(shown))
	}
}

func TestExpiredSharesAreDeleted(t *testing.T) {
	g := testCars(t, "CARA", "CARB")
	ctx := context.Background()
	left := func() (n int) {
		_ = g[0].pool.QueryRow(ctx, `SELECT count(*) FROM shares`).Scan(&n)
		return
	}
	for _, act := range []func(){
		func() { g[0].handleShares(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/shares", nil)) },
		func() {
			body := `{"from":"2026-01-01T00:00:00Z","to":"2026-01-02T00:00:00Z","days":1}`
			g[0].handleShare(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/shares", strings.NewReader(body)))
		},
	} {
		if _, err := g[0].db.Exec(ctx, `INSERT INTO shares (token, from_ts, to_ts, expires) VALUES ('old', now(), now(), now() - interval '1 day')`); err != nil {
			t.Fatal(err)
		}
		act()
		var gone bool
		if err := g[0].pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM shares WHERE token = 'old')`).Scan(&gone); err != nil || !gone {
			t.Errorf("an expired link is still there: %v", err)
		}
	}
	if left() != 1 {
		t.Errorf("%d links left, want the new one", left())
	}
}

func TestLatestReading(t *testing.T) {
	a := testCars(t, "CARA")[0]
	now := time.Now()
	a.put(t, at(now.Add(-time.Hour), "Gear", `"ShiftStateD"`), at(now, "Gear", "null"), at(now, "Locked", "true"))
	for nulls, want := range map[bool]string{false: `"ShiftStateD"`, true: "null"} {
		got, err := a.latest(context.Background(), nulls, "Gear", "Locked", "Odometer")
		if err != nil || len(got) != 2 || got[0].Field != "Gear" || string(got[0].Value) != want {
			t.Errorf("nulls %v: %+v, %v", nulls, got, err)
		}
	}
}

// What is stored has to be dropped when the way it is worked out changes.
// If this fails because that change was meant, raise summaryFormat and put
// the new figures here.
func TestSummaryFormatGoesWithTheFigures(t *testing.T) {
	pts := line(t0, 47, 60)
	for i := 20; i < 30; i++ {
		pts[i].Lon -= 0.004
		pts[i].Estimated = true
	}
	d := segment(append(pts, line(t0.Add(time.Hour), 48, 1)...), []GearChange{{T: t0.Add(-time.Hour), Parked: true}, {T: t0, Parked: false}}, []Destination{{T: t0, Name: "Coffee"}}, []Counter{{T: t0, Miles: 1}, {T: t0.Add(5 * time.Minute), Miles: 3}}, nil)[0]
	d.detail(map[string][]sample{"VehicleSpeed": {{t0.Add(time.Minute), 40}}, "BatteryLevel": {{t0, 70}, {t0.Add(5 * time.Minute), 65}}, "EnergyRemaining": {{t0, 50}, {t0.Add(5 * time.Minute), 46}}})
	var kinds []string
	stored := reflect.TypeOf(Drive{})
	for i := range stored.NumField() {
		kinds = append(kinds, stored.Field(i).Name)
	}
	got := fmt.Sprintf("format %d: %s %s %.0f m, %.0f m self-driven, to %s, estimated %v, %.0f mph, %.0f to %.0f%%, %.0f kWh, %d points thinned to %d; %s", summaryFormat,
		d.Start.Format(time.TimeOnly), d.End.Format(time.TimeOnly), d.Meters, d.SelfDrivenMeters, d.To.Name, d.Estimated, *d.MaxSpeed, *d.BatteryStart, *d.BatteryEnd, *d.EnergyUsed, len(d.Track), len(thin(d.Track)), strings.Join(kinds, " "))
	if want := "format 2: 15:00:00 15:09:50 6984 m, 3203 m self-driven, to Coffee, estimated true, 40 mph, 70 to 65%, 4 kWh, 60 points thinned to 7; Start End Meters From To SelfDrivenMeters Track MaxSpeed BatteryStart BatteryEnd EnergyUsed OutsideTemp Label Driver Estimated Heading"; got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

func TestThinKeepsTheRoadAndTheFlags(t *testing.T) {
	var track [][4]float64
	for i := range 2000 {
		x := float64(i) / 2000
		p := [4]float64{float64(i), 47 + 0.05*x, -100 + 0.02*math.Sin(9*x), 0}
		if i > 700 && i <= 900 {
			p[3] = flagEstimated
		}
		track = append(track, p)
	}
	got := thin(track)
	if len(got) < 10 || len(got) > 200 {
		t.Fatalf("%d of %d points left", len(got), len(track))
	}
	flags := map[float64]float64{}
	next := 1
	for _, p := range track {
		if next < len(got)-1 && p[0] > got[next][0] {
			next++
		}
		if m := offLine(got[next-1], got[next], p); m > thinMeters+2 {
			t.Fatalf("the point at %v is %.0f m off the thinned track", p[0], m)
		}
		if p[0] > 0 && got[next][3] != p[3] {
			t.Fatalf("the point at %v lost its flags", p[0])
		}
		flags[p[3]]++
	}
	if len(flags) != 2 {
		t.Error("the track was meant to have both flags")
	}
	if n := len(thin(nil)); n != 0 {
		t.Errorf("no track thins to %d points", n)
	}
}

func TestAnswersAreCompressedWhenAsked(t *testing.T) {
	kinds := map[string]bool{"application/json": true, "text/csv; charset=utf-8": true, "application/gpx+xml": true, "application/gzip": false, "application/x-protobuf": false, "image/jpeg": false}
	for kind, packs := range kinds {
		for accept, wants := range map[string]bool{"": false, "gzip, deflate, br": true, "br, gzip;q=0": false, "gzip;q=0.5": true} {
			h := compressed(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", kind)
				w.Header().Set("Content-Length", "4000")
				_, _ = io.WriteString(w, strings.Repeat("data", 500))
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(w, strings.Repeat("more", 500))
			}))
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Accept-Encoding", accept)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			var body io.Reader = rec.Body
			zipped := rec.Header().Get("Content-Encoding") == "gzip"
			if zipped != (packs && wants) {
				t.Errorf("%s with %q: compressed %v", kind, accept, zipped)
			}
			if zipped {
				if rec.Header().Get("Content-Length") != "" {
					t.Error("a compressed answer kept its old length")
				}
				body, _ = gzip.NewReader(rec.Body)
			}
			if raw, err := io.ReadAll(body); err != nil || len(raw) != 4000 {
				t.Errorf("%s with %q: %d bytes, %v", kind, accept, len(raw), err)
			}
		}
	}
	// A failure stays readable, and an answer that broke off stays broken.
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	compressed(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", 500) })).ServeHTTP(rec, r)
	if rec.Body.String() != "no\n" {
		t.Errorf("an error came as %q", rec.Body)
	}
	srv := httptest.NewServer(compressed(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		_, _ = io.WriteString(w, "a,b\n")
		cutShort("test", io.ErrUnexpectedEOF)
	})))
	defer srv.Close()
	if res, err := http.Get(srv.URL); err == nil {
		_, err = io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err == nil {
			t.Error("a file that was cut short looks complete")
		}
	}
}

func TestAStopKeepsTheNameItArrivedWith(t *testing.T) {
	a := testCars(t, "CARA")[0]
	ctx := context.Background()
	now := time.Now()
	// Two days ago the car drove to a navigation destination, and today it
	// leaves from a parking space 44 m from where it had stopped.
	first, second := now.AddDate(0, 0, -2), now.Add(-time.Hour)
	a.put(t, at(first.Add(-3*time.Second), "DestinationName", `"KFC"`))
	a.put(t, trip(first, 47, 20, true)...)
	a.put(t, at(second.Add(-3*time.Second), "DestinationName", `""`))
	a.put(t, trip(second, 47.0194, 20, true)...)
	for _, list := range []func(context.Context, time.Time, time.Time) ([]Drive, error){a.drives, a.summaries} {
		// The list begins after the first drive.
		got, err := list(ctx, now.Add(-2*time.Hour), now)
		if err != nil || len(got) != 1 {
			t.Fatalf("%d drives, %v, want the second one alone", len(got), err)
		}
		if got[0].From.Name != "KFC" {
			t.Errorf("the drive starts at %q, want the stop the car arrived at", got[0].From.Name)
		}
	}
	end := position{Lat: 47.0384, Lon: -100}
	if got := a.settled(ctx, position{Lat: 47.0381, Lon: -100}, now); meters(got.Lat, got.Lon, end.Lat, end.Lon) > 1 {
		t.Errorf("33 m from where a drive too new to be stored ended, the car is at %v, want that end", got)
	}
	if got := a.settled(ctx, position{Lat: 47.0381, Lon: -100}, second.Add(-time.Minute)); got.Lat != 47.0381 {
		t.Errorf("before the second drive the car is at %v, want its own position: the first drive ended elsewhere", got)
	}
	if got := a.settled(ctx, position{Lat: 47.05, Lon: -100}, now); got.Lat != 47.05 {
		t.Errorf("far from the last stop the car is at %v, want its own position", got)
	}
}
