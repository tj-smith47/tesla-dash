package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type api struct {
	db *pgxpool.Pool
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

type position struct {
	Lat float64 `json:"latitude"`
	Lon float64 `json:"longitude"`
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
	rows, err := a.db.Query(ctx, `SELECT id, name, lat, lon FROM places ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	places := []Place{}
	for rows.Next() {
		var p Place
		if err := rows.Scan(&p.ID, &p.Name, &p.Lat, &p.Lon); err != nil {
			return nil, err
		}
		places = append(places, p)
	}
	return places, rows.Err()
}

// drives loads the readings between from and to and splits them into drives.
// The last gear and destination before from are included so the state at the
// start of the range is known.
//
// ponytail: a drive that crosses from or to is cut at the boundary, and every
// call segments from raw readings. Store drives in a table if a year of data
// makes search slow.
func (a *api) drives(ctx context.Context, from, to time.Time) ([]Drive, error) {
	places, err := a.places(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `
		SELECT ts, field, value FROM readings
		WHERE ts >= $1 AND ts < $2 AND field IN ('Location', 'Gear', 'DestinationName')
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'Gear' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		UNION ALL
		(SELECT ts, field, value FROM readings WHERE field = 'DestinationName' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		ORDER BY ts`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var (
		points []Point
		gears  []GearChange
		dests  []Destination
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
				points = append(points, Point{T: ts, Lat: p.Lat, Lon: p.Lon})
			}
		case "Gear":
			var g string
			json.Unmarshal(raw, &g)
			gears = append(gears, GearChange{T: ts, Parked: g == "ShiftStateP"})
		case "DestinationName":
			var name string
			json.Unmarshal(raw, &name)
			dests = append(dests, Destination{T: ts, Name: name})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return segment(points, gears, dests, places), nil
}

// handleDrives serves GET /api/drives?from=&to=&q=. from and to are RFC 3339
// instants; without them the whole history is searched, which is what a name
// search wants.
func (a *api) handleDrives(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := time.Unix(0, 0), time.Now().Add(time.Hour)
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				http.Error(w, name+" must be an RFC 3339 time, like 2026-12-29T00:00:00-08:00", http.StatusBadRequest)
				return
			}
			*dst = t
		}
	}
	drives, err := a.drives(r.Context(), from, to)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	out := []Drive{}
	for _, d := range drives {
		if name := strings.TrimSpace(q.Get("q")); name == "" || d.matches(name) {
			out = append(out, d)
		}
	}
	writeJSON(w, out)
}

// handleSpan serves GET /api/span: the first and last recorded position times
// and the last position, so the page can open on the most recent day that has
// data, looking at where the car is.
func (a *api) handleSpan(w http.ResponseWriter, r *http.Request) {
	var first, last *time.Time
	err := a.db.QueryRow(r.Context(), `SELECT min(ts), max(ts) FROM readings WHERE field = 'Location'`).Scan(&first, &last)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	out := map[string]any{"first": first, "last": last}
	var raw []byte
	if a.db.QueryRow(r.Context(), `SELECT value FROM readings WHERE field = 'Location' ORDER BY ts DESC LIMIT 1`).Scan(&raw) == nil {
		if p, ok := parsePosition(raw); ok {
			out["lat"], out["lon"] = p.Lat, p.Lon
		}
	}
	writeJSON(w, out)
}

func (a *api) handlePlaces(w http.ResponseWriter, r *http.Request) {
	places, err := a.places(r.Context())
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, places)
}

// handleNamePlace serves POST /api/places. Naming a spot within reach of an
// existing place renames that place, so one spot never carries two names.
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
		_, err = a.db.Exec(r.Context(), `UPDATE places SET name = $1 WHERE id = $2`, in.Name, in.ID)
	} else {
		err = a.db.QueryRow(r.Context(), `INSERT INTO places (name, lat, lon) VALUES ($1, $2, $3) RETURNING id`, in.Name, in.Lat, in.Lon).Scan(&in.ID)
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
