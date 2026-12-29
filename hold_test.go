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
	again.Resent = true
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
		"already repeated once":              {again, other, far, true, now, holdForget},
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
