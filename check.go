package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/jackc/pgx/v5"
)

// checkTimeout bounds each check. The sender may renew its Tesla login
// before it answers, which is the slowest of them.
const checkTimeout = 10 * time.Second

// staleAfter is how old a car's newest reading may be.
const staleAfter = 24 * time.Hour

// Results of a check.
const (
	checkOK   = "ok"
	checkFail = "FAIL"
	checkSkip = "skip"
)

// report prints the result of each check and remembers whether one failed.
type report struct {
	out    io.Writer
	failed bool
}

func (r *report) line(result, what, format string, args ...any) {
	r.failed = r.failed || result == checkFail
	_, _ = fmt.Fprintf(r.out, "%-4s  %-15s  %s\n", result, what, fmt.Sprintf(format, args...))
}

// runCheck tests everything the site's environment names, prints one line
// for each and reports whether all is well. It changes nothing.
func runCheck(ctx context.Context, out io.Writer) bool {
	r := &report{out: out}
	demo := os.Getenv("DEMO") == "1"
	r.environment(demo)
	cars := parseVINs(os.Getenv("VIN"))
	if demo {
		cars = nil
	}
	r.database(ctx, os.Getenv("DATABASE_URL"), cars)
	if demo {
		r.line(checkSkip, "mqtt", "DEMO=1: no car is connected")
		r.line(checkSkip, "sender", "DEMO=1: the site is read-only")
	} else {
		r.broker(os.Getenv("MQTT_URL"), os.Getenv("MQTT_USER"), os.Getenv("MQTT_PASSWORD"))
		r.sender(ctx, os.Getenv("SENDER_URL"))
	}
	// Each question is one the service answers even when it knows nothing
	// about the place, with the word that tells it from another server.
	r.service(ctx, "geocoder", "GEOCODER_URL", "/api?q=main&limit=1", `"features"`, "stops show as coordinates")
	r.service(ctx, "router", "ROUTER_URL", "/nearest/v1/driving/0,0", `"code"`, "there are no routes or drive times")
	r.tiles(os.Getenv("TILES_DIR"))
	r.address("public link", "PUBLIC_URL", "on-my-way messages carry no link")
	r.address("notifications", "ALERT_URL", "none are sent")
	return !r.failed
}

func (r *report) environment(demo bool) {
	need := []string{"VIN", "DATABASE_URL", "MQTT_URL", "MQTT_USER", "MQTT_PASSWORD", "TILES_DIR"}
	if demo {
		need = []string{"DATABASE_URL", "TILES_DIR"}
	}
	var missing []string
	for _, key := range need {
		if os.Getenv(key) == "" {
			missing = append(missing, key)
		}
	}
	switch {
	case len(missing) > 0:
		r.line(checkFail, "environment", "not set: %s", strings.Join(missing, ", "))
	case demo && os.Getenv("VIN") != "":
		r.line(checkFail, "environment", "%v", errDemoVIN)
	case !demo && len(parseVINs(os.Getenv("VIN"))) == 0:
		r.line(checkFail, "environment", "VIN must be a VIN, or several separated by commas")
	default:
		r.line(checkOK, "environment", "required variables are set")
	}
}

var tableNames = regexp.MustCompile(`CREATE TABLE IF NOT EXISTS (\w+)`)

func (r *report) database(ctx context.Context, address string, cars []string) {
	if address == "" {
		r.line(checkSkip, "database", "DATABASE_URL not set")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	db, err := pgx.Connect(ctx, address)
	if err != nil {
		r.line(checkFail, "database", "%s", oneLine(err))
		return
	}
	defer func() { _ = db.Close(context.WithoutCancel(ctx)) }()
	var missing []string
	for _, table := range tableNames.FindAllStringSubmatch(schema, -1) {
		var there bool
		if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table[1]).Scan(&there); err != nil {
			r.line(checkFail, "database", "%s", oneLine(err))
			return
		}
		if !there {
			missing = append(missing, table[1])
		}
	}
	if len(missing) > 0 {
		r.line(checkFail, "database", "connected, but without the tables %s: start the site once, which creates them", strings.Join(missing, ", "))
		return
	}
	r.line(checkOK, "database", "connected, schema present")
	for _, vin := range cars {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkTimeout)
		// The name, model and tire pressures come from the sender, so they
		// say nothing about the car's stream.
		var newest *time.Time
		err := db.QueryRow(ctx, `SELECT max(ts) FROM readings WHERE vin = $1 AND field NOT IN ('VehicleName', 'CarModel') AND field NOT LIKE 'Tpms%'`, vin).Scan(&newest)
		cancel()
		if err != nil {
			r.line(checkFail, "telemetry", "VIN ending %s: %s", tail(vin), oneLine(err))
			continue
		}
		r.telemetry(vin, newest, time.Now())
	}
}

func (r *report) telemetry(vin string, newest *time.Time, now time.Time) {
	switch {
	case newest == nil:
		r.line(checkFail, "telemetry", "nothing received from VIN ending %s yet: is the car paired and its telemetry configured?", tail(vin))
	case now.Sub(*newest) >= staleAfter:
		r.line(checkFail, "telemetry", "nothing received from VIN ending %s in 24 h, last on %s: is the car paired and its telemetry configured?", tail(vin), newest.Local().Format("2006-01-02 15:04"))
	default:
		r.line(checkOK, "telemetry", "VIN ending %s last heard from %s ago", tail(vin), now.Sub(*newest).Round(time.Second))
	}
}

func (r *report) broker(address, user, password string) {
	if address == "" {
		r.line(checkSkip, "mqtt", "MQTT_URL not set")
		return
	}
	where := "the broker"
	if u, err := url.Parse(address); err == nil {
		where = u.Redacted()
	}
	// The broker drops a client when another connects under its id, so this
	// must not use the site's.
	client := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(address).SetUsername(user).SetPassword(password).
		SetClientID("tesla-dash-check").SetCleanSession(true).SetAutoReconnect(false).SetConnectTimeout(checkTimeout))
	defer client.Disconnect(100)
	t := client.Connect()
	if !t.WaitTimeout(checkTimeout) {
		r.line(checkFail, "mqtt", "%s did not answer", where)
	} else if t.Error() != nil {
		r.line(checkFail, "mqtt", "%s: %s", where, oneLine(t.Error()))
	} else {
		r.line(checkOK, "mqtt", "connected to %s", where)
	}
}

func (r *report) sender(ctx context.Context, base string) {
	if base == "" {
		r.line(checkSkip, "sender", "SENDER_URL not set: the site is read-only")
		return
	}
	status, body, err := get(ctx, base+"/can")
	var c Can
	switch {
	case err != nil:
		r.line(checkFail, "sender", "%s", oneLine(err))
	case status != http.StatusOK:
		r.line(checkFail, "sender", "reachable, but it answered %d: %s", status, strings.TrimSpace(string(body[:min(len(body), 200)])))
	case json.Unmarshal(body, &c) != nil || !c.Sender:
		r.line(checkFail, "sender", "something answers at SENDER_URL, but not a tesla-dash sender")
	default:
		r.line(checkOK, "sender", "reachable; %s", c.words())
	}
}

// words says what a login allows.
func (c Can) words() string {
	var can []string
	for _, x := range []struct {
		on   bool
		what string
	}{{c.Commands, "commands"}, {c.Charging, "charging"}, {c.Nav, "navigation"}} {
		if x.on {
			can = append(can, x.what)
		}
	}
	switch n := len(can); n {
	case 0:
		return "the Tesla login allows no controls"
	case 1:
		return "only " + can[0] + " allowed"
	default:
		return strings.Join(can[:n-1], ", ") + " and " + can[n-1] + " allowed"
	}
}

// service checks an optional service: that it answers a question with the
// word expected in the answer. without is what its absence means.
func (r *report) service(ctx context.Context, what, key, question, word, without string) {
	base := strings.TrimRight(os.Getenv(key), "/")
	if base == "" {
		r.line(checkSkip, what, "%s not set: %s", key, without)
		return
	}
	status, body, err := get(ctx, base+question)
	switch {
	case err != nil:
		r.line(checkFail, what, "%s", oneLine(err))
	case !strings.Contains(string(body), word):
		r.line(checkFail, what, "something answers at %s (status %d), but not a %s", key, status, what)
	default:
		r.line(checkOK, what, "reachable")
	}
}

func (r *report) tiles(dir string) {
	if dir == "" {
		r.line(checkSkip, "tiles", "TILES_DIR not set")
		return
	}
	f, err := os.CreateTemp(dir, ".check-*")
	if err != nil {
		r.line(checkFail, "tiles", "%s", oneLine(err))
		return
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	r.line(checkOK, "tiles", "%s is writable", dir)
}

// address checks that a variable holds a web address, without using it. The
// address is not printed, since a webhook's is a secret.
func (r *report) address(what, key, without string) {
	v := os.Getenv(key)
	if v == "" {
		r.line(checkSkip, what, "%s not set: %s", key, without)
		return
	}
	if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		r.line(checkFail, what, "%s is not an http or https address", key)
		return
	}
	r.line(checkOK, what, "%s is a valid address", key)
}

// get fetches the start of a page.
func get(ctx context.Context, address string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, errors.New("not a valid address")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	return res.StatusCode, body, err
}

// tail is the last four characters of a VIN, all of it that is printed.
func tail(vin string) string { return vin[max(0, len(vin)-4):] }

// oneLine keeps an error to the one line a check has.
func oneLine(err error) string { return strings.Join(strings.Fields(err.Error()), " ") }
