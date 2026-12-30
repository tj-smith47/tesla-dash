package main

import (
	"cmp"
	"context"
	"encoding/json"

	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
)

// read fetches a record from the sender. A failure comes back as words for
// the page.
func (a *api) read(ctx context.Context, path string, timeout time.Duration) ([]byte, *words) {
	if a.sender == "" {
		return nil, errNoSender
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.sender+path, nil)
	if err != nil {
		return nil, say("sender.noAnswer")
	}
	req.Header.Set("X-Vin", a.vin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("read", "path", path, "err", err)
		return nil, say("sender.noAnswer")
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusOK:
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
		if err != nil {
			return nil, say("sender.noAnswer")
		}
		return raw, nil
	case res.Header.Get(wordsHeader) != "":
		return nil, refusal(res)
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, say("sender.login")
	}
	slog.Error("read", "path", path, "status", res.StatusCode)
	return nil, say("sender.noAnswer")
}

// keep is how long an answer from Tesla is reused before asking again.
// Schedules are not kept: they are read only when the owner asks, and must
// show a change just made.
var keep = map[string]time.Duration{"alerts": 10 * time.Minute, "notes": 6 * time.Hour, "drivers": 6 * time.Hour, "service": 6 * time.Hour}

type kept struct {
	at  time.Time
	raw []byte
}

// due reports whether what was last asked of Tesla at least every ago, and
// if so marks it as asked now, whatever the answer turns out to be.
func (a *api) due(what string, every time.Duration) bool {
	now := time.Now()
	last, _ := a.asked.Load(what)
	if at, ok := last.(time.Time); ok && now.Sub(at) < every {
		return false
	}
	a.asked.Store(what, now)
	return true
}

// awake reports whether the car has sent anything in the time after which
// it is taken to be asleep. A sleeping car answers Tesla's data requests
// with nothing, and they are billed all the same.
func (a *api) awake(ctx context.Context) bool {
	var yes bool
	_ = a.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM readings WHERE ts > now() - make_interval(secs => $1))`, asleepAfter.Seconds()).Scan(&yes)
	return yes
}

// serveRead answers with one of the sender's records, cut down to what the
// page shows by reduce.
func serveRead[T any](a *api, w http.ResponseWriter, r *http.Request, what string, timeout time.Duration, reduce func([]byte) (T, error)) {
	var raw []byte
	if had, ok := a.kept.Load(what); ok && time.Since(had.(kept).at) < keep[what] {
		raw = had.(kept).raw
	} else {
		var why *words
		if raw, why = a.read(r.Context(), "/read/"+what, timeout); why != nil {
			a.refuse(w, r, http.StatusBadGateway, why)
			return
		}
		a.kept.Store(what, kept{time.Now(), raw})
	}
	out, err := reduce(raw)
	if err != nil {
		slog.Error("read", "what", what, "err", err)
		a.refuse(w, r, http.StatusBadGateway, say("sender.noAnswer"))
		return
	}
	writeJSON(w, out)
}

// Schedule is a time the car charges, or has its cabin ready, by itself.
// Times are minutes after midnight.
type Schedule struct {
	ID   int64    `json:"id"`
	Days []string `json:"days"`
	On   bool     `json:"on"`
	Once bool     `json:"once"`
	// Start and End are for charging, each nil when it is not in use, and
	// Ready is for the cabin.
	Start *int    `json:"start,omitempty"`
	End   *int    `json:"end,omitempty"`
	Ready *int    `json:"ready,omitempty"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	// Place is the saved place it applies at, if it is one.
	Place string `json:"place"`
}

// Schedules are the car's schedules of both kinds.
type Schedules struct {
	Charge       []Schedule `json:"charge"`
	Precondition []Schedule `json:"precondition"`
}

func parseSchedules(raw []byte, places []Place) (Schedules, error) {
	type common struct {
		ID      int64   `json:"id"`
		Days    int     `json:"days_of_week"`
		Once    bool    `json:"one_time"`
		Enabled bool    `json:"enabled"`
		Lat     float64 `json:"latitude"`
		Lon     float64 `json:"longitude"`
	}
	var in struct {
		Response struct {
			Charge struct {
				List []struct {
					common
					StartOn bool `json:"start_enabled"`
					Start   int  `json:"start_time"`
					EndOn   bool `json:"end_enabled"`
					End     int  `json:"end_time"`
				} `json:"charge_schedules"`
			} `json:"charge_schedule_data"`
			Precondition struct {
				List []struct {
					common
					Ready int `json:"precondition_time"`
				} `json:"precondition_schedules"`
			} `json:"preconditioning_schedule_data"`
		} `json:"response"`
	}
	out := Schedules{Charge: []Schedule{}, Precondition: []Schedule{}}
	if err := json.Unmarshal(raw, &in); err != nil {
		return out, err
	}
	base := func(c common) Schedule {
		return Schedule{ID: c.ID, Days: dayNames(c.Days), On: c.Enabled, Once: c.Once, Lat: c.Lat, Lon: c.Lon, Place: placeName(places, c.Lat, c.Lon)}
	}
	for _, c := range in.Response.Charge.List {
		s := base(c.common)
		if c.StartOn {
			s.Start = &c.Start
		}
		if c.EndOn {
			s.End = &c.End
		}
		out.Charge = append(out.Charge, s)
	}
	for _, c := range in.Response.Precondition.List {
		s := base(c.common)
		s.Ready = &c.Ready
		out.Precondition = append(out.Precondition, s)
	}
	return out, nil
}

// handleSchedules serves GET /api/schedules. The car answers this itself, so
// a sleeping one is woken.
func (a *api) handleSchedules(w http.ResponseWriter, r *http.Request) {
	places, _ := a.places(r.Context())
	serveRead(a, w, r, "schedules", 65*time.Second, func(raw []byte) (Schedules, error) { return parseSchedules(raw, places) })
}

// CarAlert is a message the car showed its driver.
type CarAlert struct {
	At     *time.Time `json:"at"`
	Title  string     `json:"title"`
	Advice string     `json:"advice"`
}

// parseAlerts keeps the alerts meant for the driver, newest first.
func parseAlerts(raw []byte) ([]CarAlert, error) {
	var in struct {
		Response struct {
			Alerts []struct {
				Name      string   `json:"name"`
				Time      string   `json:"time"`
				Audiences []string `json:"audiences"`
				Text      string   `json:"user_text"`
			} `json:"recent_alerts"`
		} `json:"response"`
	}
	out := []CarAlert{}
	if err := json.Unmarshal(raw, &in); err != nil {
		return out, err
	}
	for _, x := range in.Response.Alerts {
		if !slices.Contains(x.Audiences, "customer") {
			continue
		}
		title, advice, _ := strings.Cut(x.Text, "/")
		al := CarAlert{Title: cmp.Or(strings.TrimSpace(title), x.Name), Advice: strings.TrimSpace(advice)}
		if at, err := mail.ParseDate(x.Time); err == nil {
			al.At = &at
		}
		out = append(out, al)
	}
	when := func(al CarAlert) time.Time {
		if al.At == nil {
			return time.Time{}
		}
		return *al.At
	}
	slices.SortStableFunc(out, func(a, b CarAlert) int { return when(b).Compare(when(a)) })
	return out, nil
}

// handleAlerts serves GET /api/alerts.
func (a *api) handleAlerts(w http.ResponseWriter, r *http.Request) {
	serveRead(a, w, r, "alerts", 20*time.Second, parseAlerts)
}

// parseDrivers keeps the names. Tesla's record also holds account ids and
// keys, which stay on the server.
func parseDrivers(raw []byte) ([]string, error) {
	var in struct {
		Response []struct {
			First string `json:"driver_first_name"`
			Last  string `json:"driver_last_name"`
		} `json:"response"`
	}
	out := []string{}
	if err := json.Unmarshal(raw, &in); err != nil {
		return out, err
	}
	for _, d := range in.Response {
		if name := strings.TrimSpace(d.First + " " + d.Last); name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}

// handleDrivers serves GET /api/drivers: who may drive the car, by name.
func (a *api) handleDrivers(w http.ResponseWriter, r *http.Request) {
	serveRead(a, w, r, "drivers", 20*time.Second, parseDrivers)
}

// Service is whether the car is in for service, and what Tesla says of it.
type Service struct {
	In      bool     `json:"in"`
	Details []string `json:"details"`
}

func parseService(raw []byte) (Service, error) {
	var in struct {
		Response map[string]any `json:"response"`
	}
	out := Service{Details: []string{}}
	if err := json.Unmarshal(raw, &in); err != nil {
		return out, err
	}
	out.In = len(in.Response) > 0
	for _, v := range in.Response {
		if text, ok := v.(string); ok && text != "" {
			out.Details = append(out.Details, text)
		}
	}
	slices.Sort(out.Details)
	return out, nil
}

// handleService serves GET /api/service.
func (a *api) handleService(w http.ResponseWriter, r *http.Request) {
	serveRead(a, w, r, "service", 20*time.Second, parseService)
}

// Note is one entry of the release notes.
type Note struct {
	Title   string `json:"title"`
	Text    string `json:"text"`
	Version string `json:"version"`
}

func parseNotes(raw []byte) ([]Note, error) {
	var in struct {
		Response struct {
			Notes []struct {
				Title   string `json:"title"`
				Text    string `json:"description"`
				Version string `json:"customer_version"`
			} `json:"release_notes"`
		} `json:"response"`
	}
	out := []Note{}
	if err := json.Unmarshal(raw, &in); err != nil {
		return out, err
	}
	for _, n := range in.Response.Notes {
		out = append(out, Note(n))
	}
	return out, nil
}

// handleNotes serves GET /api/notes: what is new in the car's software.
func (a *api) handleNotes(w http.ResponseWriter, r *http.Request) {
	serveRead(a, w, r, "notes", 20*time.Second, parseNotes)
}

// curve pairs each charging power reading between from and to with the
// battery level at that moment, as [percent, kW]. A charge is on one kind of
// current, so the kind that reached the higher power is the one drawn.
func curve(r map[string][]sample, from, to time.Time) [][2]float64 {
	power := r["ACChargingPower"]
	if dc := peak(r["DCChargingPower"], from, to); dc != nil {
		if ac := peak(power, from, to); ac == nil || *dc > *ac {
			power = r["DCChargingPower"]
		}
	}
	out := [][2]float64{}
	for _, s := range power {
		// The car reports no power as the charge starts and ends.
		if s.T.Before(from) || s.T.After(to) || s.V <= 0 {
			continue
		}
		if battery := valueAt(r["BatteryLevel"], s.T); battery != nil {
			out = append(out, [2]float64{*battery, s.V})
		}
	}
	return out
}

// handleCurve serves GET /api/curve?from=&to=: the power of the charge in
// that time against the battery level.
func (a *api) handleCurve(w http.ResponseWriter, r *http.Request) {
	from, to, ok := timeRange(w, r)
	if !ok {
		return
	}
	readings, err := a.series(r.Context(), from, to.Add(time.Second), "ACChargingPower", "DCChargingPower", "BatteryLevel")
	if err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	writeJSON(w, curve(readings, from, to))
}

// handleReceipts serves GET /api/receipts: everything Tesla billed for
// charging the car, newest first.
func (a *api) handleReceipts(w http.ResponseWriter, r *http.Request) {
	out := a.invoices(r.Context(), time.Unix(0, 0), time.Now())
	slices.Reverse(out)
	writeJSON(w, append([]invoice{}, out...))
}

// handleReceipt serves GET /api/invoice/{id}: the PDF of one of those.
func (a *api) handleReceipt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var name string
	if id == "" || a.pool.QueryRow(r.Context(), `SELECT file_name FROM invoices WHERE vin = $1 AND content_id = $2 LIMIT 1`, a.vin, id).Scan(&name) != nil {
		http.NotFound(w, r)
		return
	}
	pdf, why := a.read(r.Context(), "/invoice/"+url.PathEscape(id), 25*time.Second)
	if why != nil {
		a.refuse(w, r, http.StatusBadGateway, why)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": cmp.Or(name, "invoice.pdf")}))
	_, _ = w.Write(pdf)
}

// handleRename serves POST /api/name: {"name": "Rosie"}. The car sends its
// name only when its stream next does, so the site takes the new one at once.
func (a *api) handleRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		a.refuse(w, r, http.StatusBadRequest, say("error.request"))
		return
	}
	if err := a.toSender(r.Context(), "/command", CommandRequest{Action: "name", Name: in.Name}); err != nil {
		a.sendFailed(w, r, err)
		return
	}
	name, _ := json.Marshal(strings.TrimSpace(in.Name))
	a.setName(name)
	if _, err := a.db.Exec(r.Context(), `INSERT INTO readings (field, value) VALUES ('VehicleName', $1)`, name); err != nil {
		slog.Error("store name", "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

// doorNames are the openings in a DoorState reading.
var doorNames = []string{"DriverFront", "DriverRear", "PassengerFront", "PassengerRear", "TrunkFront", "TrunkRear"}

// doors reads a DoorState reading, true meaning open. The car sends either
// an object of booleans or the open ones by name, as "DriverFront|TrunkRear".
func doors(raw []byte) map[string]bool {
	var state map[string]bool
	var open string
	_ = json.Unmarshal(raw, &state)
	_ = json.Unmarshal(raw, &open)
	names := strings.Split(open, "|")
	out := map[string]bool{}
	for _, door := range doorNames {
		out[door] = state[door] || slices.Contains(names, door)
	}
	return out
}
