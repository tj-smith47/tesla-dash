package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDays(t *testing.T) {
	for mask, want := range map[int]string{0: "", 1: "SUN", 14: "MON,TUES,WED", 62: "MON,TUES,WED,THURS,FRI", 64: "SAT", 127: "SUN,MON,TUES,WED,THURS,FRI,SAT"} {
		names := dayNames(mask)
		if got := strings.Join(names, ","); got != want {
			t.Errorf("dayNames(%d) = %s, want %s", mask, got, want)
		}
		if back, ok := dayMask(names); back != mask || ok != (mask != 0) {
			t.Errorf("dayMask(%v) = %d, %v", names, back, ok)
		}
	}
	if _, ok := dayMask([]string{"MON", "TUE"}); ok {
		t.Error("TUE is not one of Tesla's names")
	}
}

// What each request becomes at the signing proxy; an empty want is refused
// before it gets there.
func TestCommands(t *testing.T) {
	var got string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:] + " " + string(body)
		_, _ = w.Write([]byte(`{"response":{"result":true}}`))
	}))
	defer proxy.Close()
	s := &sender{vins: []string{"VIN"}, api: proxy.URL, signed: proxy.URL, client: proxy.Client(), access: "a", expires: time.Now().Add(time.Hour)}
	const at = `"lat":47.5,"lon":-122,`
	for _, c := range [][2]string{
		{`{"action":"charge_schedule",` + at + `"on":true,"days":["TUES","MON"],"start":90}`, `add_charge_schedule {"days_of_week":"MON,TUES","enabled":true,"end_enabled":false,"lat":47.5,"lon":-122,"one_time":false,"start_enabled":true,"start_time":90}`},
		{`{"action":"charge_schedule",` + at + `"id":7,"days":["SUN"],"end":0,"once":true}`, `add_charge_schedule {"days_of_week":"SUN","enabled":false,"end_enabled":true,"end_time":0,"id":7,"lat":47.5,"lon":-122,"one_time":true,"start_enabled":false}`},
		{`{"action":"charge_schedule",` + at + `"days":["SUN"],"start":1440}`, ""},
		{`{"action":"charge_schedule",` + at + `"days":["SUN"],"start":-1}`, ""},
		{`{"action":"charge_schedule",` + at + `"days":["SUN"]}`, ""},
		{`{"action":"charge_schedule",` + at + `"days":[],"start":90}`, ""},
		{`{"action":"charge_schedule",` + at + `"days":["ALL"],"start":90}`, ""},
		{`{"action":"charge_schedule","days":["SUN"],"start":90}`, ""},
		{`{"action":"charge_schedule_remove","id":7}`, `remove_charge_schedule {"id":7}`},
		{`{"action":"charge_schedule_remove"}`, ""},
		{`{"action":"precondition_schedule",` + at + `"on":true,"days":["SAT"],"minutes":450}`, `add_precondition_schedule {"days_of_week":"SAT","enabled":true,"lat":47.5,"lon":-122,"one_time":false,"precondition_time":450}`},
		{`{"action":"precondition_schedule",` + at + `"days":["SAT"],"minutes":1440}`, ""},
		{`{"action":"precondition_schedule_remove","id":8}`, `remove_precondition_schedule {"id":8}`},
		{`{"action":"schedule","on":true,"minutes":90}`, ""},
		{`{"action":"amps","amps":80}`, `set_charging_amps {"charging_amps":80}`},
		{`{"action":"amps","amps":81}`, ""},
		{`{"action":"amps"}`, ""},
		{`{"action":"name","name":" Rosie "}`, `set_vehicle_name {"vehicle_name":"Rosie"}`},
		{`{"action":"name","name":"` + strings.Repeat("é", 50) + `"}`, `set_vehicle_name {"vehicle_name":"` + strings.Repeat("é", 50) + `"}`},
		{`{"action":"name","name":"` + strings.Repeat("a", 51) + `"}`, ""},
		{`{"action":"name","name":"  "}`, ""},
		{`{"action":"valet","on":true,"pin":"1234"}`, `set_valet_mode {"on":true,"password":"1234"}`},
		{`{"action":"valet","on":true,"pin":"123"}`, ""},
		{`{"action":"valet","on":false}`, `set_valet_mode {"on":false}`},
		{`{"action":"pin_to_drive","on":true,"pin":"0000"}`, `set_pin_to_drive {"on":true,"password":"0000"}`},
		{`{"action":"pin_to_drive","on":false}`, ""},
		{`{"action":"pin_to_drive","on":true,"pin":"12345"}`, ""},
		{`{"action":"speed_limit","on":true,"pin":"1234"}`, `speed_limit_activate {"pin":"1234"}`},
		{`{"action":"speed_limit","on":false,"pin":"1234"}`, `speed_limit_deactivate {"pin":"1234"}`},
		{`{"action":"speed_limit","on":true,"pin":"12a4"}`, ""},
		{`{"action":"speed_limit_set","mph":70.2}`, `speed_limit_set_limit {"limit_mph":70.2}`},
		{`{"action":"speed_limit_set","mph":120}`, ""},
		{`{"action":"guest","on":true}`, `guest_mode {"enable":true}`},
		{`{"action":"bioweapon","on":true}`, `set_bioweapon_mode {"manual_override":true,"on":true}`},
		{`{"action":"remote_start"}`, `remote_start_drive {}`},
		{`{"action":"homelink",` + at + `"on":true}`, `trigger_homelink {"lat":47.5,"lon":-122}`},
		{`{"action":"homelink"}`, ""},
		{`{"action":"media","which":"previous"}`, `media_prev_track {}`},
		{`{"action":"media","which":"loud"}`, ""},
	} {
		got = ""
		rec := httptest.NewRecorder()
		s.handleCommand(rec, httptest.NewRequest(http.MethodPost, "/command", strings.NewReader(c[0])))
		if got != c[1] || (rec.Code == http.StatusNoContent) != (c[1] != "") {
			t.Errorf("%s\n sent %s\n want %s (status %d)", c[0], got, c[1], rec.Code)
		}
	}
}

// Schedules come from the car, which is woken for them. The other records
// do not need it awake.
func TestReadSchedulesWakesTheCar(t *testing.T) {
	var calls []string
	asleep := true
	tesla := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RequestURI())
		switch {
		case strings.HasSuffix(r.URL.Path, "/wake_up"):
			asleep = false
		case asleep:
			w.WriteHeader(http.StatusRequestTimeout)
		default:
			_, _ = w.Write([]byte(`{"response":{}}`))
		}
	}))
	defer tesla.Close()
	old := wakePause
	wakePause = 0
	defer func() { wakePause = old }()
	s := &sender{vins: []string{"VIN"}, api: tesla.URL, client: tesla.Client(), access: "a", expires: time.Now().Add(time.Hour)}
	for what, want := range map[string]int{"alerts": http.StatusRequestTimeout, "schedules": http.StatusOK} {
		asleep, calls = true, nil
		req := httptest.NewRequest(http.MethodGet, "/read/"+what, nil)
		req.SetPathValue("what", what)
		rec := httptest.NewRecorder()
		s.handleRead(rec, req)
		if rec.Code != want {
			t.Errorf("%s: status %d after %v", what, rec.Code, calls)
		}
		if n := map[string]int{"alerts": 1, "schedules": 3}[what]; len(calls) != n {
			t.Errorf("%s: calls %v", what, calls)
		}
	}
}

func TestParseSchedules(t *testing.T) {
	got, err := parseSchedules([]byte(`{"response":{"charge_schedule_data":{"charge_schedules":[{"id":1700000001,"name":"","days_of_week":14,"start_enabled":true,"start_time":960,"end_enabled":false,"end_time":360,"one_time":false,"enabled":false,"latitude":47.61,"longitude":-122.33}]},
		"preconditioning_schedule_data":{"precondition_schedules":[{"id":1700000002,"days_of_week":62,"precondition_time":915,"one_time":true,"enabled":true,"latitude":40,"longitude":-100}]}}}`),
		[]Place{{Name: "Home", Lat: 47.61, Lon: -122.33}})
	if err != nil {
		t.Fatal(err)
	}
	start, ready := 960, 915
	want := Schedules{
		Charge:       []Schedule{{ID: 1700000001, Days: []string{"MON", "TUES", "WED"}, Start: &start, Lat: 47.61, Lon: -122.33, Place: "Home"}},
		Precondition: []Schedule{{ID: 1700000002, Days: []string{"MON", "TUES", "WED", "THURS", "FRI"}, On: true, Once: true, Ready: &ready, Lat: 40, Lon: -100}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if none, err := parseSchedules([]byte(`{"response":{}}`), nil); err != nil || none.Charge == nil || none.Precondition == nil {
		t.Errorf("a car without schedules: %+v %v", none, err)
	}
}

func TestParseAlerts(t *testing.T) {
	got, err := parseAlerts([]byte(`{"response":{"recent_alerts":[
		{"name":"Older","time":"Mon, 7 Dec 2026 09:00:00 +0000","audiences":["customer"],"user_text":"Just a headline"},
		{"name":"Hidden","time":"Tue, 29 Dec 2026 15:00:00 +0000","audiences":["service"],"user_text":"For the workshop/x"},
		{"name":"UI_a080_DashcamUsbDriveSlow","time":"Tue, 29 Dec 2026 09:00:00 +0000","audiences":["customer","service"],"user_text":"Some clips not saved - USB too slow for Dashcam/Use device with write speed over 4MB/s."}]}}`))
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if a := got[0]; a.Title != "Some clips not saved - USB too slow for Dashcam" || a.Advice != "Use device with write speed over 4MB/s." || a.At == nil || a.At.UTC().Hour() != 9 {
		t.Errorf("newest: %+v", a)
	}
	if a := got[1]; a.Title != "Just a headline" || a.Advice != "" || a.At == nil {
		t.Errorf("older: %+v", a)
	}
}

func TestDriversAreNamesOnly(t *testing.T) {
	got, err := parseDrivers([]byte(`{"response":[{"driver_first_name":"A","driver_last_name":"B","user_id":123,"public_key":"secret","active_pubkeys":["k1","k2"]},{"driver_first_name":"C","driver_last_name":""},{"user_id":5}],"count":3}`))
	if err != nil || !slices.Equal(got, []Driver{{Name: "A B", Keys: 2}, {Name: "C"}}) {
		t.Errorf("%+v %v", got, err)
	}
	if out, _ := json.Marshal(got); strings.Contains(string(out), "k1") || strings.Contains(string(out), "secret") || strings.Contains(string(out), "123") {
		t.Errorf("ids or keys passed on: %s", out)
	}
}

func TestParseService(t *testing.T) {
	for in, want := range map[string]Service{
		`{"response":{}}`: {Details: []string{}},
		`{"response":{"service_status":"in_service","n":3,"a":"Springfield"}}`: {In: true, Details: []string{"Springfield", "in_service"}},
	} {
		if got, err := parseService([]byte(in)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
}

func TestDoors(t *testing.T) {
	for in, want := range map[string]string{
		`{"DriverFront":true,"DriverRear":false,"TrunkRear":true}`: "DriverFront TrunkRear",
		`"DriverFront|TrunkRear"`:                                  "DriverFront TrunkRear",
		`"PassengerRear"`:                                          "PassengerRear",
		`{"DriverFront":false}`:                                    "",
		`""`:                                                       "",
	} {
		got := doors(json.RawMessage(in))
		var open []string
		for _, door := range doorNames {
			if got[door] {
				open = append(open, door)
			}
		}
		if strings.Join(open, " ") != want || len(got) != len(doorNames) {
			t.Errorf("doors(%s) = %v, want %q open", in, got, want)
		}
	}
}

func TestCurve(t *testing.T) {
	from := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	at := func(minutes int, v float64) sample {
		return sample{T: from.Add(time.Duration(minutes) * time.Minute), V: v}
	}
	to := from.Add(30 * time.Minute)
	battery := []sample{at(-5, 20), at(10, 40), at(20, 60)}
	for _, c := range []struct {
		name string
		in   map[string][]sample
		want [][2]float64
	}{
		{"fast, with no power at the ends and readings outside left out", map[string][]sample{"BatteryLevel": battery, "ACChargingPower": {at(1, 0)}, "DCChargingPower": {at(-1, 99), at(0, 0), at(1, 150), at(11, 120), at(21, 80), at(30, 0), at(31, 70)}}, [][2]float64{{20, 150}, {40, 120}, {60, 80}}},
		{"at home", map[string][]sample{"BatteryLevel": battery, "ACChargingPower": {at(1, 11), at(12, 10)}, "DCChargingPower": {at(1, 0)}}, [][2]float64{{20, 11}, {40, 10}}},
		{"battery never reported", map[string][]sample{"ACChargingPower": {at(1, 11)}}, [][2]float64{}},
	} {
		if got := curve(c.in, from, to); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDue(t *testing.T) {
	a := &api{}
	if !a.due("tires", time.Hour) || a.due("tires", time.Hour) || !a.due("model", time.Hour) || !a.due("tires", 0) {
		t.Error("due must allow the first ask of each kind and then wait")
	}
}

func TestModelYear(t *testing.T) {
	for vin, want := range map[string]int{"TESTVIN00T0000001": 2026, "TESTVIN00J0000001": 2018, "TESTVIN0000000001": 0, "short": 0} {
		if got := modelYear(vin); got != want {
			t.Errorf("%s: %d, want %d", vin, got, want)
		}
	}
	model := "Model 3 Performance"
	a := &api{vin: "TESTVIN00T0000001"}
	a.cars = []*api{{}, a}
	a.model.Store(&model)
	for form, want := range map[string]string{"": "'26 Model 3 Performance", "full": "2026 Model 3 Performance", "off": "Model 3 Performance"} {
		t.Setenv("CAR_YEAR", form)
		if got := a.badge(); got != want {
			t.Errorf("CAR_YEAR=%q: %q, want %q", form, got, want)
		}
	}
}

func TestProfilePictureOnlyFromTesla(t *testing.T) {
	for picture, want := range map[string]bool{
		"https://vehicle-files.prd.usw2.vn.cloud.tesla.com/a.jpg": true,
		"http://files.tesla.com/a.jpg":                            false,
		"https://tesla.com.example.org/a.jpg":                     false,
		"https://example.org/a.jpg":                               false,
		"":                                                        false,
	} {
		a := &api{}
		a.kept.Store("me", kept{time.Now(), []byte(`{"response":{"full_name":" A B ","email":"a@example.org","profile_image_url":"` + picture + `"}}`)})
		p, ok := a.profile(t.Context())
		if !ok || p.Name != "A B" || p.Picture != want {
			t.Errorf("%q: %+v %v", picture, p, ok)
		}
	}
}
