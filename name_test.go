package main

import "testing"

func TestNamedPutsTheCarsNameInMessages(t *testing.T) {
	a := &api{}
	if got := a.named("en", "The car is asleep"); got != "The car is asleep" {
		t.Errorf("with no name known: %q", got)
	}
	a.setName([]byte(`"Rosie"`))
	for in, want := range map[string]string{
		"Next stop sent to the car: Home": "Next stop sent to Rosie: Home",
		"The car refused":                 "Rosie refused",
		"Portland is on the car's screen": "Portland is on Rosie's screen",
		"the carpet":                      "the carpet",
	} {
		if got := a.named("en", in); got != want {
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

func TestPaint(t *testing.T) {
	for in, want := range map[string]string{"DeepBlue": "#2a6ff0", "MidnightCherryRed": "#6b1322", "RedMulticoat": "#c2202e", "Quicksilver": "#b4b9bf", "MidnightSilver": "#7d848c", "StealthGrey": "#5b6168", "Unheard": ""} {
		if got := paint(in); got != want {
			t.Errorf("paint(%q) = %q, want %q", in, got, want)
		}
	}
}
