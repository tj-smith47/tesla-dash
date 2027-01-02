package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The car is in Exampleton, a made-up town near Denver, for every search here.
var parked = &[2]float64{39.32, -104.95}

func town(name, state string, lat, lon float64) candidate {
	return candidate{Hit: Hit{Name: name, Detail: state, Lat: lat, Lon: lon}, where: located("", state, "", "US"), town: true, big: true}
}

func spot(name, street, city, state string, lat, lon float64) candidate {
	return candidate{Hit: Hit{Name: name, Detail: joined(street, city, state), Lat: lat, Lon: lon}, street: street, where: located(city, state, "", "US")}
}

func TestSearchOrder(t *testing.T) {
	var (
		exampleton  = spot("Costco", "100 Example Avenue Southwest", "Exampleton", "Colorado", 39.296, -104.970)
		elsewhere   = spot("Costco", "200 Elsewhere Avenue East", "Elsewhere Lake", "Colorado", 39.31, -104.82)
		tires       = spot("Costco Tire Center", "100 Example Avenue Southwest", "Exampleton", "Colorado", 39.296, -104.969)
		inPortland  = spot("Costco", "300 Northeast Example Avenue", "Portland", "Oregon", 45.56, -122.52)
		inBoise     = spot("Costco", "400 South Example Road", "Boise", "Idaho", 43.58, -116.27)
		portland    = town("Portland", "Oregon", 45.52, -122.67)
		portlandME  = town("Portland", "Maine", 43.66, -70.26)
		denver      = town("Denver", "Colorado", 39.74, -104.99)
		motorCars   = spot("Denver Motor Cars", "12 E Example St", "Exampleton", "CO", 39.33, -104.95)
		wheels      = spot("Portland Wheels & Tires", "14 Portland Ave E", "Nowhere Springs", "CO", 39.31, -105.07)
		sampleville = spot("123 Main Street", "123 Main Street", "Sampleville", "Colorado", 39.42, -104.91)
		winnipeg    = spot("Winnipeg Union Station", "123 Main Street", "Winnipeg", "Manitoba", 49.89, -97.13)
		homeDepot   = spot("The Home Depot", "16 Example Ave Se", "Exampleton", "CO", 39.30, -104.95)
		mattress    = spot("Mattress Depot USA", "18 S Example St", "Exampleton", "CO", 39.31, -104.95)
		craterLake  = spot("Crater Lake", "", "", "Oregon", 42.94, -122.10)
		craterRoad  = spot("Crater Lake Road", "", "Placeholder", "Colorado", 39.29, -105.06)
		phoenix     = town("Phoenix", "Arizona", 33.45, -112.07)
		phoenixCafe = spot("Phoenix", "12 A Street", "Nowhere Springs", "CO", 39.38, -105.10)
	)
	stClair := spot("123 Main Street", "123 Main Street", "St. Clair", "Ontario", 42.82, -82.46)
	named := spot("Coffee", "", "", "Colorado", 40.13, -104.79)
	farCoffee := spot("Coffee", "", "", "Georgia", 31.53, -82.84)
	listed := func(c candidate) candidate { c.listed = true; return c }
	coffee := listed(spot("Dutch Bros", "1 Example St", "Exampleton", "CO", 39.321, -104.95))
	coffee.Category = "coffee shop"
	roaster := listed(spot("Coffee House", "2 Example St", "Exampleton", "CO", 39.34, -104.95))
	for _, c := range []struct {
		name, q string
		found   []candidate
		want    []candidate
	}{
		{"closest first, other states left out", "costco", []candidate{inBoise, inPortland, tires, elsewhere, exampleton}, []candidate{exampleton, elsewhere, tires}},
		{"a city in the search moves it there", "costco portland", []candidate{inPortland}, []candidate{inPortland}},
		{"a state in the search does too", "Costco, ID", []candidate{inBoise, tires}, []candidate{inBoise, tires}},
		{"a city typed in full beats a shop named after it", "denver", []candidate{motorCars, denver}, []candidate{denver, motorCars}},
		{"a far city typed in full comes first", "portland", []candidate{wheels, portland, portlandME}, []candidate{portland, portlandME, wheels}},
		{"with its state, only that one", "portland or", []candidate{portland, portlandME}, []candidate{portland}},
		{"a city still being typed", "portl", []candidate{wheels, portlandME, portland}, []candidate{wheels, portlandME}},
		{"a nearby city still being typed", "denv", []candidate{motorCars, denver}, []candidate{denver, motorCars}},
		{"an address with no city is the closest one", "123 main st", []candidate{winnipeg, sampleville}, []candidate{sampleville}},
		{"st is not the start of a city", "123 main st", []candidate{stClair, sampleville}, []candidate{sampleville}},
		{"the closest of a kind, not one named after it", "coffee", []candidate{farCoffee, named, coffee, roaster}, []candidate{coffee, roaster, named}},
		{"a pasted address", "123 Main St, Winnipeg, MB", []candidate{sampleville, winnipeg}, []candidate{winnipeg, sampleville}},
		{"a name without its the", "home depot", []candidate{mattress, homeDepot}, []candidate{homeDepot, mattress}},
		{"half typed", "home dep", []candidate{listed(mattress), listed(homeDepot)}, []candidate{homeDepot, mattress}},
		{"a landmark in another state", "crater lake", []candidate{craterRoad, craterLake}, []candidate{craterLake, craterRoad}},
		{"a nearby namesake of a far city", "phoenix", []candidate{phoenix, phoenixCafe}, []candidate{phoenixCafe, phoenix}},
		{"nothing nearby", "costco", []candidate{inPortland, inBoise}, []candidate{inBoise, inPortland}},
		{"a kind of place, whatever its name", "coffee", []candidate{roaster, coffee}, []candidate{coffee, roaster}},
	} {
		var got, want []string
		for _, h := range rank(c.q, parked, nil, c.found) {
			got = append(got, h.Name+", "+h.Detail)
		}
		for _, w := range c.want {
			want = append(want, w.Name+", "+w.Detail)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q gives\n  %s\nwant\n  %s", c.name, c.q, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
	}
	// What is on screen counts as nearby however far the car is.
	if got := rank("costco", parked, []float64{-123, 45, -122, 46}, []candidate{inBoise, inPortland, exampleton}); len(got) != 2 || got[1].Detail != inPortland.Detail {
		t.Errorf("with Portland on screen: %+v", got)
	}
}

// Two sources list one store, one of them with the pin a mile off. The
// geocoder's pin is kept, with what only the other knows.
func TestSearchFoldsOneStoreFromTwoSources(t *testing.T) {
	osm := spot("Costco", "100 Example Avenue Southwest", "Exampleton", "Colorado", 39.296, -104.970)
	overture := spot("Costco", "100 Example Ave Sw", "Exampleton", "CO", 39.29, -104.95)
	overture.Phone = "+13035550100"
	got := rank("costco", parked, nil, []candidate{osm, overture})
	if len(got) != 1 || got[0].Lon != osm.Lon || got[0].Phone != overture.Phone {
		t.Errorf("got %+v", got)
	}
}

// Every search box goes through one function in search.js, so none of them
// can order results, or answer Enter, in a way of its own.
func TestSearchBoxesShareOneSearch(t *testing.T) {
	files, err := filepath.Glob("web/js/*.js")
	if err != nil || len(files) == 0 {
		t.Fatal("no page code found", err)
	}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(f) != "search.js" && strings.Contains(string(text), "api/search") {
			t.Errorf("%s calls api/search itself: use searchBox from search.js", f)
		}
	}
}
