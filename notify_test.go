package main

import (
	"testing"
	"time"
)

func TestCarAlerts(t *testing.T) {
	c := &carState{}
	at := time.Date(2026, 1, 5, 14, 0, 0, 0, time.Local)
	feed := func(field, payload string, after time.Duration) *alert {
		at = at.Add(after)
		return c.reading(field, []byte(payload), at)
	}
	feed("Gear", `"ShiftStateP"`, 0)
	feed("LocatedAtHome", "false", 0)
	feed("Locked", "true", 0)
	feed("BatteryLevel", "40", 0)
	feed("ChargeLimitSoc", "80", 0)
	feed("DetailedChargeState", `"DetailedChargeStateDisconnected"`, 0)
	if a := feed("SentryMode", `"SentryModeStateAware"`, 0); a != nil {
		t.Errorf("aware is not an alarm: %+v", a)
	}
	if a := feed("SentryMode", `"SentryModeStatePanic"`, 0); a == nil || a.key != alertSentry {
		t.Errorf("alarm: %+v", a)
	}
	if a := feed("SoftwareUpdateVersion", `" "`, 0); a != nil {
		t.Errorf("no update waiting: %+v", a)
	}
	if a := feed("SoftwareUpdateVersion", `"2026.2.1"`, 0); a == nil || a.key != alertUpdate {
		t.Errorf("update: %+v", a)
	}
	if a := feed("SoftwareUpdateVersion", `"2026.2.1"`, 0); a != nil {
		t.Errorf("the same update twice: %+v", a)
	}

	feed("Locked", "false", time.Minute)
	if a := c.due(at.Add(5 * time.Minute)); a != nil {
		t.Errorf("unlocked for five minutes: %+v", a)
	}
	if a := c.due(at.Add(11 * time.Minute)); a == nil || a.key != alertUnlocked {
		t.Errorf("unlocked for eleven minutes: %+v", a)
	}
	if a := c.due(at.Add(20 * time.Minute)); a != nil {
		t.Errorf("said once per unlocking: %+v", a)
	}
	feed("Locked", "true", 30*time.Minute)

	feed("LocatedAtHome", "true", 0)
	evening := time.Date(2026, 1, 5, 21, 30, 0, 0, time.Local)
	if a := c.due(evening.Add(-2 * time.Hour)); a != nil {
		t.Errorf("before the evening: %+v", a)
	}
	if a := c.due(evening); a == nil || a.key != alertUnplugged {
		t.Errorf("evening, at home, unplugged: %+v", a)
	}
	if a := c.due(evening.Add(time.Hour)); a != nil {
		t.Errorf("said once a day: %+v", a)
	}
	c.reading("DetailedChargeState", []byte(`"DetailedChargeStateCharging"`), evening)
	if a := c.due(evening.Add(24 * time.Hour)); a != nil {
		t.Errorf("plugged in: %+v", a)
	}
	c.reading("Gear", []byte(`"ShiftStateD"`), evening)
	c.reading("DetailedChargeState", []byte(`"DetailedChargeStateDisconnected"`), evening)
	if a := c.due(evening.Add(48 * time.Hour)); a != nil {
		t.Errorf("driving: %+v", a)
	}
}
