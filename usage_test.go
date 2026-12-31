package main

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestBillable(t *testing.T) {
	for status, want := range map[int]bool{200: true, 301: false, 302: false, 400: true, 401: false, 403: false, 404: false, 408: true, 412: true, 429: false, 500: false, 503: false} {
		if billable(status) != want {
			t.Errorf("billable(%d) = %v", status, !want)
		}
	}
}

func TestRequestKinds(t *testing.T) {
	var got Requests
	for _, r := range [][2]string{
		{http.MethodPost, "/api/1/vehicles/VIN/command/door_lock"},
		{http.MethodPost, "/api/1/vehicles/VIN/wake_up"},
		{http.MethodGet, "/api/1/vehicles/VIN/vehicle_data?endpoints=/command/"},
		{http.MethodGet, "/api/1/vehicles/VIN"},
		{http.MethodGet, "/api/1/dx/charging/history?pageNo=1"},
		{http.MethodPost, "/oauth2/v3/token"},
	} {
		got.add(r[0], r[1])
	}
	if want := (Requests{Commands: 1, Wakes: 1, Data: 3}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestMonthRollover(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var m Metered
	m.roll(at("2026-12-30T10:00:00Z"))
	m.Current.Data = 5
	// Still December in UTC, though already January further east.
	m.roll(at("2027-01-01T01:00:00+02:00"))
	if m.Current.Data != 5 || !m.Current.Since.Equal(at("2026-12-30T10:00:00Z")) || m.Previous != nil {
		t.Errorf("same month: %+v", m)
	}
	m.roll(at("2027-01-03T00:00:00Z"))
	if m.Current != (Requests{Month: "2027-01", Since: at("2027-01-01T00:00:00Z")}) || m.Previous == nil || m.Previous.Month != "2026-12" || m.Previous.Data != 5 {
		t.Errorf("next month: %+v, before it %+v", m.Current, m.Previous)
	}
	m.roll(at("2027-04-03T00:00:00Z"))
	if m.Current.Month != "2027-04" || m.Previous != nil {
		t.Errorf("after a gap: %+v", m)
	}
}

func TestUsageCost(t *testing.T) {
	near := func(what string, got, want float64) {
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	u := newUsage(now, 1_500_000, time.Time{}, &Requests{Commands: 1211, Data: 384, Wakes: 4})
	for i, want := range []float64{10, 1.211, 0.768, 0.08} {
		near(u.Lines[i].Kind, u.Lines[i].Cost, want)
	}
	near("total", u.Total, 12.059)
	near("due", u.Due, 2.059)
	near("elapsed", u.Elapsed, 0.5)
	if !u.Lines[0].Since.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("since = %v", u.Lines[0].Since)
	}
	u = newUsage(now, 150_000, now, nil)
	if len(u.Lines) != 1 || u.Requests || u.Due != 0 || !u.Lines[0].Since.Equal(now) {
		t.Errorf("without the sender: %+v", u)
	}
}

// Each answered request is counted once, whether it goes to Tesla or to the
// signing proxy, and the counts outlive a restart.
func TestSenderCountsItsRequests(t *testing.T) {
	status := http.StatusOK
	tesla := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer tesla.Close()
	s := &sender{vins: []string{"VIN"}, api: tesla.URL, client: tesla.Client(), access: "a", expires: time.Now().Add(time.Hour)}
	path := filepath.Join(t.TempDir(), "usage.json")
	s.usage.load(path)
	for _, status = range []int{200, 408, 429, 503} {
		if _, _, err := s.requestAt(context.Background(), tesla.URL, http.MethodPost, "/api/1/vehicles/VIN/command/door_lock", nil); err != nil {
			t.Fatal(err)
		}
	}
	s.usage.save()
	var again meter
	again.load(path)
	if got := again.counts.Current; got.Commands != 2 || got.Data != 0 || got.Wakes != 0 {
		t.Errorf("counted %+v", got)
	}
}
