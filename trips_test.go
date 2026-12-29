package main

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)

// line returns n points 10 s apart heading north from lat, starting at start.
// Each step is about 111 m.
func line(start time.Time, lat float64, n int) []Point {
	pts := make([]Point, n)
	for i := range pts {
		pts[i] = Point{T: start.Add(time.Duration(i) * 10 * time.Second), Lat: lat + float64(i)*0.001, Lon: -122}
	}
	return pts
}

func TestSegment(t *testing.T) {
	home := Place{Name: "Home", Lat: 47, Lon: -122}
	out := line(t0, 47, 20)                          // leaves home
	back := line(t0.Add(30*time.Minute), 47.019, 10) // later, from where it stopped
	drift := []Point{{T: t0.Add(10 * time.Minute), Lat: 47.0191, Lon: -122}, {T: t0.Add(11 * time.Minute), Lat: 47.0192, Lon: -122}}
	points := append(append(append([]Point{}, out...), drift...), back...)

	gears := []GearChange{
		{T: t0.Add(-time.Hour), Parked: true},
		{T: t0.Add(-time.Second), Parked: false},
		{T: t0.Add(4 * time.Minute), Parked: true},
		{T: t0.Add(29 * time.Minute), Parked: false},
	}
	dests := []Destination{
		{T: t0.Add(-2 * time.Hour), Name: "Old trip"},
		{T: t0.Add(-90 * time.Minute), Name: ""},
		{T: t0.Add(5 * time.Second), Name: "Coffee"},
		{T: t0.Add(3 * time.Minute), Name: ""},
	}

	drives := segment(points, gears, dests, []Place{home})
	if len(drives) != 2 {
		t.Fatalf("got %d drives, want 2 (drift while parked must not count)", len(drives))
	}
	a, b := drives[0], drives[1]
	if a.From.Name != "Home" || a.To.Name != "Coffee" {
		t.Errorf("first drive %q -> %q, want Home -> Coffee", a.From.Name, a.To.Name)
	}
	if b.To.Name != "" {
		t.Errorf("second drive ends at %q, want unnamed: its navigation was cleared before it began", b.To.Name)
	}
	if len(a.Track) != 20 || a.Meters < 2000 || a.Meters > 2200 {
		t.Errorf("first drive: %d points, %.0f m", len(a.Track), a.Meters)
	}
	if !a.matches("coff") || a.matches("zzz") {
		t.Error("name search is wrong")
	}
}

func TestSegmentKeepsDriveWhenShiftWasMissed(t *testing.T) {
	gears := []GearChange{{T: t0.Add(-time.Hour), Parked: true}, {T: t0.Add(10 * time.Minute), Parked: true}}
	if got := len(segment(line(t0, 47, 20), gears, nil, nil)); got != 1 {
		t.Fatalf("got %d drives, want 1: the car moved 2 km, so the missing shift out of park must not drop it", got)
	}
}

func TestSegmentWithoutGear(t *testing.T) {
	points := append(line(t0, 47, 10), line(t0.Add(20*time.Minute), 47.5, 10)...)
	if got := len(segment(points, nil, nil, nil)); got != 2 {
		t.Fatalf("got %d drives, want 2: a long silence splits drives when no gear change was recorded", got)
	}
	if got := len(segment(line(t0, 47, 2), nil, nil, nil)); got != 0 {
		t.Fatalf("got %d drives, want 0: 111 m is below the minimum", got)
	}
}
