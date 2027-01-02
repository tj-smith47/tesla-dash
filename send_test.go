package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A sleeping car is woken and the command retried, and each new refresh
// token is saved because the old one is spent.
func TestSenderWakesTheCarAndKeepsItsLogin(t *testing.T) {
	var calls []string
	asleep := true
	tesla := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch {
		case r.URL.Path == "/token":
			_ = r.ParseForm()
			if r.Form.Get("refresh_token") != "seed" {
				t.Errorf("refresh token = %q", r.Form.Get("refresh_token"))
			}
			_, _ = w.Write([]byte(`{"access_token":"a1","refresh_token":"r2","expires_in":28800}`))
		case r.Header.Get("Authorization") != "Bearer a1":
			w.WriteHeader(http.StatusUnauthorized)
		case strings.HasSuffix(r.URL.Path, "/wake_up"):
			asleep = false
		case asleep:
			w.WriteHeader(http.StatusRequestTimeout)
		default:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["lat"] != 47.5 || body["lon"] != -100.0 {
				t.Errorf("body = %v", body)
			}
			_, _ = w.Write([]byte(`{"response":{"result":true,"reason":""}}`))
		}
	}))
	defer tesla.Close()

	s := &sender{clientID: "c", vins: []string{"VIN"}, api: tesla.URL, tokenURL: tesla.URL + "/token", state: filepath.Join(t.TempDir(), "token.json"), seed: "seed", client: tesla.Client()}
	old := wakePause
	wakePause = 0
	defer func() { wakePause = old }()
	if err := s.send(context.Background(), SendRequest{Lat: 47.5, Lon: -100.0}); err != nil {
		t.Fatal(err)
	}
	want := "/token /api/1/vehicles/VIN/command/navigation_gps_request /api/1/vehicles/VIN/wake_up /api/1/vehicles/VIN/command/navigation_gps_request"
	if got := strings.Join(calls, " "); got != want {
		t.Errorf("calls = %s", got)
	}
	raw, _ := os.ReadFile(s.state)
	if string(raw) != `{"seed":"seed","refresh":"r2"}` {
		t.Errorf("saved = %s", raw)
	}
}

func TestSendRequestValid(t *testing.T) {
	for req, want := range map[SendRequest]bool{
		{Lat: 47.5, Lon: -100}: true,
		{Lat: 0, Lon: 0}:       false,
		{Lat: 91, Lon: 0}:      false,
		{Lat: 47, Lon: -181}:   false,
	} {
		if req.valid() != want {
			t.Errorf("%+v valid = %v", req, !want)
		}
	}
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		scopes []string
		signed bool
		want   Can
	}{
		{[]string{"vehicle_device_data"}, true, Can{Sender: true}},
		{[]string{"vehicle_cmds"}, false, Can{Sender: true, Nav: true}},
		{[]string{"vehicle_charging_cmds"}, true, Can{Sender: true, Charging: true}},
		{[]string{"vehicle_cmds", "vehicle_charging_cmds"}, true, Can{Sender: true, Nav: true, Commands: true, Charging: true}},
	} {
		if got := allowed(c.scopes, c.signed); got != c.want {
			t.Errorf("allowed(%v, %v) = %+v, want %+v", c.scopes, c.signed, got, c.want)
		}
	}
	// {"scp":["openid","vehicle_cmds"]}
	if got := scopes("x.eyJzY3AiOlsib3BlbmlkIiwidmVoaWNsZV9jbWRzIl19.y"); len(got) != 2 || got[1] != "vehicle_cmds" {
		t.Errorf("scopes = %v", got)
	}
}
