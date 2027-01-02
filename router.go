package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Leg is the road between two points as the router sees it.
type Leg struct {
	Meters  float64 `json:"meters"`
	Seconds float64 `json:"seconds"`
	// Line is the road as [lat, lon] points, for drawing the leg on the map.
	Line [][2]float64 `json:"line,omitempty"`
	// Arrive is the battery the car is estimated to have on arriving, in
	// percent; it goes below zero when the leg is out of reach. Charger is
	// a charger on the way, suggested when the car would arrive low.
	Arrive  *float64 `json:"arrive,omitempty"`
	Charger *Hit     `json:"charger,omitempty"`
	// ChargeTo and ChargeMinutes are set for a charging stop: the percent
	// to charge to and roughly how long that takes.
	ChargeTo      float64 `json:"chargeTo,omitempty"`
	ChargeMinutes float64 `json:"chargeMinutes,omitempty"`
	// Stranded is set for the last stop when the car would arrive with too
	// little charge to reach any Supercharger from there.
	Stranded bool `json:"stranded,omitempty"`
}

const (
	// lowArrival is the charge below which a leg gets a charger suggested.
	lowArrival = 10.0
	// A charger this far from the road counts as on the way.
	chargerDetour = 3000.0
	// Used until the car has recorded drives with their energy use.
	defaultWhPerMile = 270.0
	// A charging stop fills the car to its charge limit, or to this when
	// the limit is set lower for daily use.
	tripCharge = 80.0
	// ponytail: one average power for every Supercharger session; a charge
	// curve per battery level if the time estimate needs to be closer.
	chargerKW = 100.0
	// A road is about this much longer than the straight line between its
	// ends, which is all the stranded check has to go on.
	roadFactor = 1.3
	// The stranded check looks no farther than this; with more reach than
	// that a Supercharger is taken as given.
	strandedLook = 200000.0
)

// charger reports whether a stop is one the car charges at.
func (s PlanStop) charger() bool {
	return s.Charge || strings.Contains(strings.ToLower(s.Name+" "+s.Address), "supercharger")
}

// position is where the car last reported being.
func (a *api) position(ctx context.Context) (at [2]float64, ok bool) {
	var raw []byte
	if a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'Location' AND jsonb_typeof(value) = 'object' ORDER BY ts DESC LIMIT 1`).Scan(&raw) != nil {
		return at, false
	}
	p, ok := parsePosition(raw)
	return [2]float64{p.Lat, p.Lon}, ok
}

// around is the box reaching the given meters from a point, as chargersIn
// takes it.
func around(lat, lon, reach float64) [4]float64 {
	dLat := reach / 111000
	dLon := dLat / math.Max(0.2, math.Cos(lat*math.Pi/180))
	return [4]float64{lon - dLon, lat - dLat, lon + dLon, lat + dLat}
}

// along is the box around a road, as chargersIn takes it.
func along(line [][2]float64) [4]float64 {
	box := [4]float64{180, 90, -180, -90}
	for _, p := range line {
		box[0], box[1], box[2], box[3] = min(box[0], p[1]-0.05), min(box[1], p[0]-0.05), max(box[2], p[1]+0.05), max(box[3], p[0]+0.05)
	}
	return box
}

// addCharging puts a charging stop into the plan wherever the drive to the
// next stop is longer than the car's charge allows: the Supercharger
// farthest along the road that the car still reaches with lowArrival
// percent left. Stops it added earlier and the car has not been sent to are
// dropped first, so the result always fits the battery as it is now. A leg
// with no Supercharger in reach is left alone and shows as out of range.
func (a *api) addCharging(ctx context.Context) {
	if _, err := a.db.Exec(ctx, `DELETE FROM plan_stops WHERE charge AND sent_at IS NULL AND arrived_at IS NULL`); err != nil {
		slog.Error("plan charging", "err", err)
		return
	}
	stops, err := a.plan(ctx)
	from, here := a.position(ctx)
	perMeter, level, limit, known := a.usage(ctx)
	if err != nil || !here || !known {
		return
	}
	full := max(limit, tripCharge)
	out, added := []PlanStop{}, false
	for i, s := range stops {
		if s.ArrivedAt != nil {
			out, from = append(out, s), [2]float64{s.Lat, s.Lon}
			continue
		}
		// ponytail: at most eight charges between two stops, about 1,500
		// miles; raise it for a car with less range.
		for range 8 {
			leg, err := a.route(ctx, from, [2]float64{s.Lat, s.Lon})
			if err != nil {
				out = append(out, stops[i:]...)
				a.savePlan(ctx, out, added)
				return
			}
			if level-leg.Meters*perMeter >= lowArrival {
				level -= leg.Meters * perMeter
				break
			}
			chargers, err := a.chargersIn(ctx, along(leg.Line))
			c, ok := pickCharger(leg.Line, chargers, level, perMeter)
			// A charger the car is already at gets it no farther.
			if err != nil || !ok || meters(from[0], from[1], c.Lat, c.Lon) < 2000 {
				level -= leg.Meters * perMeter
				break
			}
			out, added = append(out, PlanStop{Name: c.Name, Address: c.Detail, Lat: c.Lat, Lon: c.Lon, Charge: true}), true
			from, level = [2]float64{c.Lat, c.Lon}, full
		}
		if s.charger() {
			level = max(level, full)
		}
		out, from = append(out, s), [2]float64{s.Lat, s.Lon}
	}
	a.savePlan(ctx, out, added)
}

// savePlan stores the order addCharging worked out, with its new stops.
func (a *api) savePlan(ctx context.Context, stops []PlanStop, added bool) {
	if !added {
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		slog.Error("plan charging", "err", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i, s := range stops {
		if s.ID != 0 {
			_, err = tx.Exec(ctx, `UPDATE plan_stops SET position = $1 WHERE id = $2`, i, s.ID)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO plan_stops (position, name, address, lat, lon, charge) VALUES ($1, $2, $3, $4, $5, true)`, i, s.Name, s.Address, s.Lat, s.Lon)
		}
		if err != nil {
			slog.Error("plan charging", "err", err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		slog.Error("plan charging", "err", err)
	}
}

// pickCharger chooses where to charge on a leg the car would finish low:
// the charger near the road that is farthest along it while still reached
// with lowArrival percent left. level is the charge at the start and
// perMeter the percent used per meter. ok is false when none is in reach.
func pickCharger(line [][2]float64, chargers []Hit, level, perMeter float64) (best Hit, ok bool) {
	along, farthest := 0.0, -1.0
	for i, p := range line {
		if i > 0 {
			along += meters(line[i-1][0], line[i-1][1], p[0], p[1])
		}
		if level-along*perMeter < lowArrival {
			break
		}
		for _, c := range chargers {
			if along > farthest && meters(p[0], p[1], c.Lat, c.Lon) <= chargerDetour {
				best, farthest, ok = c, along, true
			}
		}
	}
	return best, ok
}

// usage reports what the car uses per meter, in percent of its battery, and
// its charge now and its charge limit, from its own readings.
func (a *api) usage(ctx context.Context) (perMeter, level, limit float64, ok bool) {
	latest := func(field string) (v float64, found bool) {
		found = a.db.QueryRow(ctx, `SELECT (value #>> '{}')::float8 FROM readings WHERE field = $1 AND jsonb_typeof(value) = 'number' ORDER BY ts DESC LIMIT 1`, field).Scan(&v) == nil
		return
	}
	level, ok = latest("BatteryLevel")
	energy, ok2 := latest("EnergyRemaining")
	if !ok || !ok2 || level < 1 || energy <= 0 {
		return 0, 0, 0, false
	}
	if limit, ok = latest("ChargeLimitSoc"); !ok {
		limit = 80
	}
	whPerMile := defaultWhPerMile
	if drives, err := a.cut(ctx, time.Now().AddDate(0, 0, -30), time.Now()); err == nil {
		var wh, m float64
		for _, d := range drives {
			if d.EnergyUsed != nil && *d.EnergyUsed > 0 && d.Meters > 800 {
				wh, m = wh+*d.EnergyUsed*1000, m+d.Meters
			}
		}
		if m > 0 {
			whPerMile = wh / (m / mile)
		}
	}
	return whPerMile / mile / 1000 / (energy / level), level, limit, true
}

// kwhPerPercent is the energy one percent of the battery holds, from the
// car's own figures; 0.75 stands in until it has reported them.
func (a *api) kwhPerPercent(ctx context.Context) float64 {
	var v float64
	if a.db.QueryRow(ctx, `SELECT (SELECT (value #>> '{}')::float8 FROM readings WHERE field = 'EnergyRemaining' AND jsonb_typeof(value) = 'number' ORDER BY ts DESC LIMIT 1) / NULLIF((SELECT (value #>> '{}')::float8 FROM readings WHERE field = 'BatteryLevel' AND jsonb_typeof(value) = 'number' ORDER BY ts DESC LIMIT 1), 0)`).Scan(&v) != nil || v <= 0 {
		return 0.75
	}
	return v
}

// route asks the self-hosted router for the drive through the given
// [lat, lon] points. Without a router, or outside the region it covers,
// there is no answer.
func (a *api) route(ctx context.Context, points ...[2]float64) (Leg, error) {
	if a.router == "" {
		return Leg{}, fmt.Errorf("no router configured")
	}
	parts := make([]string, len(points))
	for i, p := range points {
		parts[i] = fmt.Sprintf("%.6f,%.6f", p[1], p[0])
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.router+"/route/v1/driving/"+strings.Join(parts, ";")+"?overview=full&geometries=geojson", nil)
	if err != nil {
		return Leg{}, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return Leg{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		Routes []struct {
			Distance float64 `json:"distance"`
			Duration float64 `json:"duration"`
			Geometry struct {
				Coordinates [][2]float64 `json:"coordinates"`
			} `json:"geometry"`
		} `json:"routes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || len(out.Routes) == 0 {
		return Leg{}, fmt.Errorf("the router found no road")
	}
	leg := Leg{Meters: out.Routes[0].Distance, Seconds: out.Routes[0].Duration}
	for _, c := range out.Routes[0].Geometry.Coordinates {
		leg.Line = append(leg.Line, [2]float64{c[1], c[0]})
	}
	return leg, nil
}

// handlePlanLegs serves GET /api/plan/legs: the drive to each stop the car
// has not reached, the first from where the car is now. A leg the router
// cannot answer is null.
func (a *api) handlePlanLegs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stops, err := a.plan(ctx)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	legs := map[int64]*Leg{}
	var from *[2]float64
	if at, ok := a.position(ctx); ok {
		from = &at
	}
	perMeter, level, limit, known := a.usage(ctx)
	full := max(limit, tripCharge)
	var last *Leg
	var end PlanStop
	for _, s := range stops {
		to := [2]float64{s.Lat, s.Lon}
		if s.ArrivedAt == nil && from != nil {
			if leg, err := a.route(ctx, *from, to); err == nil {
				legs[s.ID] = &leg
				if known {
					a.estimate(ctx, &leg, &level, perMeter)
					last, end = &leg, s
					if s.charger() && level < full {
						// kWh per percent is what one percent of travel
						// costs over what a meter costs.
						leg.ChargeTo = full
						leg.ChargeMinutes = (full - max(level, 0)) * a.kwhPerPercent(ctx) / chargerKW * 60
						level = full
					}
				}
			} else {
				known = false
			}
		}
		from = &to
	}
	// Arriving at the last stop with charge to spare is no use if none of it
	// reaches a charger.
	if known && last != nil && !end.charger() && *last.Arrive >= lowArrival {
		if reach := (*last.Arrive - 5) / perMeter / roadFactor; reach < strandedLook {
			chargers, err := a.chargersIn(ctx, around(end.Lat, end.Lon, reach))
			last.Stranded = err == nil && a.geo != nil && !slices.ContainsFunc(chargers, func(c Hit) bool { return meters(end.Lat, end.Lon, c.Lat, c.Lon) <= reach })
		}
	}
	writeJSON(w, legs)
}

// estimate fills in the charge a leg ends with, takes it off level, and
// suggests a charger when that would be low.
func (a *api) estimate(ctx context.Context, leg *Leg, level *float64, perMeter float64) {
	start := *level
	*level -= leg.Meters * perMeter
	arrive := *level
	leg.Arrive = &arrive
	if arrive >= lowArrival || len(leg.Line) == 0 {
		return
	}
	if chargers, err := a.chargersIn(ctx, along(leg.Line)); err == nil {
		if c, ok := pickCharger(leg.Line, chargers, start, perMeter); ok {
			leg.Charger = &c
		}
	}
}

// A jump this far between two positions, after this long a silence, means
// the car drove while nothing was recorded.
const (
	gapMeters  = 1000
	gapSilence = time.Minute
)

// spread times a road's points between start and end by how far along the
// road each one is, as estimated positions. Every point of the road is
// kept, so the drawn line follows its bends.
func spread(line [][2]float64, start, end time.Time) []Point {
	if len(line) < 2 || !end.After(start) {
		return nil
	}
	along := make([]float64, len(line))
	for i := 1; i < len(line); i++ {
		along[i] = along[i-1] + meters(line[i-1][0], line[i-1][1], line[i][0], line[i][1])
	}
	total := along[len(line)-1]
	if total == 0 {
		return nil
	}
	out := make([]Point, len(line))
	for i, p := range line {
		at := start.Add(time.Duration(float64(end.Sub(start)) * along[i] / total))
		out[i] = Point{T: at, Lat: p[0], Lon: p[1], Estimated: true}
	}
	return out
}

// fillGap records an estimated route for a stretch the car drove unrecorded:
// the road the router picks from the last known position to the new one,
// timed to end now. It is a guess at the road, marked as estimated, and it
// can be wrong about the way taken.
func (a *api) fillGap(ctx context.Context, from, to position, lastSeen, now time.Time) {
	leg, err := a.route(ctx, [2]float64{from.Lat, from.Lon}, [2]float64{to.Lat, to.Lon})
	if err != nil {
		slog.Info("gap not filled", "err", withoutAddress(err))
		return
	}
	start := now.Add(-time.Duration(leg.Seconds * float64(time.Second)))
	if start.Before(lastSeen) {
		start = lastSeen.Add(time.Second)
	}
	points := spread(leg.Line, start, now.Add(-time.Second))
	for _, p := range points {
		if _, err := a.db.Exec(ctx, `INSERT INTO readings (ts, field, value) VALUES ($1, 'Location', jsonb_build_object('latitude', $2::float8, 'longitude', $3::float8, 'estimated', true))`, p.T, p.Lat, p.Lon); err != nil {
			slog.Error("fill gap", "err", err)
			return
		}
	}
	slog.Info("filled a gap with an estimated route", "points", len(points), "meters", int(leg.Meters))
}
