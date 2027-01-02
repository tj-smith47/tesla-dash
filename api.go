package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type api struct {
	// asked is when each kind of request was last made to Tesla, and kept
	// the last answers worth reusing. Tesla bills every request, including
	// the ones a sleeping car does not answer.
	asked, kept sync.Map
	// vin is the car this is about, and db the database as that car sees
	// it. pool is the whole database, for what is not about one car.
	vin  string
	db   carDB
	pool *pgxpool.Pool
	// cars is every car the site follows, this one included.
	cars garage
	// name is what the owner called the car, once known: it stands in for
	// "the car" wherever the site speaks to the owner. model is the model
	// and trim, such as "Model 3 Performance", and color the paint the car
	// is drawn in, as #rrggbb.
	name, model, color atomic.Pointer[string]
	// nameAsked and modelAsked are when Tesla was last asked for each, in
	// Unix seconds.
	nameAsked, modelAsked atomic.Int64
	// invoicesAsked is when Tesla's charging record was last pulled.
	invoicesAsked atomic.Int64
	// geo is nil when no geocoder is configured: stops then show without
	// addresses and address search finds nothing.
	geo *geocoder
	// sender is the address of the service that holds the car's login; empty
	// when sending destinations is not set up.
	sender string
	// maps downloads map tiles for places that come up; nil in tests.
	maps *tiles
	// alertURL is the notification webhook; empty when alerts are not set up.
	alertURL string
	// router is the address of the self-hosted routing service; empty when
	// there is none.
	router string
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type position struct {
	Lat       float64 `json:"latitude"`
	Lon       float64 `json:"longitude"`
	Estimated bool    `json:"estimated"`
}

// parsePosition reads the car's position payload. ok is false for null and
// for the 0,0 the car sends before it has a GPS fix.
func parsePosition(raw []byte) (p position, ok bool) {
	if json.Unmarshal(raw, &p) != nil {
		return p, false
	}
	return p, p.Lat != 0 || p.Lon != 0
}

func (a *api) places(ctx context.Context) ([]Place, error) {
	rows, err := a.db.Query(ctx, `SELECT id, name, lat, lon, alert, home, price FROM places ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	places := []Place{}
	for rows.Next() {
		var p Place
		if err := rows.Scan(&p.ID, &p.Name, &p.Lat, &p.Lon, &p.Alert, &p.Home, &p.Price); err != nil {
			return nil, err
		}
		places = append(places, p)
	}
	return places, rows.Err()
}

// drives works out the drives between from and to from the readings, with
// their whole tracks. It holds every position of the range in memory: a
// range over longRange goes through summaries or monthly instead.
func (a *api) drives(ctx context.Context, from, to time.Time) ([]Drive, error) {
	drives, err := a.cut(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return drives, a.dress(ctx, drives)
}

// dress gives drives what can change after they are made: the names and
// addresses of their ends, their labels and their drivers.
func (a *api) dress(ctx context.Context, drives []Drive) error {
	if len(drives) == 0 {
		return nil
	}
	places, err := a.places(ctx)
	if err != nil {
		return err
	}
	for i := range drives {
		drives[i].name(places)
	}
	a.geo.address(ctx, drives)
	var before End
	if last, ok := a.arrival(ctx, drives[0].Start); ok {
		stop := []Drive{last}
		stop[0].name(places)
		a.geo.address(ctx, stop)
		before = stop[0].To
	}
	carry(before, drives)
	if err := a.label(ctx, drives); err != nil {
		return err
	}
	return a.driver(ctx, drives)
}

// sameStop reports whether a position is still at the stop a drive ended
// at. Moving across a car park is too short to be a drive, and the business
// nearest the new parking space is not where the car had stopped: a stop
// keeps the name it got when the car arrived.
func sameStop(to End, lat, lon float64) bool {
	return (to.Lat != 0 || to.Lon != 0) && meters(to.Lat, to.Lon, lat, lon) <= placeRadiusMeters
}

// carry describes the start of each drive as the end of the drive before
// it when the car had not left that stop. before is the end of the drive
// before the first one, if there was any.
func carry(before End, drives []Drive) {
	for i := range drives {
		to, from := before, &drives[i].From
		if i > 0 {
			to = drives[i-1].To
		}
		if !sameStop(to, from.Lat, from.Lon) {
			continue
		}
		// An address not looked up yet is no reason to drop a known one.
		if to.Address != "" {
			from.Address = to.Address
		}
		if from.Name == "" {
			from.Name = to.Name
		}
	}
}

// arrival is the end of the last drive that ended by at, as a drive that
// starts and ends there, without names. ok is false when there was none.
func (a *api) arrival(ctx context.Context, at time.Time) (last Drive, ok bool) {
	if a.summarize(ctx) != nil {
		return Drive{}, false
	}
	var stop time.Time
	ok = a.db.QueryRow(ctx, `SELECT drive, stop, heading FROM drive_summaries WHERE stop <= $1 ORDER BY stop DESC LIMIT 1`, at).Scan(&last, &stop, &last.Heading) == nil
	// Drives too new to be stored yet.
	if newer, err := a.cut(ctx, stop.Add(time.Microsecond), at); err == nil {
		for _, d := range newer {
			if !d.End.After(at) {
				last, ok = d, true
			}
		}
	}
	return Drive{From: last.To, To: last.To, Heading: last.Heading}, ok
}

// settled is the spot to name a parked car's position by: where it arrived
// at this stop, if p is still there, else p itself.
func (a *api) settled(ctx context.Context, p position, at time.Time) position {
	if last, ok := a.arrival(ctx, at); ok && sameStop(last.To, p.Lat, p.Lon) {
		return position{Lat: last.To.Lat, Lon: last.To.Lon}
	}
	return p
}

// cut loads the readings between from and to and splits them into drives
// with no names. The last gear and destination before from are included so
// the state at the start of the range is known.
//
// ponytail: a drive that crosses from or to is cut at the boundary.
func (a *api) cut(ctx context.Context, from, to time.Time) ([]Drive, error) {
	// Two positions of a destination matter from before the range: the last
	// one, which the next name may go with, and the one that went with the
	// last name. A position can also follow its name by some seconds, past
	// the end of the range.
	rows, err := a.db.Query(ctx, `
		SELECT ts, field, value FROM readings
		WHERE ts >= $1 AND ts < $2 AND field IN ('Location', 'Gear', 'DestinationName', 'DestinationLocation', 'SelfDrivingMilesSinceReset')
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'Gear' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'DestinationName' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'DestinationLocation' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'DestinationLocation' AND ts < $1
		 AND ts <= (SELECT ts FROM readings WHERE field = 'DestinationName' AND ts < $1 ORDER BY ts DESC LIMIT 1) + make_interval(secs => $3) ORDER BY ts DESC LIMIT 1)
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'DestinationLocation' AND ts >= $2 AND ts <= $2 + make_interval(secs => $3))
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'SelfDrivingMilesSinceReset' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		ORDER BY ts`, from, to, destinationLag.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var (
		points   []Point
		gears    []GearChange
		dests    []Destination
		counters []Counter
		// targets are the positions of the navigation destinations.
		targets []Point
	)
	for rows.Next() {
		var (
			ts    time.Time
			field string
			raw   []byte
		)
		if err := rows.Scan(&ts, &field, &raw); err != nil {
			return nil, err
		}
		switch field {
		case "Location":
			if p, ok := parsePosition(raw); ok {
				points = append(points, Point{T: ts, Lat: p.Lat, Lon: p.Lon, Estimated: p.Estimated})
			}
		case "Gear":
			var g string
			_ = json.Unmarshal(raw, &g)
			gears = append(gears, GearChange{T: ts, Parked: g == "ShiftStateP"})
		case "DestinationName":
			var name string
			_ = json.Unmarshal(raw, &name)
			dests = append(dests, Destination{T: ts, Name: name})
		case "DestinationLocation":
			if p, ok := parsePosition(raw); ok {
				targets = append(targets, Point{T: ts, Lat: p.Lat, Lon: p.Lon})
			}
		case "SelfDrivingMilesSinceReset":
			var miles float64
			if json.Unmarshal(raw, &miles) == nil {
				counters = append(counters, Counter{T: ts, Miles: miles})
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	placeDestinations(dests, targets)
	drives := segment(points, gears, dests, counters, nil)
	if len(drives) > 0 {
		readings, err := a.series(ctx, drives[0].Start, drives[len(drives)-1].End.Add(time.Second), "VehicleSpeed", "BatteryLevel", "EnergyRemaining", "OutsideTemp")
		if err != nil {
			return nil, err
		}
		for i := range drives {
			drives[i].detail(readings)
		}
	}
	return drives, nil
}

// timeRange reads from and to, RFC 3339 instants. Without them the range
// is the whole history.
func timeRange(w http.ResponseWriter, r *http.Request) (from, to time.Time, ok bool) {
	from, to = time.Unix(0, 0), time.Now().Add(time.Hour)
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if v := r.URL.Query().Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				http.Error(w, name+" must be an RFC 3339 time, like 2026-12-29T00:00:00-08:00", http.StatusBadRequest)
				return from, to, false
			}
			*dst = t
		}
	}
	return from, to, true
}

// placeDestinations tells each navigation destination where it is. The car
// sends a destination's name and position as two readings moments apart, so
// the position is the latest one up to a few seconds after the name.
func placeDestinations(dests []Destination, targets []Point) {
	for i := range dests {
		for j := len(targets) - 1; j >= 0; j-- {
			if targets[j].T.After(dests[i].T.Add(destinationLag)) {
				continue
			}
			dests[i].At = &position{Lat: targets[j].Lat, Lon: targets[j].Lon}
			break
		}
	}
}

// handleSeries serves GET /api/series?from=&to=: the speed and battery
// readings in that time as [unix seconds, value] pairs, for a drive's graphs.
func (a *api) handleSeries(w http.ResponseWriter, r *http.Request) {
	from, to, ok := timeRange(w, r)
	if !ok {
		return
	}
	if to.Sub(from) > 48*time.Hour {
		http.Error(w, "the range must be at most two days", http.StatusBadRequest)
		return
	}
	readings, err := a.series(r.Context(), from, to, "VehicleSpeed", "BatteryLevel")
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	out := map[string][][2]float64{}
	for field, samples := range readings {
		for _, s := range samples {
			if !s.T.Before(from) {
				out[field] = append(out[field], [2]float64{float64(s.T.Unix()), s.V})
			}
		}
	}
	writeJSON(w, out)
}

// handleDrives serves GET /api/drives?from=&to=. from and to are RFC 3339
// instants; without them the range is the whole history. brief=1 leaves out
// the tracks, and with it q keeps the drives whose label, driver or ends contain it
// and limit the newest so many of them. Over longRange the tracks are
// thinned.
func (a *api) handleDrives(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to, ok := timeRange(w, r)
	if !ok {
		return
	}
	if q.Get("brief") == "" {
		a.writeDrives(w, r, from, to, func(d *Drive) {})
		return
	}
	drives, err := a.summaries(r.Context(), from, to)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	if name := strings.TrimSpace(q.Get("q")); name != "" {
		drives = slices.DeleteFunc(drives, func(d Drive) bool { return !d.matches(name) })
	}
	if most, err := strconv.Atoi(q.Get("limit")); err == nil && most >= 0 {
		drives = drives[max(0, len(drives)-most):]
	}
	writeJSON(w, drives)
}

// Now is where the car is and what it is doing.
type Now struct {
	At *time.Time `json:"at"`
	// Since is when the car parked, or when the current drive began.
	Since   *time.Time `json:"since"`
	Driving bool       `json:"driving"`
	// Heading is the navigation destination while driving, when one is set:
	// the saved place it points at, else the name the car gives it. Dest is
	// its position, and Miles and Minutes are what the car says is left.
	Heading string   `json:"heading"`
	Dest    *End     `json:"dest,omitempty"`
	Miles   *float64 `json:"miles,omitempty"`
	Minutes *float64 `json:"minutes,omitempty"`
	// Arrive is the battery the car expects to have left on arrival, in
	// percent, Delay the minutes traffic adds, and Route the planned road
	// from the car to the destination as [lat, lon] points.
	Arrive *float64     `json:"arrive,omitempty"`
	Delay  *float64     `json:"delay,omitempty"`
	Route  [][2]float64 `json:"route,omitempty"`
	// Charge is set while the car is charging.
	Charge *Charging `json:"charge,omitempty"`
	// Car is the name the owner gave the car, empty until the car reports it.
	Car string `json:"car,omitempty"`
	// Model is the car's model and trim, and Color the #rrggbb it is drawn
	// in; each is empty until known.
	Model string `json:"model,omitempty"`
	Color string `json:"color,omitempty"`
	// Cars lists every car the site follows, in the order the page numbers
	// them when it asks for one.
	Cars []CarRef `json:"cars"`
	// Prefs are the site's settings: units, prices, theme.
	Prefs map[string]string `json:"prefs"`
	// Can is which controls the Tesla login allows.
	Can Can `json:"can"`
	// Theme and Accent are the site's default theme preset and accent
	// color, from THEME and THEME_ACCENT; a device may pick its own theme.
	Theme  string `json:"theme,omitempty"`
	Accent string `json:"accent,omitempty"`
	// Suggest is set when the car is parked at a spot it has saved as work
	// or a favorite and the owner has not named here: "Work" or "a favorite".
	Suggest string `json:"suggest,omitempty"`
	End
}

// Charging is a charge under way: the power going in, in kW, the battery
// and its limit in percent, and the hours the car expects it to take.
type Charging struct {
	Power     float64  `json:"power"`
	Battery   *float64 `json:"battery"`
	Limit     *float64 `json:"limit"`
	HoursLeft *float64 `json:"hoursLeft"`
}

// charging reports the charge under way, if the car's last word on the
// matter is that it is charging.
func (a *api) charging(ctx context.Context) *Charging {
	last, err := a.latest(ctx, false, "DetailedChargeState", "ACChargingPower", "DCChargingPower", "BatteryLevel", "ChargeLimitSoc", "TimeToFullCharge")
	if err != nil {
		return nil
	}
	var state string
	num := map[string]*float64{}
	for _, rd := range last {
		var v float64
		if rd.Field == "DetailedChargeState" {
			_ = json.Unmarshal(rd.Value, &state)
		} else if json.Unmarshal(rd.Value, &v) == nil {
			num[rd.Field] = &v
		}
	}
	if state != "DetailedChargeStateCharging" && state != "DetailedChargeStateStarting" {
		return nil
	}
	c := &Charging{Battery: num["BatteryLevel"], Limit: num["ChargeLimitSoc"], HoursLeft: num["TimeToFullCharge"]}
	for _, f := range []string{"ACChargingPower", "DCChargingPower"} {
		if num[f] != nil {
			c.Power += *num[f]
		}
	}
	return c
}

// handleNow serves GET /api/now. The car counts as driving when its last
// gear reading is not park and it has reported a position in the last five
// minutes; a car that lost its connection mid-drive would otherwise read as
// driving forever.
func (a *api) handleNow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var now Now
	for _, car := range a.cars {
		ref := CarRef{}
		if name := car.name.Load(); name != nil {
			ref.Name = *name
		}
		ref.Model = car.badge()
		now.Cars = append(now.Cars, ref)
	}
	if name := a.name.Load(); name != nil {
		now.Car = *name
	} else if last := a.nameAsked.Load(); time.Now().Unix()-last > 60 && a.nameAsked.CompareAndSwap(last, time.Now().Unix()) {
		// The sender may not have been up when the site started.
		go a.askName(context.WithoutCancel(ctx))
	}
	now.Theme, now.Accent = os.Getenv("THEME"), os.Getenv("THEME_ACCENT")
	now.Can = a.can(ctx)
	now.Prefs = a.prefsNow(ctx)
	if color := a.color.Load(); color != nil {
		now.Color = *color
	}
	if now.Model = a.badge(); now.Model != "" {
	} else if last := a.modelAsked.Load(); time.Now().Unix()-last > 900 && a.awake(ctx) && a.modelAsked.CompareAndSwap(last, time.Now().Unix()) {
		// A sleeping car does not answer and the request is still billed.
		go a.askModel(context.WithoutCancel(ctx))
	}
	var raw, gear, dest []byte
	var at time.Time
	if err := a.db.QueryRow(ctx, `SELECT ts, value FROM readings WHERE field = 'Location' AND jsonb_typeof(value) = 'object' ORDER BY ts DESC LIMIT 1`).Scan(&at, &raw); err != nil {
		writeJSON(w, now)
		return
	}
	p, _ := parsePosition(raw)
	now.At, now.Lat, now.Lon = &at, p.Lat, p.Lon
	_ = a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'Gear' ORDER BY ts DESC LIMIT 1`).Scan(&gear)
	_ = a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'DestinationName' ORDER BY ts DESC LIMIT 1`).Scan(&dest)
	var g string
	_ = json.Unmarshal(gear, &g)
	now.Driving = g != "" && g != "ShiftStateP" && time.Since(at) < stopGap
	places, _ := a.places(ctx)
	if now.Driving {
		_ = json.Unmarshal(dest, &now.Heading)
		var target []byte
		_ = a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'DestinationLocation' ORDER BY ts DESC LIMIT 1`).Scan(&target)
		if t, ok := parsePosition(target); ok && now.Heading != "" {
			dest := endAt(places, t.Lat, t.Lon)
			if dest.Name == "" {
				dest.Name = now.Heading
			}
			dest.Address = a.geo.at(ctx, t.Lat, t.Lon)
			now.Heading, now.Dest = dest.Name, &dest
			if left, err := a.series(ctx, at.Add(-10*time.Minute), time.Now(), "MilesToArrival", "MinutesToArrival", "ExpectedEnergyPercentAtTripArrival", "RouteTrafficMinutesDelay"); err == nil {
				now.Miles, now.Minutes = valueAt(left["MilesToArrival"], time.Now()), valueAt(left["MinutesToArrival"], time.Now())
				now.Arrive, now.Delay = valueAt(left["ExpectedEnergyPercentAtTripArrival"], time.Now()), valueAt(left["RouteTrafficMinutesDelay"], time.Now())
			}
			var line string
			if a.db.QueryRow(ctx, `SELECT value #>> '{}' FROM readings WHERE field = 'RouteLine' AND jsonb_typeof(value) = 'string' AND ts > $1 ORDER BY ts DESC LIMIT 1`, at.Add(-30*time.Minute)).Scan(&line) == nil {
				// The route on record may still be the one to the previous
				// destination; it counts only if it ends at this one.
				if route := routeLine(line); len(route) > 0 && meters(route[len(route)-1][0], route[len(route)-1][1], t.Lat, t.Lon) <= arrivedMeters {
					now.Route = ahead(route, p.Lat, p.Lon)
				}
			}
			if len(now.Route) == 0 {
				// Without the car's own planned route, the router's road to
				// the destination stands in for it.
				if leg, err := a.route(ctx, [2]float64{p.Lat, p.Lon}, [2]float64{t.Lat, t.Lon}); err == nil {
					now.Route = leg.Line
				}
			}
		}
	}
	// The car parked at its last shift into park, and the current drive
	// began at the first gear reading after that.
	var parked, left *time.Time
	_ = a.db.QueryRow(ctx, `SELECT ts FROM readings WHERE field = 'Gear' AND value = '"ShiftStateP"' ORDER BY ts DESC LIMIT 1`).Scan(&parked)
	if now.Driving && parked != nil {
		_ = a.db.QueryRow(ctx, `SELECT min(ts) FROM readings WHERE field = 'Gear' AND ts > $1`, *parked).Scan(&left)
		now.Since = left
		// A stop made without park began a new drive as well.
		if left != nil {
			if drives, err := a.cut(ctx, *left, time.Now()); err == nil && len(drives) > 0 && drives[len(drives)-1].Start.After(*left) {
				now.Since = &drives[len(drives)-1].Start
			}
		}
	} else {
		now.Since = parked
	}
	spot := p
	if !now.Driving {
		spot = a.settled(ctx, p, time.Now())
	}
	here := endAt(places, spot.Lat, spot.Lon)
	now.Name, now.Home = here.Name, here.Home
	if !now.Driving {
		now.Charge = a.charging(ctx)
		now.Address = a.geo.at(ctx, spot.Lat, spot.Lon)
		if now.Name == "" {
			// The car knows its own work and favorite spots, though not what
			// they are called.
			for _, known := range [][2]string{{"LocatedAtWork", "Work"}, {"LocatedAtFavorite", "a favorite"}} {
				var there bool
				if _ = a.db.QueryRow(ctx, `SELECT value = 'true' FROM readings WHERE field = $1 ORDER BY ts DESC LIMIT 1`, known[0]).Scan(&there); there {
					now.Name, now.Suggest = known[1], known[1]
					break
				}
			}
		}
	}
	writeJSON(w, now)
}

func (a *api) handlePlaces(w http.ResponseWriter, r *http.Request) {
	places, err := a.places(r.Context())
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, places)
}

// handleNamePlace serves POST /api/places, which sets a place's name and
// whether it alerts. Naming a spot within reach of an existing place changes
// that place, so one spot never carries two names.
func (a *api) handleNamePlace(w http.ResponseWriter, r *http.Request) {
	var in Place
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		http.Error(w, "body must be JSON: {\"name\": \"Home\", \"lat\": 47.6, \"lon\": -122.3}", http.StatusBadRequest)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 || in.Lat < -90 || in.Lat > 90 || in.Lon < -180 || in.Lon > 180 {
		http.Error(w, "name must be 1 to 80 characters, lat and lon must be valid coordinates", http.StatusBadRequest)
		return
	}
	places, err := a.places(r.Context())
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	for _, p := range places {
		if meters(in.Lat, in.Lon, p.Lat, p.Lon) <= placeRadiusMeters {
			in.ID = p.ID
		}
	}
	if in.ID != 0 {
		_, err = a.db.Exec(r.Context(), `UPDATE places SET name = $1, alert = $2, home = $3 WHERE id = $4`, in.Name, in.Alert, in.Home, in.ID)
	} else {
		err = a.db.QueryRow(r.Context(), `INSERT INTO places (name, lat, lon, alert, home) VALUES ($1, $2, $3, $4, $5) RETURNING id`, in.Name, in.Lat, in.Lon, in.Alert, in.Home).Scan(&in.ID)
	}
	if err == nil && in.Home {
		// Trips are counted from one home.
		_, err = a.db.Exec(r.Context(), `UPDATE places SET home = false WHERE id <> $1`, in.ID)
	}
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, in)
}

func (a *api) handleDeletePlace(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "place id must be a number", http.StatusBadRequest)
		return
	}
	if _, err := a.db.Exec(r.Context(), `DELETE FROM places WHERE id = $1`, id); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePlacePrice serves PUT /api/places/{id}/price: what a kWh costs at a
// place, as {"price": 0.12}, or {"price": null} to go back to the everyday
// price.
func (a *api) handlePlacePrice(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var in struct {
		Price *float64 `json:"price"`
	}
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in) != nil || (in.Price != nil && (*in.Price < 0 || *in.Price > 100)) {
		http.Error(w, "body must be JSON: {\"price\": 0.12}, with a price from 0 to 100", http.StatusBadRequest)
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE places SET price = $1 WHERE id = $2`, in.Price, id); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Setup is what the installation has connected, for the setup page.
type Setup struct {
	// LastReading is when the car last reported anything; nil if never.
	LastReading *time.Time `json:"lastReading"`
	// Home is whether a place is marked as home.
	Home       bool `json:"home"`
	Sender     bool `json:"sender"`
	Geocoder   bool `json:"geocoder"`
	Router     bool `json:"router"`
	Businesses bool `json:"businesses"`
	Alerts     bool `json:"alerts"`
	// PublicURL is whether the site knows its own address, which a link
	// in a message needs.
	PublicURL bool `json:"publicURL"`
}

// handleSetup serves GET /api/setup.
func (a *api) handleSetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := Setup{Sender: a.sender != "", Geocoder: a.geo != nil, Router: a.router != "", Alerts: a.alertURL != "", PublicURL: os.Getenv("PUBLIC_URL") != ""}
	_ = a.db.QueryRow(ctx, `SELECT ts FROM readings ORDER BY ts DESC LIMIT 1`).Scan(&out.LastReading)
	_ = a.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM places WHERE home)`).Scan(&out.Home)
	_ = a.db.QueryRow(ctx, `SELECT to_regclass('businesses') IS NOT NULL`).Scan(&out.Businesses)
	writeJSON(w, out)
}

// Visit is one stay at a place. Arrive is nil when the stay began before
// recording did, and Leave is nil while the car is still there.
type Visit struct {
	Arrive *time.Time `json:"arrive"`
	Leave  *time.Time `json:"leave"`
	From   *End       `json:"from"`
	To     *End       `json:"to"`
}

// visits lists every stay within reach of a position, newest first.
func visits(drives []Drive, lat, lon float64) []Visit {
	here := func(e End) bool { return meters(lat, lon, e.Lat, e.Lon) <= placeRadiusMeters }
	out := []Visit{}
	for i := range drives {
		d := &drives[i]
		if here(d.To) {
			v := Visit{Arrive: &d.End, From: &d.From}
			if i+1 < len(drives) && here(drives[i+1].From) {
				v.Leave, v.To = &drives[i+1].Start, &drives[i+1].To
			}
			out = append(out, v)
		} else if here(d.From) && (i == 0 || !here(drives[i-1].To)) {
			out = append(out, Visit{Leave: &d.Start, To: &d.To})
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func latLon(w http.ResponseWriter, r *http.Request) (lat, lon float64, ok bool) {
	lat, errA := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, errB := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if errA != nil || errB != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		http.Error(w, "lat and lon must be valid coordinates", http.StatusBadRequest)
		return 0, 0, false
	}
	return lat, lon, true
}

// handleVisits serves GET /api/visits?lat=&lon=.
func (a *api) handleVisits(w http.ResponseWriter, r *http.Request) {
	lat, lon, ok := latLon(w, r)
	if !ok {
		return
	}
	drives, err := a.summaries(r.Context(), time.Unix(0, 0), time.Now().Add(time.Hour))
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, visits(drives, lat, lon))
}

// handleSearch serves GET /api/search?q=&lat=&lon=: addresses and place
// names from the geocoder, nearest the given position first.
func (a *api) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if a.geo == nil || len(q) < 3 {
		writeJSON(w, []Hit{})
		return
	}
	var near *[2]float64
	if lat, err := strconv.ParseFloat(r.URL.Query().Get("lat"), 64); err == nil {
		if lon, err := strconv.ParseFloat(r.URL.Query().Get("lon"), 64); err == nil {
			near = &[2]float64{lat, lon}
		}
	}
	// view is the map in sight as west,south,east,north. Zoomed far out it
	// says nothing about where the owner means.
	var view []float64
	if box := strings.Split(r.URL.Query().Get("view"), ","); len(box) == 4 {
		west, err1 := strconv.ParseFloat(box[0], 64)
		south, err2 := strconv.ParseFloat(box[1], 64)
		east, err3 := strconv.ParseFloat(box[2], 64)
		north, err4 := strconv.ParseFloat(box[3], 64)
		if err1 == nil && err2 == nil && err3 == nil && err4 == nil && east > west && north > south && east-west <= 8 {
			view = []float64{west, south, east, north}
		}
	}
	hits, err := a.geo.search(r.Context(), q, near, view)
	if err != nil {
		http.Error(w, "address search is unavailable", http.StatusBadGateway)
		return
	}
	writeJSON(w, hits)
}

// handleReverse serves GET /api/reverse?lat=&lon=: the address at a pin, and
// the saved place there if there is one.
func (a *api) handleReverse(w http.ResponseWriter, r *http.Request) {
	lat, lon, ok := latLon(w, r)
	if !ok {
		return
	}
	places, _ := a.places(r.Context())
	out := struct {
		End
		ID    int64 `json:"id"`
		Alert bool  `json:"alert"`
	}{End: End{Address: a.geo.at(r.Context(), lat, lon), Lat: lat, Lon: lon}}
	// A place someone looks up is one they may drive to: have its map.
	if a.maps != nil {
		a.maps.cover(lat, lon)
	}
	if p := placeAt(places, lat, lon); p != nil {
		out.Name, out.Alert, out.Home, out.ID = p.Name, p.Alert, p.Home, p.ID
	}
	writeJSON(w, out)
}
