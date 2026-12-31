package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Tesla's published Fleet API prices, as how many of each a US dollar buys,
// and the monthly discount per account in dollars. They may change:
// https://developer.tesla.com/docs/fleet-api/billing-and-limits
const (
	signalsPerDollar  = 150_000
	commandsPerDollar = 1_000
	dataPerDollar     = 500
	wakesPerDollar    = 50
	monthlyDiscount   = 10.0
)

const monthForm = "2006-01"

// monthOf is the calendar month a moment falls in, in UTC.
func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// billable reports whether Tesla charges for a request it answered with
// this status.
func billable(status int) bool {
	return status < 500 && !slices.Contains([]int{301, 302, 401, 403, 404, 429}, status)
}

// Requests counts the billed requests of one month.
type Requests struct {
	// Month is the calendar month in UTC, as 2026-12.
	Month string `json:"month"`
	// Since is when counting began, which is after the start of the month
	// only in the month the sender was first run.
	Since    time.Time `json:"since"`
	Commands int       `json:"commands"`
	Data     int       `json:"data"`
	Wakes    int       `json:"wakes"`
}

// add counts one request by its kind. One that is not a Fleet API request
// is not counted.
func (r *Requests) add(method, path string) {
	path, _, _ = strings.Cut(path, "?")
	switch {
	case !strings.HasPrefix(path, "/api/1/"):
	case method == http.MethodPost && strings.Contains(path, "/command/"):
		r.Commands++
	case method == http.MethodPost && strings.HasSuffix(path, "/wake_up"):
		r.Wakes++
	default:
		r.Data++
	}
}

// Metered is the sender's count of its requests to Tesla. Previous is nil
// when nothing was counted in the month before.
type Metered struct {
	Current  Requests  `json:"current"`
	Previous *Requests `json:"previous"`
}

// roll starts a new month when now is past the current one.
func (m *Metered) roll(now time.Time) {
	start := monthOf(now)
	month := start.Format(monthForm)
	switch m.Current.Month {
	case month:
		return
	case "":
		m.Current = Requests{Month: month, Since: now.UTC()}
		return
	}
	ended := m.Current
	m.Current, m.Previous = Requests{Month: month, Since: start}, nil
	if ended.Month == start.AddDate(0, -1, 0).Format(monthForm) {
		m.Previous = &ended
	}
}

// meterPause is the least time between two writes of the counts.
const meterPause = time.Minute

// meter keeps the sender's counts in a file.
type meter struct {
	mu sync.Mutex
	// path is empty when the counts are not kept.
	path    string
	counts  Metered
	saved   time.Time
	pending bool
}

// load reads the counts kept from before a restart.
func (m *meter) load(path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.path = path
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &m.counts)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("usage: starting from zero: %v", err)
		m.counts = Metered{}
	}
	m.counts.roll(time.Now())
}

// count records one answered request, if it is billed.
func (m *meter) count(method, path string, status int) {
	if !billable(status) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counts.roll(time.Now())
	m.counts.Current.add(method, path)
	if m.path != "" && !m.pending {
		m.pending = true
		time.AfterFunc(meterPause-time.Since(m.saved), m.save)
	}
}

// save writes the counts to the file.
func (m *meter) save() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending, m.saved = false, time.Now()
	raw, _ := json.Marshal(m.counts)
	if err := writeFileAtomic(m.path, raw); err != nil {
		log.Printf("usage: %v", err)
	}
}

// handle serves GET /usage: the billed requests of this month and the last.
func (m *meter) handle(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	m.counts.roll(time.Now())
	counts := m.counts
	m.mu.Unlock()
	writeJSON(w, counts)
}

// storeSignal is the statement that keeps a reading the car sent and counts
// it, in one step so that the two cannot disagree. Its parameters are the
// field, the value and the month.
const storeSignal = `WITH kept AS (INSERT INTO readings (field, value) VALUES ($1, $2))
	INSERT INTO signal_counts (month, signals) VALUES ($3, 1)
	ON CONFLICT (month) DO UPDATE SET signals = signal_counts.signals + 1`

// UsageLine is one kind of thing Tesla bills for.
type UsageLine struct {
	// Kind is "signals", "commands", "data" or "wakes".
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	// PerDollar is how many of them a US dollar buys, and Cost the count at
	// that price, in dollars.
	PerDollar int     `json:"perDollar"`
	Cost      float64 `json:"cost"`
	// Since is when counting began this month: its start, or later when
	// tesla-dash began counting during it.
	Since time.Time `json:"since"`
}

// Usage is what the month so far is estimated to cost at Tesla's prices,
// in US dollars and for the whole account.
type Usage struct {
	Month string `json:"month"`
	// Elapsed is the share of the month that has passed, from 0 to 1.
	Elapsed float64     `json:"elapsed"`
	Lines   []UsageLine `json:"lines"`
	// Total is the sum of the lines, Discount what Tesla takes off each
	// month, and Due what is left to pay, never below zero.
	Total    float64 `json:"total"`
	Discount float64 `json:"discount"`
	Due      float64 `json:"due"`
	// Requests is whether the sender's counts are included. Without them
	// the signals are the only line, and RequestsNote says why.
	Requests     bool   `json:"requests"`
	RequestsNote string `json:"requestsNote,omitempty"`
}

// line adds a kind to the estimate.
func (u *Usage) line(kind string, count, perDollar int, since time.Time) {
	cost := float64(count) / float64(perDollar)
	u.Lines = append(u.Lines, UsageLine{Kind: kind, Count: count, PerDollar: perDollar, Cost: cost, Since: since})
	u.Total += cost
	u.Due = max(0, u.Total-u.Discount)
}

// newUsage estimates a month from its signals and, when they are known, the
// sender's requests.
func newUsage(now time.Time, signals int, since time.Time, requests *Requests) Usage {
	start := monthOf(now)
	u := Usage{Month: start.Format(monthForm), Discount: monthlyDiscount, Requests: requests != nil}
	u.Elapsed = float64(now.Sub(start)) / float64(start.AddDate(0, 1, 0).Sub(start))
	if since.Before(start) {
		since = start
	}
	u.line("signals", signals, signalsPerDollar, since)
	if requests != nil {
		u.line("commands", requests.Commands, commandsPerDollar, requests.Since)
		u.line("data", requests.Data, dataPerDollar, requests.Since)
		u.line("wakes", requests.Wakes, wakesPerDollar, requests.Since)
	}
	return u
}

// startSignalCount notes when signals began to be counted.
func (a *api) startSignalCount(ctx context.Context) error {
	_, err := a.pool.Exec(ctx, `INSERT INTO signal_counts (month, signals) VALUES ($1, 0) ON CONFLICT DO NOTHING`, time.Now().UTC().Format(monthForm))
	return err
}

// handleUsage serves GET /api/usage. Tesla bills the account, so the answer
// is the same for every car.
func (a *api) handleUsage(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	var signals int
	var since time.Time
	if err := a.pool.QueryRow(r.Context(), `SELECT coalesce(sum(signals) FILTER (WHERE month = $1), 0)::bigint, coalesce(min(since), now()) FROM signal_counts`, now.UTC().Format(monthForm)).Scan(&signals, &since); err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	var requests *Requests
	raw, why := a.read(r.Context(), "/usage", 5*time.Second)
	if why == nil {
		var m Metered
		if json.Unmarshal(raw, &m) == nil && m.Current.Month != "" {
			requests = &m.Current
		} else {
			why = say("sender.noAnswer")
		}
	}
	out := newUsage(now, signals, since.UTC(), requests)
	if why != nil {
		out.RequestsNote = why.in(a.lang(r.Context()))
	}
	writeJSON(w, out)
}
