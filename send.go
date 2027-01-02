package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// SendRequest is a spot to navigate to. Address is optional: with it the
// car searches for the address and shows it by name, without it the car is
// sent the bare position.
type SendRequest struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Address string  `json:"address"`
	// Order, when set, is how the stop joins the car's route, in Tesla's
	// numbering: 1 replaces the route, 2 puts the stop first, 3 adds it
	// last. The stop is then sent by position, without its address.
	Order int `json:"order,omitempty"`
}

func (r SendRequest) valid() bool {
	return r.Lat >= -90 && r.Lat <= 90 && r.Lon >= -180 && r.Lon <= 180 && (r.Lat != 0 || r.Lon != 0) && len(r.Address) <= 200 && r.Order >= 0 && r.Order <= 3
}

// errNoSender means sending destinations is not configured.
var errNoSender = say("sender.notSetUp")

// sendToCar passes a destination to the sender, which is the only part of
// the system holding the car's login. A failure the sender explained comes
// back as words.
func (a *api) sendToCar(ctx context.Context, req SendRequest) error {
	err := a.toSender(ctx, "/send", req)
	if err == nil {
		a.remember(ctx, req)
	}
	return err
}

// toSender posts a request to the sender, the one pod allowed to reach the
// car, and reports what it said when it refuses.
func (a *api) toSender(ctx context.Context, path string, req any) error {
	if a.sender == "" {
		return errNoSender
	}
	body, _ := json.Marshal(req)
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	out, err := http.NewRequestWithContext(ctx, http.MethodPost, a.sender+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	out.Header.Set("X-Vin", a.vin)
	res, err := http.DefaultClient.Do(out)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		return refusal(res)
	}
	return nil
}

// sendFailed answers a request whose destination did not reach the car.
func (a *api) sendFailed(w http.ResponseWriter, r *http.Request, err error) {
	var said *words
	switch {
	case errors.Is(err, errNoSender):
		a.refuse(w, r, http.StatusServiceUnavailable, errNoSender)
	case errors.As(err, &said):
		a.refuse(w, r, http.StatusBadGateway, said)
	default:
		log.Printf("send: %v", err)
		a.refuse(w, r, http.StatusBadGateway, say("sender.unreachable"))
	}
}

// pass hands a request to the sender and relays its answer.
func (a *api) pass(method, path string, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.sender == "" {
			a.refuse(w, r, http.StatusServiceUnavailable, errNoSender)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, method, a.sender+path, http.MaxBytesReader(w, r.Body, 4096))
		if err != nil {
			a.refuse(w, r, http.StatusBadGateway, say("sender.unreachable"))
			return
		}
		req.Header.Set("X-Vin", a.vin)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			a.refuse(w, r, http.StatusBadGateway, say("sender.unreachable"))
			return
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode >= 300 {
			a.refuse(w, r, res.StatusCode, refusal(res))
			return
		}
		if t := res.Header.Get("Content-Type"); t != "" {
			w.Header().Set("Content-Type", t)
		}
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(res.Body, 1<<16))
	}
}

// handleSend serves POST /api/send.
func (a *api) handleSend(w http.ResponseWriter, r *http.Request) {
	var req SendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || !req.valid() {
		a.refuse(w, r, http.StatusBadRequest, say("sender.badDestination"))
		return
	}
	if err := a.sendToCar(r.Context(), req); err != nil {
		a.sendFailed(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sender holds the Tesla login and everything done with it: setting the
// car's navigation destination, reading its tire pressures, listing the
// chargers near it, and controlling its charging and climate. Tesla's refresh tokens are single use, so each
// new one is written to stateDir before it is relied on.
type sender struct {
	clientID string
	// vins are the cars this sender may reach; the first is the one a
	// request means when it names none.
	vins []string
	api  string
	// signed is the address of the signing proxy; empty when there is none.
	signed   string
	tokenURL string
	state    string
	seed     string
	client   *http.Client
	usage    meter

	mu      sync.Mutex
	access  string
	expires time.Time
}

type savedToken struct {
	// Seed is the refresh token this chain started from. A different seed in
	// the environment means the owner signed in again, and replaces the chain.
	Seed    string `json:"seed"`
	Refresh string `json:"refresh"`
}

// parseVINs splits a list of VINs separated by commas, leaving out what is
// not one.
func parseVINs(list string) []string {
	var out []string
	for _, v := range strings.Split(list, ",") {
		if v = strings.TrimSpace(v); validVIN.MatchString(v) && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// vins reads VIN, which names one car or several separated by commas.
func vins() []string {
	out := parseVINs(env("VIN"))
	if len(out) == 0 {
		log.Fatal("VIN must be a VIN, or several separated by commas")
	}
	return out
}

type vinKey struct{}

// forCar notes which car a request is about, from its X-Vin header. A VIN
// this sender was not given is refused.
func (s *sender) forCar(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vin := cmp.Or(r.Header.Get("X-Vin"), s.vins[0])
		if !slices.Contains(s.vins, vin) {
			senderRefuse(w, http.StatusBadRequest, say("sender.unknownCar"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), vinKey{}, vin)))
	})
}

// car is the VIN a request is about.
func (s *sender) car(ctx context.Context) string {
	if vin, ok := ctx.Value(vinKey{}).(string); ok {
		return vin
	}
	return s.vins[0]
}

func runSender() {
	s := &sender{
		clientID: env("TESLA_CLIENT_ID"),
		vins:     vins(),
		api:      cmp.Or(os.Getenv("TESLA_API"), "https://fleet-api.prd.na.vn.cloud.tesla.com"),
		tokenURL: cmp.Or(os.Getenv("TESLA_TOKEN_URL"), "https://fleet-auth.prd.vn.cloud.tesla.com/oauth2/v3/token"),
		state:    filepath.Join(env("STATE_DIR"), "token.json"),
		seed:     env("TESLA_REFRESH_TOKEN"),
		client:   &http.Client{Timeout: 20 * time.Second},
	}
	log.SetOutput(hideVINs(os.Stderr, s.vins))
	if s.signed = os.Getenv("COMMAND_API"); s.signed != "" {
		// The proxy sits in the same pod behind its own certificate.
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		cert, err := os.ReadFile(env("COMMAND_CA"))
		if err != nil || !pool.AppendCertsFromPEM(cert) {
			log.Fatalf("COMMAND_CA is not a readable certificate: %v", err)
		}
		s.client.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}
	}
	s.usage.load(filepath.Join(filepath.Dir(s.state), "usage.json"))
	stopped, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-stopped.Done()
		// Counts wait up to a minute to be written.
		s.usage.save()
		os.Exit(0)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /command", s.handleCommand)
	mux.HandleFunc("GET /nearby", s.handleNearby)
	mux.HandleFunc("POST /send", s.handle)
	mux.HandleFunc("GET /tires", s.handleTires)
	mux.HandleFunc("GET /name", s.handleName)
	mux.HandleFunc("GET /model", s.handleModel)
	mux.HandleFunc("GET /can", s.handleCan)
	mux.HandleFunc("GET /usage", s.usage.handle)
	mux.HandleFunc("GET /invoices", s.handleInvoices)
	mux.HandleFunc("GET /read/{what}", s.handleRead)
	mux.HandleFunc("GET /invoice/{id}", s.handleInvoice)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	addr := cmp.Or(os.Getenv("LISTEN"), ":8081")
	log.Printf("sender listening on %s", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: s.forCar(mux), ReadHeaderTimeout: 10 * time.Second}).ListenAndServe())
}

func (s *sender) handle(w http.ResponseWriter, r *http.Request) {
	var req SendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || !req.valid() {
		senderRefuse(w, http.StatusBadRequest, say("sender.badDestination"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 70*time.Second)
	defer cancel()
	if err := s.send(ctx, req); err != nil {
		log.Printf("send: %v", err)
		said := say("sender.unreachable")
		errors.As(err, &said)
		senderRefuse(w, http.StatusBadGateway, said)
		return
	}
	log.Printf("sent a destination to the car")
	w.WriteHeader(http.StatusNoContent)
}

// wakePause is how long to give a woken car before asking again.
var wakePause = 5 * time.Second

func (s *sender) send(ctx context.Context, req SendRequest) error {
	command, body := "navigation_gps_request", map[string]any{"lat": req.Lat, "lon": req.Lon, "order": max(req.Order, 1)}
	if req.Address != "" && req.Order == 0 {
		command = "navigation_request"
		body = map[string]any{
			"type":         "share_ext_content_raw",
			"locale":       "en-US",
			"timestamp_ms": fmt.Sprint(time.Now().UnixMilli()),
			"value":        map[string]string{"android.intent.extra.TEXT": req.Address},
		}
	}
	return s.command(ctx, s.api, command, body)
}

// command runs one vehicle command and reports the car's answer. base is
// Tesla's API for the commands it takes as they are, and the signing proxy
// for those the car only accepts signed.
func (s *sender) command(ctx context.Context, base, command string, body any) error {
	path := "/api/1/vehicles/" + s.car(ctx) + "/command/" + command
	// A sleeping car answers 408 until it has been woken, which takes up to
	// about half a minute.
	for {
		status, text, err := s.requestAt(ctx, base, http.MethodPost, path, body)
		if err != nil {
			return err
		}
		switch status {
		case http.StatusOK:
			var out struct {
				Response struct {
					Result bool   `json:"result"`
					Reason string `json:"reason"`
				} `json:"response"`
			}
			if _ = json.Unmarshal(text, &out); !out.Response.Result {
				return say("sender.refused", "reason", out.Response.Reason)
			}
			return nil
		case http.StatusRequestTimeout:
			if _, _, err := s.call(ctx, "/api/1/vehicles/"+s.car(ctx)+"/wake_up", nil); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return say("sender.asleep")
			case <-time.After(wakePause):
			}
		case http.StatusUnauthorized, http.StatusForbidden:
			return say("sender.login")
		default:
			return fmt.Errorf("tesla answered %d: %.200s", status, text)
		}
	}
}

// handleTires serves GET /tires: the four tire pressures and the pressures
// the car recommends, in bar. The car's live stream reports tire pressure
// as unavailable, so this reads them from Tesla's API instead. A sleeping
// car is left asleep and answers 503.
func (s *sender) handleTires(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	status, text, err := s.request(ctx, http.MethodGet, "/api/1/vehicles/"+s.car(ctx)+"/vehicle_data?endpoints=vehicle_state", nil)
	if err != nil || status != http.StatusOK {
		http.Error(w, "The car did not answer", http.StatusServiceUnavailable)
		return
	}
	var out struct {
		Response struct {
			State struct {
				FL    *float64 `json:"tpms_pressure_fl"`
				FR    *float64 `json:"tpms_pressure_fr"`
				RL    *float64 `json:"tpms_pressure_rl"`
				RR    *float64 `json:"tpms_pressure_rr"`
				Front *float64 `json:"tpms_rcp_front_value"`
				Rear  *float64 `json:"tpms_rcp_rear_value"`
			} `json:"vehicle_state"`
		} `json:"response"`
	}
	if json.Unmarshal(text, &out) != nil {
		http.Error(w, "The car did not answer", http.StatusServiceUnavailable)
		return
	}
	t := out.Response.State
	writeJSON(w, map[string]*float64{"TpmsPressureFl": t.FL, "TpmsPressureFr": t.FR, "TpmsPressureRl": t.RL, "TpmsPressureRr": t.RR, "TpmsRecommendedFront": t.Front, "TpmsRecommendedRear": t.Rear})
}

// handleName serves GET /name: what the owner called the car, from Tesla's
// account record, which answers without waking the car.
func (s *sender) handleName(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	status, text, err := s.request(ctx, http.MethodGet, "/api/1/vehicles/"+s.car(ctx), nil)
	var out struct {
		Response struct {
			Name string `json:"display_name"`
		} `json:"response"`
	}
	if err != nil || status != http.StatusOK || json.Unmarshal(text, &out) != nil {
		http.Error(w, "Tesla did not answer", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, out.Response.Name)
}

// Can is what the Tesla login in use allows, which decides the controls
// the page shows.
type Can struct {
	// Sender is true whenever a sender answers at all.
	Sender bool `json:"sender"`
	// Nav is sending destinations.
	Nav bool `json:"nav"`
	// Commands is climate, seats, sentry and software updates.
	Commands bool `json:"commands"`
	// Charging is the charge limit, current, and start and stop.
	Charging bool `json:"charging"`
}

// allowed works out what a login may do from the scopes Tesla granted it.
// Everything but navigation is a signed command and also needs the proxy.
func allowed(scopes []string, signed bool) Can {
	cmds, charging := slices.Contains(scopes, "vehicle_cmds"), slices.Contains(scopes, "vehicle_charging_cmds")
	return Can{Sender: true, Nav: cmds, Commands: cmds && signed, Charging: (cmds || charging) && signed}
}

// scopes reads the granted scopes out of a Tesla access token, which is a
// JWT. The token came from Tesla over TLS, so its signature is not checked.
func scopes(token string) []string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims struct {
		Scopes []string `json:"scp"`
	}
	_ = json.Unmarshal(raw, &claims)
	return claims.Scopes
}

// handleInvoices serves GET /invoices?from=&to=&page=: one page of Tesla's
// own record of paid charging for the car, passed on as Tesla gives it.
func (s *sender) handleInvoices(w http.ResponseWriter, r *http.Request) {
	q := url.Values{"vin": {s.car(r.Context())}, "pageSize": {"25"}, "pageNo": {cmp.Or(r.URL.Query().Get("page"), "1")}}
	for from, to := range map[string]string{"from": "startTime", "to": "endTime"} {
		if v := r.URL.Query().Get(from); v != "" {
			q.Set(to, v)
		}
	}
	s.pass(w, r, "/api/1/dx/charging/history?"+q.Encode(), "application/json")
}

// reads are the records Tesla keeps about a car that the sender passes on
// as Tesla gives them. %s is the car.
var reads = map[string]string{
	"alerts":  "/api/1/vehicles/%s/recent_alerts",
	"notes":   "/api/1/vehicles/%s/release_notes",
	"drivers": "/api/1/vehicles/%s/drivers",
	// The account, not a car.
	"me":      "/api/1/users/me",
	"service": "/api/1/vehicles/%s/service_data",
	// The car answers this one itself, so it has to be awake.
	"schedules": "/api/1/vehicles/%s/vehicle_data?endpoints=charge_schedule_data%%3Bpreconditioning_schedule_data",
}

// handleRead serves GET /read/{what}: one of reads.
func (s *sender) handleRead(w http.ResponseWriter, r *http.Request) {
	path, ok := reads[r.PathValue("what")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.Contains(path, "%s") {
		path = fmt.Sprintf(path, s.car(r.Context()))
	}
	if r.PathValue("what") != "schedules" {
		s.pass(w, r, path, "application/json")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	status, text, err := s.getAwake(ctx, path)
	if err != nil {
		senderRefuse(w, http.StatusServiceUnavailable, say("sender.asleep"))
		return
	}
	relay(w, status, text, "application/json")
}

// getAwake reads what only an awake car answers, waking it first when it
// sleeps. It gives up when ctx ends.
func (s *sender) getAwake(ctx context.Context, path string) (int, []byte, error) {
	for {
		status, text, err := s.request(ctx, http.MethodGet, path, nil)
		if err != nil || status != http.StatusRequestTimeout {
			return status, text, err
		}
		if _, _, err := s.call(ctx, "/api/1/vehicles/"+s.car(ctx)+"/wake_up", nil); err != nil {
			return 0, nil, err
		}
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-time.After(wakePause):
		}
	}
}

// handleInvoice serves GET /invoice/{id}: the PDF Tesla issued for a paid
// charge. id is the invoice's contentId from the charging history.
func (s *sender) handleInvoice(w http.ResponseWriter, r *http.Request) {
	s.pass(w, r, "/api/1/dx/charging/invoice/"+url.PathEscape(r.PathValue("id")), "application/pdf")
}

// pass answers with what Tesla answers to a GET.
func (s *sender) pass(w http.ResponseWriter, r *http.Request, path, kind string) {
	status, text, err := s.request(r.Context(), http.MethodGet, path, nil)
	if err != nil {
		senderRefuse(w, http.StatusBadGateway, say("sender.noAnswer"))
		return
	}
	relay(w, status, text, kind)
}

// relay writes an answer from Tesla, which is of the given kind when it is
// the one asked for.
func relay(w http.ResponseWriter, status int, text []byte, kind string) {
	if status == http.StatusOK {
		w.Header().Set("Content-Type", kind)
	}
	w.WriteHeader(status)
	_, _ = w.Write(text)
}

// handleCan serves GET /can: what the login allows.
func (s *sender) handleCan(w http.ResponseWriter, r *http.Request) {
	token, err := s.token(r.Context())
	if err != nil {
		http.Error(w, "Tesla refused the login", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, allowed(scopes(token), s.signed != ""))
}

// modelLabel turns the car's own description of itself into the words on
// its badge: "model3" with trim "p74d" is a Model 3 Performance.
func modelLabel(carType, trim string) string {
	label, ok := map[string]string{"models": "Model S", "models2": "Model S", "modelx": "Model X", "model3": "Model 3", "modely": "Model Y", "cybertruck": "Cybertruck"}[strings.ToLower(carType)]
	if !ok {
		label = carType
	}
	// Performance trims are badged with a leading p.
	if strings.HasPrefix(strings.ToLower(trim), "p") && label != "" {
		label += " Performance"
	}
	return label
}

// paint turns the car's name for its color, such as "DeepBlue", into a
// color for the car drawn on the page. An unknown name gives none.
func paint(name string) string {
	name = strings.ToLower(name)
	for _, c := range [][2]string{
		{"cherry", "#6b1322"}, {"red", "#c2202e"}, {"blue", "#2a6ff0"}, {"white", "#e9edf2"},
		{"black", "#23262b"}, {"quicksilver", "#b4b9bf"}, {"silver", "#7d848c"}, {"grey", "#5b6168"}, {"gray", "#5b6168"},
	} {
		if strings.Contains(name, c[0]) {
			return c[1]
		}
	}
	return ""
}

// handleModel serves GET /model as "model|color": the car's model and trim,
// then the color to draw it in. The car has to be awake to answer, and is
// not woken for this.
func (s *sender) handleModel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	status, text, err := s.request(ctx, http.MethodGet, "/api/1/vehicles/"+s.car(ctx)+"/vehicle_data?endpoints=vehicle_config", nil)
	var out struct {
		Response struct {
			Config struct {
				CarType string `json:"car_type"`
				Trim    string `json:"trim_badging"`
				Color   string `json:"exterior_color"`
			} `json:"vehicle_config"`
		} `json:"response"`
	}
	if err != nil || status != http.StatusOK || json.Unmarshal(text, &out) != nil {
		http.Error(w, "The car did not answer", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, modelLabel(out.Response.Config.CarType, out.Response.Config.Trim)+"|"+paint(out.Response.Config.Color))
}

// Site is a Supercharger near the car, with how many stalls are free.
type Site struct {
	Name      string  `json:"name"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Miles     float64 `json:"miles"`
	Available int     `json:"available"`
	Total     int     `json:"total"`
	Closed    bool    `json:"closed"`
}

// handleNearby serves GET /nearby: the Superchargers Tesla lists around the
// car's current position. Tesla gives stall counts only for an awake car,
// so a sleeping one is woken first.
func (s *sender) handleNearby(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	status, text, err := s.getAwake(ctx, "/api/1/vehicles/"+s.car(ctx)+"/nearby_charging_sites")
	var out struct {
		Response struct {
			Superchargers []struct {
				Name     string `json:"name"`
				Location struct {
					Lat  float64 `json:"lat"`
					Long float64 `json:"long"`
				} `json:"location"`
				Miles     float64 `json:"distance_miles"`
				Available int     `json:"available_stalls"`
				Total     int     `json:"total_stalls"`
				Closed    bool    `json:"site_closed"`
			} `json:"superchargers"`
		} `json:"response"`
	}
	if err != nil || status != http.StatusOK || json.Unmarshal(text, &out) != nil {
		senderRefuse(w, http.StatusServiceUnavailable, say("sender.asleep"))
		return
	}
	sites := []Site{}
	for _, c := range out.Response.Superchargers {
		sites = append(sites, Site{Name: c.Name, Lat: c.Location.Lat, Lon: c.Location.Long, Miles: c.Miles, Available: c.Available, Total: c.Total, Closed: c.Closed})
	}
	writeJSON(w, sites)
}

// CommandRequest asks the car to do something. Charging: {"action": "limit",
// "percent": 80}, "start", "stop". Climate: "climate_on", "climate_off",
// {"action": "temp", "celsius": 21}, {"action": "defrost", "on": true},
// {"action": "seat_heat", "seat": 0, "level": 3}, {"action": "seat_cool",
// "seat": 1, "level": 2}, {"action": "wheel_heat", "on": true}, {"action":
// "keep", "level": 2}, {"action": "overheat", "on": true}. Sentry mode:
// {"action": "sentry", "on": true}. The body: "lock", "unlock", "honk",
// "flash", {"action": "trunk", "which": "rear"}, {"action": "windows", "on":
// true} to vent and false to close, {"action": "port", "on": true} for the
// charge port door. Schedules: {"action": "charge_schedule", "on": true,
// "lat": 47.6, "lon": -122.3, "days": ["MON", "TUES"], "start": 90} charges
// from 1:30 AM, and {"action": "precondition_schedule", ..., "minutes": 450}
// has the cabin ready at 7:30 AM. With "id" they change a schedule the car
// has; "charge_schedule_remove" and "precondition_schedule_remove" drop it.
// Limits on driving, each with its 4-digit "pin": "valet", "speed_limit",
// "pin_to_drive". {"action": "speed_limit_set", "mph": 70}. Also {"action":
// "name", "name": "Rosie"}, {"action": "guest", "on": true}, {"action":
// "bioweapon", "on": true}, "remote_start", {"action": "homelink", "lat":
// 47.6, "lon": -122.3} and {"action": "media", "which": "next"}.
type CommandRequest struct {
	Action  string  `json:"action"`
	Percent int     `json:"percent"`
	Celsius float64 `json:"celsius"`
	On      bool    `json:"on"`
	// Seat counts from the driver's: 0 driver, 1 passenger, 2 rear left,
	// 4 rear middle, 5 rear right. Level is 0 (off) to 3, or for "keep"
	// 0 off, 1 keep, 2 dog, 3 camp.
	Seat  int `json:"seat"`
	Level int `json:"level"`
	// Amps is the charging current for "amps". Minutes is how long from now
	// "update" installs the waiting software update; "update_cancel" calls
	// a scheduled install off.
	Amps    int `json:"amps"`
	Minutes int `json:"minutes"`
	// Which is the trunk for "trunk": "front" or "rear", and the button for
	// "media": "toggle", "next", "previous", "up" or "down".
	Which string  `json:"which"`
	Name  string  `json:"name"`
	Pin   string  `json:"pin"`
	Mph   float64 `json:"mph"`
	// A schedule applies where the car is parked at Lat and Lon. On says
	// whether it is in use and Once whether it runs a single time. ID is 0
	// for a new one. Start and End are minutes after midnight, nil when
	// charging does not wait for a time or has no time to stop at.
	Lat   float64  `json:"lat"`
	Lon   float64  `json:"lon"`
	ID    int64    `json:"id"`
	Days  []string `json:"days"`
	Start *int     `json:"start"`
	End   *int     `json:"end"`
	Once  bool     `json:"once"`
}

// weekdays are Tesla's names for the days. The car keeps a schedule's days
// as a number with one bit for each, Sunday the lowest.
var weekdays = []string{"SUN", "MON", "TUES", "WED", "THURS", "FRI", "SAT"}

// dayNames lists the days in the car's number.
func dayNames(mask int) []string {
	out := []string{}
	for i, day := range weekdays {
		if mask&(1<<i) != 0 {
			out = append(out, day)
		}
	}
	return out
}

// dayMask is the car's number for some days. ok is false for no days and
// for a name that is not a day.
func dayMask(days []string) (mask int, ok bool) {
	for _, day := range days {
		i := slices.Index(weekdays, day)
		if i < 0 {
			return 0, false
		}
		mask |= 1 << i
	}
	return mask, mask != 0
}

var validPin = regexp.MustCompile(`^[0-9]{4}$`)

// mediaCommands are Tesla's names for the buttons of "media".
var mediaCommands = map[string]string{"toggle": "media_toggle_playback", "next": "media_next_track", "previous": "media_prev_track", "up": "media_volume_up", "down": "media_volume_down"}

// schedule is what Tesla's two kinds of schedule have in common. ok is
// false when a part of it is missing or out of range.
func (r CommandRequest) schedule() (body map[string]any, ok bool) {
	mask, ok := dayMask(r.Days)
	if !ok || r.ID < 0 || !(SendRequest{Lat: r.Lat, Lon: r.Lon}).valid() {
		return nil, false
	}
	body = map[string]any{"lat": r.Lat, "lon": r.Lon, "days_of_week": strings.Join(dayNames(mask), ","), "enabled": r.On, "one_time": r.Once}
	if r.ID != 0 {
		body["id"] = r.ID
	}
	return body, true
}

// ofDay reports whether a time in minutes after midnight is one.
func ofDay(minutes int) bool { return minutes >= 0 && minutes < 24*60 }

// handleCommand serves POST /command. These commands are only accepted
// signed, so they go through the signing proxy.
func (s *sender) handleCommand(w http.ResponseWriter, r *http.Request) {
	var req CommandRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		senderRefuse(w, http.StatusBadRequest, say("error.request"))
		return
	}
	command, body := "", map[string]any{}
	level := req.Level >= 0 && req.Level <= 3
	pin := validPin.MatchString(req.Pin)
	name := strings.TrimSpace(req.Name)
	schedule, scheduled := req.schedule()
	switch {
	case req.Action == "limit" && req.Percent >= 50 && req.Percent <= 100:
		command, body = "set_charge_limit", map[string]any{"percent": req.Percent}
	case req.Action == "start":
		command = "charge_start"
	case req.Action == "stop":
		command = "charge_stop"
	case req.Action == "climate_on":
		command = "auto_conditioning_start"
	case req.Action == "climate_off":
		command = "auto_conditioning_stop"
	case req.Action == "temp" && req.Celsius >= 15 && req.Celsius <= 28:
		command, body = "set_temps", map[string]any{"driver_temp": req.Celsius, "passenger_temp": req.Celsius}
	case req.Action == "defrost":
		command, body = "set_preconditioning_max", map[string]any{"on": req.On, "manual_override": true}
	case req.Action == "seat_heat" && slices.Contains([]int{0, 1, 2, 4, 5}, req.Seat) && level:
		command, body = "remote_seat_heater_request", map[string]any{"seat_position": req.Seat, "level": req.Level}
	case req.Action == "seat_cool" && (req.Seat == 0 || req.Seat == 1) && level:
		// Tesla numbers the two ventilated seats from 1 and the levels
		// from 1 for off.
		command, body = "remote_seat_cooler_request", map[string]any{"seat_position": req.Seat + 1, "seat_cooler_level": req.Level + 1}
	case req.Action == "seat_auto" && (req.Seat == 0 || req.Seat == 1):
		command, body = "remote_auto_seat_climate_request", map[string]any{"auto_seat_position": req.Seat + 1, "auto_climate_on": req.On}
	case req.Action == "wheel_heat":
		command, body = "remote_steering_wheel_heater_request", map[string]any{"on": req.On}
	case req.Action == "keep" && level:
		command, body = "set_climate_keeper_mode", map[string]any{"climate_keeper_mode": req.Level, "manual_override": true}
	case req.Action == "amps" && req.Amps >= 1 && req.Amps <= 80:
		command, body = "set_charging_amps", map[string]any{"charging_amps": req.Amps}
	case req.Action == "update" && req.Minutes >= 0 && req.Minutes <= 24*60:
		// The car wants at least two minutes' notice before an install.
		command, body = "schedule_software_update", map[string]any{"offset_sec": max(req.Minutes, 2) * 60}
	case req.Action == "update_cancel":
		command = "cancel_software_update"
	case req.Action == "lock":
		command = "door_lock"
	case req.Action == "unlock":
		command = "door_unlock"
	case req.Action == "trunk" && (req.Which == "front" || req.Which == "rear"):
		command, body = "actuate_trunk", map[string]any{"which_trunk": req.Which}
	case req.Action == "windows":
		command, body = "window_control", map[string]any{"command": map[bool]string{true: "vent", false: "close"}[req.On]}
	case req.Action == "honk":
		command = "honk_horn"
	case req.Action == "flash":
		command = "flash_lights"
	case req.Action == "port":
		command = map[bool]string{true: "charge_port_door_open", false: "charge_port_door_close"}[req.On]
	case req.Action == "charge_schedule" && scheduled && (req.Start != nil || req.End != nil) && (req.Start == nil || ofDay(*req.Start)) && (req.End == nil || ofDay(*req.End)):
		command, body = "add_charge_schedule", schedule
		body["start_enabled"], body["end_enabled"] = req.Start != nil, req.End != nil
		if req.Start != nil {
			body["start_time"] = *req.Start
		}
		if req.End != nil {
			body["end_time"] = *req.End
		}
	case req.Action == "precondition_schedule" && scheduled && ofDay(req.Minutes):
		command, body = "add_precondition_schedule", schedule
		body["precondition_time"] = req.Minutes
	case req.Action == "charge_schedule_remove" && req.ID > 0:
		command, body = "remove_charge_schedule", map[string]any{"id": req.ID}
	case req.Action == "precondition_schedule_remove" && req.ID > 0:
		command, body = "remove_precondition_schedule", map[string]any{"id": req.ID}
	case req.Action == "name" && name != "" && utf8.RuneCountInString(name) <= 50:
		command, body = "set_vehicle_name", map[string]any{"vehicle_name": name}
	case req.Action == "valet" && !req.On:
		command, body = "set_valet_mode", map[string]any{"on": false}
	case req.Action == "valet" && pin:
		command, body = "set_valet_mode", map[string]any{"on": true, "password": req.Pin}
	case req.Action == "pin_to_drive" && pin:
		command, body = "set_pin_to_drive", map[string]any{"on": req.On, "password": req.Pin}
	case req.Action == "speed_limit" && pin:
		command, body = map[bool]string{true: "speed_limit_activate", false: "speed_limit_deactivate"}[req.On], map[string]any{"pin": req.Pin}
	case req.Action == "speed_limit_set" && req.Mph >= 50 && req.Mph <= 90:
		command, body = "speed_limit_set_limit", map[string]any{"limit_mph": req.Mph}
	case req.Action == "guest":
		command, body = "guest_mode", map[string]any{"enable": req.On}
	case req.Action == "bioweapon":
		command, body = "set_bioweapon_mode", map[string]any{"on": req.On, "manual_override": true}
	case req.Action == "remote_start":
		command = "remote_start_drive"
	case req.Action == "homelink" && (SendRequest{Lat: req.Lat, Lon: req.Lon}).valid():
		command, body = "trigger_homelink", map[string]any{"lat": req.Lat, "lon": req.Lon}
	case req.Action == "media" && mediaCommands[req.Which] != "":
		command = mediaCommands[req.Which]
	case req.Action == "sentry":
		command, body = "set_sentry_mode", map[string]any{"on": req.On}
	case req.Action == "overheat":
		command, body = "set_cabin_overheat_protection", map[string]any{"on": req.On, "fan_only": false}
	default:
		senderRefuse(w, http.StatusBadRequest, say("error.request"))
		return
	}
	if s.signed == "" {
		senderRefuse(w, http.StatusServiceUnavailable, say("sender.noControls"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 70*time.Second)
	defer cancel()
	if err := s.command(ctx, s.signed, command, body); err != nil {
		log.Printf("command %s: %v", command, err)
		said := say("sender.unreachable")
		errors.As(err, &said)
		senderRefuse(w, http.StatusBadGateway, said)
		return
	}
	log.Printf("command %s accepted", command)
	w.WriteHeader(http.StatusNoContent)
}

func (s *sender) call(ctx context.Context, path string, body any) (int, []byte, error) {
	return s.request(ctx, http.MethodPost, path, body)
}

func (s *sender) request(ctx context.Context, method, path string, body any) (int, []byte, error) {
	return s.requestAt(ctx, s.api, method, path, body)
}

// maxAnswer is the most read of one answer: an invoice is a PDF, which can
// run to a few megabytes.
const maxAnswer = 8 << 20

func (s *sender) requestAt(ctx context.Context, base, method, path string, body any) (int, []byte, error) {
	token, err := s.token(ctx)
	if err != nil {
		return 0, nil, err
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	s.usage.count(method, path, res.StatusCode)
	text, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	return res.StatusCode, text, err
}

// token returns an access token, renewing it when it is close to expiry.
func (s *sender) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Until(s.expires) > time.Minute {
		return s.access, nil
	}
	saved := savedToken{Seed: s.seed, Refresh: s.seed}
	if raw, err := os.ReadFile(s.state); err == nil {
		var onDisk savedToken
		if json.Unmarshal(raw, &onDisk) == nil && onDisk.Seed == s.seed {
			saved = onDisk
		}
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {s.clientID}, "refresh_token": {saved.Refresh}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out); err != nil || out.Access == "" || out.Refresh == "" {
		return "", say("sender.login")
	}
	saved.Refresh = out.Refresh
	raw, _ := json.Marshal(saved)
	// The old refresh token is already spent, so losing the new one would
	// lock the sender out until the owner signs in again.
	if err := writeFileAtomic(s.state, raw); err != nil {
		return "", fmt.Errorf("saving the new refresh token: %w", err)
	}
	s.access, s.expires = out.Access, time.Now().Add(time.Duration(out.Expires)*time.Second)
	return s.access, nil
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
