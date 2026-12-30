package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// The car's automatic navigation picks a destination of its own when the
// driver gets in, and that replaces one sent earlier. The last destination
// sent is therefore remembered until the car reaches it, and sent once more
// if the car swaps it out before the drive is under way.

const (
	sentKey = "lastSent"
	// sentLife is how long a sent destination is still meant.
	sentLife = 12 * time.Hour
	// sentSettle is how long the car may keep reporting its old destination
	// after a new one is sent.
	sentSettle = 20 * time.Second
	// sentNear is how close two positions are to count as the same place.
	sentNear = 300
	// driveStart is how far into a drive a changed destination is still
	// taken for the car's doing. Later, the driver chose it.
	driveStart = 3 * time.Minute
)

// sentRecord is the last destination sent and whether it has been repeated.
type sentRecord struct {
	Req    SendRequest `json:"req"`
	At     time.Time   `json:"at"`
	Resent bool        `json:"resent"`
}

type holdAction int

const (
	holdKeep   holdAction = iota // nothing to do
	holdForget                   // the destination is reached, stale, or given up by the driver
	holdResend                   // the car replaced it: send it again
)

// holdDecision says what to do when the car reports a destination. to is
// where the car now says it is headed, nil when it has none; car is where
// the car is, nil if unknown; parked and gearAt are its gear and when that
// last changed.
func holdDecision(rec sentRecord, now time.Time, to, car *position, parked bool, gearAt time.Time) holdAction {
	switch {
	case now.Sub(rec.At) > sentLife:
		return holdForget
	case car != nil && meters(car.Lat, car.Lon, rec.Req.Lat, rec.Req.Lon) <= sentNear:
		return holdForget
	case to != nil && meters(to.Lat, to.Lon, rec.Req.Lat, rec.Req.Lon) <= sentNear:
		return holdKeep
	case now.Sub(rec.At) < sentSettle:
		return holdKeep
	case rec.Resent:
		// One repeat only: after that the car, or its driver, wins.
		return holdForget
	case parked || now.Sub(gearAt) <= driveStart:
		return holdResend
	}
	return holdForget
}

var holdMu sync.Mutex

// remember keeps a destination that was just sent.
func (a *api) remember(ctx context.Context, req SendRequest) {
	a.saveSent(ctx, &sentRecord{Req: req, At: time.Now()})
}

func (a *api) saveSent(ctx context.Context, rec *sentRecord) {
	if rec == nil {
		if _, err := a.db.Exec(ctx, `DELETE FROM settings WHERE key = $1`, a.key(sentKey)); err != nil {
			slog.Error("forget sent destination", "err", err)
		}
		return
	}
	text, _ := json.Marshal(rec)
	if _, err := a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, a.key(sentKey), string(text)); err != nil {
		slog.Error("store sent destination", "err", err)
	}
}

// hold reacts to the car reporting where it is headed, or that it is headed
// nowhere: a destination sent earlier that the car has replaced goes to the
// car once more.
func (a *api) hold(ctx context.Context, to, car *position) {
	holdMu.Lock()
	defer holdMu.Unlock()
	var text string
	var rec sentRecord
	if a.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, a.key(sentKey)).Scan(&text) != nil || json.Unmarshal([]byte(text), &rec) != nil {
		return
	}
	var gear string
	var gearAt time.Time
	_ = a.db.QueryRow(ctx, `SELECT value #>> '{}', ts FROM readings WHERE field = 'Gear' ORDER BY ts DESC LIMIT 1`).Scan(&gear, &gearAt)
	switch holdDecision(rec, time.Now(), to, car, gear == "ShiftStateP" || gear == "", gearAt) {
	case holdForget:
		a.saveSent(ctx, nil)
	case holdResend:
		rec.Resent = true
		a.saveSent(ctx, &rec)
		err := a.toSender(ctx, "/send", rec.Req)
		slog.Info("sent a replaced destination again", "err", err)
		if err == nil {
			a.notify(ctx, say("alert.resent"))
		}
	}
}
