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
	"strconv"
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
func (w *watcher) moved(p position, places []Place) []*words {
	var out []*words
	if w.prev != nil {
		for _, pl := range places {
			if pl.Alert && meters(w.prev.Lat, w.prev.Lon, pl.Lat, pl.Lon) <= leftMeters && meters(p.Lat, p.Lon, pl.Lat, pl.Lon) > leftMeters {
				out = append(out, say("alert.left", "place", pl.Name))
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
func (w *watcher) parked(places []Place) *words {
	if w.prev == nil {
		return nil
	}
	for _, pl := range places {
		if pl.Alert && pl.ID != w.announced && meters(w.prev.Lat, w.prev.Lon, pl.Lat, pl.Lon) <= placeRadiusMeters {
			w.announced = pl.ID
			return say("alert.arrived", "place", pl.Name)
		}
	}
	return nil
}

// lingering notices, as readings arrive, that the car has stopped somewhere
// without being put in park: at a drive-through, or to let someone out. It
// uses the rule the drive history is cut by.
type lingering struct {
	at    position
	since time.Time
	// dest is where the navigation is set to, nil when it is off.
	dest *position
	// told is set once the stop at this spot has been reported.
	told bool
	// parked is set while the car is in park, which is a stop already.
	parked bool
}

// moved takes a new position. Leaving the spot starts the wait again.
func (l *lingering) moved(p position, now time.Time) {
	if l.since.IsZero() || meters(l.at.Lat, l.at.Lon, p.Lat, p.Lon) > dwellMeters {
		l.at, l.since, l.told = p, now, false
	}
}

// shifted takes a gear change. Time spent in park does not count towards a
// stop made out of it.
func (l *lingering) shifted(parked bool, now time.Time) {
	l.since, l.told, l.parked = now, false, parked
}

// stopped reports, once for each spot, that the car has now been there for
// long enough to have stopped.
func (l *lingering) stopped(now time.Time) bool {
	if l.told || l.parked || l.since.IsZero() || now.Sub(l.since) < stopWait(l.at.Lat, l.at.Lon, l.dest) {
		return false
	}
	l.told = true
	return true
}

// post sends a message to a notification address. One body serves the
// common receivers: Home Assistant and automation tools read message, the
// Apprise API reads title and body, and ntfy reads topic, title and message.
func post(ctx context.Context, url, topic, message string) *words {
	out := map[string]string{"message": message, "body": message, "title": "Tesla Dash"}
	if topic != "" {
		out["topic"] = topic
	}
	body, _ := json.Marshal(out)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return say("headsup.unreachable")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("message not sent", "to", server(url), "err", withoutAddress(err))
		return say("headsup.unreachable")
	}
	_ = res.Body.Close()
	if res.StatusCode >= 300 {
		slog.Error("message refused", "to", server(url), "status", res.StatusCode)
		return say("headsup.answered", "status", strconv.Itoa(res.StatusCode))
	}
	slog.Info("message sent", "to", server(url), "status", res.StatusCode)
	return nil
}

// notify posts an alert to the notification webhook, when there is one, in
// the owner's language and with the car's name.
func (a *api) notify(ctx context.Context, message ...*words) {
	if a.alertURL == "" {
		return
	}
	lang := a.lang(ctx)
	_ = post(ctx, a.alertURL, os.Getenv("ALERT_TOPIC"), a.named(lang, sentences(lang, message)))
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
		_, err = a.db.Exec(r.Context(), `INSERT INTO labels (start, label) VALUES ($1, $2) ON CONFLICT (vin, start) DO UPDATE SET label = EXCLUDED.label`, in.Start, in.Label)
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
	if r.URL.Query().Get("format") == "gpx" {
		a.writeGPX(w, r, from, to)
		return
	}
	drives, err := a.summaries(r.Context(), from, to)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="drives.csv"`)
	out := csv.NewWriter(w)
	_ = out.Write([]string{"start", "end", "from", "from_address", "to", "to_address", "miles", "minutes", "self_driven_miles", "energy_kwh", "partly_estimated", "label", "driver"})
	for _, d := range drives {
		energy, estimated := "", "no"
		if d.EnergyUsed != nil {
			energy = fmt.Sprintf("%.1f", *d.EnergyUsed)
		}
		if d.Estimated {
			estimated = "yes"
		}
		_ = out.Write([]string{
			d.Start.Format(time.RFC3339), d.End.Format(time.RFC3339),
			csvCell(d.From.Name), csvCell(d.From.Address), csvCell(d.To.Name), csvCell(d.To.Address),
			fmt.Sprintf("%.1f", d.Meters/mile), fmt.Sprintf("%.0f", d.End.Sub(d.Start).Minutes()),
			fmt.Sprintf("%.1f", d.SelfDrivenMeters/mile), energy, estimated, csvCell(d.Label), csvCell(d.Driver),
		})
	}
	out.Flush()
}

// writeGPX writes each drive between from and to as one GPX track, every
// recorded point included.
func (a *api) writeGPX(w http.ResponseWriter, r *http.Request, from, to time.Time) {
	began := false
	begin := func() {
		if !began {
			began = true
			w.Header().Set("Content-Type", "application/gpx+xml")
			w.Header().Set("Content-Disposition", `attachment; filename="drives.gpx"`)
			_, _ = fmt.Fprint(w, xml.Header, `<gpx version="1.1" creator="tesla-dash" xmlns="http://www.topografix.com/GPX/1/1">`+"\n")
		}
	}
	err := a.monthly(r.Context(), from, to, func(drives []Drive) error {
		begin()
		for _, d := range drives {
			var name strings.Builder
			_ = xml.EscapeText(&name, []byte(d.From.Name+" to "+d.To.Name))
			_, _ = fmt.Fprintf(w, "<trk><name>%s</name><trkseg>\n", name.String())
			for _, p := range d.Track {
				_, _ = fmt.Fprintf(w, `<trkpt lat="%.6f" lon="%.6f"><time>%s</time></trkpt>`+"\n", p[1], p[2], time.Unix(int64(p[0]), 0).UTC().Format(time.RFC3339))
			}
			_, _ = fmt.Fprint(w, "</trkseg></trk>\n")
		}
		return nil
	})
	switch {
	case err != nil && began:
		cutShort("GPX export", err)
	case err != nil:
		http.Error(w, "database error", http.StatusInternalServerError)
	default:
		_, _ = fmt.Fprint(w, "</gpx>\n")
	}
}

// setting is one of the owner's switches, stored as "true" or "false". One
// never touched is off, except holding on to a sent destination.
func (a *api) setting(ctx context.Context, key string) bool {
	on := key == holdKey
	_ = a.db.QueryRow(ctx, `SELECT value = 'true' FROM settings WHERE key = $1`, key).Scan(&on)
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

// named puts the car's name where a message in lang says "the car".
func (a *api) named(lang, message string) string {
	name := a.name.Load()
	if name == nil || *name == "" {
		return message
	}
	return catalogs[lang].car.ReplaceAllLiteralString(message, *name)
}

// setName takes the name from a VehicleName reading.
func (a *api) setName(payload []byte) {
	var name string
	if json.Unmarshal(payload, &name) == nil {
		name = strings.TrimSpace(name)
		a.name.Store(&name)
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
	req.Header.Set("X-Vin", a.vin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("ask sender", "path", path, "err", err)
		return "", false
	}
	defer func() { _ = res.Body.Close() }()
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
	if old := a.name.Load(); old == nil || *old != name {
		if _, err := a.db.Exec(ctx, `INSERT INTO readings (field, value) VALUES ('VehicleName', to_jsonb($1::text))`, name); err != nil {
			slog.Error("store name", "err", err)
		}
	}
	a.name.Store(&name)
}

// askModel reads the model from the car, which answers only while awake,
// and keeps it as a reading so one answer is enough.
func (a *api) askModel(ctx context.Context) {
	answer, ok := a.askSender(ctx, "/model")
	if !ok {
		return
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO readings (field, value) VALUES ('CarModel', to_jsonb($1::text))`, answer); err != nil {
		slog.Error("store model", "err", err)
	}
	a.setModel(answer)
}

// modelYear reads the model year from the tenth character of a VIN, or
// returns 0 when that character is not a year code.
func modelYear(vin string) int {
	if len(vin) != 17 {
		return 0
	}
	if i := strings.IndexByte("ABCDEFGHJKLMNPRSTVWXY", vin[9]); i >= 0 {
		return 2010 + i
	}
	return 0
}

// badge is the model as shown beside the car's name, led by its model year
// in the form CAR_YEAR asks for: "short" for '26 (the default), "full" for
// 2026, "off" for none. A model given in CAR_MODEL is shown as written.
func (a *api) badge() string {
	m := a.model.Load()
	if m == nil {
		return ""
	}
	year, form := modelYear(a.vin), os.Getenv("CAR_YEAR")
	if year == 0 || form == "off" || (a.cars[0] == a && os.Getenv("CAR_MODEL") != "") {
		return *m
	}
	if form == "full" {
		return strconv.Itoa(year) + " " + *m
	}
	return fmt.Sprintf("'%02d %s", year%100, *m)
}

// setModel takes the sender's "model|color" answer. CAR_MODEL and CAR_COLOR
// describe the first car, and for that car they are kept.
func (a *api) setModel(answer string) {
	model, color, _ := strings.Cut(answer, "|")
	first := a.cars[0] == a
	if model != "" && (!first || os.Getenv("CAR_MODEL") == "") {
		a.model.Store(&model)
	}
	if color != "" && (!first || os.Getenv("CAR_COLOR") == "") {
		a.color.Store(&color)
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
// the request. Until it has answered, its last answer stands; with none on
// record nothing is allowed.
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
			defer func() { _ = res.Body.Close() }()
			var c Can
			if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 512)).Decode(&c) == nil {
				canNow.Store(&c)
				text, _ := json.Marshal(c)
				if _, err := a.pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('can', $1) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, string(text)); err != nil {
					slog.Error("store login permissions", "err", err)
				}
			}
		}()
	}
	if c := canNow.Load(); c != nil {
		return *c
	}
	// Just started and the sender has not answered yet: the last answer
	// still holds, so the controls do not drop off the page meanwhile.
	var text string
	var c Can
	if a.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = 'can'`).Scan(&text) == nil && json.Unmarshal([]byte(text), &c) == nil {
		canNow.CompareAndSwap(nil, &c)
	}
	return c
}
