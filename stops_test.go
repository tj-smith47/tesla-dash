package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// A road due north from lat 47, a position every 3 s at about 50 km/h.
func road(start time.Time, lat float64, n int) []Point {
	pts := make([]Point, n)
	for i := range pts {
		pts[i] = Point{T: start.Add(time.Duration(i) * 3 * time.Second), Lat: lat + float64(i)*0.0004, Lon: -100}
	}
	return pts
}

// The car creeping forward a few meters at a time, as in a queue.
func creep(start time.Time, lat float64, wait time.Duration) []Point {
	var pts []Point
	for at := time.Duration(0); at <= wait; at += 15 * time.Second {
		pts = append(pts, Point{T: start.Add(at), Lat: lat + 0.0003*float64(at)/float64(wait), Lon: -100})
	}
	return pts
}

func TestAStopWithoutParkEndsTheDrive(t *testing.T) {
	t0 := time.Date(2026, 5, 2, 15, 0, 0, 0, time.UTC)
	gears := []GearChange{{T: t0.Add(-time.Minute), Parked: false}}
	// 40 positions up the road reach lat 47.016, where the car waits.
	trip := func(wait time.Duration, after int) []Point {
		pts := road(t0, 47, 41)
		pts = append(pts, creep(pts[40].T.Add(3*time.Second), 47.016, wait)...)
		return append(pts, road(pts[len(pts)-1].T.Add(3*time.Second), 47.0164, after)...)
	}
	there := []Destination{{T: t0, Name: "Burgers", At: &position{Lat: 47.0161, Lon: -100}}}
	elsewhere := []Destination{{T: t0, Name: "Far", At: &position{Lat: 47.2, Lon: -100}}}
	for name, c := range map[string]struct {
		pts   []Point
		dests []Destination
		want  int
	}{
		"a drive-through the navigation was set to":   {trip(90*time.Second, 40), there, 2},
		"a red light on the way":                      {trip(90*time.Second, 40), elsewhere, 1},
		"a red light with navigation off":             {trip(3*time.Minute, 40), nil, 1},
		"six minutes in a queue anywhere":             {trip(6*time.Minute, 40), nil, 2},
		"passing the destination without waiting":     {trip(30*time.Second, 40), there, 1},
		"creeping through the car park, then parking": {trip(90*time.Second, 4), there, 1},
		"a queue that moves up, then six more minutes": {func() []Point {
			pts := trip(90*time.Second, 0)
			pts = append(pts, creep(pts[len(pts)-1].T.Add(5*time.Second), 47.0171, 6*time.Minute)...)
			return append(pts, road(pts[len(pts)-1].T.Add(3*time.Second), 47.0178, 40)...)
		}(), there, 2},
		"waiting in the driveway before leaving": {append(creep(t0.Add(-7*time.Minute), 47, 6*time.Minute), road(t0, 47.0004, 40)...), nil, 1},
	} {
		if got := segment(c.pts, gears, c.dests, nil, nil); len(got) != c.want {
			t.Errorf("%s: %d drives, want %d", name, len(got), c.want)
		} else if c.want == 2 && (!got[0].End.Before(got[1].Start) || got[1].Start.Sub(got[0].End) < time.Minute || got[1].End.Sub(got[1].Start) > 3*time.Minute) {
			t.Errorf("%s: the stop lasts %s and the drive after it %s", name, got[1].Start.Sub(got[0].End), got[1].End.Sub(got[1].Start))
		}
	}
}

func TestLingeringReportsAStopOnce(t *testing.T) {
	t0 := time.Date(2026, 5, 2, 15, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	spot, next := position{Lat: 47, Lon: -100}, position{Lat: 47.01, Lon: -100}
	l := &lingering{}
	if l.stopped(at(0)) {
		t.Error("a stop before any position")
	}
	l.moved(spot, at(0))
	l.moved(position{Lat: 47.0002, Lon: -100}, at(200))
	if l.stopped(at(299)) {
		t.Error("a stop before the wait was over")
	}
	if !l.stopped(at(300)) || l.stopped(at(400)) {
		t.Error("want one stop after five minutes at a spot")
	}
	l.moved(next, at(500))
	l.dest = &next
	if l.stopped(at(559)) || !l.stopped(at(560)) {
		t.Error("want a stop after one minute at the navigation's destination")
	}
	// In park nothing is reported, and the time in park does not count
	// once the car is out of it.
	l.moved(spot, at(600))
	l.shifted(true, at(610))
	if l.stopped(at(2000)) {
		t.Error("a stop reported while in park")
	}
	l.shifted(false, at(2000))
	if l.stopped(at(2100)) || !l.stopped(at(2300)) {
		t.Error("want the wait to start again on leaving park")
	}
}

// A recorded drive with a stop made without park, when one is at hand.
func TestRecordedDriveThrough(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("DRIVE_FILE"))
	if err != nil {
		t.Skip("no recorded drive")
	}
	var in struct {
		Track [][4]float64
		Dests []struct {
			T        int64
			Name     string
			Lat, Lon float64
		}
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	var pts []Point
	for _, p := range in.Track {
		pts = append(pts, Point{T: time.Unix(int64(p[0]), 0), Lat: p[1], Lon: p[2]})
	}
	var dests []Destination
	for _, d := range in.Dests {
		dests = append(dests, Destination{T: time.Unix(d.T, 0), Name: d.Name, At: &position{Lat: d.Lat, Lon: d.Lon}})
	}
	for _, d := range segment(pts, nil, dests, nil, nil) {
		t.Logf("%s to %s, %.1f km", d.Start.Format("15:04:05"), d.End.Format("15:04:05"), d.Meters/1000)
	}
}
