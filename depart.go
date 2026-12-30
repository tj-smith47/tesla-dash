package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// departKey is the setting holding when the planned trip leaves.
const departKey = "planDepart"

// departLead is how long before leaving the car is made ready: climate on
// and the first stop on its screen.
const departLead = 30 * time.Minute

// Depart is when the planned trip leaves; At is null when no time is set.
type Depart struct {
	At *time.Time `json:"at"`
}

func (a *api) depart(ctx context.Context) *time.Time {
	var raw string
	if a.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, a.key(departKey)).Scan(&raw) != nil {
		return nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil
	}
	return &at
}

// handleDepart serves GET and PUT /api/plan/depart. {"at": null} clears
// the time.
func (a *api) handleDepart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodPut {
		var in Depart
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&in); err != nil {
			http.Error(w, `body must be {"at": time or null}`, http.StatusBadRequest)
			return
		}
		var err error
		switch {
		case in.At == nil:
			_, err = a.db.Exec(ctx, `DELETE FROM settings WHERE key = $1`, a.key(departKey))
		case in.At.Before(time.Now()):
			http.Error(w, "That time has passed", http.StatusBadRequest)
			return
		default:
			_, err = a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, a.key(departKey), in.At.UTC().Format(time.RFC3339))
		}
		if err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, Depart{At: a.depart(ctx)})
}

// watchDeparture makes the car ready departLead before the planned trip
// leaves, once.
func (a *api) watchDeparture(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		at := a.depart(ctx)
		if at == nil || time.Now().Before(at.Add(-departLead)) {
			continue
		}
		// Cleared before acting: a failure must not repeat every tick.
		if _, err := a.db.Exec(ctx, `DELETE FROM settings WHERE key = $1`, a.key(departKey)); err != nil {
			slog.Error("departure", "err", err)
			continue
		}
		// The site was down across the whole window: the trip has left.
		if time.Now().After(*at) {
			continue
		}
		message := a.makeReady(ctx, *at)
		slog.Info("departure", "message", message)
		if a.alertURL != "" {
			notify(ctx, a.alertURL, a.named(message))
		}
	}
}

// makeReady turns the climate on and puts the trip's first stop on the
// car's screen, and says what happened.
func (a *api) makeReady(ctx context.Context, at time.Time) string {
	message := "Leaving in " + fmt.Sprint(int(time.Until(at).Minutes()+0.5)) + " minutes" + ". "
	if err := a.toSender(ctx, "/command", CommandRequest{Action: "climate_on"}); err != nil {
		message += "Climate could not be turned on. "
	} else {
		message += "Climate is on. "
	}
	a.addCharging(ctx)
	stops, err := a.plan(ctx)
	if err != nil {
		return message + "The trip could not be read."
	}
	first := next(stops)
	if first == nil {
		return message + "The trip has no stops."
	}
	if err := a.sendStop(ctx, first); err != nil {
		return message + "Could not send " + first.Name + " to the car. Send it from the Plan tab."
	}
	return message + first.Name + " is on the car's screen."
}
