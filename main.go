// Command tesla-dash records a car's telemetry from MQTT into Postgres and serves
// the site that shows where the car went.
package main

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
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
ALTER TABLE readings ADD COLUMN IF NOT EXISTS vin text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS readings_vin_field_ts ON readings (vin, field, ts);
DROP INDEX IF EXISTS readings_field_ts;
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
ALTER TABLE shares ADD COLUMN IF NOT EXISTS vin text NOT NULL DEFAULT '';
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
ALTER TABLE plan_stops ADD COLUMN IF NOT EXISTS vin text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS invoices (
	id       bigint PRIMARY KEY,
	vin      text NOT NULL,
	start    timestamptz NOT NULL,
	stop     timestamptz NOT NULL,
	site     text NOT NULL,
	kwh      double precision NOT NULL,
	cost     double precision NOT NULL,
	currency text NOT NULL
);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS content_id text NOT NULL DEFAULT '';
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS file_name text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS heads_up (
	id         bigserial PRIMARY KEY,
	name       text NOT NULL,
	url        text NOT NULL,
	topic      text NOT NULL DEFAULT '',
	from_place bigint REFERENCES places (id) ON DELETE CASCADE,
	to_place   bigint REFERENCES places (id) ON DELETE CASCADE,
	message    text NOT NULL,
	link       boolean NOT NULL DEFAULT false
);
CREATE TABLE IF NOT EXISTS signal_counts (
	month   text PRIMARY KEY,
	signals bigint NOT NULL,
	since   timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS labels (
	start timestamptz NOT NULL,
	label text NOT NULL
);
ALTER TABLE labels ADD COLUMN IF NOT EXISTS vin text NOT NULL DEFAULT '';
ALTER TABLE labels DROP CONSTRAINT IF EXISTS labels_pkey;
CREATE UNIQUE INDEX IF NOT EXISTS labels_vin_start ON labels (vin, start);
CREATE TABLE IF NOT EXISTS drive_drivers (
	start  timestamptz NOT NULL,
	driver text NOT NULL
);
ALTER TABLE drive_drivers ADD COLUMN IF NOT EXISTS vin text NOT NULL DEFAULT '';
ALTER TABLE drive_drivers DROP CONSTRAINT IF EXISTS drive_drivers_pkey;
CREATE UNIQUE INDEX IF NOT EXISTS drive_drivers_vin_start ON drive_drivers (vin, start);
CREATE TABLE IF NOT EXISTS summarized (
	vin    text PRIMARY KEY,
	format text NOT NULL,
	seen   bigint NOT NULL
);
CREATE TABLE IF NOT EXISTS drive_summaries (
	vin       text NOT NULL,
	start     timestamptz NOT NULL,
	stop      timestamptz NOT NULL,
	estimated boolean NOT NULL,
	heading   jsonb,
	drive     jsonb NOT NULL,
	track     json NOT NULL,
	PRIMARY KEY (vin, start)
);
CREATE TABLE IF NOT EXISTS health_days (
	vin      text NOT NULL,
	day      date NOT NULL,
	range    double precision,
	capacity double precision,
	PRIMARY KEY (vin, day)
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

// errDemoVIN refuses a demo of a real car.
var errDemoVIN = errors.New("DEMO=1 shows a made-up car, so it cannot be used together with VIN: unset one of them")

func main() {
	if len(os.Args) > 1 && os.Args[1] == "sender" {
		runSender()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "check" {
		if !runCheck(context.Background(), os.Stdout) {
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	demo := os.Getenv("DEMO") == "1"
	senderURL, cover := os.Getenv("SENDER_URL"), os.Getenv("TILES_COVER")
	var fleet []string
	if demo {
		if os.Getenv("VIN") != "" {
			slog.Error(errDemoVIN.Error())
			os.Exit(2)
		}
		// Nothing a visitor of the demo does may reach a real car.
		fleet, senderURL, cover = []string{demoVIN}, "", cmp.Or(cover, demoCover)
	} else {
		fleet = vins()
	}
	log.SetOutput(hideVINs(os.Stderr, fleet))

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

	if demo {
		if err := seedDemo(ctx, db); err != nil {
			slog.Error("demo data", "err", err)
			os.Exit(1)
		}
	}

	// Trips were first counted from the place named Home; mark it once, so
	// the owner's later choice of home is not overridden at every start.
	if tag, err := db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('homeSeeded', 'true') ON CONFLICT DO NOTHING`); err == nil && tag.RowsAffected() == 1 {
		if _, err := db.Exec(ctx, `UPDATE places SET home = true WHERE id = (SELECT id FROM places WHERE lower(name) = 'home' ORDER BY id LIMIT 1)`); err != nil {
			slog.Error("mark home", "err", err)
		}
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

	// Reads every position ever recorded, so the site does not wait for it.
	go coverHistory(ctx, db, maps)
	if cover != "" {
		go maps.coverBox(cover)
	}

	if err := carViews(ctx, db, fleet); err != nil {
		slog.Error("database views", "err", err)
		os.Exit(1)
	}
	go func() {
		if err := timeIndex(ctx, db); err != nil {
			slog.Error("index readings by time", "err", err)
		}
	}()
	var geo *geocoder
	if base := os.Getenv("GEOCODER_URL"); base != "" {
		geo = newGeocoder(base, db)
	}
	var g garage
	for _, vin := range fleet {
		g = append(g, &api{vin: vin, db: carDB{db, vin}, pool: db, geo: geo, maps: maps, sender: senderURL, alertURL: os.Getenv("ALERT_URL"), router: strings.TrimRight(os.Getenv("ROUTER_URL"), "/")})
	}
	for _, a := range g {
		a.cars = g
		go a.watchDeparture(ctx)
		var name []byte
		if a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'VehicleName' AND jsonb_typeof(value) = 'string' ORDER BY ts DESC LIMIT 1`).Scan(&name) == nil {
			a.setName(name)
		}
		go a.askName(ctx)
		if a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'CarModel' AND jsonb_typeof(value) = 'string' ORDER BY ts DESC LIMIT 1`).Scan(&name) == nil {
			var answer string
			if json.Unmarshal(name, &answer) == nil {
				a.setModel(answer)
			}
		}
	}
	// Done ahead of the first visit, which would otherwise wait for it.
	go func() {
		for _, a := range g {
			began := time.Now()
			if err := a.summarize(ctx); err != nil {
				slog.Error("store drives", "err", err)
				continue
			}
			slog.Info("drives stored", "took", time.Since(began).Round(time.Millisecond))
		}
	}()
	// CAR_MODEL and CAR_COLOR describe the first car.
	for key, into := range map[string]*atomic.Pointer[string]{"CAR_MODEL": &g[0].model, "CAR_COLOR": &g[0].color} {
		if v := os.Getenv(key); v != "" {
			into.Store(&v)
		}
	}
	if !demo {
		if err := g[0].startSignalCount(ctx); err != nil {
			slog.Error("signal count", "err", err)
		}
		client := subscribe(ctx, g, maps, env("MQTT_URL"), env("MQTT_USER"), env("MQTT_PASSWORD"))
		defer client.Disconnect(250)
	}
	pages, _ := fs.Sub(web, "web")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/drives", g.each((*api).handleDrives))
	mux.HandleFunc("GET /api/now", g.each((*api).handleNow))
	mux.HandleFunc("GET /api/visits", g.each((*api).handleVisits))
	mux.HandleFunc("GET /api/charges", g.each((*api).handleCharges))
	mux.HandleFunc("GET /api/car", g.each((*api).handleCar))
	mux.HandleFunc("GET /api/search", g.each((*api).handleSearch))
	mux.HandleFunc("GET /api/reverse", g.each((*api).handleReverse))
	mux.HandleFunc("GET /api/places", g.each((*api).handlePlaces))
	mux.HandleFunc("POST /api/places", g.each((*api).handleNamePlace))
	mux.HandleFunc("DELETE /api/places/{id}", g.each((*api).handleDeletePlace))
	mux.HandleFunc("POST /api/send", g.each((*api).handleSend))
	mux.HandleFunc("POST /api/labels", g.each((*api).handleLabel))
	mux.HandleFunc("GET /api/driver-names", g.each((*api).handleDriverNames))
	mux.HandleFunc("PUT /api/driver-names", g.each((*api).handleDriverNames))
	mux.HandleFunc("POST /api/driver", g.each((*api).handleDriver))
	mux.HandleFunc("GET /api/plan", g.each((*api).handlePlan))
	mux.HandleFunc("GET /api/plan/legs", g.each((*api).handlePlanLegs))
	mux.HandleFunc("PUT /api/plan", g.each((*api).handleSavePlan))
	mux.HandleFunc("POST /api/plan/send", g.each((*api).handleSendNext))
	mux.HandleFunc("POST /api/plan/send-all", g.each((*api).handleSendAll))
	mux.HandleFunc("GET /api/plan/depart", g.each((*api).handleDepart))
	mux.HandleFunc("PUT /api/plan/depart", g.each((*api).handleDepart))
	mux.HandleFunc("GET /api/chargers", g.each((*api).handleChargers))
	mux.HandleFunc("GET /api/businesses", g.each((*api).handleBusinesses))
	// Superchargers near the car with their free stalls, and charging and
	// climate control, both through the sender.
	mux.HandleFunc("GET /api/nearby", g.each(func(a *api, w http.ResponseWriter, r *http.Request) {
		a.pass(http.MethodGet, "/nearby", 65*time.Second)(w, r)
	}))
	mux.HandleFunc("PUT /api/places/{id}/price", g.each((*api).handlePlacePrice))
	mux.HandleFunc("GET /api/setup", g.each((*api).handleSetup))
	// Tesla bills the account, so this one is not about a car.
	mux.HandleFunc("GET /api/usage", g.each((*api).handleUsage))
	mux.HandleFunc("GET /api/headsup", g.each((*api).handleHeadsUps))
	mux.HandleFunc("POST /api/headsup", g.each((*api).handleSaveHeadsUp))
	mux.HandleFunc("DELETE /api/headsup/{id}", g.each((*api).handleDropHeadsUp))
	mux.HandleFunc("POST /api/headsup/{id}/test", g.each((*api).handleTryHeadsUp))
	mux.HandleFunc("GET /api/backup", g.each((*api).handleBackup))
	mux.HandleFunc("POST /api/backup", g.each((*api).handleRestore))
	mux.HandleFunc("GET /api/insights", g.each((*api).handleInsights))
	mux.HandleFunc("GET /api/sentry", g.each((*api).handleSentry))
	mux.HandleFunc("GET /api/prefs", g.each((*api).handlePrefs))
	mux.HandleFunc("PUT /api/prefs", g.each((*api).handlePrefs))
	mux.HandleFunc("POST /api/command", g.each(func(a *api, w http.ResponseWriter, r *http.Request) {
		a.pass(http.MethodPost, "/command", 75*time.Second)(w, r)
	}))
	mux.HandleFunc("POST /api/name", g.each((*api).handleRename))
	mux.HandleFunc("GET /api/schedules", g.each((*api).handleSchedules))
	mux.HandleFunc("GET /api/alerts", g.each((*api).handleAlerts))
	mux.HandleFunc("GET /api/drivers", g.each((*api).handleDrivers))
	mux.HandleFunc("GET /api/profile/picture", g.each((*api).handlePicture))
	mux.HandleFunc("GET /api/profile", g.each((*api).handleProfile))
	mux.HandleFunc("GET /api/service", g.each((*api).handleService))
	mux.HandleFunc("GET /api/notes", g.each((*api).handleNotes))
	mux.HandleFunc("GET /api/curve", g.each((*api).handleCurve))
	mux.HandleFunc("GET /api/receipts", g.each((*api).handleReceipts))
	mux.HandleFunc("GET /api/invoice/{id}", g.each((*api).handleReceipt))
	mux.HandleFunc("GET /api/plans", g.each((*api).handleSavedPlans))
	mux.HandleFunc("POST /api/plans", g.each((*api).handleKeepPlan))
	mux.HandleFunc("POST /api/plans/{name}/load", g.each((*api).handleLoadPlan))
	mux.HandleFunc("DELETE /api/plans/{name}", g.each((*api).handleDropPlan))
	mux.HandleFunc("GET /api/settings", g.each((*api).handleSettings))
	mux.HandleFunc("PUT /api/settings", g.each((*api).handleSettings))
	mux.HandleFunc("GET /api/series", g.each((*api).handleSeries))
	mux.HandleFunc("GET /api/export", g.each((*api).handleExport))
	mux.HandleFunc("GET /tiles/{z}/{x}/{y}", maps.handle)
	mux.HandleFunc("GET /api/shares", g.each((*api).handleShares))
	mux.HandleFunc("POST /api/shares", g.each((*api).handleShare))
	mux.HandleFunc("DELETE /api/shares/{token}", g.each((*api).handleRevoke))
	mux.Handle("GET /s/", g.shared(pages, maps))
	mux.HandleFunc("GET /lang/index.json", handleLanguages)
	mux.Handle("GET /", http.FileServerFS(pages))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		// Only the database decides readiness: the broker client reconnects by
		// itself and queues nothing that staying in rotation could lose.
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	srv := &http.Server{Addr: cmp.Or(os.Getenv("LISTEN"), ":8080"), Handler: (&login{password: os.Getenv("PASSWORD"), lang: g[0].lang}).guard(http.NewCrossOriginProtection().Handler(compressed(mux))), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("http server", "err", err)
		os.Exit(1)
	}
}

// watch sets up one car's alerts and returns the topic prefix its readings
// arrive under and the handler that records them.
func (a *api) watch(ctx context.Context, maps *tiles) (string, mqtt.MessageHandler) {
	db := a.db
	prefix := "telemetry/" + a.vin + "/v/"
	// The broker client delivers messages one at a time, in order, so the
	// watcher needs no lock.
	watch, still := &watcher{}, &lingering{}
	car, out := &carState{}, &leaving{}
	tell := func(al *alert) {
		if al != nil && a.alertURL != "" && a.setting(ctx, al.key) {
			go a.notify(ctx, al.message)
		}
	}
	// What the car last said, so alerts work from the start and not only
	// after each value next changes. Nothing is announced from old readings.
	if last, err := a.latest(ctx, true, "Gear", "Locked", "LocatedAtHome", "DetailedChargeState", "BatteryLevel", "ChargeLimitSoc", "SoftwareUpdateVersion"); err == nil {
		for _, rd := range last {
			car.reading(rd.Field, rd.Value, rd.TS)
			if rd.Field == "Gear" {
				still.parked = string(rd.Value) == `"ShiftStateP"`
			}
		}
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
			a.setName(m.Payload())
		}
		if _, err := db.Exec(ctx, storeSignal, field, m.Payload(), time.Now().UTC().Format(monthForm)); err != nil {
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
		switch field {
		case "Gear", "DestinationLocation", "DestinationName", "MinutesToArrival", "Location":
			if places, err := a.places(ctx); err == nil && out.reading(field, m.Payload(), watch.prev, places, time.Now()) {
				a.announce(ctx, out, places, time.Now())
			}
		}
		// The car naming a destination, or dropping the one it had, is when
		// one sent earlier may have been replaced.
		if p, ok := parsePosition(m.Payload()); field == "DestinationLocation" && ok {
			go a.hold(ctx, &p, watch.prev)
		} else if field == "DestinationName" && string(m.Payload()) == "null" {
			go a.hold(ctx, nil, watch.prev)
		}
		parked := string(m.Payload()) == `"ShiftStateP"`
		now := time.Now()
		switch p, ok := parsePosition(m.Payload()); {
		case field == "Location" && ok:
			still.moved(p, now)
		case field == "DestinationLocation" && ok:
			still.dest = &p
		case field == "DestinationName" && string(m.Payload()) == "null":
			still.dest = nil
		case field == "Gear":
			still.shifted(parked, now)
		}
		// Any reading can be the one that shows the wait is over: a car
		// standing still reports no positions.
		if still.stopped(now) {
			go a.advancePlan(ctx, still.at)
			if places, err := a.places(ctx); err == nil {
				if msg := watch.parked(places); msg != nil {
					go a.notify(ctx, msg)
				}
			}
		}
		if field != "Location" && field != "Gear" {
			return
		}
		if field == "Gear" && parked && watch.prev != nil {
			// Sending can wait on a sleeping car, and must not hold up the
			// readings behind it.
			go a.advancePlan(ctx, *watch.prev)
		}
		places, err := a.places(ctx)
		if err != nil {
			slog.Error("alert places", "err", err)
			return
		}
		var alerts []*words
		if p, ok := parsePosition(m.Payload()); field == "Location" && ok {
			alerts = watch.moved(p, places)
		} else if parked {
			if msg := watch.parked(places); msg != nil {
				alerts = []*words{msg}
			}
		}
		for _, msg := range alerts {
			go a.notify(ctx, msg)
		}
	}
	return prefix, handler
}

// subscribe connects to the broker and records every car's readings. The
// client delivers messages one at a time, in order, across all the cars.
func subscribe(ctx context.Context, g garage, maps *tiles, url, user, password string) mqtt.Client {
	handlers := map[string]mqtt.MessageHandler{}
	for _, a := range g {
		prefix, handler := a.watch(ctx, maps)
		handlers[prefix] = handler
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
			// Home Assistant finds the cars by MQTT discovery, when asked
			// to (HASS_DISCOVERY). The messages are retained, so sending
			// them again on each connection only refreshes the names.
			if os.Getenv("HASS_DISCOVERY") != "" {
				for _, a := range g {
					var name, model string
					if n := a.name.Load(); n != nil {
						name = *n
					}
					if m := a.model.Load(); m != nil {
						model = *m
					}
					for topic, payload := range hassDiscovery(a.vin, name, model) {
						c.Publish(topic, 1, true, payload)
					}
				}
			}
			for prefix, handler := range handlers {
				if t := c.Subscribe(prefix+"+", 1, handler); t.Wait() && t.Error() != nil {
					slog.Error("subscribe", "err", t.Error())
					continue
				}
				slog.Info("subscribed", "topic", prefix+"+")
			}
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
