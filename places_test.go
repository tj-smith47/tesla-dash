package main

import (
	"slices"
	"testing"
)

func TestPatternsMatchWholeWordsAndPlurals(t *testing.T) {
	for in, want := range map[string][]string{
		"Tony’s Tacos": {`\mtonys?\M`, `\m(tacos?|tacos\w*)\M`},
		"starb":        {`\m(starbs?|starb\w*)\M`},
		"gas":          {`\m(gass?|gas\w*)\M`},
		"  ":           nil,
	} {
		if got := patterns(in); !slices.Equal(got, want) {
			t.Errorf("patterns(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOnePerAddress(t *testing.T) {
	at := func(name, address string, lat float64, confidence float32) business {
		return business{Hit: Hit{Name: name, Lat: lat, Lon: -100.33}, address: address, confidence: confidence}
	}
	found := []business{
		at("Corner Store", "400 Example Ave E", 47.6101, 0.85),
		at("Beauty Counter at Corner Store", "400 EXAMPLE Ave E", 47.6104, 0.85),
		at("Corner Store", "400 Example E", 47.6265, 0.947),
		at("Corner Avenue Southwest", "", 47.62, 0.9),
		at("Corner Store", "900 Route 99", 47.6926, 0.947),
		at("Beauty Counter at Corner Store", "900 Route 99 E", 47.6932, 0.92),
		// The same house number on the same street name a city away is
		// another building.
		at("Corner Store", "400 Example Ave", 48.10, 0.9),
	}
	var got []string
	for _, b := range onePerAddress(found, norm("Corner Store")) {
		got = append(got, b.Name+" @ "+b.address)
	}
	want := []string{"Corner Store @ 400 Example E", "Corner Avenue Southwest @ ", "Corner Store @ 900 Route 99", "Corner Store @ 400 Example Ave"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// Typing the counter's name keeps the counter.
	if got := onePerAddress(found[:3], norm("beauty counter at corner store")); len(got) != 1 || got[0].Name != "Beauty Counter at Corner Store" {
		t.Errorf("got %+v", got)
	}
}
