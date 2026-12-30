package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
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
	message = named(message)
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

// handleExport serves GET /api/export?from=&to=&format=: the drives as a
// CSV file, or with format=gpx their tracks as a GPX file.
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
	if r.URL.Query().Get("format") == "gpx" {
		writeGPX(w, drives)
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

// writeGPX writes each drive as one GPX track.
func writeGPX(w http.ResponseWriter, drives []Drive) {
	w.Header().Set("Content-Type", "application/gpx+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="drives.gpx"`)
	fmt.Fprint(w, xml.Header, `<gpx version="1.1" creator="tesla-dash" xmlns="http://www.topografix.com/GPX/1/1">`+"\n")
	for _, d := range drives {
		var name strings.Builder
		xml.EscapeText(&name, []byte(d.From.Name+" to "+d.To.Name))
		fmt.Fprintf(w, "<trk><name>%s</name><trkseg>\n", name.String())
		for _, p := range d.Track {
			fmt.Fprintf(w, `<trkpt lat="%.6f" lon="%.6f"><time>%s</time></trkpt>`+"\n", p[1], p[2], time.Unix(int64(p[0]), 0).UTC().Format(time.RFC3339))
		}
		fmt.Fprint(w, "</trkseg></trk>\n")
	}
	fmt.Fprint(w, "</gpx>\n")
}

// settings are the owner's switches, each stored as "true" or "false".
var settingKeys = []string{"alertLowTire"}

func (a *api) setting(ctx context.Context, key string) bool {
	var on bool
	a.db.QueryRow(ctx, `SELECT value = 'true' FROM settings WHERE key = $1`, key).Scan(&on)
	return on
}

// handleSettings serves GET and PUT /api/settings: a JSON object of switches.
func (a *api) handleSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var in map[string]bool
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			http.Error(w, "body must be a JSON object of true and false", http.StatusBadRequest)
			return
		}
		for _, key := range settingKeys {
			if v, ok := in[key]; ok {
				if _, err := a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, fmt.Sprint(v)); err != nil {
					http.Error(w, "database error", http.StatusInternalServerError)
					return
				}
			}
		}
	}
	out := map[string]bool{}
	for _, key := range settingKeys {
		out[key] = a.setting(ctx, key)
	}
	writeJSON(w, out)
}

// vehicleName is what the owner called the car, once the car has said. It
// stands in for "the car" wherever the site speaks to the owner.
var vehicleName atomic.Pointer[string]

// nameAsked is when Tesla was last asked for the name, in Unix seconds.
var nameAsked atomic.Int64

var theCar = regexp.MustCompile(`\b[Tt]he car\b`)

// named puts the car's name where a message says "the car".
func named(message string) string {
	name := vehicleName.Load()
	if name == nil || *name == "" {
		return message
	}
	return theCar.ReplaceAllLiteralString(message, *name)
}

// setVehicleName takes the name from a VehicleName reading.
func setVehicleName(payload []byte) {
	var name string
	if json.Unmarshal(payload, &name) == nil {
		name = strings.TrimSpace(name)
		vehicleName.Store(&name)
	}
}

// askSender fetches one JSON string from the sender, which holds the login
// to Tesla's API.
func (a *api) askSender(ctx context.Context, path string) (string, bool) {
	if a.sender == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.sender+path, nil)
	if err != nil {
		return "", false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("ask sender", "path", path, "err", err)
		return "", false
	}
	defer res.Body.Close()
	var text string
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 512)).Decode(&text) != nil {
		return "", false
	}
	text = strings.TrimSpace(text)
	return text, text != ""
}

// askName reads the car's name from Tesla's account record and keeps it as
// a reading. The car's own stream sends the name only when it changes, so
// without this a name set long ago would never arrive.
func (a *api) askName(ctx context.Context) {
	name, ok := a.askSender(ctx, "/name")
	if !ok {
		return
	}
	if old := vehicleName.Load(); old == nil || *old != name {
		a.db.Exec(ctx, `INSERT INTO readings (field, value) VALUES ('VehicleName', to_jsonb($1::text))`, name)
	}
	vehicleName.Store(&name)
}

// vehicleModel is the car's model and trim, such as "Model 3 Performance",
// and vehicleColor the color it is drawn in, as #rrggbb. Each is CAR_MODEL
// or CAR_COLOR when set, else what the car reports about itself.
var vehicleModel, vehicleColor atomic.Pointer[string]

// modelAsked is when the car was last asked for its model, in Unix seconds.
var modelAsked atomic.Int64

// askModel reads the model from the car, which answers only while awake,
// and keeps it as a reading so one answer is enough.
func (a *api) askModel(ctx context.Context) {
	answer, ok := a.askSender(ctx, "/model")
	if !ok {
		return
	}
	a.db.Exec(ctx, `INSERT INTO readings (field, value) VALUES ('CarModel', to_jsonb($1::text))`, answer)
	setModel(answer)
}

// setModel takes the sender's "model|color" answer. A value set in the
// environment is kept.
func setModel(answer string) {
	model, color, _ := strings.Cut(answer, "|")
	if model != "" && os.Getenv("CAR_MODEL") == "" {
		vehicleModel.Store(&model)
	}
	if color != "" && os.Getenv("CAR_COLOR") == "" {
		vehicleColor.Store(&color)
	}
}

// canNow is what the sender last said the login allows, and canAsked when
// it was last asked, in Unix seconds.
var (
	canNow   atomic.Pointer[Can]
	canAsked atomic.Int64
)

// can reports which controls the login allows. The answer changes only when
// the owner signs in again, so the sender is asked every few minutes, off
// the request; until it has answered nothing is allowed.
func (a *api) can(ctx context.Context) Can {
	if last := canAsked.Load(); a.sender != "" && time.Now().Unix()-last > 300 && canAsked.CompareAndSwap(last, time.Now().Unix()) {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.sender+"/can", nil)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				// Asked again soon: the sender may still be starting.
				canAsked.Store(time.Now().Unix() - 280)
				return
			}
			defer res.Body.Close()
			var c Can
			if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 512)).Decode(&c) == nil {
				canNow.Store(&c)
			}
		}()
	}
	if c := canNow.Load(); c != nil {
		return *c
	}
	return Can{}
}
