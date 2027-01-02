package main

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// backupTables are the tables a backup carries besides the readings, each
// with the serial column to move past the restored rows, if it has one.
var backupTables = map[string]string{"places": "id", "settings": "", "labels": "", "drive_drivers": "", "saved_plans": ""}

// handleBackup serves GET /api/backup: everything the site has recorded, as
// gzipped JSON lines of {"table": ..., "row": {...}}.
func (a *api) handleBackup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="tesla-dash-`+time.Now().Format("2006-01-02")+`.ndjson.gz"`)
	zip := gzip.NewWriter(w)
	defer func() { _ = zip.Close() }()
	dump := func(table, query string) error {
		rows, err := a.pool.Query(r.Context(), query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row []byte
			if err := rows.Scan(&row); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(zip, `{"table":%q,"row":%s}`+"\n", table, row); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	for table := range backupTables {
		if err := dump(table, `SELECT to_jsonb(t) FROM `+table+` t`); err != nil {
			slog.Error("backup", "table", table, "err", err)
			return
		}
	}
	if err := dump("readings", `SELECT jsonb_build_object('vin', vin, 'ts', ts, 'field', field, 'value', value) FROM ONLY readings ORDER BY ts`); err != nil {
		slog.Error("backup", "table", "readings", "err", err)
	}
}

// reading is one row on its way into the readings table. VIN is empty for
// the car the file is being brought in for.
type reading struct {
	VIN   string          `json:"vin"`
	TS    time.Time       `json:"ts"`
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
}

// handleRestore serves POST /api/backup: a backup made by this site, or a
// CSV export from TeslaFi or of TeslaMate's positions table. Readings
// already present are left alone, so the same file can be sent twice.
func (a *api) handleRestore(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	in := bufio.NewReaderSize(http.MaxBytesReader(w, r.Body, 4<<30), 1<<16)
	var body io.Reader = in
	if magic, _ := in.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		zip, err := gzip.NewReader(in)
		if err != nil {
			a.refuse(w, r, http.StatusBadRequest, say("backup.badGzip"))
			return
		}
		body = zip
	}
	text := bufio.NewReaderSize(body, 1<<20)
	first, _ := text.Peek(1)

	// The whole database: a backup carries every car's readings.
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE incoming (vin text, ts timestamptz, field text, value jsonb) ON COMMIT DROP`); err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	// Rows for the small tables wait until the readings are in: the
	// connection can do nothing else while it is copying.
	var rest []tableRow
	var next func() (reading, error)
	if bytes.Equal(first, []byte("{")) {
		next = backupReadings(text, &rest)
	} else {
		next = csvReadings(text)
	}
	var failed *words
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"incoming"}, []string{"vin", "ts", "field", "value"}, pgx.CopyFromFunc(func() ([]any, error) {
		rd, err := next()
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.As(err, &failed) {
				failed = say("backup.unreadable")
			}
			return nil, nil
		}
		return []any{cmp.Or(rd.VIN, a.vin), rd.TS, rd.Field, []byte(rd.Value)}, nil
	}))
	if failed != nil {
		a.refuse(w, r, http.StatusBadRequest, failed)
		return
	}
	if err != nil {
		a.refuse(w, r, http.StatusBadRequest, say("backup.unreadable"))
		return
	}
	added, err := restored(ctx, tx)
	if err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	var fleet []string
	for _, car := range a.cars {
		fleet = append(fleet, car.vin)
	}
	other := 0
	for _, row := range rest {
		record, args := `$1::jsonb`, []any{[]byte(row.Row)}
		if slices.Contains(perDriveTables, row.Table) {
			// A backup from before these had a VIN does not say whose drive
			// it was; the readings, in place by now, do.
			record = `jsonb_build_object('vin', coalesce(` + droveAt(`($3::jsonb->>'start')::timestamptz`) + `, $2)) || $3::jsonb`
			args = []any{fleet, a.vin, []byte(row.Row)}
		}
		// The table name comes from the fixed list, never from the file.
		tag, err := tx.Exec(ctx, `INSERT INTO `+row.Table+` SELECT * FROM jsonb_populate_record(NULL::`+row.Table+`, `+record+`) ON CONFLICT DO NOTHING`, args...)
		if err != nil {
			a.refuse(w, r, http.StatusBadRequest, say("backup.badRow", "table", row.Table))
			return
		}
		other += int(tag.RowsAffected())
	}
	for table, serial := range backupTables {
		if serial != "" {
			if _, err := tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence($1, $2), (SELECT max(`+serial+`) FROM `+table+`))`, table, serial); err != nil {
				a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
				return
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		a.refuse(w, r, http.StatusInternalServerError, say("error.database"))
		return
	}
	done := say("backup.done", "readings", fmt.Sprint(added))
	if other > 0 {
		done = say("backup.doneAlso", "readings", fmt.Sprint(added), "other", fmt.Sprint(other))
	}
	_, _ = fmt.Fprint(w, done.in(a.lang(ctx)))
}

// restored moves the incoming readings that are new into place and drops
// what was stored about the time they are from, saying how many there were.
func restored(ctx context.Context, tx pgx.Tx) (added int, err error) {
	type part struct {
		VIN   string
		First time.Time
		Count int
	}
	rows, err := tx.Query(ctx, `WITH added AS (INSERT INTO readings (vin, ts, field, value) SELECT vin, ts, field, value FROM incoming i
			WHERE NOT EXISTS (SELECT FROM readings r WHERE r.vin = i.vin AND r.field = i.field AND r.ts = i.ts) RETURNING vin, ts)
		SELECT vin, min(ts), count(*) FROM added GROUP BY vin`)
	if err != nil {
		return 0, err
	}
	parts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[part])
	if err != nil || len(parts) == 0 {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE summarized IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return 0, err
	}
	for _, p := range parts {
		added += p.Count
		if err := forget(ctx, tx, p.VIN, p.First); err != nil {
			return 0, err
		}
	}
	return added, nil
}

// tableRow is one row of a small table, as a backup carries it.
type tableRow struct {
	Table string          `json:"table"`
	Row   json.RawMessage `json:"row"`
}

// backupReadings reads this site's own backup, handing back the readings one
// at a time and setting the rows of the other tables aside in rest.
func backupReadings(in *bufio.Reader, rest *[]tableRow) func() (reading, error) {
	lines := json.NewDecoder(in)
	return func() (reading, error) {
		for {
			var line tableRow
			if err := lines.Decode(&line); err != nil {
				if errors.Is(err, io.EOF) {
					return reading{}, io.EOF
				}
				return reading{}, say("backup.notBackup")
			}
			if line.Table == "readings" {
				var rd reading
				if json.Unmarshal(line.Row, &rd) != nil || rd.Field == "" || rd.TS.IsZero() || len(rd.Value) == 0 {
					return reading{}, say("backup.badReading")
				}
				return rd, nil
			}
			if _, known := backupTables[line.Table]; known {
				*rest = append(*rest, line)
			}
		}
	}
}

// csvReadings turns a CSV of positions into readings. It knows two layouts
// by their headers: TeslaFi's export (a "Date" column, miles, local time)
// and TeslaMate's positions table (a "date" column, kilometers, UTC).
//
// ponytail: brings in where the car was, its drives, battery, range and
// temperatures. Charging sessions are not rebuilt from either layout.
func csvReadings(in io.Reader) func() (reading, error) {
	rows := csv.NewReader(in)
	rows.FieldsPerRecord, rows.LazyQuotes, rows.ReuseRecord = -1, true, true
	header, err := rows.Read()
	col := map[string]int{}
	for i, name := range header {
		col[strings.TrimSpace(strings.TrimPrefix(name, "\ufeff"))] = i
	}
	_, teslafi := col["Date"]
	_, teslamate := col["date"]
	toMiles := 1.0
	if teslamate {
		toMiles = 1 / 1.609344
	}
	var queue []reading
	last := map[string]string{}
	return func() (reading, error) {
		if err != nil || (!teslafi && !teslamate) || col["latitude"] == 0 && col["longitude"] == 0 {
			return reading{}, say("backup.unknown")
		}
		for len(queue) == 0 {
			row, err := rows.Read()
			if err != nil {
				if errors.Is(err, io.EOF) {
					return reading{}, io.EOF
				}
				return reading{}, say("backup.badCSV")
			}
			get := func(name string) string {
				if i, ok := col[name]; ok && i < len(row) {
					if v := strings.TrimSpace(row[i]); v != "None" && v != "none" && v != "NULL" {
						return v
					}
				}
				return ""
			}
			var at time.Time
			if teslafi {
				at, err = time.ParseInLocation("2006-01-02 15:04:05", get("Date"), time.Local)
			} else {
				at, err = time.Parse("2006-01-02 15:04:05.999999", strings.TrimSuffix(get("date"), "+00"))
			}
			if err != nil {
				continue
			}
			// A value is written only when it changes, as the car reports.
			put := func(field, key, value string) {
				if value != "" && last[field] != key {
					last[field] = key
					queue = append(queue, reading{TS: at, Field: field, Value: json.RawMessage(value)})
				}
			}
			number := func(field, raw string, scale float64) {
				if v, err := strconv.ParseFloat(raw, 64); err == nil {
					s := strconv.FormatFloat(v*scale, 'f', -1, 64)
					put(field, s, s)
				}
			}
			gear := "P"
			if teslafi {
				if g := get("shift_state"); g != "" {
					gear = g
				}
			} else if get("drive_id") != "" {
				gear = "D"
			}
			if last["Gear"] != gear {
				// A drive starts and ends with a position of its own.
				delete(last, "Location")
			}
			put("Gear", gear, `"ShiftState`+gear+`"`)
			lat, errLat := strconv.ParseFloat(get("latitude"), 64)
			lon, errLon := strconv.ParseFloat(get("longitude"), 64)
			if errLat == nil && errLon == nil && (lat != 0 || lon != 0) {
				where := fmt.Sprintf(`{"latitude":%v,"longitude":%v}`, lat, lon)
				put("Location", where, where)
			}
			number("VehicleSpeed", get("speed"), toMiles)
			number("Odometer", get("odometer"), toMiles)
			number("BatteryLevel", get("battery_level"), 1)
			number("InsideTemp", get("inside_temp"), 1)
			number("OutsideTemp", get("outside_temp"), 1)
			if teslafi {
				number("RatedRange", get("battery_range"), 1)
			} else {
				number("RatedRange", get("rated_battery_range_km"), toMiles)
			}
		}
		rd := queue[0]
		queue = queue[1:]
		return rd, nil
	}
}
