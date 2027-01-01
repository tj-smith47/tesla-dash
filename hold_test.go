package main

import (
	"testing"
	"time"
)

func TestHoldDecision(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	rec := sentRecord{Req: SendRequest{Lat: 47.25, Lon: -122.44}, At: now.Add(-10 * time.Minute)}
	same, other, far := &position{Lat: 47.2501, Lon: -122.44}, &position{Lat: 47.30, Lon: -122.40}, &position{Lat: 47.60, Lon: -122.33}
	again := rec
	again.Resends = 1
	spent := rec
	spent.Resends = maxResends
	home := &position{Lat: 47.60, Lon: -122.33}
	from := rec
	from.From = home
	from.Resends = 3
	justResent := from
	justResent.Last = now.Add(-5 * time.Second)
	street := &position{Lat: 47.603, Lon: -122.33}
	away := &position{Lat: 47.62, Lon: -122.33}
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
