package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// With only some of it set up, each part gets its own line, failures are
// reported as such, and neither a VIN nor a webhook address is printed.
func TestCheck(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/can":
			_, _ = w.Write([]byte(`{"sender":true,"nav":true,"commands":true,"charging":true}`))
		case "/api":
			_, _ = w.Write([]byte(`{"features":[]}`))
		}
	}))
	defer up.Close()
	for key, value := range map[string]string{
		"DEMO": "", "VIN": "ABCDEFGHJKLMN0001", "DATABASE_URL": "", "MQTT_URL": "", "MQTT_USER": "", "MQTT_PASSWORD": "",
		"SENDER_URL": up.URL, "GEOCODER_URL": up.URL, "ROUTER_URL": up.URL, "TILES_DIR": t.TempDir(), "PUBLIC_URL": "", "ALERT_URL": "ntfy.example/secret",
	} {
		t.Setenv(key, value)
	}
	var out strings.Builder
	if runCheck(t.Context(), &out) {
		t.Error("passed with variables missing")
	}
	r := &report{out: &out}
	now := time.Now()
	old := now.Add(-25 * time.Hour)
	r.telemetry("ABCDEFGHJKLMN0001", &old, now)
	r.telemetry("ABCDEFGHJKLMN0002", nil, now)
	r.telemetry("ABCDEFGHJKLMN0003", &now, now)
	for _, want := range []string{
		"FAIL  environment      not set: DATABASE_URL, MQTT_URL, MQTT_USER, MQTT_PASSWORD\n",
		"ok    sender           reachable; commands, charging and navigation allowed\n",
		"ok    geocoder         reachable\n",
		"FAIL  router           something answers",
		"ok    tiles ",
		"skip  public link      PUBLIC_URL not set",
		"FAIL  notifications    ALERT_URL is not",
		"FAIL  telemetry        nothing received from VIN ending 0001 in 24 h",
		"FAIL  telemetry        nothing received from VIN ending 0002 yet",
		"ok    telemetry        VIN ending 0003",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no line %q", want)
		}
	}
	if strings.Contains(out.String(), "ABCDEF") || strings.Contains(out.String(), "secret") {
		t.Error("printed something private")
	}
	if t.Failed() {
		t.Log("\n" + out.String())
	}
}
