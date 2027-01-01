package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// PlanStop is one stop of the planned trip. The car takes one destination
// at a time, so the site keeps the list and sends the next stop each time
// the car parks at the current one.
type PlanStop struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	// SentAt is when the stop was put on the car's screen, ArrivedAt when
	// the car parked there.
	SentAt    *time.Time `json:"sentAt"`
	ArrivedAt *time.Time `json:"arrivedAt"`
	// Charge marks a charging stop the site added because the drive is
	// longer than the car's range. These are worked out again whenever the
	// plan changes, so the owner neither adds nor removes them.
	Charge bool `json:"charge"`
}

// A car parked this close to a planned stop has arrived at it. Wider than a
// saved place's reach, because a stop is often a large car park.
const arrivedMeters = 300

func (a *api) plan(ctx context.Context) ([]PlanStop, error) {
	rows, err := a.db.Query(ctx, `SELECT id, name, address, lat, lon, sent_at, arrived_at, charge FROM plan_stops ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlanStop{}
	for rows.Next() {
		var s PlanStop
		if err := rows.Scan(&s.ID, &s.Name, &s.Address, &s.Lat, &s.Lon, &s.SentAt, &s.ArrivedAt, &s.Charge); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// handlePlan serves GET /api/plan.
func (a *api) handlePlan(w http.ResponseWriter, r *http.Request) {
	stops, err := a.plan(r.Context())
	if err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	writeJSON(w, stops)
}

// handleSavePlan serves PUT /api/plan: the stops in their new order. A stop
// with an id keeps its progress, one without is new, and any stop left out
// is removed.
func (a *api) handleSavePlan(w http.ResponseWriter, r *http.Request) {
	var in []PlanStop
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || len(in) > 50 {
		http.Error(w, "body must be a JSON list of at most 50 stops", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	keep := []int64{}
	for i, s := range in {
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" || len(s.Name) > 120 || !(SendRequest{Lat: s.Lat, Lon: s.Lon, Address: s.Address}).valid() {
			http.Error(w, "every stop needs a name and valid coordinates", http.StatusBadRequest)
			return
		}
		if s.ID != 0 {
			_, err = tx.Exec(ctx, `UPDATE plan_stops SET position = $1 WHERE id = $2`, i, s.ID)
		} else {
			err = tx.QueryRow(ctx, `INSERT INTO plan_stops (position, name, address, lat, lon) VALUES ($1, $2, $3, $4, $5) RETURNING id`, i, s.Name, s.Address, s.Lat, s.Lon).Scan(&s.ID)
		}
		if err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
		keep = append(keep, s.ID)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM plan_stops WHERE NOT (id = ANY($1))`, keep); err != nil || tx.Commit(ctx) != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	a.addCharging(ctx)
	a.handlePlan(w, r)
}

// next is the first stop the car has not arrived at.
func next(stops []PlanStop) *PlanStop {
	for i := range stops {
		if stops[i].ArrivedAt == nil {
			return &stops[i]
		}
	}
	return nil
}

func (a *api) sendStop(ctx context.Context, s *PlanStop) error {
	if err := a.sendToCar(ctx, SendRequest{Lat: s.Lat, Lon: s.Lon, Address: s.Address}); err != nil {
		return err
	}
	_, err := a.db.Exec(ctx, `UPDATE plan_stops SET sent_at = now() WHERE id = $1`, s.ID)
	return err
}

// handleSendNext serves POST /api/plan/send: put the next stop on the car's
// screen now. It starts a trip, and resends a stop if the automatic send
// did not get through.
func (a *api) handleSendNext(w http.ResponseWriter, r *http.Request) {
	stops, err := a.plan(r.Context())
	if err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	// Nothing sent yet means the trip is starting: its charging stops are
	// worked out from the battery as it is now.
	if !started(stops) {
		a.addCharging(r.Context())
		if stops, err = a.plan(r.Context()); err != nil {
			a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
			return
		}
	}
	s := next(stops)
	if s == nil {
		a.refuse(w, r, http.StatusConflict, say("plan.noneLeft"))
		return
	}
	if err := a.sendStop(r.Context(), s); err != nil {
		a.sendFailed(w, r, err)
		return
	}
	a.handlePlan(w, r)
}

// handleSendAll serves POST /api/plan/send-all: every stop the car has not
// reached goes to the car at once: the first replaces the car's route and
// each later one is added to its end. Only
// the first counts as sent: if the car kept just one, the rest still follow
// as it parks at each.
func (a *api) handleSendAll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a.addCharging(ctx)
	stops, err := a.plan(ctx)
	if err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	order := 0
	for i := range stops {
		if stops[i].ArrivedAt != nil {
			continue
		}
		order++
		// Tesla's order is 1 to replace the route and 3 to add a stop to
		// its end, so the first stop starts a new route and the rest follow.
		if err := a.sendToCar(ctx, SendRequest{Lat: stops[i].Lat, Lon: stops[i].Lon, Order: min(2*order-1, 3)}); err != nil {
			a.sendFailed(w, r, err)
			return
		}
		if order == 1 {
			if _, err := a.db.Exec(ctx, `UPDATE plan_stops SET sent_at = now() WHERE id = $1`, stops[i].ID); err != nil {
				a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
				return
			}
		}
	}
	if order == 0 {
		a.refuse(w, r, http.StatusConflict, say("plan.noneLeft"))
		return
	}
	a.handlePlan(w, r)
}

// reached is the stop a car that has stopped at this position has arrived
// at, or nil. A
// stop counts however the car was told to go there, by this site, on its own
// screen or not at all. Only a trip set to leave later waits: being at its
// first stop today does not begin it.
func reached(stops []PlanStop, at position, leaves *time.Time, now time.Time) *PlanStop {
	s := next(stops)
	if s == nil || meters(at.Lat, at.Lon, s.Lat, s.Lon) > arrivedMeters {
		return nil
	}
	if !started(stops) && leaves != nil && now.Before(*leaves) {
		return nil
	}
	return s
}

// started reports whether the site has put any of the stops on the car's
// screen.
func started(stops []PlanStop) bool {
	return slices.ContainsFunc(stops, func(s PlanStop) bool { return s.SentAt != nil })
}

// advancePlan runs when the car parks, or stops without park for long enough
// to count. The stop it is at is marked reached, and on a trip started from the site the next one goes to the car.
func (a *api) advancePlan(ctx context.Context, at position) {
	stops, err := a.plan(ctx)
	if err != nil {
		slog.Error("plan", "err", err)
		return
	}
	now := time.Now()
	current := reached(stops, at, a.depart(ctx), now)
	if current == nil {
		return
	}
	if _, err := a.db.Exec(ctx, `UPDATE plan_stops SET arrived_at = $1 WHERE id = $2`, now, current.ID); err != nil {
		slog.Error("plan", "err", err)
		return
	}
	current.ArrivedAt = &now
	following := next(stops)
	if following == nil || !started(stops) {
		return
	}
	message := say("plan.nextSent", "stop", following.Name)
	if err := a.sendStop(ctx, following); err != nil {
		slog.Error("plan: sending the next stop", "err", err)
		message = say("plan.nextFailed", "stop", following.Name)
	}
	a.notify(ctx, message)
}

// handleChargers serves GET /api/chargers?bbox=west,south,east,north: the
// Tesla chargers in view, from the self-hosted map data. It knows where
// they are, not whether a stall is free.
func (a *api) handleChargers(w http.ResponseWriter, r *http.Request) {
	var box [4]float64
	if n, _ := fmt.Sscanf(r.URL.Query().Get("bbox"), "%f,%f,%f,%f", &box[0], &box[1], &box[2], &box[3]); n != 4 {
		http.Error(w, "bbox must be west,south,east,north", http.StatusBadRequest)
		return
	}
	out, err := a.chargersIn(r.Context(), box)
	if err != nil {
		http.Error(w, "charger search is not available", http.StatusBadGateway)
		return
	}
	writeJSON(w, out)
}

// chargersIn lists the Tesla chargers in a [west, south, east, north] box
// from the map data kept at home.
func (a *api) chargersIn(ctx context.Context, box [4]float64) ([]Hit, error) {
	out := []Hit{}
	if a.geo == nil {
		return out, nil
	}
	features, err := a.geo.get(ctx, "/api", url.Values{
		"q": {"Tesla Supercharger"}, "osm_tag": {"amenity:charging_station"}, "limit": {"100"}, "lang": {"en"},
		"bbox": {fmt.Sprintf("%f,%f,%f,%f", box[0], box[1], box[2], box[3])},
		"lat":  {fmt.Sprint((box[1] + box[3]) / 2)}, "lon": {fmt.Sprint((box[0] + box[2]) / 2)},
	})
	if err != nil {
		return nil, err
	}
	// The map data often lists every stall of a site; one marker per site
	// is enough, so results sharing a cell of about 300 m are merged.
	seen := map[[2]int]bool{}
	for _, f := range features {
		if !strings.Contains(strings.ToLower(f.Properties.Name), "tesla") {
			continue
		}
		lon, lat := f.Geometry.Coordinates[0], f.Geometry.Coordinates[1]
		cell := [2]int{int(math.Round(lat * 300)), int(math.Round(lon * 300))}
		if seen[cell] {
			continue
		}
		seen[cell] = true
		name, detail := f.label()
		out = append(out, Hit{Name: name, Detail: detail, Lat: lat, Lon: lon})
	}
	return out, nil
}

// handleSavedPlans serves GET /api/plans: the names of the saved trips.
func (a *api) handleSavedPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT name FROM saved_plans ORDER BY name`)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			names = append(names, name)
		}
	}
	writeJSON(w, names)
}

// handleKeepPlan serves POST /api/plans: {"name": "Coast weekend"} keeps
// the current stops under that name, replacing a saved trip of the same name.
func (a *api) handleKeepPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || strings.TrimSpace(in.Name) == "" || len(in.Name) > 60 {
		http.Error(w, "a saved trip needs a name of 1 to 60 characters", http.StatusBadRequest)
		return
	}
	stops, err := a.plan(r.Context())
	if err != nil || len(stops) == 0 {
		http.Error(w, "There are no stops to save", http.StatusConflict)
		return
	}
	// Charging stops depend on the battery the day the trip is driven, so
	// they are worked out again when the trip is loaded.
	stops = slices.DeleteFunc(stops, func(s PlanStop) bool { return s.Charge })
	for i := range stops {
		stops[i].ID, stops[i].SentAt, stops[i].ArrivedAt = 0, nil, nil
	}
	raw, _ := json.Marshal(stops)
	if _, err := a.db.Exec(r.Context(), `INSERT INTO saved_plans (name, stops) VALUES ($1, $2) ON CONFLICT (name) DO UPDATE SET stops = EXCLUDED.stops`, strings.TrimSpace(in.Name), raw); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	a.handleSavedPlans(w, r)
}

// handleLoadPlan serves POST /api/plans/{name}/load: the saved trip's stops
// replace the current plan, with no progress.
func (a *api) handleLoadPlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var raw []byte
	if a.db.QueryRow(ctx, `SELECT stops FROM saved_plans WHERE name = $1`, r.PathValue("name")).Scan(&raw) != nil {
		http.Error(w, "No saved trip of that name", http.StatusNotFound)
		return
	}
	var stops []PlanStop
	if json.Unmarshal(raw, &stops) != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM plan_stops`); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	for i, s := range stops {
		if _, err := tx.Exec(ctx, `INSERT INTO plan_stops (position, name, address, lat, lon) VALUES ($1, $2, $3, $4, $5)`, i, s.Name, s.Address, s.Lat, s.Lon); err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
	}
	if tx.Commit(ctx) != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	a.addCharging(ctx)
	a.handlePlan(w, r)
}

// handleDropPlan serves DELETE /api/plans/{name}.
func (a *api) handleDropPlan(w http.ResponseWriter, r *http.Request) {
	if _, err := a.db.Exec(r.Context(), `DELETE FROM saved_plans WHERE name = $1`, r.PathValue("name")); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	a.handleSavedPlans(w, r)
}
