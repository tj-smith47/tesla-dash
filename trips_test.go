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
		pts[i] = Point{T: start.Add(time.Duration(i) * 10 * time.Second), Lat: lat + float64(i)*0.001, Lon: -100}
	}
	return pts
}

func TestSegment(t *testing.T) {
	home := Place{Name: "Home", Lat: 47, Lon: -100}
	out := line(t0, 47, 20)                          // leaves home
	back := line(t0.Add(30*time.Minute), 47.019, 10) // later, from where it stopped
	drift := []Point{{T: t0.Add(10 * time.Minute), Lat: 47.0191, Lon: -100}, {T: t0.Add(11 * time.Minute), Lat: 47.0192, Lon: -100}}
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

	drives := segment(points, gears, dests, nil, []Place{home})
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
	if got := len(segment(line(t0, 47, 20), gears, nil, nil, nil)); got != 1 {
		t.Fatalf("got %d drives, want 1: the car moved 2 km, so the missing shift out of park must not drop it", got)
	}
}

func TestSegmentWithoutGear(t *testing.T) {
	points := append(line(t0, 47, 10), line(t0.Add(20*time.Minute), 47.5, 10)...)
	if got := len(segment(points, nil, nil, nil, nil)); got != 2 {
		t.Fatalf("got %d drives, want 2: a long silence splits drives when no gear change was recorded", got)
	}
	if got := len(segment(line(t0, 47, 2), nil, nil, nil, nil)); got != 0 {
		t.Fatalf("got %d drives, want 0: 111 m is below the minimum", got)
	}
}

func TestSelfDriven(t *testing.T) {
	// 60 points 111 m apart: a 6.6 km drive over 590 s.
	pts := line(t0, 47, 60)
	at := func(i int) time.Time { return pts[i].T }
	counters := []Counter{
		{T: t0.Add(-time.Hour), Miles: 100}, // before the drive: the baseline
		{T: at(20), Miles: 101},             // a mile ending at point 20
		{T: at(35), Miles: 102},             // a mile ending at point 35
	}
	d := segment(pts, nil, nil, counters, nil)[0]
	self := func(i int) bool { return int(d.Track[i][3])&flagSelfDriving != 0 }
	// Point 20 is 2.2 km in; the mile before it starts 0.6 km in, near point 6.
	if self(3) || !self(10) || !self(20) {
		t.Errorf("first counted mile: points 3, 10, 20 self-driven = %v %v %v, want false true true", self(3), self(10), self(20))
	}
	// 1.67 km separates the two steps, so about 60 m just after point 20 was
	// driven by hand.
	if self(21) || !self(30) {
		t.Errorf("between steps: points 21, 30 = %v %v, want false true", self(21), self(30))
	}
	// 2.7 km remain after the last step: a full mile passed with no further
	// step, so the car was not driving itself to the end.
	if self(40) || self(59) {
		t.Errorf("after the last step: points 40, 59 = %v %v, want false false", self(40), self(59))
	}

	// The same drive cut 1 km after the last step: the car is taken to have
	// driven itself until half a mile before the stop.
	short := segment(pts[:45], nil, nil, counters, nil)[0]
	selfShort := func(i int) bool { return int(short.Track[i][3])&flagSelfDriving != 0 }
	if !selfShort(37) || selfShort(43) {
		t.Errorf("short finish: points 37, 43 = %v %v, want true false (last half mile is manual)", selfShort(37), selfShort(43))
	}
	if short.SelfDrivenMeters < 3200 || short.SelfDrivenMeters > 3800 {
		t.Errorf("self-driven distance %.0f m, want about 3.5 km", short.SelfDrivenMeters)
	}
}

func TestVisits(t *testing.T) {
	home := End{Lat: 47, Lon: -100}
	shop := End{Lat: 47.1, Lon: -100}
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	drives := []Drive{
		{Start: at(0), End: at(10), From: home, To: shop},
		{Start: at(30), End: at(40), From: shop, To: home},
		{Start: at(90), End: at(100), From: home, To: shop},
	}
	got := visits(drives, 47, -100)
	if len(got) != 2 {
		t.Fatalf("got %d visits to home, want 2", len(got))
	}
	// Newest first: back at 40, gone at 90; before that, only the departure.
	if !got[0].Arrive.Equal(at(40)) || !got[0].Leave.Equal(at(90)) || got[1].Arrive != nil || !got[1].Leave.Equal(at(0)) {
		t.Errorf("visits = %+v", got)
	}
	if last := visits(drives, 47.1, -100)[0]; last.Leave != nil {
		t.Error("the car is still at the shop, so the newest visit has no departure")
	}
}

func TestDestinationNamePrefersASavedPlace(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 15, 35, 49, 0, time.UTC)
	dests := []Destination{{T: t0, Name: "1 Example St"}, {T: t0.Add(time.Hour), Name: "1 Elsewhere Rd"}, {T: t0.Add(2 * time.Hour), Name: ""}}
	targets := []Point{{T: t0.Add(time.Second), Lat: 47.300028, Lon: -100.400077}, {T: t0.Add(time.Hour), Lat: 47.5, Lon: -100.0}, {T: t0.Add(2 * time.Hour), Lat: 47.300028, Lon: -100.400077}}
	placeDestinations(dests, targets)
	places := []Place{{ID: 1, Name: "Sam's", Lat: 47.30004, Lon: -100.40008}}
	if a, b := dests[0].name(places), dests[1].name(places); a != "Sam's" || b != "1 Elsewhere Rd" {
		t.Errorf("names = %q, %q", a, b)
	}
}

// Counter steps slightly longer than the road between their reports overlap;
// the overlap must not be counted twice.
func TestSelfDrivenNeverExceedsTheDrive(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 16, 0, 0, 0, time.UTC)
	var pts []Point
	var counters []Counter
	for i := 0; i <= 60; i++ {
		// About 290 m every 10 s, due north.
		pts = append(pts, Point{T: t0.Add(time.Duration(i) * 10 * time.Second), Lat: 47 + float64(i)*0.0026, Lon: -100})
	}
	for i := 0; i <= 10; i++ {
		// One mile on the counter per minute, while the track covers 1.08.
		counters = append(counters, Counter{T: t0.Add(time.Duration(i) * time.Minute), Miles: 100 + float64(i)*1.2})
	}
	drives := segment(pts, nil, nil, counters, nil)
	if len(drives) != 1 {
		t.Fatalf("drives = %d", len(drives))
	}
	d := drives[0]
	if d.SelfDrivenMeters > d.Meters || d.SelfDrivenMeters < d.Meters*0.9 {
		t.Errorf("self-driven %.0f of %.0f m", d.SelfDrivenMeters, d.Meters)
	}
	for _, p := range d.Track {
		if p[3] != 0 && p[3] != flagSelfDriving {
			t.Fatalf("flags = %v", p[3])
		}
	}
}

func TestRouteLine(t *testing.T) {
	// Field 1 holds "_p~iF~ps|U_ulLnnqC" scaled for six decimals:
	// (3.85, -12.02) then (4.07, -12.095).
	got := routeLine("ChJfcH5pRn5wc3xVX3VsTG5ucUMSAQA=")
	if len(got) != 2 || got[0] != [2]float64{3.85, -12.02} || got[1] != [2]float64{4.07, -12.095} {
		t.Errorf("route = %v", got)
	}
	if routeLine("not base64!") != nil || routeLine("AAAA") != nil {
		t.Error("garbage gave a route")
	}
	rest := ahead([][2]float64{{47.0, -100}, {47.1, -100}, {47.2, -100}}, 47.11, -100)
	if len(rest) != 2 || rest[0] != [2]float64{47.11, -100} || rest[1] != [2]float64{47.2, -100} {
		t.Errorf("ahead = %v", rest)
	}
}

func TestNearestPrefersABusinessRightThere(t *testing.T) {
	feature := func(name, key, value, number, street string, lat float64) photonFeature {
		var f photonFeature
		f.Properties.Name, f.Properties.Key, f.Properties.Value = name, key, value
		f.Properties.HouseNumber, f.Properties.Street = number, street
		f.Geometry.Coordinates = [2]float64{-100, lat}
		return f
	}
	house := feature("", "building", "house", "12", "Oak St", 47.00005)
	lot := feature("Lot B", "amenity", "parking", "", "", 47.0001)
	shop := feature("Corner Cafe", "amenity", "cafe", "14", "Oak St", 47.0002)
	far := feature("Big Store", "shop", "supermarket", "90", "Oak St", 47.001)

	if f, _ := nearest([]photonFeature{house, lot, shop}, 47, -100); f.Properties.Name != "Corner Cafe" {
		t.Errorf("with a cafe 22 m away got %+v", f.Properties)
	}
	if f, _ := nearest([]photonFeature{lot, house, far}, 47, -100); f.Properties.Street != "Oak St" || f.Properties.Name != "" {
		t.Errorf("with the only business 110 m away got %+v", f.Properties)
	}
	if _, ok := nearest(nil, 47, -100); ok {
		t.Error("nothing around should give nothing")
	}
}

func TestSpreadKeepsEveryPointOfTheRoad(t *testing.T) {
	start := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	// Due north: the second stretch is three times the first.
	got := spread([][2]float64{{47.0, -100}, {47.1, -100}, {47.4, -100}}, start, start.Add(40*time.Second))
	if len(got) != 3 {
		t.Fatalf("points = %d, want 3", len(got))
	}
	for i, want := range []time.Duration{0, 10 * time.Second, 40 * time.Second} {
		if d := got[i].T.Sub(start) - want; d > time.Millisecond || d < -time.Millisecond || !got[i].Estimated {
			t.Errorf("point %d at %v, want %v", i, got[i].T.Sub(start), want)
		}
	}
	if got[1].Lat != 47.1 {
		t.Errorf("the middle point moved: %+v", got[1])
	}
	if spread(nil, start, start.Add(time.Minute)) != nil {
		t.Error("no road should give no points")
	}
}

func TestTurningTheCarAroundIsNotADrive(t *testing.T) {
	start := time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)
	// About 300 m up the street and back to the driveway.
	loop := []Point{{T: start, Lat: 47.6000, Lon: -100.3300}, {T: start.Add(20 * time.Second), Lat: 47.6014, Lon: -100.3300}, {T: start.Add(40 * time.Second), Lat: 47.6027, Lon: -100.3300}, {T: start.Add(60 * time.Second), Lat: 47.6014, Lon: -100.3300}, {T: start.Add(80 * time.Second), Lat: 47.6001, Lon: -100.3300}}
	if got := segment(loop, nil, nil, nil, nil); len(got) != 0 {
		t.Errorf("a turnaround was recorded as %d drive(s)", len(got))
	}
	// The same distance one way is a real, short drive.
	if got := segment(loop[:3], nil, nil, nil, nil); len(got) != 1 {
		t.Errorf("a short one-way drive gave %d drives, want 1", len(got))
	}
}

func TestPickChargerTakesTheFarthestInReach(t *testing.T) {
	// A road due north, about 111 km per degree, using 0.5% per km.
	line := [][2]float64{{47.0, -100}, {47.5, -100}, {48.0, -100}, {48.5, -100}}
	chargers := []Hit{{Name: "near", Lat: 47.5, Lon: -100.001}, {Name: "far", Lat: 48.0, Lon: -100.001}, {Name: "too far", Lat: 48.5, Lon: -100.001}, {Name: "off route", Lat: 47.5, Lon: -99.5}}
	// 70% covers 120 km down to 10%: "far" at 111 km is in reach, the next is not.
	if c, ok := pickCharger(line, chargers, 70, 0.0005); !ok || c.Name != "far" {
		t.Errorf("picked %q %v, want far", c.Name, ok)
	}
	if _, ok := pickCharger(line, chargers, 12, 0.0005); ok {
		t.Error("a charger 55 km away was picked with 4 km of range to spare")
	}
}

func TestDriveStartsWhereTheLastOneEnded(t *testing.T) {
	drives := []Drive{
		{To: End{Lat: 47.368014, Lon: -100.254385, Name: "Corner Cafe", Address: "Corner Cafe, Example Hill Road"}},
		// 45 m across the same car park, next to another business.
		{From: End{Lat: 47.367844, Lon: -100.253778, Address: "Car Wash, Example Hill Road"}, To: End{Lat: 47.359317, Lon: -100.276163, Address: "Elsewhere St E"}},
		{From: End{Lat: 47.359317, Lon: -100.276163, Name: "Saved", Address: "Elsewhere St E"}},
		{From: End{Lat: 47.2, Lon: -100.2, Address: "Elsewhere"}},
	}
	carry(End{}, drives)
	if f := drives[1].From; f.Name != "Corner Cafe" || f.Address != "Corner Cafe, Example Hill Road" {
		t.Errorf("start across the car park = %q, %q, want the end before it", f.Name, f.Address)
	}
	if f := drives[2].From; f.Name != "Saved" {
		t.Errorf("a saved place lost its name: %q", f.Name)
	}
	if f := drives[0].From; f.Name != "" || f.Address != "" {
		t.Errorf("with no drive before it, the first start = %q, %q, want its own", f.Name, f.Address)
	}
	first := []Drive{drives[1]}
	first[0].From = End{Lat: 47.367844, Lon: -100.253778, Address: "Car Wash, Example Hill Road"}
	carry(drives[0].To, first)
	if f := first[0].From; f.Name != "Corner Cafe" || f.Address != "Corner Cafe, Example Hill Road" {
		t.Errorf("first drive of a list = %q, %q, want the end of the drive before the list", f.Name, f.Address)
	}
	carry(End{Lat: 47.368014, Lon: -100.254385}, first)
	if f := first[0].From; f.Address != "Corner Cafe, Example Hill Road" {
		t.Errorf("an end without an address took the start's away: %q", f.Address)
	}
	if f := drives[3].From; f.Name != "" || f.Address != "Elsewhere" {
		t.Errorf("a start far from the last end = %q, %q, want its own", f.Name, f.Address)
	}
}
