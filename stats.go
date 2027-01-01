package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// sample is one numeric reading.
type sample struct {
	T time.Time
	V float64
}

// latest reads the newest reading of each field, looked up field by field
// in the index: the time it takes does not grow with the history. nulls
// says whether a null, which the car sends for "not known", counts.
func (a *api) latest(ctx context.Context, nulls bool, fields ...string) ([]reading, error) {
	rows, err := a.db.Query(ctx, `SELECT l.ts, f, l.value FROM unnest($1::text[]) f CROSS JOIN LATERAL
		(SELECT ts, value FROM readings WHERE field = f AND ($2 OR jsonb_typeof(value) <> 'null') ORDER BY ts DESC LIMIT 1) l`, fields, nulls)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (rd reading, err error) {
		return rd, row.Scan(&rd.TS, &rd.Field, &rd.Value)
	})
}

// series loads the numeric readings of fields between from and to, oldest
// first, with the last reading of each before from so the value at the
// start of the range is known.
func (a *api) series(ctx context.Context, from, to time.Time, fields ...string) (map[string][]sample, error) {
	rows, err := a.db.Query(ctx, `
		SELECT ts, field, value FROM readings
		WHERE ts >= $1 AND ts < $2 AND field = ANY($3) AND jsonb_typeof(value) = 'number'
		UNION ALL
		(SELECT l.ts, f, l.value FROM unnest($3::text[]) f CROSS JOIN LATERAL
		 (SELECT ts, value FROM readings WHERE field = f AND ts < $1 AND jsonb_typeof(value) = 'number' ORDER BY ts DESC LIMIT 1) l)
		ORDER BY ts`, from, to, fields)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]sample{}
	for rows.Next() {
		var (
			s     sample
			field string
		)
		if err := rows.Scan(&s.T, &field, &s.V); err != nil {
			return nil, err
		}
		out[field] = append(out[field], s)
	}
	return out, rows.Err()
}

// valueAt is the last reading at or before t.
func valueAt(s []sample, t time.Time) *float64 {
	i := sort.Search(len(s), func(i int) bool { return s[i].T.After(t) })
	if i == 0 {
		return nil
	}
	return &s[i-1].V
}

// peak is the largest reading between from and to.
func peak(s []sample, from, to time.Time) *float64 {
	var out *float64
	first := sort.Search(len(s), func(i int) bool { return !s[i].T.Before(from) })
	for i := first; i < len(s) && !s[i].T.After(to); i++ {
		if out == nil || s[i].V > *out {
			out = &s[i].V
		}
	}
	return out
}

// detail fills in a drive's speed, battery, energy and temperature.
func (d *Drive) detail(r map[string][]sample) {
	d.MaxSpeed = peak(r["VehicleSpeed"], d.Start, d.End)
	d.BatteryStart, d.BatteryEnd = valueAt(r["BatteryLevel"], d.Start), valueAt(r["BatteryLevel"], d.End)
	d.OutsideTemp = valueAt(r["OutsideTemp"], d.End)
	if before, after := valueAt(r["EnergyRemaining"], d.Start), valueAt(r["EnergyRemaining"], d.End); before != nil && after != nil && *before > *after {
		used := *before - *after
		d.EnergyUsed = &used
	}
}

// Charge is one charging session.
type Charge struct {
	Start time.Time `json:"start"`
	// End is nil while the car is still charging.
	End   *time.Time `json:"end"`
	Place End        `json:"place"`
	// Added is the energy that went in, in kWh, and Power the highest rate
	// seen, in kW.
	Added        float64  `json:"added"`
	Power        float64  `json:"power"`
	Fast         bool     `json:"fast"`
	BatteryStart *float64 `json:"batteryStart,omitempty"`
	BatteryEnd   *float64 `json:"batteryEnd,omitempty"`
	// Cost is what the session cost: Tesla's own figure when Billed, else
	// an estimate at the price that applies to it.
	Cost   *float64 `json:"cost,omitempty"`
	Billed bool     `json:"billed,omitempty"`
}

// stateChange is a change of the car's charging state.
type stateChange struct {
	T        time.Time
	Charging bool
}

// charges turns charging-state changes into sessions. A session runs from
// the first charging state to the next state that is not charging.
func charges(states []stateChange, r map[string][]sample) []Charge {
	out := []Charge{}
	var open *Charge
	finish := func(end time.Time, ended bool) {
		last := end
		ac, dc := peak(r["ACChargingEnergyIn"], open.Start, last), peak(r["DCChargingEnergyIn"], open.Start, last)
		if ac != nil {
			open.Added = *ac
		}
		if dc != nil && *dc > open.Added {
			open.Added, open.Fast = *dc, true
		}
		for _, field := range []string{"ACChargingPower", "DCChargingPower"} {
			if p := peak(r[field], open.Start, last); p != nil && *p > open.Power {
				open.Power = *p
			}
		}
		open.BatteryStart, open.BatteryEnd = valueAt(r["BatteryLevel"], open.Start), valueAt(r["BatteryLevel"], last)
		if ended {
			open.End = &end
		}
		out = append(out, *open)
		open = nil
	}
	for _, s := range states {
		switch {
		case s.Charging && open == nil:
			open = &Charge{Start: s.T}
		case !s.Charging && open != nil:
			finish(s.T, true)
		}
	}
	if open != nil {
		finish(time.Now(), false)
	}
	return out
}

func (a *api) charges(ctx context.Context, from, to time.Time) ([]Charge, error) {
	rows, err := a.db.Query(ctx, `
		SELECT ts, value FROM readings WHERE field = 'DetailedChargeState' AND ts >= $1 AND ts < $2
		UNION ALL
		(SELECT ts, value FROM readings WHERE field = 'DetailedChargeState' AND ts < $1 ORDER BY ts DESC LIMIT 1)
		ORDER BY ts`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var states []stateChange
	for rows.Next() {
		var (
			ts  time.Time
			raw []byte
		)
		if err := rows.Scan(&ts, &raw); err != nil {
			return nil, err
		}
		var state string
		_ = json.Unmarshal(raw, &state)
		states = append(states, stateChange{T: ts, Charging: state == "DetailedChargeStateCharging" || state == "DetailedChargeStateStarting"})
	}
	if err := rows.Err(); err != nil || len(states) == 0 {
		return []Charge{}, err
	}
	r, err := a.series(ctx, states[0].T, to, "ACChargingEnergyIn", "DCChargingEnergyIn", "ACChargingPower", "DCChargingPower", "BatteryLevel")
	if err != nil {
		return nil, err
	}
	out := charges(states, r)
	places, _ := a.places(ctx)
	for i := range out {
		var raw []byte
		// A charging car is parked, so its last position before the session is
		// where it charged.
		if a.db.QueryRow(ctx, `SELECT value FROM readings WHERE field = 'Location' AND jsonb_typeof(value) = 'object' AND ts <= $1 ORDER BY ts DESC LIMIT 1`, out[i].Start).Scan(&raw) != nil {
			continue
		}
		if p, ok := parsePosition(raw); ok {
			spot := a.settled(ctx, p, out[i].Start)
			out[i].Place = End{Name: placeName(places, spot.Lat, spot.Lon), Address: a.geo.at(ctx, spot.Lat, spot.Lon), Lat: p.Lat, Lon: p.Lon}
		}
	}
	return out, nil
}

// handleCharges serves GET /api/charges?from=&to=.
func (a *api) handleCharges(w http.ResponseWriter, r *http.Request) {
	from, to, ok := timeRange(w, r)
	if !ok {
		return
	}
	out, err := a.charges(r.Context(), from, to)
	if err != nil {
		http.Error(w, "could not load charging sessions", http.StatusInternalServerError)
		return
	}
	places, _ := a.places(r.Context())
	price(out, places, a.prefsNow(r.Context()))
	bill(out, a.invoices(r.Context(), from, to))
	writeJSON(w, out)
}

// Car is the car's latest readings. A reading the car has not sent is left
// out. Units are the car's own: percent, miles, bar, °C.
type Car struct {
	Readings map[string]json.RawMessage `json:"readings"`
	// At is when the newest of them arrived.
	At *time.Time `json:"at"`
	// DrainPerDay is the share of the battery lost per day while parked and
	// not charging over the last week, in percent; nil when the car has not
	// been parked long enough to tell.
	DrainPerDay *float64 `json:"drainPerDay"`
}

var carFields = []string{"ChargePortDoorOpen", "TpmsRecommendedFront", "TpmsRecommendedRear", "BatteryLevel", "RatedRange", "Odometer", "ChargeLimitSoc", "TpmsPressureFl", "TpmsPressureFr", "TpmsPressureRl", "TpmsPressureRr", "Version", "InsideTemp", "OutsideTemp", "DetailedChargeState", "TimeToFullCharge", "Locked", "VehicleSpeed", "ACChargingPower", "DCChargingPower", "HvacPower", "HvacLeftTemperatureRequest", "SeatHeaterLeft", "SeatHeaterRight", "SeatHeaterRearLeft", "SeatHeaterRearCenter", "SeatHeaterRearRight", "ClimateSeatCoolingFrontLeft", "ClimateSeatCoolingFrontRight", "DefrostMode", "ClimateKeeperMode", "CabinOverheatProtectionMode", "HvacSteeringWheelHeatLevel", "SentryMode", "ChargeCurrentRequest", "ChargeCurrentRequestMax", "SoftwareUpdateVersion", "SoftwareUpdateDownloadPercentComplete", "SoftwareUpdateInstallationPercentComplete", "SoftwareUpdateScheduledStartTime", "SoftwareUpdateExpectedDurationMinutes", "VehicleName",
	"DoorState", "FdWindow", "FpWindow", "RdWindow", "RpWindow", "DriverSeatBelt", "PassengerSeatBelt", "DriverSeatOccupied",
	"ChargeAmps", "ChargerVoltage", "LifetimeEnergyUsed", "ModuleTempMax", "ModuleTempMin", "DiStatorTempR", "BatteryHeaterOn",
	"MediaNowPlayingTitle", "MediaNowPlayingArtist", "MediaPlaybackStatus", "MediaAudioVolume",
	"ValetModeEnabled", "SpeedLimitMode", "PinToDriveEnabled", "GuestModeEnabled", "HomelinkNearby", "ServiceMode"}

// handleCar serves GET /api/car.
func (a *api) handleCar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a.tires(ctx)
	car := Car{Readings: map[string]json.RawMessage{}}
	last, err := a.latest(ctx, false, carFields...)
	if err != nil {
		http.Error(w, "could not load the car's readings", http.StatusInternalServerError)
		return
	}
	for _, rd := range last {
		if rd.Field == "DoorState" {
			rd.Value, _ = json.Marshal(doors(rd.Value))
		}
		car.Readings[rd.Field] = rd.Value
		if car.At == nil || rd.TS.After(*car.At) {
			car.At = &rd.TS
		}
	}
	now := time.Now()
	week := now.AddDate(0, 0, -7)
	drives, err1 := a.cut(ctx, week, now)
	sessions, err2 := a.charges(ctx, week, now)
	battery, err3 := a.series(ctx, week, now, "BatteryLevel")
	if err1 == nil && err2 == nil && err3 == nil {
		car.DrainPerDay = drain(drives, sessions, battery["BatteryLevel"], now)
	}
	writeJSON(w, car)
}

// tires stores the car's tire pressures from Tesla's API when the newest
// ones on record are over half an hour old. The live stream reports them as
// unavailable on this car, so without this there would be none. A sleeping
// car is not asked, and an awake one at most every half hour, answered or
// not: its last pressures stay on record.
func (a *api) tires(ctx context.Context) {
	if a.sender == "" {
		return
	}
	var fresh bool
	_ = a.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM readings WHERE field = 'TpmsPressureFl' AND jsonb_typeof(value) = 'number' AND ts > now() - interval '30 minutes')`).Scan(&fresh)
	if fresh || !a.awake(ctx) || !a.due("tires", 30*time.Minute) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.sender+"/tires", nil)
	if err == nil {
		req.Header.Set("X-Vin", a.vin)
	}
	if err != nil {
		return
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = res.Body.Close() }()
	var values map[string]*float64
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&values) != nil {
		return
	}
	for field, v := range values {
		if v != nil && strings.HasPrefix(field, "Tpms") {
			if _, err := a.db.Exec(ctx, `INSERT INTO readings (field, value) VALUES ($1, to_jsonb($2::float8))`, field, *v); err != nil {
				slog.Error("store tire pressure", "field", field, "err", err)
			}
		}
	}
	if low := lowTires(values); len(low) > 0 && a.alertURL != "" && a.setting(ctx, "alertLowTire") {
		// At most one tire alert a day.
		tag, err := a.db.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($2, $1) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value WHERE settings.value <> EXCLUDED.value`, time.Now().Format(time.DateOnly), a.key("lastTireAlert"))
		if err == nil && tag.RowsAffected() == 1 {
			lang := a.lang(ctx)
			for i, tire := range low {
				low[i] = say(tire).in(lang)
			}
			go a.notify(context.WithoutCancel(ctx), say("alert.tires", "tires", strings.Join(low, ", ")))
		}
	}
}

// lowTires names the tires more than 15 percent under the pressure the car
// recommends, by their keys in the catalogs.
func lowTires(values map[string]*float64) []string {
	var low []string
	for _, tire := range [][3]string{{"TpmsPressureFl", "TpmsRecommendedFront", "tires.frontLeft"}, {"TpmsPressureFr", "TpmsRecommendedFront", "tires.frontRight"}, {"TpmsPressureRl", "TpmsRecommendedRear", "tires.rearLeft"}, {"TpmsPressureRr", "TpmsRecommendedRear", "tires.rearRight"}} {
		have, want := values[tire[0]], values[tire[1]]
		if have != nil && want != nil && *have < *want*0.85 {
			low = append(low, tire[2])
		}
	}
	return low
}

// drain is the battery lost per day across the stretches the car sat parked
// without charging. Less than six parked hours in total says too little.
func drain(drives []Drive, sessions []Charge, battery []sample, now time.Time) *float64 {
	var lost, hours float64
	for i, d := range drives {
		until := now
		if i+1 < len(drives) {
			until = drives[i+1].Start
		}
		charged := false
		for _, c := range sessions {
			if c.Start.Before(until) && (c.End == nil || c.End.After(d.End)) {
				charged = true
			}
		}
		before, after := valueAt(battery, d.End), valueAt(battery, until)
		if charged || before == nil || after == nil || *after > *before {
			continue
		}
		lost += *before - *after
		hours += until.Sub(d.End).Hours()
	}
	if hours < 6 {
		return nil
	}
	perDay := lost / hours * 24
	return &perDay
}
