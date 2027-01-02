package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHoldDecision(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	rec := sentRecord{Req: SendRequest{Lat: 47.25, Lon: -100.44}, At: now.Add(-10 * time.Minute)}
	same, other, far := &position{Lat: 47.2501, Lon: -100.44}, &position{Lat: 47.30, Lon: -100.40}, &position{Lat: 47.60, Lon: -100.33}
	again := rec
	again.Resends = 1
	spent := rec
	spent.Resends = maxResends
	home := &position{Lat: 47.60, Lon: -100.33}
	from := rec
	from.From = home
	from.Resends = 3
	justResent := from
	justResent.Last = now.Add(-5 * time.Second)
	street := &position{Lat: 47.603, Lon: -100.33}
	away := &position{Lat: 47.62, Lon: -100.33}
	fresh := rec
	fresh.At = now.Add(-5 * time.Second)
	old := rec
	old.At = now.Add(-13 * time.Hour)
	for name, c := range map[string]struct {
		rec    sentRecord
		to     *position
		car    *position
		parked bool
		gearAt time.Time
		want   holdAction
	}{
		"the car took it":                    {rec, same, far, true, now, holdKeep},
		"replaced while parked":              {rec, other, far, true, now.Add(-time.Hour), holdResend},
		"cleared while parked":               {rec, nil, far, true, now.Add(-time.Hour), holdResend},
		"replaced as the drive starts":       {rec, other, far, false, now.Add(-time.Minute), holdResend},
		"changed by the driver mid-drive":    {rec, other, far, false, now.Add(-20 * time.Minute), holdForget},
		"replaced again after one repeat":    {again, other, far, true, now, holdResend},
		"repeated too often":                 {spent, other, far, true, now, holdForget},
		"set off, came back, set off again":  {from, other, street, false, now.Add(-20 * time.Minute), holdResend},
		"replaced once the drive is far":     {from, other, away, false, now.Add(-time.Minute), holdForget},
		"the repeat has not settled yet":     {justResent, other, street, false, now, holdKeep},
		"the car still reports its old one":  {fresh, other, far, true, now, holdKeep},
		"arrived, navigation ends":           {rec, nil, same, true, now, holdForget},
		"sent long ago":                      {old, other, far, true, now, holdForget},
		"position unknown, replaced in park": {rec, other, nil, true, now, holdResend},
	} {
		if got := holdDecision(c.rec, now, c.to, c.car, c.parked, c.gearAt); got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
	}
}

// A sent destination is repeated unless the owner turned that off.
func TestHoldSwitch(t *testing.T) {
	ctx := context.Background()
	sent := 0
	sender := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent++ }))
	defer sender.Close()
	a := testCars(t, "CARA")[0]
	a.sender = sender.URL
	other := &position{Lat: 47.30, Lon: -100.40}
	replaced := func(want int, when string) {
		t.Helper()
		sent = 0
		if _, err := a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, a.key(sentKey),
			`{"req":{"lat":47.25,"lon":-100.44},"at":"`+time.Now().Add(-time.Minute).Format(time.RFC3339)+`"}`); err != nil {
			t.Fatal(err)
		}
		a.hold(ctx, other, nil)
		if sent != want {
			t.Errorf("%s: sent %d times, want %d", when, sent, want)
		}
	}
	remembered := func() (n int) {
		if err := a.db.QueryRow(ctx, `SELECT count(*) FROM settings WHERE key = $1`, a.key(sentKey)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	replaced(1, "never set")
	a.ask(t, (*api).handleSettings, "PUT", "/api/settings", `{"holdDestination":false}`)
	replaced(0, "off")
	a.remember(ctx, SendRequest{Lat: 47.25, Lon: -100.44})
	if n := remembered(); n != 0 {
		t.Error("a destination is remembered while this is off")
	}
	a.ask(t, (*api).handleSettings, "PUT", "/api/settings", `{"holdDestination":true}`)
	replaced(1, "on")
	a.remember(ctx, SendRequest{Lat: 47.25, Lon: -100.44})
	if n := remembered(); n != 1 {
		t.Error("a destination is not remembered while this is on")
	}
}
