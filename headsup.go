package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// HeadsUp tells someone a drive has begun: "on my way home". It goes out
// when the car leaves From, when it is headed to To, or both when both are
// set; a place id of nil means any place.
type HeadsUp struct {
	ID int64 `json:"id"`
	// Name is who it is for, as the owner knows them.
	Name string `json:"name"`
	// URL is where the message is posted, and Topic the ntfy topic when
	// that address is an ntfy server. The body is the same as an alert's.
	URL   string `json:"url"`
	Topic string `json:"topic"`
	From  *int64 `json:"from"`
	To    *int64 `json:"to"`
	// Message is the owner's words. {from} and {to} stand for the places.
	// The expected arrival is added when the car has worked one out.
	Message string `json:"message"`
	// Link adds a link to this drive on the site, good until the car is
	// due plus an hour. It needs PUBLIC_URL.
	Link bool `json:"link"`
}

const (
	// A drive is announced near its start or not at all: a destination
	// picked half an hour in is a different errand.
	headsUpWindow = 10 * time.Minute
	// How long the car gets to work out an arrival time before the message
	// goes without one.
	headsUpWait = 2 * time.Minute
	// A link outlives the expected arrival by this much.
	headsUpLinger = time.Hour
)

// leaving is one car's drive as far as these messages need it. It is only
// touched from the car's reading handler.
type leaving struct {
	driving  bool
	started  time.Time
	from     *Place
	dest     *position
	destName string
	minutes  *float64
	sent     map[int64]bool
}

// reading takes one reading and reports whether a drive is under way that
// may still be announced.
func (l *leaving) reading(field string, payload []byte, prev *position, places []Place, now time.Time) bool {
	switch field {
	case "Gear":
		driving := string(payload) != `"ShiftStateP"` && string(payload) != "null"
		if driving && !l.driving {
			l.started, l.sent, l.from = now, map[int64]bool{}, nil
			if prev != nil {
				l.from = placeAt(places, prev.Lat, prev.Lon)
			}
		}
		l.driving = driving
	case "DestinationLocation":
		l.dest = nil
		if p, ok := parsePosition(payload); ok {
			l.dest = &p
		}
	case "DestinationName":
		l.destName = ""
		_ = json.Unmarshal(payload, &l.destName)
	case "MinutesToArrival":
		l.minutes = nil
		var m float64
		if json.Unmarshal(payload, &m) == nil && m > 0 {
			l.minutes = &m
		}
	}
	return l.driving && now.Sub(l.started) <= headsUpWindow
}

// due reports whether a message should go out now, and to where the car is
// headed as the message will name it.
func (l *leaving) due(h HeadsUp, places []Place, now time.Time) (to string, ok bool) {
	if l.sent[h.ID] || (h.From == nil && h.To == nil) {
		return "", false
	}
	if h.From != nil && (l.from == nil || l.from.ID != *h.From) {
		return "", false
	}
	to = l.destName
	if h.To != nil {
		if l.dest == nil {
			return "", false
		}
		target := placeAt(places, l.dest.Lat, l.dest.Lon)
		if target == nil || target.ID != *h.To {
			return "", false
		}
		to = target.Name
	}
	// With a destination the car soon has an arrival time worth waiting
	// for; without one there is nothing to wait for.
	if l.dest != nil && l.minutes == nil && now.Sub(l.started) < headsUpWait {
		return "", false
	}
	return to, true
}

// headsUpText is the message as sent: the owner's words, then the arrival
// when it is known, then the link when there is one.
func headsUpText(lang string, h HeadsUp, from, to string, minutes *float64, now time.Time, link string) string {
	text := strings.NewReplacer("{from}", cmp.Or(from, say("headsup.somewhere").in(lang)), "{to}", cmp.Or(to, say("headsup.destination").in(lang))).Replace(h.Message)
	if minutes != nil {
		at := now.Add(time.Duration(*minutes * float64(time.Minute))).Format(say("clock.layout").in(lang))
		text += " " + say("headsup.arriving", "time", at, "minutes", strconv.Itoa(int(*minutes+0.5))).in(lang)
	}
	if link != "" {
		text += " " + link
	}
	return text
}

// headsUps loads every message the owner has set up.
func (a *api) headsUps(ctx context.Context) ([]HeadsUp, error) {
	rows, err := a.pool.Query(ctx, `SELECT id, name, url, topic, from_place, to_place, message, link FROM heads_up ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HeadsUp{}
	for rows.Next() {
		var h HeadsUp
		if err := rows.Scan(&h.ID, &h.Name, &h.URL, &h.Topic, &h.From, &h.To, &h.Message, &h.Link); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// announce sends whichever messages the drive under way calls for.
func (a *api) announce(ctx context.Context, l *leaving, places []Place, now time.Time) {
	rules, err := a.headsUps(ctx)
	if err != nil {
		slog.Error("heads up", "err", err)
		return
	}
	for _, h := range rules {
		to, ok := l.due(h, places, now)
		if !ok {
			continue
		}
		l.sent[h.ID] = true
		from := ""
		if l.from != nil {
			from = l.from.Name
		}
		link := ""
		if h.Link {
			link = a.liveLink(ctx, l.started, l.minutes, now)
		}
		text := headsUpText(a.lang(ctx), h, from, to, l.minutes, now, link)
		go func() { _ = post(context.WithoutCancel(ctx), h.URL, h.Topic, text) }()
	}
}

// liveLink makes a share link for the drive under way. Unlike a link the
// owner makes by hand, it reaches past the present, to the expected arrival
// and a little after, so the person waiting can see the drive come in.
func (a *api) liveLink(ctx context.Context, started time.Time, minutes *float64, now time.Time) string {
	base := strings.TrimRight(os.Getenv("PUBLIC_URL"), "/")
	if base == "" {
		return ""
	}
	until := now.Add(headsUpLinger)
	if minutes != nil {
		until = until.Add(time.Duration(*minutes * float64(time.Minute)))
	}
	raw := make([]byte, 24)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	if _, err := a.db.Exec(ctx, `INSERT INTO shares (token, from_ts, to_ts, expires) VALUES ($1, $2, $3, $3)`, token, started.Add(-time.Minute), until); err != nil {
		slog.Error("heads up link", "err", err)
		return ""
	}
	return base + "/s/" + token + "/"
}

// handleHeadsUps serves GET /api/headsup.
func (a *api) handleHeadsUps(w http.ResponseWriter, r *http.Request) {
	out, err := a.headsUps(r.Context())
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, out)
}

// handleSaveHeadsUp serves POST /api/headsup: a new message, or with an id
// a change to that one.
func (a *api) handleSaveHeadsUp(w http.ResponseWriter, r *http.Request) {
	var h HeadsUp
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&h); err != nil {
		a.refuse(w, r, http.StatusBadRequest, say("error.request"))
		return
	}
	h.Name, h.URL, h.Topic, h.Message = strings.TrimSpace(h.Name), strings.TrimSpace(h.URL), strings.TrimSpace(h.Topic), strings.TrimSpace(h.Message)
	to, err := url.Parse(h.URL)
	switch {
	case h.Name == "" || len(h.Name) > 80:
		a.refuse(w, r, http.StatusBadRequest, say("headsup.noName"))
	case err != nil || (to.Scheme != "http" && to.Scheme != "https") || to.Host == "" || len(h.URL) > 2000:
		a.refuse(w, r, http.StatusBadRequest, say("headsup.badURL"))
	case h.Message == "" || len(h.Message) > 500:
		a.refuse(w, r, http.StatusBadRequest, say("headsup.badMessage"))
	case h.From == nil && h.To == nil:
		a.refuse(w, r, http.StatusBadRequest, say("headsup.noPlace"))
	case len(h.Topic) > 100:
		a.refuse(w, r, http.StatusBadRequest, say("headsup.longTopic"))
	default:
		if h.ID != 0 {
			_, err = a.pool.Exec(r.Context(), `UPDATE heads_up SET name = $1, url = $2, topic = $3, from_place = $4, to_place = $5, message = $6, link = $7 WHERE id = $8`, h.Name, h.URL, h.Topic, h.From, h.To, h.Message, h.Link, h.ID)
		} else {
			err = a.pool.QueryRow(r.Context(), `INSERT INTO heads_up (name, url, topic, from_place, to_place, message, link) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, h.Name, h.URL, h.Topic, h.From, h.To, h.Message, h.Link).Scan(&h.ID)
		}
		if err != nil {
			a.refuse(w, r, http.StatusBadRequest, say("headsup.placeGone"))
			return
		}
		writeJSON(w, h)
	}
}

// handleDropHeadsUp serves DELETE /api/headsup/{id}.
func (a *api) handleDropHeadsUp(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if _, err := a.pool.Exec(r.Context(), `DELETE FROM heads_up WHERE id = $1`, id); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTryHeadsUp serves POST /api/headsup/{id}/test: sends the message as
// it would read for a drive arriving in 25 minutes, and says how it went.
func (a *api) handleTryHeadsUp(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rules, _ := a.headsUps(r.Context())
	places, _ := a.places(r.Context())
	name := func(id *int64) string {
		for _, p := range places {
			if id != nil && p.ID == *id {
				return p.Name
			}
		}
		return ""
	}
	for _, h := range rules {
		if h.ID != id {
			continue
		}
		minutes, lang := 25.0, a.lang(r.Context())
		if err := post(r.Context(), h.URL, h.Topic, say("headsup.testMark").in(lang)+" "+headsUpText(lang, h, name(h.From), name(h.To), &minutes, time.Now(), "")); err != nil {
			a.refuse(w, r, http.StatusBadGateway, say("headsup.notTaken", "reason", err.in(lang)))
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}
