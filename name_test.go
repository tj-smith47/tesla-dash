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

func TestModelLabel(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"model3", "p74d"}:  "Model 3 Performance",
		{"model3", "74d"}:   "Model 3",
		{"modely", ""}:      "Model Y",
		{"roadster2", "x"}:  "roadster2",
		{"", "p100d"}:       "",
		{"Cybertruck", "P"}: "Cybertruck Performance",
	} {
		if got := modelLabel(in[0], in[1]); got != want {
			t.Errorf("modelLabel(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}
