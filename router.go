package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Leg is the road between two points as the router sees it.
type Leg struct {
	Meters  float64 `json:"meters"`
	Seconds float64 `json:"seconds"`
	// Line is the road as [lat, lon] points.
	Line [][2]float64 `json:"-"`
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
	defer res.Body.Close()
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
	var raw []byte
	if a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'Location' AND jsonb_typeof(value) = 'object' ORDER BY ts DESC LIMIT 1`).Scan(&raw) == nil {
		if p, ok := parsePosition(raw); ok {
			from = &[2]float64{p.Lat, p.Lon}
		}
	}
	for _, s := range stops {
		to := [2]float64{s.Lat, s.Lon}
		if s.ArrivedAt == nil && from != nil {
			if leg, err := a.route(ctx, *from, to); err == nil {
				legs[s.ID] = &leg
			}
		}
		from = &to
	}
	writeJSON(w, legs)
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
		slog.Info("gap not filled", "err", err)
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
