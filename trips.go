package main

import (
	"math"
	"strings"
	"time"
)

// Point is one recorded position of the car.
type Point struct {
	T   time.Time
	Lat float64
	Lon float64
}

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
}

// Place is a spot the user has named.
type Place struct {
	ID   int64   `json:"id"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// End is where a drive started or finished. Name is empty when the spot
// matches no named place and no navigation destination.
type End struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// Drive is one continuous trip, from pulling away to parking.
type Drive struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Meters float64   `json:"meters"`
	From   End       `json:"from"`
	To     End       `json:"to"`
	// Track holds the drive's points as [unix seconds, lat, lon].
	Track [][3]float64 `json:"track"`
}

const (
	// The car reports a position only when it moves, so a silence this long
	// means it stopped, even when no gear change was recorded.
	stopGap = 5 * time.Minute
	// Shorter movements are GPS drift or a shuffle in the driveway.
	minDriveMeters = 150
	// A drive that ends this close to a named place ended at that place.
	placeRadiusMeters = 150
)

// meters is the great-circle distance between two positions.
func meters(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// segment splits recorded positions into drives. All inputs must be sorted by
// time. gears and dests may start before the first point so the state at the
// start of the range is known.
func segment(points []Point, gears []GearChange, dests []Destination, places []Place) []Drive {
	var drives []Drive
	var cur []Point
	flush := func() {
		if d, ok := newDrive(cur, dests, places); ok {
			drives = append(drives, d)
		}
		cur = nil
	}
	g, parked := 0, false
	for _, p := range points {
		// Going into park ends a drive and coming out of it starts one.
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

func newDrive(pts []Point, dests []Destination, places []Place) (Drive, bool) {
	if len(pts) < 2 {
		return Drive{}, false
	}
	first, last := pts[0], pts[len(pts)-1]
	d := Drive{Start: first.T, End: last.T, Track: make([][3]float64, len(pts))}
	for i, p := range pts {
		d.Track[i] = [3]float64{float64(p.T.Unix()), p.Lat, p.Lon}
		if i > 0 {
			d.Meters += meters(pts[i-1].Lat, pts[i-1].Lon, p.Lat, p.Lon)
		}
	}
	if d.Meters < minDriveMeters {
		return Drive{}, false
	}
	d.From = End{Name: placeName(places, first.Lat, first.Lon), Lat: first.Lat, Lon: first.Lon}
	d.To = End{Name: placeName(places, last.Lat, last.Lon), Lat: last.Lat, Lon: last.Lon}
	if d.To.Name == "" {
		// The navigation destination names the arrival only if it was still
		// set when the car stopped; the car clears it on arrival, so take the
		// last one set before the end of the drive.
		for _, dest := range dests {
			if dest.T.After(last.T) {
				break
			}
			if dest.Name != "" {
				d.To.Name = dest.Name
			} else if dest.T.Before(first.T) {
				d.To.Name = ""
			}
		}
	}
	return d, true
}

func placeName(places []Place, lat, lon float64) string {
	best, name := float64(placeRadiusMeters), ""
	for _, p := range places {
		if m := meters(lat, lon, p.Lat, p.Lon); m <= best {
			best, name = m, p.Name
		}
	}
	return name
}

// matches reports whether a drive starts or ends somewhere whose name
// contains q, ignoring case.
func (d Drive) matches(q string) bool {
	q = strings.ToLower(q)
	return strings.Contains(strings.ToLower(d.To.Name), q) || strings.Contains(strings.ToLower(d.From.Name), q)
}
