package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The car is in Puyallup, Washington, for every search here.
var parked = &[2]float64{47.18, -122.29}

func town(name, state string, lat, lon float64) candidate {
	return candidate{Hit: Hit{Name: name, Detail: state, Lat: lat, Lon: lon}, where: located("", state, "", "US"), town: true, big: true}
}

func spot(name, street, city, state string, lat, lon float64) candidate {
	return candidate{Hit: Hit{Name: name, Detail: joined(street, city, state), Lat: lat, Lon: lon}, street: street, where: located(city, state, "", "US")}
}

func TestSearchOrder(t *testing.T) {
	var (
		puyallup    = spot("Costco", "1201 39th Avenue Southwest", "Puyallup", "Washington", 47.156, -122.310)
		bonneyLake  = spot("Costco", "9801 204th Avenue East", "Bonney Lake", "Washington", 47.17, -122.16)
		tires       = spot("Costco Tire Center", "1201 39th Avenue Southwest", "Puyallup", "Washington", 47.156, -122.309)
		inPortland  = spot("Costco", "4849 Northeast 138th Avenue", "Portland", "Oregon", 45.56, -122.52)
		inBoise     = spot("Costco", "2051 South Cole Road", "Boise", "Idaho", 43.58, -116.27)
		portland    = town("Portland", "Oregon", 45.52, -122.67)
		portlandME  = town("Portland", "Maine", 43.66, -70.26)
		seattle     = town("Seattle", "Washington", 47.60, -122.33)
		motorCars   = spot("Seattle Motor Cars", "513 E Main", "Puyallup", "WA", 47.19, -122.29)
		wheels      = spot("Portland Wheels & Tires", "9119 Portland Ave E", "Tacoma", "WA", 47.17, -122.41)
		algona      = spot("123 Main Street", "123 Main Street", "Algona", "Washington", 47.28, -122.25)
		winnipeg    = spot("Winnipeg Union Station", "123 Main Street", "Winnipeg", "Manitoba", 49.89, -97.13)
		homeDepot   = spot("The Home Depot", "303 35th Ave Se", "Puyallup", "WA", 47.16, -122.29)
		mattress    = spot("Mattress Depot USA", "4102 S Meridian", "Puyallup", "WA", 47.17, -122.29)
		craterLake  = spot("Crater Lake", "", "", "Oregon", 42.94, -122.10)
		craterRoad  = spot("Crater Lake Road", "", "Midland", "Washington", 47.15, -122.40)
		phoenix     = town("Phoenix", "Arizona", 33.45, -112.07)
		phoenixCafe = spot("Phoenix", "12 A Street", "Tacoma", "WA", 47.24, -122.44)
	)
	stClair := spot("123 Main Street", "123 Main Street", "St. Clair", "Ontario", 42.82, -82.46)
	named := spot("Coffee", "", "", "Washington", 47.99, -122.13)
	farCoffee := spot("Coffee", "", "", "Georgia", 31.53, -82.84)
	listed := func(c candidate) candidate { c.listed = true; return c }
	coffee := listed(spot("Dutch Bros", "1 Meridian", "Puyallup", "WA", 47.181, -122.29))
	coffee.Category = "coffee shop"
	roaster := listed(spot("Coffee House", "2 Meridian", "Puyallup", "WA", 47.20, -122.29))
	for _, c := range []struct {
		name, q string
		found   []candidate
		want    []candidate
	}{
		{"closest first, other states left out", "costco", []candidate{inBoise, inPortland, tires, bonneyLake, puyallup}, []candidate{puyallup, bonneyLake, tires}},
		{"a city in the search moves it there", "costco portland", []candidate{inPortland}, []candidate{inPortland}},
		{"a state in the search does too", "Costco, ID", []candidate{inBoise, tires}, []candidate{inBoise, tires}},
		{"a city typed in full beats a shop named after it", "seattle", []candidate{motorCars, seattle}, []candidate{seattle, motorCars}},
		{"a far city typed in full comes first", "portland", []candidate{wheels, portland, portlandME}, []candidate{portland, portlandME, wheels}},
		{"with its state, only that one", "portland or", []candidate{portland, portlandME}, []candidate{portland}},
		{"a city still being typed", "portl", []candidate{wheels, portlandME, portland}, []candidate{wheels, portlandME}},
		{"a nearby city still being typed", "seat", []candidate{motorCars, seattle}, []candidate{seattle, motorCars}},
		{"an address with no city is the closest one", "123 main st", []candidate{winnipeg, algona}, []candidate{algona}},
		{"st is not the start of a city", "123 main st", []candidate{stClair, algona}, []candidate{algona}},
		{"the closest of a kind, not one named after it", "coffee", []candidate{farCoffee, named, coffee, roaster}, []candidate{coffee, roaster, named}},
		{"a pasted address", "123 Main St, Winnipeg, MB", []candidate{algona, winnipeg}, []candidate{winnipeg, algona}},
		{"a name without its the", "home depot", []candidate{mattress, homeDepot}, []candidate{homeDepot, mattress}},
		{"half typed", "home dep", []candidate{listed(mattress), listed(homeDepot)}, []candidate{homeDepot, mattress}},
		{"a landmark in another state", "crater lake", []candidate{craterRoad, craterLake}, []candidate{craterLake, craterRoad}},
		{"a nearby namesake of a far city", "phoenix", []candidate{phoenix, phoenixCafe}, []candidate{phoenixCafe, phoenix}},
		{"nothing nearby", "costco", []candidate{inBoise, inPortland}, []candidate{inPortland, inBoise}},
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
	if got := rank("costco", parked, []float64{-123, 45, -122, 46}, []candidate{inBoise, inPortland, puyallup}); len(got) != 2 || got[1].Detail != inPortland.Detail {
		t.Errorf("with Portland on screen: %+v", got)
	}
}

// Two sources list one store, one of them with the pin a mile off. The
// geocoder's pin is kept, with what only the other knows.
func TestSearchFoldsOneStoreFromTwoSources(t *testing.T) {
	osm := spot("Costco", "1201 39th Avenue Southwest", "Puyallup", "Washington", 47.156, -122.310)
	overture := spot("Costco", "1201 39 Th Ave Sw", "Puyallup", "WA", 47.15, -122.29)
	overture.Phone = "+12535550100"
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
