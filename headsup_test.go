package main

import (
	"testing"
	"time"
)

func TestHeadsUp(t *testing.T) {
	id := func(v int64) *int64 { return &v }
	places := []Place{{ID: 1, Name: "Work", Lat: 47.6, Lon: -122.3}, {ID: 2, Name: "Home", Lat: 47.1, Lon: -122.4}}
	rule := HeadsUp{ID: 9, From: id(1), To: id(2), Message: "Leaving {from}, on my way {to}."}
	at := time.Date(2026, 1, 5, 17, 0, 0, 0, time.Local)
	work := &position{Lat: 47.6, Lon: -122.3}

	l := &leaving{}
	l.reading("DestinationLocation", []byte(`{"latitude":47.1,"longitude":-122.4}`), work, places, at)
	if !l.reading("Gear", []byte(`"ShiftStateD"`), work, places, at) {
		t.Fatal("a drive has begun")
	}
	if _, ok := l.due(rule, places, at.Add(10*time.Second)); ok {
		t.Error("waits a little for an arrival time")
	}
	l.reading("MinutesToArrival", []byte("42.4"), work, places, at.Add(20*time.Second))
	to, ok := l.due(rule, places, at.Add(20*time.Second))
	if !ok || to != "Home" {
		t.Fatalf("due: %v %q", ok, to)
	}
	text := headsUpText("en", rule, l.from.Name, to, l.minutes, at.Add(20*time.Second), "https://x/s/t/")
	if text != "Leaving Work, on my way Home. Arriving about 5:42 PM, in 42 min. https://x/s/t/" {
		t.Errorf("text: %q", text)
	}
	l.sent[rule.ID] = true
	if _, ok := l.due(rule, places, at.Add(time.Minute)); ok {
		t.Error("sent once a drive")
	}

	// No arrival time ever comes: the message goes without one.
	l = &leaving{}
	l.reading("DestinationLocation", []byte(`{"latitude":47.1,"longitude":-122.4}`), work, places, at)
	l.reading("Gear", []byte(`"ShiftStateD"`), work, places, at)
	if _, ok := l.due(rule, places, at.Add(3*time.Minute)); !ok {
		t.Error("goes without an arrival time after the wait")
	}
	if l.reading("Location", []byte(`{"latitude":47.5,"longitude":-122.3}`), work, places, at.Add(11*time.Minute)) {
		t.Error("too far into the drive to announce")
	}

	for name, c := range map[string]struct {
		start *position
		dest  string
		rule  HeadsUp
		want  bool
	}{
		"from elsewhere":            {&position{Lat: 45, Lon: -120}, `{"latitude":47.1,"longitude":-122.4}`, rule, false},
		"headed elsewhere":          {work, `{"latitude":45,"longitude":-120}`, rule, false},
		"no destination":            {work, `null`, rule, false},
		"leaving only":              {work, `null`, HeadsUp{ID: 1, From: id(1), Message: "x"}, true},
		"headed home from anywhere": {&position{Lat: 45, Lon: -120}, `{"latitude":47.1,"longitude":-122.4}`, HeadsUp{ID: 2, To: id(2), Message: "x"}, true},
		"neither place set":         {work, `null`, HeadsUp{ID: 3, Message: "x"}, false},
	} {
		l := &leaving{}
		l.reading("DestinationLocation", []byte(c.dest), c.start, places, at)
		l.reading("Gear", []byte(`"ShiftStateD"`), c.start, places, at)
		if _, ok := l.due(c.rule, places, at.Add(3*time.Minute)); ok != c.want {
			t.Errorf("%s: due = %v", name, ok)
		}
	}
}
