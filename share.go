package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Share is a link that shows the drives of one time range to anyone who
// has it, without signing in, until it expires or is revoked.
type Share struct {
	// vin is the car the link shows.
	vin     string
	Token   string    `json:"token"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Expires time.Time `json:"expires"`
}

// dropExpired deletes the car's links that no longer work.
func (a *api) dropExpired(ctx context.Context) {
	if _, err := a.db.Exec(ctx, `DELETE FROM shares WHERE expires <= now()`); err != nil {
		slog.Error("expired links", "err", err)
	}
}

// handleShares serves GET /api/shares: the links that still work.
func (a *api) handleShares(w http.ResponseWriter, r *http.Request) {
	a.dropExpired(r.Context())
	rows, err := a.db.Query(r.Context(), `SELECT token, from_ts, to_ts, expires FROM shares WHERE expires > now() ORDER BY expires`)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		var s Share
		if rows.Scan(&s.Token, &s.From, &s.To, &s.Expires) == nil {
			out = append(out, s)
		}
	}
	writeJSON(w, out)
}

// handleShare serves POST /api/shares: {"from": ..., "to": ..., "days": 7}
// makes a link for the drives in that range. The range is fixed when the
// link is made and cannot reach past the present, so a link never shows
// drives made after it was shared.
func (a *api) handleShare(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From time.Time `json:"from"`
		To   time.Time `json:"to"`
		Days int       `json:"days"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.From.IsZero() || !in.To.After(in.From) || in.Days < 1 || in.Days > 30 {
		http.Error(w, "a share needs from, to and days (1 to 30)", http.StatusBadRequest)
		return
	}
	if now := time.Now(); in.To.After(now) {
		in.To = now
	}
	a.dropExpired(r.Context())
	raw := make([]byte, 24)
	rand.Read(raw)
	s := Share{Token: hex.EncodeToString(raw), From: in.From, To: in.To, Expires: time.Now().AddDate(0, 0, in.Days)}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO shares (token, from_ts, to_ts, expires) VALUES ($1, $2, $3, $4)`, s.Token, s.From, s.To, s.Expires); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, s)
}

// handleRevoke serves DELETE /api/shares/{token}.
func (a *api) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if _, err := a.db.Exec(r.Context(), `DELETE FROM shares WHERE token = $1`, r.PathValue("token")); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type shareKey struct{}

func contextWith(r *http.Request, s Share) context.Context {
	return context.WithValue(r.Context(), shareKey{}, s)
}

// shared serves /s/{token}/..., the only part of the site reachable without
// signing in. A valid link gets the page, its files, map tiles and the
// drives of the shared range; nothing else of the API exists under it, so
// the car's position now, the places list and every write stay private.
func (g garage) shared(pages fs.FS, maps *tiles) http.Handler {
	inner := http.NewServeMux()
	inner.HandleFunc("GET /api/drives", func(w http.ResponseWriter, r *http.Request) {
		s := r.Context().Value(shareKey{}).(Share)
		a := g.byVIN(s.vin)
		if a == nil {
			http.NotFound(w, r)
			return
		}
		// A label is the owner's note to self, and who drove is the
		// household's business: neither is part of the route.
		a.writeDrives(w, r, s.From, s.To, func(d *Drive) { d.Label, d.Driver = "", "" })
	})
	inner.HandleFunc("GET /api/", http.NotFound)
	inner.HandleFunc("GET /tiles/{z}/{x}/{y}", maps.handle)
	inner.HandleFunc("GET /lang/index.json", handleLanguages)
	inner.Handle("GET /", http.FileServerFS(pages))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, rest, found := strings.Cut(strings.TrimPrefix(r.URL.Path, "/s/"), "/")
		var s Share
		if len(token) != 48 || g[0].pool.QueryRow(r.Context(), `SELECT token, from_ts, to_ts, expires, vin FROM shares WHERE token = $1 AND expires > now()`, token).Scan(&s.Token, &s.From, &s.To, &s.Expires, &s.vin) != nil {
			g[0].refuse(w, r, http.StatusNotFound, say("share.gone"))
			return
		}
		if !found {
			// The page's files are addressed relative to the link.
			http.Redirect(w, r, "/s/"+token+"/", http.StatusFound)
			return
		}
		// A shared page must not be kept by caches past the link's life.
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex")
		r2 := r.Clone(contextWith(r, s))
		r2.URL.Path = "/" + rest
		r2.URL.RawPath = ""
		inner.ServeHTTP(w, r2)
	})
}
