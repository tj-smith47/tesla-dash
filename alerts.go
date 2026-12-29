package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// watcher turns the car's positions and gear changes into arrivals at and
// departures from the places that have alerts switched on.
type watcher struct {
	prev *position
	// announced is the place the last arrival alert was for, so that
	// shuffling the car in a driveway does not announce it twice.
	announced int64
}

// A departure needs the car to be clearly gone, not parked across the street.
const leftMeters = 2 * placeRadiusMeters

// moved takes a new position and returns the alerts for places the car has
// just left.
func (w *watcher) moved(p position, places []Place) []string {
	var out []string
	if w.prev != nil {
		for _, pl := range places {
			if pl.Alert && meters(w.prev.Lat, w.prev.Lon, pl.Lat, pl.Lon) <= leftMeters && meters(p.Lat, p.Lon, pl.Lat, pl.Lon) > leftMeters {
				out = append(out, "Left "+pl.Name)
				if w.announced == pl.ID {
					w.announced = 0
				}
			}
		}
	}
	w.prev = &p
	return out
}

// parked returns the alert for the place the car has just parked at, if any.
func (w *watcher) parked(places []Place) string {
	if w.prev == nil {
		return ""
	}
	for _, pl := range places {
		if pl.Alert && pl.ID != w.announced && meters(w.prev.Lat, w.prev.Lon, pl.Lat, pl.Lon) <= placeRadiusMeters {
			w.announced = pl.ID
			return "Arrived at " + pl.Name
		}
	}
	return ""
}

// notify posts an alert to the notification webhook.
func notify(ctx context.Context, url, message string) {
	body, _ := json.Marshal(map[string]string{"message": message})
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		slog.Error("alert", "err", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("alert", "err", err)
		return
	}
	res.Body.Close()
	slog.Info("alert sent", "status", res.StatusCode)
}

// handleLabel serves POST /api/labels: {"start": "<drive start>", "label":
// "Work"}. An empty label removes it.
//
// ponytail: a label hangs on the drive's start time, so a drive that is
// later split or merged by new readings loses it. Give drives stored ids if
// that ever happens in practice.
func (a *api) handleLabel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Start time.Time `json:"start"`
		Label string    `json:"label"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.Start.IsZero() {
		http.Error(w, "body must be JSON: {\"start\": \"2026-12-29T08:00:00Z\", \"label\": \"Work\"}", http.StatusBadRequest)
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	if len(in.Label) > 40 {
		http.Error(w, "label must be at most 40 characters", http.StatusBadRequest)
		return
	}
	var err error
	if in.Label == "" {
		_, err = a.db.Exec(r.Context(), `DELETE FROM labels WHERE start = $1`, in.Start)
	} else {
		_, err = a.db.Exec(r.Context(), `INSERT INTO labels (start, label) VALUES ($1, $2) ON CONFLICT (start) DO UPDATE SET label = EXCLUDED.label`, in.Start, in.Label)
	}
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// label sets each drive's label from the stored ones.
func (a *api) label(ctx context.Context, drives []Drive) error {
	if len(drives) == 0 {
		return nil
	}
	rows, err := a.db.Query(ctx, `SELECT start, label FROM labels WHERE start >= $1 AND start <= $2`, drives[0].Start, drives[len(drives)-1].Start)
	if err != nil {
		return err
	}
	defer rows.Close()
	labels := map[int64]string{}
	for rows.Next() {
		var (
			start time.Time
			label string
		)
		if err := rows.Scan(&start, &label); err != nil {
			return err
		}
		labels[start.UnixMicro()] = label
	}
	for i := range drives {
		drives[i].Label = labels[drives[i].Start.UnixMicro()]
	}
	return rows.Err()
}

// csvCell keeps a spreadsheet from running a name as a formula.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handleExport serves GET /api/export?from=&to=: the drives as a CSV file.
func (a *api) handleExport(w http.ResponseWriter, r *http.Request) {
	from, to, ok := timeRange(w, r)
	if !ok {
		return
	}
	drives, err := a.drives(r.Context(), from, to)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="drives.csv"`)
	out := csv.NewWriter(w)
	out.Write([]string{"start", "end", "from", "from_address", "to", "to_address", "miles", "minutes", "self_driven_miles", "energy_kwh", "partly_estimated", "label"})
	for _, d := range drives {
		energy, estimated := "", "no"
		if d.EnergyUsed != nil {
			energy = fmt.Sprintf("%.1f", *d.EnergyUsed)
		}
		for _, p := range d.Track {
			if int(p[3])&1 != 0 {
				estimated = "yes"
				break
			}
		}
		out.Write([]string{
			d.Start.Format(time.RFC3339), d.End.Format(time.RFC3339),
			csvCell(d.From.Name), csvCell(d.From.Address), csvCell(d.To.Name), csvCell(d.To.Address),
			fmt.Sprintf("%.1f", d.Meters/mile), fmt.Sprintf("%.0f", d.End.Sub(d.Start).Minutes()),
			fmt.Sprintf("%.1f", d.SelfDrivenMeters/mile), energy, estimated, csvCell(d.Label),
		})
	}
	out.Flush()
}
