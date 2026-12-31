package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// Whatever the hour, the made-up history ends before now, its drives and
// charges do not overlap, and the car is home at the end.
func TestDemoReadings(t *testing.T) {
	for _, hour := range []int{0, 4, 12, 23} {
		now := time.Date(2026, 12, 30, hour, 5, 0, 0, time.UTC)
		rows, err := demoReadings(now)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortStableFunc(rows, func(a, b reading) int { return a.TS.Compare(b.TS) })
		if newest := rows[len(rows)-1].TS; newest.After(now) || now.Sub(newest) > 6*time.Hour {
			t.Errorf("at %d:05 the newest reading is from %s", hour, newest)
		}
		var moving, charging bool
		var at position
		drives, charges := 0, 0
		for _, r := range rows {
			var state string
			switch r.Field {
			case "Location":
				at, _ = parsePosition(r.Value)
			case "Gear":
				_ = json.Unmarshal(r.Value, &state)
				moving = state == "ShiftStateD"
				if moving {
					drives++
				}
			case "DetailedChargeState":
				_ = json.Unmarshal(r.Value, &state)
				if charging = state == "DetailedChargeStateCharging"; charging {
					charges++
				}
			}
			if moving && charging {
				t.Fatalf("at %d:05 the car drives while charging at %s", hour, r.TS)
			}
		}
		if drives < 65 || charges < 4 || moving || charging {
			t.Errorf("at %d:05: %d drives, %d charges, moving %v, charging %v", hour, drives, charges, moving, charging)
		}
		if placeName(demoPlaces, at.Lat, at.Lon) != "Home" {
			t.Errorf("at %d:05 the car ends at %v", hour, at)
		}
	}
	if modelYear(demoVIN) != 2026 {
		t.Errorf("model year = %d", modelYear(demoVIN))
	}
}
