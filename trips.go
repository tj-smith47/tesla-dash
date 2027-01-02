package main

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Point is one recorded position of the car.
type Point struct {
	T   time.Time
	Lat float64
	Lon float64
	// Estimated marks a position that was reconstructed after the fact
	// instead of reported by the car.
	Estimated bool
}

// Counter is a reading of the car's running total of self-driven miles. The
// car reports it in whole miles.
type Counter struct {
	T     time.Time
	Miles float64
}

// Flags on a track point, describing the stretch that ends at it.
const (
	flagEstimated   = 1
	flagSelfDriving = 2
)

// GearChange is a recorded change of the gear selector.
type GearChange struct {
	T      time.Time
	Parked bool
}

// Destination is what the navigation was set to at a point in time. An empty
// Name means navigation was cleared.
type Destination struct {
	T    time.Time
	Name string
	// At is where it is, when the car said.
	At *position
}

// name is what to call the destination: the saved place it points at, else
// the name the car gives it, which is an address.
func (d Destination) name(places []Place) string {
	if d.At != nil {
		if name := placeName(places, d.At.Lat, d.At.Lon); name != "" {
			return name
		}
	}
	return d.Name
}

// Place is a spot the user has named.
type Place struct {
	ID   int64   `json:"id"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	// Alert asks for a notification when the car arrives here or leaves.
	Alert bool `json:"alert"`
	// Home marks the place trips are counted from. At most one place is home.
	Home bool `json:"home"`
	// Price is what a kWh costs here, when charging here has its own price.
	Price *float64 `json:"price"`
}

// End is where a drive started or finished. Name is empty when the spot
// matches no named place and no navigation destination.
type End struct {
	Name string `json:"name"`
	// Address is the street address nearest the spot, when a geocoder is
	// configured and knows one.
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	// Home reports that the spot is the saved place marked as home.
	Home bool `json:"home"`
}

// Drive is one continuous trip, from pulling away to the next stop.
type Drive struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Meters float64   `json:"meters"`
	From   End       `json:"from"`
	To     End       `json:"to"`
	// SelfDrivenMeters is how much of the drive the car drove itself.
	SelfDrivenMeters float64 `json:"selfDrivenMeters"`
	// Track holds the drive's points as [unix seconds, lat, lon, flags].
	// Flags describe the stretch ending at the point: 1 estimated, 2 driven
	// by the car.
	Track [][4]float64 `json:"track"`
	// The rest is known only for drives made while the car was reporting
	// these readings. Speed is in mph, energy in kWh, temperature in °C.
	MaxSpeed     *float64 `json:"maxSpeed,omitempty"`
	BatteryStart *float64 `json:"batteryStart,omitempty"`
	BatteryEnd   *float64 `json:"batteryEnd,omitempty"`
	EnergyUsed   *float64 `json:"energyUsed,omitempty"`
	OutsideTemp  *float64 `json:"outsideTemp,omitempty"`
	// Label is the owner's own tag for the drive, such as "Work".
	Label string `json:"label"`
	// Driver is who drove: the owner's correction, else the default driver,
	// and empty when no drivers are named.
	Driver string `json:"driver"`
	// Estimated reports that some of the track is.
	Estimated bool `json:"-"`
	// Heading is the navigation destination that was set when the drive
	// ended, which names its end when no saved place does.
	Heading *Destination `json:"-"`
}

const (
	// The car reports a position only when it moves, so a silence this long
	// means it stopped, even when no gear change was recorded.
	stopGap = 5 * time.Minute
	// A car that stays within this distance of a spot has not moved on: a
	// drive-through lane or a pick-up bay is this long.
	dwellMeters = 75
	// Staying this long at the spot the navigation is set to is an arrival,
	// with or without a shift into park.
	arrivalWait = time.Minute
	// The position of a navigation destination follows its name by up to this
	// long.
	destinationLag = 5 * time.Second
	// Shorter movements are GPS drift or a shuffle in the driveway.
	minDriveMeters = 150
	// A movement shorter than this that ends where it began is the car
	// being repositioned.
	repositionMeters = mile / 2
	// A drive that ends this close to a named place ended at that place.
	placeRadiusMeters = 150
	mile              = 1609.344
	// Self-driving is usually switched off to park, and the counter cannot
	// show it: the end of a self-driven drive is taken to be manual for this
	// distance.
	manualFinishMeters = mile / 2
)

// meters is the great-circle distance between two positions.
func meters(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// stopWait is how long the car must stay at a spot before that counts as a
// stop although it was never put in park. Right at the navigation's
// destination a short wait is enough; a red light down the street from it is
// not there yet. Anywhere else it takes as long as the silence that
// already ends a drive, so a red light or a queue of traffic is not a stop.
func stopWait(lat, lon float64, dest *position) time.Duration {
	if dest != nil && meters(lat, lon, dest.Lat, dest.Lon) <= dwellMeters {
		return arrivalWait
	}
	return stopGap
}

// stops finds where the car stayed at one spot for long enough to have
// stopped there, as index ranges of pts: the first and the last position at
// the spot.
func stops(pts []Point, dests []Destination) [][2]int {
	var out [][2]int
	var dest *position
	d := 0
	for i := 0; i < len(pts); i++ {
		for ; d < len(dests) && !dests[d].T.After(pts[i].T); d++ {
			dest = nil
			if dests[d].Name != "" {
				dest = dests[d].At
			}
		}
		j := i
		for j+1 < len(pts) && meters(pts[i].Lat, pts[i].Lon, pts[j+1].Lat, pts[j+1].Lon) <= dwellMeters {
			j++
		}
		if pts[j].T.Sub(pts[i].T) >= stopWait(pts[i].Lat, pts[i].Lon, dest) {
			out = append(out, [2]int{i, j})
			i = j
		}
	}
	return out
}

// legs cuts one stretch out of park at the stops made along it. A stop only
// counts when the car came from somewhere else and clearly drove on after
// it: waiting at the start, or creeping through a car park before parking,
// belongs to the one drive.
func legs(pts []Point, dests []Destination) [][]Point {
	gone := func(part []Point, from Point) bool {
		return slices.ContainsFunc(part, func(p Point) bool { return meters(p.Lat, p.Lon, from.Lat, from.Lon) > leftMeters })
	}
	var out [][]Point
	from := 0
	for _, s := range stops(pts, dests) {
		at := pts[s[0]]
		if !gone(pts[s[1]:], at) {
			continue
		}
		if gone(pts[from:s[0]], at) {
			out = append(out, pts[from:s[0]+1])
			from = s[1]
		} else if len(out) > 0 {
			// Still at the stop before: the queue moved up. The next
			// drive begins when the car leaves for good.
			from = s[1]
		}
	}
	return append(out, pts[from:])
}

// segment splits recorded positions into drives. All inputs must be sorted by
// time. gears and dests may start before the first point so the state at the
// start of the range is known.
func segment(points []Point, gears []GearChange, dests []Destination, counters []Counter, places []Place) []Drive {
	var drives []Drive
	var cur []Point
	flush := func() {
		for _, leg := range legs(cur, dests) {
			if d, ok := newDrive(leg, dests, counters, places); ok {
				drives = append(drives, d)
			}
		}
		cur = nil
	}
	g, parked := 0, false
	for _, p := range points {
		// Going into park ends a drive and coming out of it starts one. A
		// stop made without park is found afterwards, from the positions.
		// Positions reported while parked are kept as a candidate of their
		// own: GPS drift is too short to count as a drive, and real movement
		// means the shift out of park was never recorded, which must not
		// cost the whole drive.
		boundary := false
		for ; g < len(gears) && !gears[g].T.After(p.T); g++ {
			boundary = boundary || gears[g].Parked != parked
			parked = gears[g].Parked
		}
		if len(cur) > 0 && (boundary || p.T.Sub(cur[len(cur)-1].T) > stopGap) {
			flush()
		}
		cur = append(cur, p)
	}
	flush()
	return drives
}

func newDrive(pts []Point, dests []Destination, counters []Counter, places []Place) (Drive, bool) {
	if len(pts) < 2 {
		return Drive{}, false
	}
	first, last := pts[0], pts[len(pts)-1]
	d := Drive{Start: first.T, End: last.T, Track: make([][4]float64, len(pts))}
	// along[i] is the distance driven from the start to point i.
	along := make([]float64, len(pts))
	for i, p := range pts {
		if i > 0 {
			along[i] = along[i-1] + meters(pts[i-1].Lat, pts[i-1].Lon, p.Lat, p.Lon)
		}
		flags := 0.0
		if p.Estimated {
			flags, d.Estimated = flagEstimated, true
		}
		d.Track[i] = [4]float64{float64(p.T.Unix()), p.Lat, p.Lon, flags}
	}
	d.Meters = along[len(pts)-1]
	ranges := selfDriven(pts, along, counters)
	for i := 1; i < len(pts); i++ {
		// A stretch counts when its midpoint falls in a self-driven range.
		// Ranges can overlap, because the counter's miles and the distance
		// between reported positions do not agree exactly, so each stretch
		// is counted once however many ranges cover it.
		mid := (along[i-1] + along[i]) / 2
		if slices.ContainsFunc(ranges, func(r [2]float64) bool { return mid >= r[0] && mid < r[1] }) {
			d.Track[i][3] += flagSelfDriving
			d.SelfDrivenMeters += along[i] - along[i-1]
		}
	}
	if d.Meters < minDriveMeters {
		return Drive{}, false
	}
	// Turning the car around or moving it to the charger ends where it
	// began: that is not a drive anywhere.
	if d.Meters < repositionMeters && meters(first.Lat, first.Lon, last.Lat, last.Lon) <= placeRadiusMeters {
		return Drive{}, false
	}
	// The navigation destination names the arrival only if it was still
	// set when the car stopped; the car clears it on arrival, so take the
	// last one set before the end of the drive.
	for i := range dests {
		if dests[i].T.After(last.T) {
			break
		}
		if dests[i].Name != "" {
			d.Heading = &dests[i]
		} else if dests[i].T.Before(first.T) {
			d.Heading = nil
		}
	}
	d.From, d.To = End{Lat: first.Lat, Lon: first.Lon}, End{Lat: last.Lat, Lon: last.Lon}
	d.name(places)
	return d, true
}

// name gives the ends of a drive the names they have now.
func (d *Drive) name(places []Place) {
	d.From, d.To = endAt(places, d.From.Lat, d.From.Lon), endAt(places, d.To.Lat, d.To.Lon)
	if d.To.Name == "" && d.Heading != nil {
		d.To.Name = d.Heading.name(places)
	}
}

// placeAt returns the named place nearest a position, or nil when none is
// within reach.
func placeAt(places []Place, lat, lon float64) *Place {
	best, found := float64(placeRadiusMeters), (*Place)(nil)
	for i, p := range places {
		// 0.002 degrees of latitude is 222 m, so this rules most places out
		// without the trigonometry.
		if math.Abs(lat-p.Lat) > 0.002 {
			continue
		}
		if m := meters(lat, lon, p.Lat, p.Lon); m <= best {
			best, found = m, &places[i]
		}
	}
	return found
}

// endAt describes a position as the end of a drive: the saved place there,
// if any.
func endAt(places []Place, lat, lon float64) End {
	e := End{Lat: lat, Lon: lon}
	if p := placeAt(places, lat, lon); p != nil {
		e.Name, e.Home = p.Name, p.Home
	}
	return e
}

func placeName(places []Place, lat, lon float64) string {
	if p := placeAt(places, lat, lon); p != nil {
		return p.Name
	}
	return ""
}

// matches reports whether a drive's label or driver, or the name of where it
// starts or ends, contains q, ignoring case.
func (d Drive) matches(q string) bool {
	q = strings.ToLower(q)
	return strings.Contains(strings.ToLower(d.To.Name), q) || strings.Contains(strings.ToLower(d.From.Name), q) || strings.Contains(strings.ToLower(d.Label), q) || strings.Contains(strings.ToLower(d.Driver), q)
}

// selfDriven returns the ranges of a drive, as distances from its start, that
// the car drove itself. The counter only moves in whole miles, so each step
// of n miles marks the n miles of road that end where the step was reported.
// After the last step the car is taken to have kept driving itself unless it
// went a full mile with no further step, and to have been driven by hand for
// the last half mile before it stopped.
func selfDriven(pts []Point, along []float64, counters []Counter) [][2]float64 {
	first, last := pts[0].T, pts[len(pts)-1].T
	total := along[len(pts)-1]
	// at is the distance driven by time t, taken from the last point at or
	// before it.
	at := func(t time.Time) float64 {
		d := 0.0
		for i, p := range pts {
			if p.T.After(t) {
				break
			}
			d = along[i]
		}
		return d
	}
	var ranges [][2]float64
	prev, havePrev := 0.0, false
	lastStep := -1.0
	for _, c := range counters {
		if c.T.After(last) {
			break
		}
		// A lower value means the counter was reset; it restarts the count.
		if havePrev && c.Miles > prev && !c.T.Before(first) {
			end := at(c.T)
			start := max(end-(c.Miles-prev)*mile, 0)
			ranges = append(ranges, [2]float64{start, end})
			lastStep = end
		}
		prev, havePrev = c.Miles, true
	}
	if lastStep >= 0 && total-lastStep < mile {
		if end := total - manualFinishMeters; end > lastStep {
			ranges = append(ranges, [2]float64{lastStep, end})
		}
	}
	return ranges
}
