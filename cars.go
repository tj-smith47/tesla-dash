package main

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// perCarTables hold a row per car: its readings, what is worked out from
// them (see summaries.go), its trip plan, its share links, and the labels and
// drivers set on its drives. Everything else (places, settings, saved plans)
// is shared.
var perCarTables = []string{"readings", "plan_stops", "shares", "summarized", "drive_summaries", "health_days", "labels", "drive_drivers"}

// perDriveTables hold what the owner set on a drive, by the drive's start.
// They had no VIN column at first.
var perDriveTables = []string{"labels", "drive_drivers"}

// droveAt finds which of the cars in $1 set off at a time: a drive starts at
// one of its positions.
func droveAt(start string) string {
	return `(SELECT r.vin FROM readings r WHERE r.vin = ANY($1) AND r.field = 'Location' AND r.ts = ` + start + ` LIMIT 1)`
}

var (
	perCar   = regexp.MustCompile(`\b(FROM|INTO|UPDATE|JOIN) (` + strings.Join(perCarTables, "|") + `)\b`)
	validVIN = regexp.MustCompile(`^[A-Za-z0-9]{1,17}$`)
)

// carDB is the database as one car sees it. The per-car tables are read and
// written through views that show only that car's rows and stamp new rows
// with its VIN, so every query is written as if there were one car and
// cannot reach another car's rows by leaving out a condition.
type carDB struct {
	*pgxpool.Pool
	vin string
}

// own points a query at the car's views.
func (d carDB) own(sql string) string {
	return perCar.ReplaceAllString(sql, `$1 "${2}_`+d.vin+`"`)
}

func (d carDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return d.Pool.Query(ctx, d.own(sql), args...)
}

func (d carDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return d.Pool.QueryRow(ctx, d.own(sql), args...)
}

func (d carDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return d.Pool.Exec(ctx, d.own(sql), args...)
}

// Begin starts a transaction that sees the same views.
func (d carDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return carTx{tx, d}, nil
}

type carTx struct {
	pgx.Tx
	d carDB
}

func (t carTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return t.Tx.Query(ctx, t.d.own(sql), args...)
}

func (t carTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.Tx.QueryRow(ctx, t.d.own(sql), args...)
}

func (t carTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return t.Tx.Exec(ctx, t.d.own(sql), args...)
}

// carViews makes the views for each car. Rows recorded before there was a
// VIN column belong to the first car, except what was set on a drive that
// another car made.
func carViews(ctx context.Context, db *pgxpool.Pool, vins []string) error {
	for _, table := range perDriveTables {
		if _, err := db.Exec(ctx, `UPDATE `+table+` t SET vin = coalesce(`+droveAt("t.start")+`, '') WHERE vin = ''`, vins); err != nil {
			return err
		}
	}
	for _, table := range perCarTables {
		if _, err := db.Exec(ctx, `UPDATE `+table+` SET vin = $1 WHERE vin = ''`, vins[0]); err != nil {
			return err
		}
		for _, vin := range vins {
			// A VIN is letters and digits, checked before it gets here.
			view := pgx.Identifier{table + "_" + vin}.Sanitize()
			if _, err := db.Exec(ctx, `CREATE OR REPLACE VIEW `+view+` AS SELECT * FROM `+table+` WHERE vin = '`+vin+`'`); err != nil {
				return err
			}
			if _, err := db.Exec(ctx, `ALTER VIEW `+view+` ALTER COLUMN vin SET DEFAULT '`+vin+`'`); err != nil {
				return err
			}
		}
	}
	return nil
}

// garage is every car the site follows. The first is the one shown until a
// device picks another.
type garage []*api

// pick returns the car a request is about: its number in the X-Car header
// or the car query parameter, counted from 0, else the first.
func (g garage) pick(r *http.Request) *api {
	which := r.Header.Get("X-Car")
	if which == "" {
		which = r.URL.Query().Get("car")
	}
	if n, err := strconv.Atoi(which); err == nil && n > 0 && n < len(g) {
		return g[n]
	}
	return g[0]
}

// each serves a route with the handler of whichever car the request names.
func (g garage) each(h func(*api, http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { h(g.pick(r), w, r) }
}

// byVIN returns the car with a VIN, or nil.
func (g garage) byVIN(vin string) *api {
	for _, a := range g {
		if a.vin == vin {
			return a
		}
	}
	return nil
}

// CarRef names one of the cars for the page's car chooser.
type CarRef struct {
	Name  string `json:"name"`
	Model string `json:"model"`
}

// key names a setting that each car has its own copy of. The first car
// keeps the plain name, which is what a one-car site has always used.
func (a *api) key(name string) string {
	if a.cars[0] == a {
		return name
	}
	return name + "." + a.vin
}
