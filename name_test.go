package main

import "testing"

func TestNamedPutsTheCarsNameInMessages(t *testing.T) {
	if got := named("The car is asleep"); got != "The car is asleep" {
		t.Errorf("with no name known: %q", got)
	}
	setVehicleName([]byte(`"Tesla Dash"`))
	defer vehicleName.Store(nil)
	for in, want := range map[string]string{
		"Next stop sent to the car: Home": "Next stop sent to Tesla Dash: Home",
		"The car refused":                 "Tesla Dash refused",
		"Portland is on the car's screen": "Portland is on Tesla Dash's screen",
		"the carpet":                      "the carpet",
	} {
		if got := named(in); got != want {
			t.Errorf("named(%q) = %q, want %q", in, got, want)
		}
	}
}
