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

// driverNames are the people who drive, as the owner named them. The first is
// the default driver.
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
	return names, json.Unmarshal([]byte(text), &names)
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
// "Robin"]}, the default driver first.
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
		text, _ := json.Marshal(in.Drivers)
		if _, err := a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('drivers', $1) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, string(text)); err != nil {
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
			_, err = a.db.Exec(r.Context(), `INSERT INTO drive_drivers (start, driver) VALUES ($1, $2) ON CONFLICT (start) DO UPDATE SET driver = EXCLUDED.driver`, in.Start, in.Driver)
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
