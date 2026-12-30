// Command tesla-dash records a car's telemetry from MQTT into Postgres and serves
// the site that shows where the car went.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/jackc/pgx/v5/pgxpool"
)

const schema = `
CREATE TABLE IF NOT EXISTS readings (
	id    bigserial PRIMARY KEY,
	ts    timestamptz NOT NULL DEFAULT now(),
	field text NOT NULL,
	value jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS readings_field_ts ON readings (field, ts);
CREATE TABLE IF NOT EXISTS addresses (
	lat_e4 integer NOT NULL,
	lon_e4 integer NOT NULL,
	label  text NOT NULL,
	PRIMARY KEY (lat_e4, lon_e4)
);
CREATE TABLE IF NOT EXISTS places (
	id   bigserial PRIMARY KEY,
	name text NOT NULL,
	lat  double precision NOT NULL,
	lon  double precision NOT NULL
);
ALTER TABLE places ADD COLUMN IF NOT EXISTS alert boolean NOT NULL DEFAULT false;
ALTER TABLE places ADD COLUMN IF NOT EXISTS home boolean NOT NULL DEFAULT false;
ALTER TABLE places ADD COLUMN IF NOT EXISTS price double precision;
CREATE TABLE IF NOT EXISTS settings (
	key   text PRIMARY KEY,
	value text NOT NULL
);
CREATE TABLE IF NOT EXISTS saved_plans (
	name  text PRIMARY KEY,
	stops jsonb NOT NULL
);
CREATE TABLE IF NOT EXISTS shares (
	token   text PRIMARY KEY,
	from_ts timestamptz NOT NULL,
	to_ts   timestamptz NOT NULL,
	expires timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS plan_stops (
	id         bigserial PRIMARY KEY,
	position   integer NOT NULL,
	name       text NOT NULL,
	address    text NOT NULL DEFAULT '',
	lat        double precision NOT NULL,
	lon        double precision NOT NULL,
	sent_at    timestamptz,
	arrived_at timestamptz
);
ALTER TABLE plan_stops ADD COLUMN IF NOT EXISTS charge boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS labels (
	start timestamptz PRIMARY KEY,
	label text NOT NULL
);
`

//go:embed web
var web embed.FS

func env(key string) string {
	v := os.Getenv(key)
	if v == "" {
		slog.Error("missing environment variable", "name", key)
		os.Exit(2)
	}
	return v
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "sender" {
		runSender()
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, env("DATABASE_URL"))
	if err != nil {
		slog.Error("database config", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if _, err := db.Exec(ctx, schema); err != nil {
		slog.Error("database schema", "err", err)
		os.Exit(1)
	}

	// Trips were first counted from the place named Home; mark it once, so
	// the owner's later choice of home is not overridden at every start.
	if tag, err := db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('homeSeeded', 'true') ON CONFLICT DO NOTHING`); err == nil && tag.RowsAffected() == 1 {
		db.Exec(ctx, `UPDATE places SET home = true WHERE id = (SELECT id FROM places WHERE lower(name) = 'home' ORDER BY id LIMIT 1)`)
	}

	source := os.Getenv("TILES_SOURCE")
	if source == "" {
		source = "https://build.protomaps.com"
	}
	maps, err := newTiles(env("TILES_DIR"), source)
	if err != nil {
		slog.Error("tile archives", "err", err)
		os.Exit(1)
	}

	coverHistory(ctx, db, maps)
	if box := os.Getenv("TILES_COVER"); box != "" {
		go maps.coverBox(box)
	}

	a := &api{db: db, maps: maps, sender: os.Getenv("SENDER_URL"), alertURL: os.Getenv("ALERT_URL"), router: strings.TrimRight(os.Getenv("ROUTER_URL"), "/")}
	if base := os.Getenv("GEOCODER_URL"); base != "" {
		a.geo = newGeocoder(base, db)
	}
	go a.watchDeparture(ctx)
	var name []byte
	if db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'VehicleName' AND jsonb_typeof(value) = 'string' ORDER BY ts DESC LIMIT 1`).Scan(&name) == nil {
		setVehicleName(name)
	}
	go a.askName(ctx)
	if db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'CarModel' AND jsonb_typeof(value) = 'string' ORDER BY ts DESC LIMIT 1`).Scan(&name) == nil {
		var answer string
		if json.Unmarshal(name, &answer) == nil {
			setModel(answer)
		}
	}
	for key, into := range map[string]*atomic.Pointer[string]{"CAR_MODEL": &vehicleModel, "CAR_COLOR": &vehicleColor} {
		if v := os.Getenv(key); v != "" {
			into.Store(&v)
		}
	}
	client := subscribe(ctx, a, maps, env("MQTT_URL"), env("MQTT_USER"), env("MQTT_PASSWORD"), env("VIN"))
	defer client.Disconnect(250)
	pages, _ := fs.Sub(web, "web")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/drives", a.handleDrives)
	mux.HandleFunc("GET /api/now", a.handleNow)
	mux.HandleFunc("GET /api/visits", a.handleVisits)
	mux.HandleFunc("GET /api/charges", a.handleCharges)
	mux.HandleFunc("GET /api/car", a.handleCar)
	mux.HandleFunc("GET /api/search", a.handleSearch)
	mux.HandleFunc("GET /api/reverse", a.handleReverse)
	mux.HandleFunc("GET /api/places", a.handlePlaces)
	mux.HandleFunc("POST /api/places", a.handleNamePlace)
	mux.HandleFunc("DELETE /api/places/{id}", a.handleDeletePlace)
	mux.HandleFunc("POST /api/send", a.handleSend)
	mux.HandleFunc("POST /api/labels", a.handleLabel)
	mux.HandleFunc("GET /api/plan", a.handlePlan)
	mux.HandleFunc("GET /api/plan/legs", a.handlePlanLegs)
	mux.HandleFunc("PUT /api/plan", a.handleSavePlan)
	mux.HandleFunc("POST /api/plan/send", a.handleSendNext)
	mux.HandleFunc("POST /api/plan/send-all", a.handleSendAll)
	mux.HandleFunc("GET /api/plan/depart", a.handleDepart)
	mux.HandleFunc("PUT /api/plan/depart", a.handleDepart)
	mux.HandleFunc("GET /api/chargers", a.handleChargers)
	mux.HandleFunc("GET /api/businesses", a.handleBusinesses)
	// Superchargers near the car with their free stalls, and charging and
	// climate control, both through the sender.
	mux.HandleFunc("GET /api/nearby", a.pass(http.MethodGet, "/nearby", 65*time.Second))
	mux.HandleFunc("PUT /api/places/{id}/price", a.handlePlacePrice)
	mux.HandleFunc("GET /api/setup", a.handleSetup)
	mux.HandleFunc("GET /api/backup", a.handleBackup)
	mux.HandleFunc("POST /api/backup", a.handleRestore)
	mux.HandleFunc("GET /api/insights", a.handleInsights)
	mux.HandleFunc("GET /api/prefs", a.handlePrefs)
	mux.HandleFunc("PUT /api/prefs", a.handlePrefs)
	mux.HandleFunc("POST /api/command", a.pass(http.MethodPost, "/command", 75*time.Second))
	mux.HandleFunc("GET /api/plans", a.handleSavedPlans)
	mux.HandleFunc("POST /api/plans", a.handleKeepPlan)
	mux.HandleFunc("POST /api/plans/{name}/load", a.handleLoadPlan)
	mux.HandleFunc("DELETE /api/plans/{name}", a.handleDropPlan)
	mux.HandleFunc("GET /api/settings", a.handleSettings)
	mux.HandleFunc("PUT /api/settings", a.handleSettings)
	mux.HandleFunc("GET /api/series", a.handleSeries)
	mux.HandleFunc("GET /api/export", a.handleExport)
	mux.HandleFunc("GET /tiles/{z}/{x}/{y}", maps.handle)
	mux.HandleFunc("GET /api/shares", a.handleShares)
	mux.HandleFunc("POST /api/shares", a.handleShare)
	mux.HandleFunc("DELETE /api/shares/{token}", a.handleRevoke)
	mux.Handle("GET /s/", a.shared(pages, maps))
	mux.Handle("GET /", http.FileServerFS(pages))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		// Only the database decides readiness: the broker client reconnects by
		// itself and queues nothing we could lose by staying in rotation.
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok\n"))
	})
	srv := &http.Server{Addr: ":8080", Handler: (&login{password: os.Getenv("PASSWORD")}).guard(http.NewCrossOriginProtection().Handler(mux)), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	slog.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("http server", "err", err)
		os.Exit(1)
	}
}

func subscribe(ctx context.Context, a *api, maps *tiles, url, user, password, vin string) mqtt.Client {
	db := a.db
	prefix := "telemetry/" + vin + "/v/"
	// The broker client delivers messages one at a time, in order, so the
	// watcher needs no lock.
	alertURL, watch := a.alertURL, &watcher{}
	car := &carState{}
	tell := func(al *alert) {
		if al != nil && alertURL != "" && a.setting(ctx, al.key) {
			go notify(ctx, alertURL, al.message)
		}
	}
	// What the car last said, so alerts work from the start and not only
	// after each value next changes. Nothing is announced from old readings.
	if rows, err := db.Query(ctx, `SELECT DISTINCT ON (field) field, value, ts FROM readings WHERE field IN ('Gear', 'Locked', 'LocatedAtHome', 'DetailedChargeState', 'BatteryLevel', 'ChargeLimitSoc', 'SoftwareUpdateVersion') ORDER BY field, ts DESC`); err == nil {
		for rows.Next() {
			var field string
			var value []byte
			var at time.Time
			if rows.Scan(&field, &value, &at) == nil {
				car.reading(field, value, at)
			}
		}
		rows.Close()
	}
	// Alerts that come due with time rather than with a reading.
	go func() {
		for range time.Tick(time.Minute) {
			tell(car.due(time.Now()))
		}
	}()
	var last []byte
	// seen is when the last position arrived.
	var seen time.Time
	if db.QueryRow(ctx, `SELECT value, ts FROM readings WHERE field = 'Location' AND jsonb_typeof(value) = 'object' ORDER BY ts DESC LIMIT 1`).Scan(&last, &seen) == nil {
		// Start from where the car already is, so a restart while it sits at
		// a place does not miss its departure.
		if p, ok := parsePosition(last); ok {
			watch.prev = &p
		}
	}
	handler := func(_ mqtt.Client, m mqtt.Message) {
		field := strings.TrimPrefix(m.Topic(), prefix)
		// Every field the car streams is kept: which ones exist is decided by
		// the telemetry config, and a reading that was not stored cannot be
		// recovered later. A retained message is the broker replaying the last
		// value on (re)subscribe; recording it would stamp an old value with a
		// new time.
		if m.Retained() || !json.Valid(m.Payload()) {
			return
		}
		if p, ok := parsePosition(m.Payload()); field == "DestinationLocation" && ok {
			// Where the car is headed gets its map before the car arrives.
			maps.cover(p.Lat, p.Lon)
		}
		if p, ok := parsePosition(m.Payload()); field == "Location" && ok {
			now := time.Now()
			if watch.prev != nil && a.router != "" && now.Sub(seen) > gapSilence && meters(watch.prev.Lat, watch.prev.Lon, p.Lat, p.Lon) > gapMeters {
				// Done before this position is stored, so the estimate
				// lands between the two in time.
				a.fillGap(ctx, *watch.prev, p, seen, now)
			}
			seen = now
		}
		if field == "VehicleName" {
			setVehicleName(m.Payload())
		}
		if _, err := db.Exec(ctx, `INSERT INTO readings (field, value) VALUES ($1, $2)`, field, m.Payload()); err != nil {
			slog.Error("store reading", "field", field, "err", err)
		}
		// Where the car is and where it is headed both need street-level
		// tiles, and the destination is known long before arrival.
		if field == "Location" || field == "DestinationLocation" {
			if p, ok := parsePosition(m.Payload()); ok {
				maps.cover(p.Lat, p.Lon)
			}
		}
		tell(car.reading(field, m.Payload(), time.Now()))
		// The car naming a destination, or dropping the one it had, is when
		// one sent earlier may have been replaced.
		if p, ok := parsePosition(m.Payload()); field == "DestinationLocation" && ok {
			go a.hold(ctx, &p, watch.prev, alertURL)
		} else if field == "DestinationName" && string(m.Payload()) == "null" {
			go a.hold(ctx, nil, watch.prev, alertURL)
		}
		if field != "Location" && field != "Gear" {
			return
		}
		parked := string(m.Payload()) == `"ShiftStateP"`
		if field == "Gear" && parked && watch.prev != nil {
			// Sending can wait on a sleeping car, and must not hold up the
			// readings behind it.
			go a.advancePlan(ctx, *watch.prev, alertURL)
		}
		places, err := a.places(ctx)
		if err != nil {
			slog.Error("alert places", "err", err)
			return
		}
		var alerts []string
		if p, ok := parsePosition(m.Payload()); field == "Location" && ok {
			alerts = watch.moved(p, places)
		} else if parked {
			if msg := watch.parked(places); msg != "" {
				alerts = []string{msg}
			}
		}
		for _, msg := range alerts {
			if alertURL != "" {
				go notify(ctx, alertURL, msg)
			}
		}
	}
	opts := mqtt.NewClientOptions().
		AddBroker(url).
		SetUsername(user).
		SetPassword(password).
		// Readings are stamped when they arrive, because the payload carries no
		// time of its own. A kept session would replay a backlog after downtime
		// and stamp all of it "now", so a gap is recorded as a gap instead.
		SetClientID("tesla-dash").
		SetCleanSession(true).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(10 * time.Second).
		SetOnConnectHandler(func(c mqtt.Client) {
			if t := c.Subscribe(prefix+"+", 1, handler); t.Wait() && t.Error() != nil {
				slog.Error("subscribe", "err", t.Error())
				return
			}
			slog.Info("subscribed", "topic", prefix+"+")
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			slog.Warn("broker connection lost", "err", err)
		})
	client := mqtt.NewClient(opts)
	client.Connect()
	return client
}

// coverHistory asks for street-level tiles everywhere the car has already
// been, so a new or emptied tiles directory fills itself in.
func coverHistory(ctx context.Context, db *pgxpool.Pool, maps *tiles) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT floor((value->>'latitude')::float8), floor((value->>'longitude')::float8)
		FROM readings
		WHERE field IN ('Location', 'DestinationLocation') AND jsonb_typeof(value) = 'object'`)
	if err != nil {
		slog.Error("list visited areas", "err", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var lat, lon *float64
		if rows.Scan(&lat, &lon) == nil && lat != nil && lon != nil && (*lat != 0 || *lon != 0) {
			// The middle of the cell: any point in it names the same cell.
			maps.cover(*lat+0.5, *lon+0.5)
		}
	}
}
