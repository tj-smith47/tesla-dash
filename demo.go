package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// demoVIN is the made-up car DEMO=1 shows. Its tenth character makes it a
// 2026 model.
const demoVIN = "DEMO00000T0000001"

// demoCover is the area the demo's map holds at street level from the start.
const demoCover = "-122.46,47.48,-122.20,47.72"

// demoRoutes are the roads between the demo's places, from OpenStreetMap
// through OSRM, by "from>to".
//
//go:embed demo/routes.json
var demoRoutes []byte

type demoRoute struct {
	Meters  float64      `json:"meters"`
	Seconds float64      `json:"seconds"`
	Path    [][2]float64 `json:"path"`
}

// demoPlaces are public landmarks around Seattle.
var demoPlaces = []Place{
	{Name: "Home", Lat: 47.6686, Lon: -122.3840, Home: true},
	{Name: "Work", Lat: 47.6205, Lon: -122.3493},
	{Name: "Gym", Lat: 47.6615, Lon: -122.3130},
	{Name: "Market", Lat: 47.6097, Lon: -122.3422},
	{Name: "Supercharger, Capitol Hill", Lat: 47.6145, Lon: -122.3180},
}

// demoCar makes up a car's readings.
type demoCar struct {
	routes map[string]demoRoute
	rng    *rand.Rand
	rows   []reading
	// battery is in percent; odometer and selfDriven are in miles.
	battery, odometer, selfDriven float64
}

func (c *demoCar) put(at time.Time, field string, value any) {
	raw, _ := json.Marshal(value)
	c.rows = append(c.rows, reading{VIN: demoVIN, TS: at, Field: field, Value: raw})
}

func (c *demoCar) between(low, high float64) float64 { return low + c.rng.Float64()*(high-low) }

func round(v float64, places int) float64 {
	scale := math.Pow10(places)
	return math.Round(v*scale) / scale
}

// charge fills the battery to a level at up to kw and returns when it ends.
// A battery already about there is left alone.
func (c *demoCar) charge(at time.Time, fast bool, kw, to float64) time.Time {
	from := c.battery
	if to <= from+2 {
		return at
	}
	start := at.Add(3 * time.Minute)
	kind, step, slack := "AC", 10, 1.05
	if fast {
		kind, step, slack = "DC", 2, 1.25
	}
	minutes := max(4, int((to-from)/100*75/kw*60*slack))
	c.put(start, "DetailedChargeState", "DetailedChargeStateCharging")
	if fast {
		c.put(start, "FastChargerType", "FastChargerSupercharger")
	}
	for m := 0; m <= minutes; m += step {
		done := float64(m) / float64(minutes)
		level, power, t := from+(to-from)*done, kw, start.Add(time.Duration(m)*time.Minute)
		if fast {
			power = kw * (1 - 0.75*math.Pow(done, 1.6))
		}
		c.put(t, "BatteryLevel", round(level, 1))
		c.put(t, kind+"ChargingPower", round(power, 1))
		c.put(t, kind+"ChargingEnergyIn", round((level-from)/100*75, 2))
	}
	end := start.Add(time.Duration(minutes) * time.Minute)
	c.battery = to
	c.put(end, "BatteryLevel", to)
	c.put(end, "RatedRange", round(to*2.95+c.between(-1, 1), 1))
	c.put(end, "EnergyRemaining", round(to/100*74.2, 2))
	if fast {
		c.put(end, "DetailedChargeState", "DetailedChargeStateDisconnected")
	} else {
		c.put(end, "DetailedChargeState", "DetailedChargeStateComplete")
	}
	c.put(end, kind+"ChargingPower", 0)
	return end
}

// drive takes one of the routes and returns when it ends. The car drives
// itself for one stretch of it, selfDriving of its length.
func (c *demoCar) drive(start time.Time, route string, selfDriving, temp float64) time.Time {
	leg := c.routes[route]
	length, last := time.Duration(leg.Seconds*1.25*float64(time.Second)), len(leg.Path)-1
	miles := leg.Meters / mile
	use := miles * (0.25 + max(0, 12-temp)*0.004) / 75 * 100
	c.put(start, "Gear", "ShiftStateD")
	c.put(start, "OutsideTemp", temp)
	for i, p := range leg.Path {
		done := float64(i) / float64(last)
		t := start.Add(time.Duration(float64(length) * done))
		c.put(t, "Location", map[string]float64{"latitude": p[0], "longitude": p[1]})
		if i%4 != 0 {
			continue
		}
		speed := 0.0
		if i != 0 && i != last {
			speed = max(4, 38*(1-math.Pow(math.Abs(2*done-1), 3))+c.between(-9, 9))
		}
		level := c.battery - use*done
		c.put(t, "VehicleSpeed", round(speed, 1))
		c.put(t, "BatteryLevel", round(level, 1))
		c.put(t, "EnergyRemaining", round(level/100*74.2, 2))
		c.put(t, "RatedRange", round(level*2.95, 1))
		c.put(t, "Odometer", round(c.odometer+miles*done, 2))
		c.put(t, "SelfDrivingMilesSinceReset", round(c.selfDriven+miles*min(max(done-0.12, 0), selfDriving), 2))
	}
	end := start.Add(length)
	c.battery -= use
	c.odometer += miles
	c.selfDriven += miles * selfDriving
	c.put(end, "Gear", "ShiftStateP")
	c.put(end, "VehicleSpeed", 0)
	c.put(end, "BatteryLevel", round(c.battery, 1))
	return end
}

// demoReadings makes up five weeks of driving that end shortly before now:
// commutes on weekdays, errands on weekends, charges at home and at a
// Supercharger.
func demoReadings(now time.Time) ([]reading, error) {
	c := &demoCar{rng: rand.New(rand.NewPCG(7, 7)), battery: 78, odometer: 11900, selfDriven: 2600}
	if err := json.Unmarshal(demoRoutes, &c.routes); err != nil {
		return nil, err
	}
	now = now.Truncate(time.Second)
	at := func(back, hour, minute int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()-back, hour, minute, 0, 0, now.Location())
	}

	first := at(36, 6, 0)
	c.put(first, "Location", map[string]float64{"latitude": demoPlaces[0].Lat, "longitude": demoPlaces[0].Lon})
	c.put(first, "Gear", "ShiftStateP")
	c.put(first, "BatteryLevel", c.battery)
	c.put(first, "Odometer", c.odometer)
	c.put(first, "Version", "2026.40.2")
	c.put(at(12, 3, 0), "Version", "2026.44.25")

	for back := 35; back > 1; back-- {
		temp, self := 6+c.between(0, 5), c.between(0.4, 0.9)
		if back > 20 {
			temp += 3
		}
		temp = round(temp, 1)
		day := at(back, 0, 0).Weekday()
		switch {
		case day != time.Saturday && day != time.Sunday:
			c.drive(at(back, 8, c.rng.IntN(21)), "Home>Work", self, temp)
			if c.rng.Float64() < 0.3 {
				end := c.drive(at(back, 17, 10), "Work>Market", self, temp)
				c.drive(end.Add(25*time.Minute), "Market>Home", self, temp)
			} else {
				c.drive(at(back, 17, 15+c.rng.IntN(31)), "Work>Home", self, temp)
			}
		case c.rng.Float64() < 0.6:
			end := c.drive(at(back, 10, 30), "Home>Gym", self, temp).Add(70 * time.Minute)
			if c.battery < 72 {
				end = c.drive(end, "Gym>Supercharger", self, temp)
				c.charge(end, true, []float64{150, 170, 240}[c.rng.IntN(3)], 78)
				c.drive(end.Add(30*time.Minute), "Supercharger>Home", self, temp)
			} else {
				c.drive(end, "Gym>Home", self, temp)
			}
		default:
			end := c.drive(at(back, 13, 0), "Home>Market", self, temp)
			c.drive(end.Add(40*time.Minute), "Market>Home", self, temp)
		}
		if c.battery < 62 {
			c.charge(at(back, 22, 30), false, 11, 80)
		}
	}

	c.drive(at(1, 8, 5), "Home>Work", 0.6, 8)
	c.drive(at(1, 12, 20), "Work>Market", 0.6, 8)
	end := c.charge(c.drive(at(1, 17, 40), "Market>Home", 0.6, 8), false, 11, 80)

	// Just after midnight, five hours ago is still yesterday's charge.
	outing := now.Add(-5 * time.Hour)
	if earliest := end.Add(10 * time.Minute); outing.Before(earliest) {
		outing = earliest
	}
	end = c.drive(outing, "Home>Gym", 0.6, 8)
	end = c.drive(end.Add(75*time.Minute), "Gym>Supercharger", 0.8, 8)
	// The newest charge starts low, so that its curve has a shape to show.
	c.battery = 31
	c.put(end, "BatteryLevel", c.battery)
	c.charge(end, true, 170, 74)
	end = c.drive(end.Add(32*time.Minute), "Supercharger>Home", 0.9, 8).Add(5 * time.Second)

	for field, value := range map[string]any{
		"VehicleName": "Rosie", "CarModel": "Model 3 Performance",
		"BatteryLevel": round(c.battery, 1), "RatedRange": round(c.battery*2.95, 0), "ChargeLimitSoc": 80,
		"InsideTemp": 19.5, "OutsideTemp": 8.0,
		"TpmsPressureFl": 2.9, "TpmsPressureFr": 2.9, "TpmsPressureRl": 2.85, "TpmsPressureRr": 2.9,
		"Version": "2026.44.25", "Locked": true, "SentryMode": "SentryModeStateArmed",
		"DetailedChargeState": "DetailedChargeStateDisconnected", "HvacPower": "HvacPowerStateOff",
		"Odometer": round(c.odometer, 1), "LocatedAtHome": true,
		"ModuleTempMin": 17.0, "ModuleTempMax": 18.5, "DiStatorTempR": 24.0, "LifetimeEnergyUsed": 3410.0,
		"ChargeCurrentRequest": 32, "ChargeCurrentRequestMax": 48, "ChargeAmps": 32,
	} {
		c.put(end, field, value)
	}
	return c.rows, nil
}

// seedDemo fills an empty database with the demo car's history, places and
// prices. A database the demo filled before is left as it is, and one that
// holds a real car's readings is refused.
func seedDemo(ctx context.Context, db *pgxpool.Pool) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Two copies starting together must not both find it empty.
	if _, err := tx.Exec(ctx, `LOCK TABLE readings IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var filled, ours bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM readings), EXISTS (SELECT FROM readings WHERE vin = $1)`, demoVIN).Scan(&filled, &ours); err != nil {
		return err
	}
	if ours {
		return nil
	}
	if filled {
		return errors.New("this database holds a real car's readings: give the demo an empty one")
	}
	rows, err := demoReadings(time.Now())
	if err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"readings"}, []string{"vin", "ts", "field", "value"}, pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
		return []any{rows[i].VIN, rows[i].TS, rows[i].Field, []byte(rows[i].Value)}, nil
	})); err != nil {
		return err
	}
	for _, p := range demoPlaces {
		if _, err := tx.Exec(ctx, `INSERT INTO places (name, lat, lon, home) VALUES ($1, $2, $3, $4)`, p.Name, p.Lat, p.Lon, p.Home); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('pref.setup', 'done'), ('pref.price', '0.14'), ('pref.priceFast', '0.42') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	// Two made-up drivers, the second taking the weekends.
	if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('drivers', '["Alex","Robin"]') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	for _, r := range rows {
		if day := r.TS.Weekday(); r.Field != "Gear" || string(r.Value) != `"ShiftStateD"` || (day != time.Saturday && day != time.Sunday) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO drive_drivers (vin, start, driver) VALUES ($1, $2, 'Robin') ON CONFLICT DO NOTHING`, demoVIN, r.TS); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
