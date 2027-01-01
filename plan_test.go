package main

import (
	"testing"
	"time"
)

func TestReachedCountsAStopHoweverTheCarGotThere(t *testing.T) {
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	earlier, later := now.Add(-time.Hour), now.Add(time.Hour)
	first, second := PlanStop{ID: 1, Lat: 40, Lon: -100}, PlanStop{ID: 2, Lat: 41, Lon: -100}
	sent, done := first, first
	sent.SentAt = &earlier
	done.SentAt, done.ArrivedAt = &earlier, &earlier
	for name, c := range map[string]struct {
		stops  []PlanStop
		lat    float64
		leaves *time.Time
		want   int64
	}{
		"sent from the site":               {[]PlanStop{sent, second}, 40, nil, 1},
		"never sent":                       {[]PlanStop{first, second}, 40, nil, 1},
		"a large car park":                 {[]PlanStop{first}, 40.002, nil, 1},
		"parked elsewhere":                 {[]PlanStop{first}, 40.01, nil, 0},
		"only the next stop counts":        {[]PlanStop{first, second}, 41, nil, 0},
		"the next one after a reached one": {[]PlanStop{done, second}, 41, nil, 2},
		"the trip leaves later":            {[]PlanStop{first}, 40, &later, 0},
		"its leaving time has passed":      {[]PlanStop{first}, 40, &earlier, 1},
		"sent ahead of its leaving time":   {[]PlanStop{sent}, 40, &later, 1},
		"every stop reached":               {[]PlanStop{done}, 40, nil, 0},
		"no stops":                         {nil, 40, nil, 0},
	} {
		var got int64
		if s := reached(c.stops, position{Lat: c.lat, Lon: -100}, c.leaves, now); s != nil {
			got = s.ID
		}
		if got != c.want {
			t.Errorf("%s: reached stop %d, want %d", name, got, c.want)
		}
	}
}
