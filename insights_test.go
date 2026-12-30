package main

import (
	"testing"
	"time"
)

func TestEfficiency(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	drives := []Drive{
		{Start: start, End: start.Add(time.Hour), Meters: 30 * mile, EnergyUsed: f(7.5), OutsideTemp: f(3)},
		{Start: start, End: start.Add(30 * time.Minute), Meters: 17 * mile, EnergyUsed: f(4), OutsideTemp: f(4)},
		{Start: start, End: start.Add(time.Hour), Meters: 60 * mile, EnergyUsed: f(18), OutsideTemp: f(21)},
		// Too short to count, and one with no energy reading.
		{Start: start, End: start.Add(5 * time.Minute), Meters: mile, EnergyUsed: f(0.4), OutsideTemp: f(3)},
		{Start: start, End: start.Add(time.Hour), Meters: 30 * mile},
	}
	temp, speed := efficiency(drives)
	if len(temp) != 2 || temp[0].From != 0 || temp[0].Miles != 47 || temp[0].KWh != 11.5 || temp[1].From != 20 {
		t.Errorf("by temperature: %+v", temp)
	}
	if len(speed) != 2 || speed[0].From != 30 || speed[0].Miles != 47 || speed[1].From != 60 {
		t.Errorf("by speed: %+v", speed)
	}
}

func TestStates(t *testing.T) {
	from := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	at := func(h, m int) time.Time { return from.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	end := at(5, 0)
	got := states(from, at(8, 0),
		[]Drive{{Start: at(6, 0), End: at(6, 29)}},
		[]Charge{{Start: at(3, 0), End: &end}},
		// The car is quiet through part of the charge; the charge wins.
		[][2]time.Time{{at(0, 30), at(4, 0)}})
	want := []Span{{"awake", at(0, 0), at(0, 30)}, {"asleep", at(0, 30), at(3, 0)}, {"charging", at(3, 0), at(5, 0)}, {"awake", at(5, 0), at(6, 0)}, {"driving", at(6, 0), at(6, 30)}, {"awake", at(6, 30), at(8, 0)}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("span %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPrice(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	sessions := []Charge{
		{Added: 40, Place: End{Lat: 47, Lon: -122}},
		{Added: 50, Fast: true, Place: End{Lat: 45, Lon: -120}},
		{Added: 10, Place: End{Lat: 46, Lon: -121}},
	}
	places := []Place{{ID: 1, Lat: 47, Lon: -122}, {ID: 2, Lat: 46, Lon: -121, Price: f(0)}}
	price(sessions, places, map[string]string{"price": "0.12", "priceFast": "0.45"})
	if *sessions[0].Cost != 4.8 || *sessions[1].Cost != 22.5 || *sessions[2].Cost != 0 {
		t.Errorf("costs: %v %v %v", *sessions[0].Cost, *sessions[1].Cost, *sessions[2].Cost)
	}
	bare := []Charge{{Added: 40}}
	price(bare, nil, nil)
	if bare[0].Cost != nil {
		t.Error("no price set, no cost")
	}
	for k, v := range map[string]string{"distance": "km", "price": "0.1234", "themeCustom": `{"bg":"#0b1020","accent":"#4c8dff"}`} {
		if !prefs[k].MatchString(v) {
			t.Errorf("%s should accept %s", k, v)
		}
	}
	for k, v := range map[string]string{"distance": "furlongs", "price": "-1", "themeCustom": `{"bg":"url(x)"}`, "currency": "<b>12"} {
		if prefs[k].MatchString(v) {
			t.Errorf("%s should refuse %s", k, v)
		}
	}
}
