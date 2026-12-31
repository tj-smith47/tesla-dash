package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Working drives out of raw readings takes longer the longer the range, so
// each finished drive is stored once in drive_summaries, and each finished
// day's battery estimate in health_days. Both are only ever a shortcut: they
// hold what the readings say up to some moment, the time after it is worked
// out when asked, and dropping them loses nothing.
//
// The stored drives of a car always run from its first reading without a
// hole. Whatever makes some of them wrong therefore deletes every one from
// that moment on, and the next request stores them again.

const (
	// summaryFormat goes up with any change to how readings are cut into
	// drives or days, or to what is stored of them. Rows stored under
	// another number are dropped and made again.
	summaryFormat = 1
	// A drive is stored once it is this old. Readings are stamped as they
	// arrive, so by then all of its own are in.
	settled = time.Hour
	// A range longer than any month is served without loading every position
	// in it.
	longRange = 32 * 24 * time.Hour
	// How far a thinned track may stray from the recorded one.
	thinMeters = 10
)

// summarizing lets one request at a time store drives. The others wait and
// find them there.
//
// ponytail: one lock for all cars, so a car's first build, some seconds per
// year of driving, holds up the others. Use one per car if that is felt.
var summarizing sync.Mutex

// timeIndex makes the index that finds readings by time alone. Built beside
// the site instead of with the tables, because an ordinary build on a large
// database stops readings from being stored until it is done.
func timeIndex(ctx context.Context, db *pgxpool.Pool) error {
	var valid bool
	if err := db.QueryRow(ctx, `SELECT coalesce((SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass('readings_vin_ts')), false)`).Scan(&valid); err != nil || valid {
		return err
	}
	// A build that was interrupted leaves an index that is never used.
	if _, err := db.Exec(ctx, `DROP INDEX CONCURRENTLY IF EXISTS readings_vin_ts`); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `CREATE INDEX CONCURRENTLY readings_vin_ts ON readings (vin, ts)`)
	return err
}

// forget drops what is stored about a car that a reading added at since can
// have changed: the drives that ended after it, or so shortly before that it
// may belong to them, and the days from its own on.
func forget(ctx context.Context, tx pgx.Tx, vin string, since time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM drive_summaries WHERE vin = $1 AND stop >= $2`, vin, since.Add(-stopGap-destinationLag)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM health_days WHERE vin = $1 AND day >= $2::timestamptz::date`, vin, since)
	return err
}

// summarize stores the drives and days that have finished since it last ran.
// The first time that is the whole history, taken a month at a time so that
// only a month of positions is in memory.
func (a *api) summarize(ctx context.Context) error {
	summarizing.Lock()
	defer summarizing.Unlock()
	for {
		if more, err := a.summarizeMonth(ctx); err != nil || !more {
			return err
		}
	}
}

func (a *api) summarizeMonth(ctx context.Context) (more bool, err error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A restore takes the same lock before it drops what it made wrong, so
	// nothing worked out from the readings before it can be stored after it.
	if _, err := tx.Exec(ctx, `LOCK TABLE summarized IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return false, err
	}
	var had, zone string
	var seen, newest int64
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT format FROM summarized), ''), coalesce((SELECT seen FROM summarized), 0), current_setting('TimeZone')`).Scan(&had, &seen, &zone); err != nil {
		return false, err
	}
	if err := a.pool.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM readings`).Scan(&newest); err != nil {
		return false, err
	}
	// Days are the database's days, so they are only good in its time zone.
	format := fmt.Sprint(summaryFormat, " ", zone)
	if had != format {
		if err := forget(ctx, tx, a.vin, time.Unix(0, 0)); err != nil {
			return false, err
		}
	} else {
		// Readings added since with a time already covered.
		var late *time.Time
		if err := tx.QueryRow(ctx, `WITH added AS MATERIALIZED (SELECT ts FROM readings WHERE id > $1)
			SELECT min(ts) FROM added WHERE ts < greatest((SELECT max(stop) FROM drive_summaries), (SELECT max(day) + 1 FROM health_days))`, seen).Scan(&late); err != nil {
			return false, err
		}
		if late != nil {
			if err := forget(ctx, tx, a.vin, *late); err != nil {
				return false, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO summarized (format, seen) VALUES ($1, $2) ON CONFLICT (vin) DO UPDATE SET format = EXCLUDED.format, seen = EXCLUDED.seen`, format, newest); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO health_days (day, range, capacity) `+healthDays, healthMinLevel, settled.Seconds()); err != nil {
		return false, err
	}

	var from *time.Time
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT max(stop) + interval '1 microsecond' FROM drive_summaries),
		(SELECT ts FROM readings WHERE field = 'Location' ORDER BY ts LIMIT 1))`).Scan(&from); err != nil {
		return false, err
	}
	until := time.Now().Add(-settled)
	for to := from; from != nil && to.Before(until); {
		next := to.AddDate(0, 1, 0)
		if next.After(until) {
			next = until
		}
		to = &next
		drives, err := a.cut(ctx, *from, *to)
		if err != nil {
			return false, err
		}
		// The last drive may go on past the end of the month, so it waits for
		// one after it. With no other, the month is made longer.
		if len(drives) < 2 {
			continue
		}
		for _, d := range drives[:len(drives)-1] {
			track, _ := json.Marshal(thin(d.Track))
			d.Track = nil
			if _, err := tx.Exec(ctx, `INSERT INTO drive_summaries (start, stop, estimated, heading, drive, track) VALUES ($1, $2, $3, $4, $5, $6)`, d.Start, d.End, d.Estimated, d.Heading, d, track); err != nil {
				return false, err
			}
		}
		more = to.Before(until)
		break
	}
	return more, tx.Commit(ctx)
}

// thin leaves out the points of a track that its line passes within
// thinMeters of. A point where the flags change always stays, so the flags
// of each one left still describe the whole stretch that ends at it.
func thin(track [][4]float64) [][4]float64 {
	keep := make([]bool, len(track))
	var split func(a, b int)
	split = func(a, b int) {
		far, at := float64(thinMeters), 0
		for i := a + 1; i < b; i++ {
			if m := offLine(track[a], track[b], track[i]); m > far {
				far, at = m, i
			}
		}
		if at > 0 {
			keep[at] = true
			split(a, at)
			split(at, b)
		}
	}
	start := 0
	for i := range track {
		if i == 0 || i == len(track)-1 || track[i+1][3] != track[i][3] {
			keep[i] = true
			split(start, i)
			start = i
		}
	}
	out := [][4]float64{}
	for i, p := range track {
		if keep[i] {
			// Five decimals are about a meter.
			p[1], p[2] = math.Round(p[1]*1e5)/1e5, math.Round(p[2]*1e5)/1e5
			out = append(out, p)
		}
	}
	return out
}

// offLine is how far p is from the straight line between a and b, in meters.
func offLine(a, b, p [4]float64) float64 {
	const perDegree = 6371000 * math.Pi / 180
	east := perDegree * math.Cos(a[1]*math.Pi/180)
	bx, by := (b[2]-a[2])*east, (b[1]-a[1])*perDegree
	px, py := (p[2]-a[2])*east, (p[1]-a[1])*perDegree
	if l := bx*bx + by*by; l > 0 {
		t := min(max((px*bx+py*by)/l, 0), 1)
		px, py = px-t*bx, py-t*by
	}
	return math.Hypot(px, py)
}

// whole picks the stored drives that lie in a range whole.
const whole = ` FROM drive_summaries WHERE start >= $1 AND stop < $2 ORDER BY start`

// span finds the drives between from and to: the stored ones, without their
// tracks, and around them, worked out now, what the range cuts through and
// what is too new to be stored.
func (a *api) span(ctx context.Context, from, to time.Time) (before, stored, after []Drive, err error) {
	if err := a.summarize(ctx); err != nil {
		return nil, nil, nil, err
	}
	rows, err := a.db.Query(ctx, `SELECT drive, start, stop, estimated, heading`+whole, from, to)
	if err != nil {
		return nil, nil, nil, err
	}
	stored, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (d Drive, err error) {
		var start, end time.Time
		// Reading the drive clears all of d, so it comes first.
		err = row.Scan(&d, &start, &end, &d.Estimated, &d.Heading)
		// In the server's time zone, like a drive worked out now.
		d.Start, d.End = start, end
		return d, err
	})
	if err == nil && len(stored) > 0 {
		if before, err = a.cut(ctx, from, stored[0].Start); err != nil {
			return nil, nil, nil, err
		}
		from = stored[len(stored)-1].End.Add(time.Microsecond)
	}
	if err == nil {
		after, err = a.cut(ctx, from, to)
	}
	return before, stored, after, err
}

// summaries gives the drives between from and to without their tracks. Its
// cost grows with the number of drives and not with the readings behind
// them, so it is the way to ask about any range that can be long.
func (a *api) summaries(ctx context.Context, from, to time.Time) ([]Drive, error) {
	before, stored, after, err := a.span(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := append(append(append([]Drive{}, before...), stored...), after...)
	for i := range out {
		out[i].Track = [][4]float64{}
	}
	return out, a.dress(ctx, out)
}

// monthly hands over the drives between from and to with their whole
// tracks, about a month at a time.
func (a *api) monthly(ctx context.Context, from, to time.Time, each func([]Drive) error) error {
	if err := a.summarize(ctx); err != nil {
		return err
	}
	// Just after a stored drive is a moment that cuts through none.
	rows, err := a.db.Query(ctx, `SELECT max(stop) + interval '1 microsecond' FROM drive_summaries WHERE stop >= $1 AND stop < $2 GROUP BY date_trunc('month', stop) ORDER BY 1`, from, to)
	if err != nil {
		return err
	}
	cuts, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return err
	}
	for _, until := range append(cuts, to) {
		drives, err := a.drives(ctx, from, until)
		if err != nil {
			return err
		}
		if err := each(drives); err != nil {
			return err
		}
		from = until
	}
	return nil
}

// cutShort ends an answer that failed after part of it was sent, so that the
// browser sees a broken download and not a complete, shorter file.
func cutShort(what string, err error) {
	slog.Error("answer cut short", "what", what, "err", err)
	panic(http.ErrAbortHandler)
}

// writeDrives answers with the drives between from and to as JSON, each
// after change has had it. Over longRange their tracks are thinned and sent
// as they are read.
func (a *api) writeDrives(w http.ResponseWriter, r *http.Request, from, to time.Time, change func(*Drive)) {
	ctx := r.Context()
	fail := func() { http.Error(w, "database error", http.StatusInternalServerError) }
	if to.Sub(from) <= longRange {
		drives, err := a.drives(ctx, from, to)
		if err != nil {
			fail()
			return
		}
		for i := range drives {
			change(&drives[i])
		}
		writeJSON(w, append([]Drive{}, drives...))
		return
	}
	before, stored, after, err := a.span(ctx, from, to)
	if err != nil {
		fail()
		return
	}
	drives := slices.Concat(before, stored, after)
	if err := a.dress(ctx, drives); err != nil {
		fail()
		return
	}
	rows, err := a.db.Query(ctx, `SELECT start, track`+whole, from, to)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "application/json")
	out := json.NewEncoder(w)
	for i := range drives {
		sep := ","
		if i == 0 {
			sep = "["
		}
		_, _ = w.Write([]byte(sep))
		d := &drives[i]
		change(d)
		if i < len(before) || i >= len(before)+len(stored) {
			d.Track = thin(d.Track)
			err = out.Encode(d)
		} else {
			var start time.Time
			var track json.RawMessage
			if !rows.Next() {
				cutShort("drives", fmt.Errorf("stored drives changed meanwhile: %w", rows.Err()))
			}
			if err = rows.Scan(&start, &track); err == nil && !start.Equal(d.Start) {
				err = fmt.Errorf("stored drives changed meanwhile")
			}
			if err == nil {
				err = out.Encode(struct {
					*Drive
					Track json.RawMessage `json:"track"`
				}{d, track})
			}
		}
		if err != nil {
			cutShort("drives", err)
		}
	}
	if len(drives) == 0 {
		_, _ = w.Write([]byte("["))
	}
	_, _ = w.Write([]byte("]\n"))
}
