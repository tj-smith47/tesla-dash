package main

import (
	"testing"
	"time"
)

func TestChargesAndDrain(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 29, h, m, 0, 0, time.UTC) }
	r := map[string][]sample{
		"ACChargingEnergyIn": {{at(1, 5), 1.5}, {at(2, 0), 11}, {at(9, 0), 0}},
		"ACChargingPower":    {{at(1, 5), 11.2}, {at(2, 0), 7}},
		"BatteryLevel":       {{at(0, 0), 40}, {at(2, 0), 55}, {at(8, 0), 54}, {at(20, 0), 52}},
	}
	got := charges([]stateChange{{at(0, 30), false}, {at(1, 0), true}, {at(1, 1), true}, {at(2, 0), false}, {at(21, 0), true}}, r)
	if len(got) != 2 {
		t.Fatalf("sessions = %d, want 2", len(got))
	}
	c := got[0]
	if !c.Start.Equal(at(1, 0)) || c.End == nil || !c.End.Equal(at(2, 0)) || c.Added != 11 || c.Power != 11.2 || c.Fast || *c.BatteryStart != 40 || *c.BatteryEnd != 55 {
		t.Errorf("first session = %+v", c)
	}
	if got[1].End != nil {
		t.Errorf("the session still running has an end: %+v", got[1])
	}

	// Parked 00:10 to 03:00 with a charge in between, which does not count,
	// then 03:30 to 20:00 losing 55 - 52 = 3 percent over 16.5 hours.
	drives := []Drive{{Start: at(0, 0), End: at(0, 10)}, {Start: at(3, 0), End: at(3, 30)}}
	perDay := drain(drives, got[:1], r["BatteryLevel"], at(20, 0))
	if perDay == nil || *perDay < 4.36 || *perDay > 4.37 {
		t.Errorf("drain = %v, want about 4.36", perDay)
	}
	if drain(drives[:1], nil, r["BatteryLevel"], at(1, 0)) != nil {
		t.Error("under six parked hours should give no figure")
	}
}

func TestDriveDetail(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 29, 8, m, 0, 0, time.UTC) }
	d := Drive{Start: at(10), End: at(40)}
	d.detail(map[string][]sample{
		"VehicleSpeed":    {{at(5), 90}, {at(15), 45}, {at(30), 71}, {at(45), 80}},
		"BatteryLevel":    {{at(0), 80}, {at(35), 70}},
		"EnergyRemaining": {{at(0), 60}, {at(35), 52.5}},
	})
	if *d.MaxSpeed != 71 || *d.BatteryStart != 80 || *d.BatteryEnd != 70 || *d.EnergyUsed != 7.5 || d.OutsideTemp != nil {
		t.Errorf("detail = %v %v %v %v %v", *d.MaxSpeed, *d.BatteryStart, *d.BatteryEnd, *d.EnergyUsed, d.OutsideTemp)
	}
}
