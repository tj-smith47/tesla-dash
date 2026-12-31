package main

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// prefs are the site's settings that are not on-off switches, each with the
// rule a new value has to meet. An empty value puts the default back.
var prefs = map[string]*regexp.Regexp{
	"distance":    regexp.MustCompile(`^(mi|km)$`),
	"temperature": regexp.MustCompile(`^[FC]$`),
	"pressure":    regexp.MustCompile(`^(psi|bar|kPa)$`),
	"currency":    regexp.MustCompile(`^\S{1,4}$`),
	// The price of a kWh, and what fast chargers cost when that differs.
	"price":     regexp.MustCompile(`^\d{1,3}(\.\d{1,4})?$`),
	"priceFast": regexp.MustCompile(`^\d{1,3}(\.\d{1,4})?$`),
	"theme":     regexp.MustCompile(`^[a-z]{1,20}$`),
	// The owner's own theme: ten colors, as the page's presets have.
	"themeCustom": regexp.MustCompile(`^\{("[a-z]{1,12}":"#[0-9a-f]{6}",?){1,12}\}$`),
	"setup":       regexp.MustCompile(`^done$`),
	"lang":        langCodes(),
}

// prefsNow returns every setting that has been given a value.
func (a *api) prefsNow(ctx context.Context) map[string]string {
	out := map[string]string{}
	rows, err := a.db.Query(ctx, `SELECT substr(key, 6), value FROM settings WHERE key LIKE 'pref.%'`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil && prefs[k] != nil {
			out[k] = v
		}
	}
	return out
}

// handlePrefs serves GET and PUT /api/prefs: a JSON object of settings, such
// as {"distance": "km", "price": "0.12"}.
func (a *api) handlePrefs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var in map[string]string
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			http.Error(w, "body must be a JSON object of text values", http.StatusBadRequest)
			return
		}
		for k, v := range in {
			rule := prefs[k]
			if rule == nil || (v != "" && !rule.MatchString(v)) {
				http.Error(w, "not a valid value for "+k, http.StatusBadRequest)
				return
			}
		}
		for k, v := range in {
			var err error
			if v == "" {
				_, err = a.db.Exec(ctx, `DELETE FROM settings WHERE key = $1`, "pref."+k)
			} else {
				_, err = a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, "pref."+k, v)
			}
			if err != nil {
				http.Error(w, "database error", http.StatusInternalServerError)
				return
			}
		}
	}
	writeJSON(w, a.prefsNow(ctx))
}

// price puts a cost on each charging session: the price set on the place it
// happened at, else the fast-charger price for a fast charge, else the
// everyday price. A session with no price that applies is left without.
func price(sessions []Charge, places []Place, prefs map[string]string) {
	rate := func(key string) *float64 {
		if v, err := strconv.ParseFloat(prefs[key], 64); err == nil {
			return &v
		}
		return nil
	}
	for i := range sessions {
		s := &sessions[i]
		per := rate("price")
		if fast := rate("priceFast"); s.Fast && fast != nil {
			per = fast
		}
		if p := placeAt(places, s.Place.Lat, s.Place.Lon); p != nil && p.Price != nil {
			per = p.Price
		}
		if per != nil {
			cost := math.Round(s.Added**per*100) / 100
			s.Cost = &cost
		}
	}
}

// SentryEvent is one time the car's sentry mode saw something: "aware" when
// it noticed movement nearby, "alarm" when the alarm went off.
type SentryEvent struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Place string    `json:"place"`
	Lat   float64   `json:"lat"`
	Lon   float64   `json:"lon"`
}

// eachSentryEvent hands over the times sentry mode saw something, newest
// first, each with where the car stood: the newest so many, or with a most
// of nil all of them.
func (a *api) eachSentryEvent(ctx context.Context, most *int, each func(SentryEvent)) error {
	places, _ := a.places(ctx)
	rows, err := a.db.Query(ctx, `SELECT s.ts, s.value #>> '{}', l.value FROM readings s
		LEFT JOIN LATERAL (SELECT value FROM readings WHERE field = 'Location' AND ts <= s.ts ORDER BY ts DESC LIMIT 1) l ON true
		WHERE s.field = 'SentryMode' AND s.value IN ('"SentryModeStateAware"', '"SentryModeStatePanic"') ORDER BY s.ts DESC LIMIT $1`, most)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e SentryEvent
		var kind string
		var where []byte
		if rows.Scan(&e.At, &kind, &where) != nil {
			continue
		}
		e.Kind = map[string]string{"SentryModeStateAware": "aware", "SentryModeStatePanic": "alarm"}[kind]
		if p, ok := parsePosition(where); ok {
			e.Lat, e.Lon, e.Place = p.Lat, p.Lon, placeName(places, p.Lat, p.Lon)
		}
		each(e)
	}
	return rows.Err()
}

// sentryEvents gives the newest times sentry mode saw something.
func (a *api) sentryEvents(ctx context.Context, most int) ([]SentryEvent, error) {
	out := []SentryEvent{}
	err := a.eachSentryEvent(ctx, &most, func(e SentryEvent) { out = append(out, e) })
	return out, err
}

// handleSentry serves GET /api/sentry: the newest sentry events, for the
// map, or with format=csv every one as a file to keep.
func (a *api) handleSentry(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("format") != "csv" {
		events, err := a.sentryEvents(r.Context(), 1000)
		if err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, events)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sentry.csv"`)
	out := csv.NewWriter(w)
	_ = out.Write([]string{"time", "event", "place", "latitude", "longitude"})
	err := a.eachSentryEvent(r.Context(), nil, func(e SentryEvent) {
		_ = out.Write([]string{e.At.Format(time.RFC3339), e.Kind, csvCell(e.Place), strconv.FormatFloat(e.Lat, 'f', 6, 64), strconv.FormatFloat(e.Lon, 'f', 6, 64)})
	})
	out.Flush()
	if err != nil {
		cutShort("sentry export", err)
	}
}

// Version is a software version and when the car was first seen running it.
type Version struct {
	Version string    `json:"version"`
	Since   time.Time `json:"since"`
}

// HealthDay is the battery's estimated size on one day: the rated range a
// full charge would show, in miles, and the energy a full pack would hold,
// in kWh. Either is nil on a day without the readings for it.
type HealthDay struct {
	Day      string   `json:"day"`
	Range    *float64 `json:"range"`
	Capacity *float64 `json:"capacity"`
}

// Efficiency is the energy used by the drives that fall in one bucket. From
// is the bucket's lower edge: °C for temperature, mph for speed.
type Efficiency struct {
	From  float64 `json:"from"`
	Miles float64 `json:"miles"`
	KWh   float64 `json:"kWh"`
}

// Span is a stretch of time the car spent in one state: "driving",
// "charging", "asleep" or "awake".
type Span struct {
	State string    `json:"state"`
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
}

// Insights is what the history says about the car beyond its drives.
type Insights struct {
	Sentry   []SentryEvent `json:"sentry"`
	Versions []Version     `json:"versions"`
	Health   []HealthDay   `json:"health"`
	ByTemp   []Efficiency  `json:"byTemp"`
	BySpeed  []Efficiency  `json:"bySpeed"`
	// States covers the last seven days, oldest first.
	States []Span `json:"states"`
}

const (
	// The car stops reporting when it sleeps, so a silence this long while
	// parked is taken to be sleep.
	asleepAfter = 20 * time.Minute
	// A battery estimate from a low state of charge magnifies rounding.
	healthMinLevel = 50
	stateDays      = 7
	tempBucket     = 5.0
	speedBucket    = 10.0
)

// buckets adds a drive's distance and energy to the bucket value falls in.
func buckets(into map[float64]*Efficiency, value, size, miles, kWh float64) {
	from := math.Floor(value/size) * size
	if into[from] == nil {
		into[from] = &Efficiency{From: from}
	}
	into[from].Miles += miles
	into[from].KWh += kWh
}

// efficiency groups drives by the temperature outside and by their average
// speed. Short hops are left out: their energy use is mostly rounding.
func efficiency(drives []Drive) (byTemp, bySpeed []Efficiency) {
	temp, speed := map[float64]*Efficiency{}, map[float64]*Efficiency{}
	for _, d := range drives {
		miles, hours := d.Meters/mile, d.End.Sub(d.Start).Hours()
		if d.EnergyUsed == nil || *d.EnergyUsed <= 0 || miles < 2 || hours <= 0 {
			continue
		}
		buckets(speed, miles/hours, speedBucket, miles, *d.EnergyUsed)
		if d.OutsideTemp != nil {
			buckets(temp, *d.OutsideTemp, tempBucket, miles, *d.EnergyUsed)
		}
	}
	sorted := func(m map[float64]*Efficiency) []Efficiency {
		out := []Efficiency{}
		for _, e := range m {
			out = append(out, *e)
		}
		slices.SortFunc(out, func(a, b Efficiency) int { return cmp.Compare(a.From, b.From) })
		return out
	}
	return sorted(temp), sorted(speed)
}

// states lays the car's last days out as spans. Whatever is not a drive, a
// charge or a silence is the car awake and parked.
func states(from, to time.Time, drives []Drive, sessions []Charge, silences [][2]time.Time) []Span {
	// One slot a minute; later paints win.
	slots := make([]string, int(to.Sub(from).Minutes()))
	paint := func(state string, a, b time.Time) {
		for i := max(int(a.Sub(from).Minutes()), 0); i < min(int(b.Sub(from).Minutes()), len(slots)); i++ {
			slots[i] = state
		}
	}
	for _, s := range silences {
		paint("asleep", s[0], s[1])
	}
	for _, s := range sessions {
		end := to
		if s.End != nil {
			end = *s.End
		}
		paint("charging", s.Start, end)
	}
	for _, d := range drives {
		paint("driving", d.Start, d.End.Add(time.Minute))
	}
	out := []Span{}
	for i, s := range slots {
		if s == "" {
			s = "awake"
		}
		at := from.Add(time.Duration(i) * time.Minute)
		if n := len(out); n > 0 && out[n-1].State == s {
			out[n-1].To = at.Add(time.Minute)
		} else {
			out = append(out, Span{s, at, at.Add(time.Minute)})
		}
	}
	return out
}

// number reads a reading that holds a number.
const number = `(value #>> '{}')::float8`

// Each range or energy reading, scaled up by the battery level at that
// moment, is one estimate of a full pack; a day's median steadies it.
const estimates = `SELECT day::date,
		percentile_cont(0.5) WITHIN GROUP (ORDER BY est) FILTER (WHERE field = 'RatedRange'),
		percentile_cont(0.5) WITHIN GROUP (ORDER BY est) FILTER (WHERE field = 'EnergyRemaining')
	FROM (SELECT date_trunc('day', r.ts) AS day, r.field, ` + number + ` * 100 / b.level AS est
		FROM readings r CROSS JOIN LATERAL (SELECT ` + number + ` AS level FROM readings WHERE field = 'BatteryLevel' AND ts <= r.ts AND jsonb_typeof(value) = 'number' ORDER BY ts DESC LIMIT 1) b
		WHERE r.field IN ('RatedRange', 'EnergyRemaining') AND jsonb_typeof(r.value) = 'number' AND b.level >= $1
			AND r.ts >= coalesce((SELECT (max(day) + 1)::timestamptz FROM health_days), '-infinity')`

// healthDays works out the finished days that are not stored yet, and
// newDays every day that is not.
const (
	healthDays = estimates + ` AND r.ts < date_trunc('day', now() - make_interval(secs => $2))) x GROUP BY day`
	newDays    = estimates + `) x GROUP BY day`
)

// handleInsights serves GET /api/insights.
func (a *api) handleInsights(w http.ResponseWriter, r *http.Request) {
	ctx, now := r.Context(), time.Now()
	out := Insights{Sentry: []SentryEvent{}, Versions: []Version{}, Health: []HealthDay{}}
	var err error
	if out.Sentry, err = a.sentryEvents(ctx, 50); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}

	rows, err := a.db.Query(ctx, `SELECT value #>> '{}', min(ts) FROM readings WHERE field = 'Version' AND jsonb_typeof(value) = 'string' AND value <> '""' GROUP BY 1 ORDER BY 2 DESC`)
	if err == nil {
		for rows.Next() {
			var v Version
			if rows.Scan(&v.Version, &v.Since) == nil {
				out.Versions = append(out.Versions, v)
			}
		}
		rows.Close()
	}

	drives, err := a.summaries(ctx, now.AddDate(-1, 0, 0), now)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	out.ByTemp, out.BySpeed = efficiency(drives)

	// The finished days were stored along with the drives just now.
	rows, err = a.db.Query(ctx, `SELECT to_char(day, 'YYYY-MM-DD'), range, capacity FROM (SELECT day, range, capacity FROM health_days UNION ALL `+newDays+`) d ORDER BY day`, healthMinLevel)
	if err != nil {
		log.Printf("battery health: %v", err)
	} else {
		for rows.Next() {
			var d HealthDay
			if rows.Scan(&d.Day, &d.Range, &d.Capacity) == nil {
				out.Health = append(out.Health, d)
			}
		}
		rows.Close()
	}

	from := now.Add(-stateDays * 24 * time.Hour).Truncate(time.Minute)
	// Nothing is known about the time before the first reading.
	var first *time.Time
	if _ = a.db.QueryRow(ctx, `SELECT min(ts) FROM readings WHERE ts >= $1`, from).Scan(&first); first != nil {
		from = first.Truncate(time.Minute)
	}
	recent := drives[:0:0]
	for _, d := range drives {
		if d.End.After(from) {
			recent = append(recent, d)
		}
	}
	sessions, _ := a.charges(ctx, from, now)
	var silences [][2]time.Time
	rows, err = a.db.Query(ctx, `SELECT ts, next FROM (SELECT ts, lead(ts, 1, now()) OVER (ORDER BY ts) AS next FROM readings WHERE ts >= $1) g WHERE next - ts > $2`, from, asleepAfter)
	if err == nil {
		for rows.Next() {
			var s [2]time.Time
			if rows.Scan(&s[0], &s[1]) == nil {
				silences = append(silences, s)
			}
		}
		rows.Close()
	}
	out.States = states(from, now, recent, sessions, silences)
	writeJSON(w, out)
}
