package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	maxDrivers    = 8
	maxDriverName = 40
)

// defaultDriverKey is the setting with a further car's own default driver. The
// first car's is the first of the names, which all cars share.
const defaultDriverKey = "defaultDriver"

// driverNames are the people who drive, as the owner named them, this car's
// default driver first. A car without a default of its own has the first car's.
func (a *api) driverNames(ctx context.Context) ([]string, error) {
	names := []string{}
	var text string
	err := a.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = 'drivers'`).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return names, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(text), &names); err != nil || a.cars[0] == a {
		return names, err
	}
	var own string
	err = a.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, a.key(defaultDriverKey)).Scan(&own)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return putFirst(names, own), err
}

// putFirst moves a name to the front of the list, if it is in it.
func putFirst(names []string, name string) []string {
	if i := slices.Index(names, name); i > 0 {
		return slices.Insert(slices.Delete(slices.Clone(names), i, i+1), 0, name)
	}
	return names
}

// saveDriverNames stores the names and this car's default, the first of them,
// without changing the first car's default from another car.
func (a *api) saveDriverNames(ctx context.Context, names []string) error {
	before, err := a.cars[0].driverNames(ctx)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const save = `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`
	if a.cars[0] != a && len(names) > 0 {
		if _, err := tx.Exec(ctx, save, a.key(defaultDriverKey), names[0]); err != nil {
			return err
		}
		if len(before) > 0 {
			names = putFirst(names, before[0])
		}
	}
	text, _ := json.Marshal(names)
	if _, err := tx.Exec(ctx, save, "drivers", string(text)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// cleanDrivers trims the names and reports whether the list can be stored.
func cleanDrivers(names []string) bool {
	if names == nil || len(names) > maxDrivers {
		return false
	}
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
		if n := utf8.RuneCountInString(names[i]); n == 0 || n > maxDriverName {
			return false
		}
		if slices.ContainsFunc(names[:i], func(other string) bool { return strings.EqualFold(other, names[i]) }) {
			return false
		}
	}
	return true
}

// handleDriverNames serves GET and PUT /api/driver-names: {"drivers": ["Alex",
// "Robin"]}, the car's default driver first.
func (a *api) handleDriverNames(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var in struct {
			Drivers []string `json:"drivers"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || !cleanDrivers(in.Drivers) {
			http.Error(w, "body must be JSON: {\"drivers\": [\"Alex\", \"Robin\"]}, with at most 8 different names of 1 to 40 characters", http.StatusBadRequest)
			return
		}
		if err := a.saveDriverNames(ctx, in.Drivers); err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
	}
	names, err := a.driverNames(ctx)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string][]string{"drivers": names})
}

// handleDriver serves POST /api/driver: {"start": "<drive start>", "driver":
// "Robin"}. An empty driver removes the correction. Like a label, it hangs on
// the drive's start time.
//
// ponytail: the default driver is applied when drives are read, so changing
// the default also changes past drives without a correction. Store the driver
// at the end of each drive once a presence source decides it.
func (a *api) handleDriver(w http.ResponseWriter, r *http.Request) {
	const usage = "body must be JSON: {\"start\": \"2026-12-29T08:00:00Z\", \"driver\": \"Robin\"}"
	var in struct {
		Start  time.Time `json:"start"`
		Driver string    `json:"driver"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.Start.IsZero() {
		http.Error(w, usage, http.StatusBadRequest)
		return
	}
	var err error
	if in.Driver = strings.TrimSpace(in.Driver); in.Driver == "" {
		_, err = a.db.Exec(r.Context(), `DELETE FROM drive_drivers WHERE start = $1`, in.Start)
	} else {
		var names []string
		if names, err = a.driverNames(r.Context()); err == nil {
			if !slices.Contains(names, in.Driver) {
				http.Error(w, "driver must be one of the names in GET /api/driver-names, or empty; "+usage, http.StatusBadRequest)
				return
			}
			_, err = a.db.Exec(r.Context(), `INSERT INTO drive_drivers (start, driver) VALUES ($1, $2) ON CONFLICT (vin, start) DO UPDATE SET driver = EXCLUDED.driver`, in.Start, in.Driver)
		}
	}
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// driver sets who drove each drive.
func (a *api) driver(ctx context.Context, drives []Drive) error {
	if len(drives) == 0 {
		return nil
	}
	names, err := a.driverNames(ctx)
	if err != nil {
		return err
	}
	rows, err := a.db.Query(ctx, `SELECT start, driver FROM drive_drivers WHERE start >= $1 AND start <= $2`, drives[0].Start, drives[len(drives)-1].Start)
	if err != nil {
		return err
	}
	defer rows.Close()
	corrected := map[int64]string{}
	for rows.Next() {
		var (
			start  time.Time
			driver string
		)
		if err := rows.Scan(&start, &driver); err != nil {
			return err
		}
		corrected[start.UnixMicro()] = driver
	}
	var usual string
	if len(names) > 0 {
		usual = names[0]
	}
	for i := range drives {
		drives[i].Driver = usual
		if d, ok := corrected[drives[i].Start.UnixMicro()]; ok {
			drives[i].Driver = d
		}
	}
	return rows.Err()
}
