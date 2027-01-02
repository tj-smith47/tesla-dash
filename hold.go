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
// sent is therefore remembered until the car reaches it, and sent again each
// time the car swaps it out before the drive is under way. A drive that is
// broken off near its start (back inside for something forgotten) begins
// again with the car picking its own destination, so one repeat is not enough.

const (
	// holdKey is the switch for all of this, on unless the owner turns it off.
	holdKey = "holdDestination"
	sentKey = "lastSent"
	// sentLife is how long a sent destination is still meant.
	sentLife = 12 * time.Hour
	// sentSettle is how long the car may keep reporting its old destination
	// after a new one is sent.
	sentSettle = 20 * time.Second
	// sentNear is how close two positions are to count as the same place.
	sentNear = 300
	// driveStart is how far into a drive a changed destination is still
	// taken for the car's doing when it is not known where the car was when
	// the destination was sent. Later, the driver chose it.
	driveStart = 3 * time.Minute
	// underWay is how far from where the destination was sent the car has
	// to be before a changed destination is taken for the driver's choice.
	underWay = 800
	// maxResends stops a car and a site that keep replacing each other's
	// destination; a driver who picks another one near the start gives up
	// on the sent one this way too.
	maxResends = 10
)

// sentRecord is the last destination sent, where the car was then, and how
// often it has been repeated.
type sentRecord struct {
	Req  SendRequest `json:"req"`
	At   time.Time   `json:"at"`
	From *position   `json:"from,omitempty"`
	// Last is when it last went to the car, At until it is repeated.
	Last    time.Time `json:"last,omitzero"`
	Resends int       `json:"resends,omitempty"`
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
	case now.Sub(rec.At) < sentSettle || now.Sub(rec.Last) < sentSettle:
		return holdKeep
	case rec.Resends >= maxResends:
		return holdForget
	case parked:
		return holdResend
	case rec.From != nil && car != nil:
		if meters(car.Lat, car.Lon, rec.From.Lat, rec.From.Lon) <= underWay {
			return holdResend
		}
	case now.Sub(gearAt) <= driveStart:
		return holdResend
	}
	return holdForget
}

var holdMu sync.Mutex

// remember keeps a destination that was just sent.
func (a *api) remember(ctx context.Context, req SendRequest) {
	if !a.setting(ctx, holdKey) {
		a.saveSent(ctx, nil)
		return
	}
	rec := sentRecord{Req: req, At: time.Now()}
	var from position
	var text string
	if a.db.QueryRow(ctx, `SELECT value::text FROM readings WHERE field = 'Location' ORDER BY ts DESC LIMIT 1`).Scan(&text) == nil && json.Unmarshal([]byte(text), &from) == nil && (from.Lat != 0 || from.Lon != 0) {
		rec.From = &from
	}
	a.saveSent(ctx, &rec)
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
	if !a.setting(ctx, holdKey) {
		a.saveSent(ctx, nil)
		return
	}
	var gear string
	var gearAt time.Time
	_ = a.db.QueryRow(ctx, `SELECT value #>> '{}', ts FROM readings WHERE field = 'Gear' ORDER BY ts DESC LIMIT 1`).Scan(&gear, &gearAt)
	switch holdDecision(rec, time.Now(), to, car, gear == "ShiftStateP" || gear == "", gearAt) {
	case holdForget:
		a.saveSent(ctx, nil)
	case holdResend:
		rec.Resends++
		rec.Last = time.Now()
		a.saveSent(ctx, &rec)
		err := a.toSender(ctx, "/send", rec.Req)
		slog.Info("sent a replaced destination again", "times", rec.Resends, "err", err)
		// Said once: a drive broken off and begun again would repeat it.
		if err == nil && rec.Resends == 1 {
			a.notify(ctx, say("alert.resent"))
		}
	}
}
