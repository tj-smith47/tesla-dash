package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLogin(t *testing.T) {
	l := &login{password: "open sesame"}
	site := l.guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("inside")) }))
	get := func(path, cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", "session="+cookie)
		}
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/", ""); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=/" {
		t.Errorf("a stranger at the page: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get("/api/now", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("a stranger at the API: %d", rec.Code)
	}
	for _, open := range []string{"/healthz", "/s/abc/"} {
		if rec := get(open, ""); rec.Body.String() != "inside" {
			t.Errorf("%s should stay open", open)
		}
	}
	now := time.Now()
	if rec := get("/", l.sign(now.Add(time.Hour).Unix())); rec.Body.String() != "inside" {
		t.Error("a signed-in visitor is let in")
	}
	for name, cookie := range map[string]string{
		"run out":            l.sign(now.Add(-time.Hour).Unix()),
		"another password":   (&login{password: "other"}).sign(now.Add(time.Hour).Unix()),
		"a later date faked": strings.Replace(l.sign(now.Add(time.Hour).Unix()), ".", "0.", 1),
	} {
		if rec := get("/", cookie); rec.Body.String() == "inside" {
			t.Errorf("a session that has %s is let in", name)
		}
	}
	post := func(password, next string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{"password": {password}, "next": {next}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		return rec
	}
	if rec := post("guess", "/"); rec.Code != http.StatusUnauthorized || rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("a wrong password: %d", rec.Code)
	}
	rec := post("open sesame", "//evil.example")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" || !strings.Contains(rec.Header().Get("Set-Cookie"), "HttpOnly") {
		t.Errorf("the right password: %d to %s, cookie %s", rec.Code, rec.Header().Get("Location"), rec.Header().Get("Set-Cookie"))
	}
}

func TestCSVReadings(t *testing.T) {
	read := func(text string) (out []reading, err error) {
		next := csvReadings(strings.NewReader(text))
		for {
			rd, e := next()
			if e != nil {
				if e.Error() != "EOF" {
					err = e
				}
				return out, err
			}
			out = append(out, rd)
		}
	}
	count := func(rs []reading, field string) (n int, last string) {
		for _, r := range rs {
			if r.Field == field {
				n, last = n+1, string(r.Value)
			}
		}
		return
	}
	teslafi, err := read("data_id,Date,battery_level,battery_range,latitude,longitude,speed,shift_state,odometer,outside_temp\n" +
		"1,2024-03-01 08:00:00,80,240.5,47.1,-122.3,None,P,1000.5,4.5\n" +
		"2,2024-03-01 08:01:00,80,240.5,47.1,-122.3,25,D,1000.6,4.5\n" +
		"3,2024-03-01 08:02:00,79,238.0,47.11,-122.31,40,D,1001.2,4.5\n" +
		"4,2024-03-01 08:03:00,79,238.0,47.11,-122.31,None,,1001.2,4.5\n")
	if err != nil {
		t.Fatal(err)
	}
	if n, last := count(teslafi, "Gear"); n != 3 || last != `"ShiftStateP"` {
		t.Errorf("TeslaFi gears: %d, last %s", n, last)
	}
	if n, _ := count(teslafi, "Location"); n != 4 {
		t.Errorf("TeslaFi positions: %d", n)
	}
	if n, last := count(teslafi, "VehicleSpeed"); n != 2 || last != "40" {
		t.Errorf("TeslaFi speeds: %d, last %s", n, last)
	}
	if n, _ := count(teslafi, "OutsideTemp"); n != 1 {
		t.Errorf("an unchanged value is written once, got %d", n)
	}

	teslamate, err := read("id,date,latitude,longitude,speed,odometer,rated_battery_range_km,battery_level,drive_id\n" +
		"1,2024-03-01 16:00:00.123,47.1,-122.3,0,1609.344,321.8688,80,\n" +
		"2,2024-03-01 16:01:00.123,47.2,-122.4,100,1610.5,320,80,7\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, last := count(teslamate, "Odometer"); !strings.HasPrefix(last, "1000.7") {
		t.Errorf("TeslaMate odometer in miles: %s", last)
	}
	if _, last := count(teslamate, "VehicleSpeed"); !strings.HasPrefix(last, "62.1") {
		t.Errorf("TeslaMate speed in mph: %s", last)
	}
	if n, last := count(teslamate, "Gear"); n != 2 || last != `"ShiftStateD"` {
		t.Errorf("TeslaMate gears: %d, last %s", n, last)
	}
	if teslamate[0].TS.UTC().Hour() != 16 {
		t.Errorf("TeslaMate times are UTC: %v", teslamate[0].TS)
	}
	if _, err := read("a,b\n1,2\n"); err == nil {
		t.Error("an unknown CSV is refused")
	}
}
