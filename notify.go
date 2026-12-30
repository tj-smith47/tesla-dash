package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"
)

// The alerts about the car itself, each behind its own switch. Ones the
// Tesla app already sends, such as charging finished, are left to it.
const (
	alertTire      = "alertLowTire"
	alertSentry    = "alertSentry"
	alertUpdate    = "alertUpdate"
	alertUnlocked  = "alertUnlocked"
	alertUnplugged = "alertUnplugged"
)

var settingKeys = []string{alertTire, alertSentry, alertUpdate, alertUnlocked, alertUnplugged}

// unlockedFor is how long the car may sit unlocked away from home before
// its owner is told.
const unlockedFor = 10 * time.Minute

// plugHour is the hour of the evening, in the server's time zone (TZ), by
// which a car at home is expected to be plugged in. PLUG_REMINDER_HOUR
// changes it.
func plugHour() int {
	if h, err := strconv.Atoi(os.Getenv("PLUG_REMINDER_HOUR")); err == nil && h >= 0 && h <= 23 {
		return h
	}
	return 21
}

// carState is what the car last reported, as far as the alerts need it.
type carState struct {
	mu                                    sync.Mutex
	parked, unlocked, home, plugged, seen bool
	unlockedAt                            time.Time
	battery, limit                        float64
	update                                string
	toldUnlocked                          bool
	toldUnplugged                         string // the day it was last said, as 2006-01-02
}

// alert is a message and the switch that has to be on for it to be sent.
type alert struct{ key, message string }

// reading takes one reading and returns the alert it calls for at once, if
// any: the alarm going off, or a software update becoming ready.
func (c *carState) reading(field string, payload []byte, now time.Time) *alert {
	c.mu.Lock()
	defer c.mu.Unlock()
	var text string
	var number float64
	var flag bool
	json.Unmarshal(payload, &text)
	json.Unmarshal(payload, &number)
	json.Unmarshal(payload, &flag)
	switch field {
	case "Gear":
		c.parked, c.seen = text == "ShiftStateP" || string(payload) == "null", true
	case "Locked":
		if c.unlocked == flag || c.unlockedAt.IsZero() {
			c.unlockedAt = now
		}
		c.unlocked = !flag
		if flag {
			c.toldUnlocked = false
		}
	case "LocatedAtHome":
		c.home = flag
	case "DetailedChargeState":
		c.plugged = text != "" && text != "DetailedChargeStateDisconnected"
	case "BatteryLevel":
		c.battery = number
	case "ChargeLimitSoc":
		c.limit = number
	case "SentryMode":
		if text == "SentryModeStatePanic" {
			return &alert{alertSentry, "The car's alarm is going off."}
		}
	case "SoftwareUpdateVersion":
		was := c.update
		c.update = text
		// The car reports a blank or a lone space when nothing is waiting.
		if len(text) > 1 && text != was {
			return &alert{alertUpdate, "Software update " + text + " is ready to install."}
		}
	}
	return nil
}

// due returns the alert that the passing of time calls for, if any: the car
// left unlocked away from home, or at home in the evening and not plugged
// in. Each is said once: per unlocking, and per day.
func (c *carState) due(now time.Time) *alert {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.seen || !c.parked {
		return nil
	}
	if c.unlocked && !c.home && !c.toldUnlocked && now.Sub(c.unlockedAt) >= unlockedFor {
		c.toldUnlocked = true
		return &alert{alertUnlocked, fmt.Sprintf("The car has been unlocked for %d minutes, away from home.", int(now.Sub(c.unlockedAt).Minutes()))}
	}
	// With room to charge: a car already at its limit needs no cable.
	limit := c.limit
	if limit == 0 {
		limit = 80
	}
	day := now.Format("2006-01-02")
	if c.home && !c.plugged && c.battery > 0 && c.battery < limit-5 && now.Hour() >= plugHour() && c.toldUnplugged != day {
		c.toldUnplugged = day
		return &alert{alertUnplugged, fmt.Sprintf("The car is at home at %.0f%% and not plugged in.", c.battery)}
	}
	return nil
}
