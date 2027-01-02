package main

import (
	"bytes"
	"context"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// logged is what f writes to the log of a site that follows vins.
func logged(t *testing.T, vins []string, f func()) string {
	t.Helper()
	var out bytes.Buffer
	log.SetOutput(hideVINs(&out, vins))
	defer log.SetOutput(os.Stderr)
	f()
	return out.String()
}

func TestLogShowsTheEndOfAVIN(t *testing.T) {
	const one, two = "TEST00000T0000001", "TEST00000T0000002"
	got := logged(t, []string{one, two}, func() {
		slog.Info("subscribed", "topic", "telemetry/"+one+"/v/+")
		log.Printf("send: Post \"https://example.com/api/1/vehicles/%s/command\": timeout", two)
	})
	if strings.Contains(got, one) || strings.Contains(got, two) {
		t.Errorf("a whole VIN is logged:\n%s", got)
	}
	if !strings.Contains(got, "telemetry/…0001/v/+") || !strings.Contains(got, "vehicles/…0002/command") {
		t.Errorf("the log does not tell the cars apart:\n%s", got)
	}
}

func TestLogKeepsTheNotificationAddressSecret(t *testing.T) {
	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer refuses.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for _, base := range []string{refuses.URL, gone.URL} {
		address := strings.Replace(base, "http://", "http://user:hunter2@", 1) + "/api/webhook/s3cret?token=s3cret"
		got := logged(t, nil, func() {
			if post(context.Background(), address, "", "hello") == nil {
				t.Errorf("%s: no error", base)
			}
		})
		if strings.Contains(got, "s3cret") || strings.Contains(got, "hunter2") || !strings.Contains(got, base) {
			t.Errorf("want %s and nothing more of the address, got:\n%s", base, got)
		}
	}
}

func TestLogNamesNoPositionWhenTheRouterIsDown(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	a := &api{router: gone.URL}
	got := logged(t, nil, func() {
		a.fillGap(context.Background(), position{Lat: 48.8584, Lon: 2.2945}, position{Lat: 48.8738, Lon: 2.295}, time.Now(), time.Now())
	})
	if got == "" || strings.Contains(got, "48.8") {
		t.Errorf("logged:\n%s", got)
	}
}

func TestLogNamesNoStopAtDeparture(t *testing.T) {
	if got := keys([]*words{say("depart.leaving", "minutes", "30"), say("depart.sent", "stop", "Dentist")}); got != "depart.leaving depart.sent" {
		t.Errorf("got %q", got)
	}
}
