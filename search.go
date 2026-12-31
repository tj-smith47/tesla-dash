package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// nearbyMeters is how far a result can be and still be listed when the
// search does not say where to look.
const nearbyMeters = 160_000

// A search lists at most this many results.
const maxHits = 10

// candidate is a search result with what ranking it needs.
type candidate struct {
	Hit
	street string // house number and street
	where  string // city, state, postcode and country, as an owner may type them
	town   bool   // a town, city or state
	big    bool   // a city or state, which people mean from far away too
	listed bool   // from the businesses table, which matches every word typed
}

func (f photonFeature) candidate() candidate {
	p := f.Properties
	name, detail := f.label()
	c := candidate{
		Hit:    Hit{Name: name, Detail: detail, Lat: f.Geometry.Coordinates[1], Lon: f.Geometry.Coordinates[0]},
		street: strings.TrimSpace(p.HouseNumber + " " + p.Street),
		where:  located(p.City, p.State, p.Postcode, p.Country),
	}
	if p.Key == "place" {
		c.big = slices.Contains([]string{"city", "town", "state", "province"}, p.Value)
		c.town = c.big || p.Value == "village" || p.Value == "hamlet"
	}
	return c
}

// search finds places by name or address, from the geocoder and from the
// businesses table together, closest to near first. view, as
// west,south,east,north, is the part of the map on screen.
func (g *geocoder) search(ctx context.Context, q string, near *[2]float64, view []float64) ([]Hit, error) {
	query := url.Values{"q": {q}, "limit": {"20"}, "lang": {"en"}}
	if near != nil {
		query.Set("lat", fmt.Sprint(near[0]))
		query.Set("lon", fmt.Sprint(near[1]))
	}
	// The three lookups run side by side: the geocoder takes a second or
	// two on a common word, and the wait is the slowest of them, not the sum.
	var inView, wide, towns []photonFeature
	var listed []candidate
	var err error
	var wg sync.WaitGroup
	if len(view) == 4 {
		boxed := maps.Clone(query)
		boxed.Set("bbox", fmt.Sprintf("%g,%g,%g,%g", view[0], view[1], view[2], view[3]))
		wg.Go(func() { inView, _ = g.get(ctx, "/api", boxed) })
	}
	wg.Go(func() { wide, err = g.get(ctx, "/api", query) })
	// Asked for by themselves, or the streets named after a city still being
	// typed fill the list before it.
	wg.Go(func() {
		only := maps.Clone(query)
		only.Set("layer", "city")
		only.Set("limit", "3")
		towns, _ = g.get(ctx, "/api", only)
	})
	wg.Go(func() { listed = g.places(ctx, q, near) })
	wg.Wait()
	if err != nil && inView == nil && listed == nil {
		return nil, err
	}
	// The geocoder's come first, because its pins are the better placed.
	var found []candidate
	for _, f := range slices.Concat(wide, inView, towns) {
		found = append(found, f.candidate())
	}
	return rank(q, near, view, append(found, listed...)), nil
}

// rank orders what a search found and leaves out what is far away, unless
// the search asks for it. What is named exactly as typed comes first, then
// what has the words typed in its name, then the rest, each closest first.
//
// Far away is asked for by naming the city or state ("costco portland"), or
// by typing the whole name of something that is not found nearby. Of a city
// typed in full ("portland") one is always listed. With nothing nearby at
// all, the closest of the rest are listed.
func rank(q string, near *[2]float64, view []float64, found []candidate) []Hit {
	const (
		exactTown = iota
		exact
		farExact
		nearTown
		named
		other
		farTown
		far
	)
	type ranked struct {
		candidate
		class  int
		meters float64
	}
	typed := spelled(q)
	found = merged(found)
	// For a kind of place ("coffee", "gas station") the closest one is meant,
	// even with another somewhere that is named just that.
	kind := slices.ContainsFunc(found, func(c candidate) bool { return c.listed && hasWords(spelled(c.Category), singular(typed)) })
	var all []ranked
	for _, c := range found {
		if c.Name == "" {
			continue
		}
		r := ranked{candidate: c, class: other}
		name, street, rest := spelled(c.Name), spelled(c.street), unplaced(typed, spelled(c.where))
		is := func(match func(text, typed []string) bool) bool {
			return match(name, typed) || match(name, rest)
		}
		full := is(slices.Equal) || slices.Equal(street, typed) || slices.Equal(street, rest)
		begins := is(startsWith)
		asked := len(rest) < len(typed) && (hasWords(name, rest) || hasWords(street, rest))
		inReach := near == nil || asked || len(view) == 4 && c.Lon >= view[0] && c.Lon <= view[2] && c.Lat >= view[1] && c.Lat <= view[3]
		if near != nil {
			r.meters = meters(near[0], near[1], c.Lat, c.Lon)
			inReach = inReach || r.meters <= nearbyMeters
		}
		switch {
		case inReach && full && c.town:
			r.class = exactTown
		case inReach && full && !kind:
			r.class = exact
		case full && !inReach && (c.big || !kind):
			r.class = farExact
		case inReach && begins && c.big:
			r.class = nearTown
		case inReach && (is(hasWords) || c.listed && (kind || len(typed) == 1)):
			r.class = named
		case inReach:
		case begins && c.big:
			r.class = farTown
		default:
			r.class = far
		}
		all = append(all, r)
	}
	slices.SortStableFunc(all, func(a, b ranked) int {
		if a.class != b.class {
			return a.class - b.class
		}
		// Between far cities of one name the geocoder's order, which knows
		// how prominent each is, beats which is a little less far.
		if a.class == farExact || a.class == farTown {
			if a.big != b.big {
				if a.big {
					return -1
				}
				return 1
			}
			if a.big {
				return 0
			}
		}
		return cmp.Compare(a.meters, b.meters)
	})
	count := map[int]int{}
	for _, r := range all {
		count[r.class]++
	}
	nearby := len(all) - count[farExact] - count[farTown] - count[far]
	namesake := count[exactTown]+count[exact] > 0
	hits, taken := []Hit{}, map[int]int{}
	for _, r := range all {
		most := maxHits
		switch r.class {
		case farExact:
			most = 2
			if nearby == 0 && !r.big {
				most = 5
			}
			if namesake {
				most = 0
				if r.big && count[exactTown] == 0 {
					most = 1
				}
			}
		case nearTown, named, other:
			// The last line is kept for the city still being typed.
			if count[farTown] > 0 && len(hits) == maxHits-1 {
				most = 0
			}
		case farTown:
			most = 1
		case far:
			most = 5
			if nearby > 0 || taken[farExact] > 0 {
				most = 0
			}
		}
		if taken[r.class] < most && len(hits) < maxHits {
			taken[r.class]++
			hits = append(hits, r.Hit)
		}
	}
	return hits
}

// merged folds the same place from two sources into the first of them. They
// put the pin of one building as much as two kilometers apart.
func merged(found []candidate) []candidate {
	number := func(c candidate) string {
		if w := strings.Fields(c.street); len(w) > 0 && unicode.IsDigit(rune(w[0][0])) {
			return w[0]
		}
		return ""
	}
	var out []candidate
next:
	for _, c := range found {
		for i, kept := range out {
			apart := meters(kept.Lat, kept.Lon, c.Lat, c.Lon)
			if slices.Equal(spelled(kept.Name), spelled(c.Name)) && (apart < 200 || apart <= sameAddressMeters && number(c) != "" && number(c) == number(kept)) {
				out[i].Phone, out[i].Website, out[i].Category = cmp.Or(kept.Phone, c.Phone), cmp.Or(kept.Website, c.Website), cmp.Or(kept.Category, c.Category)
				out[i].town, out[i].big = kept.town || c.town, kept.big || c.big
				continue next
			}
		}
		out = append(out, c)
	}
	return out
}

// long is the full form of what people and sources shorten in an address.
// Saint shares St with street, so all three become one word.
var long = pairs(`st:street saint:street ave:avenue av:avenue rd:road dr:drive blvd:boulevard ln:lane hwy:highway ct:court pl:place pkwy:parkway
	n:north s:south e:east w:west ne:northeast nw:northwest se:southeast sw:southwest mt:mount ft:fort`)

// regions is every US state and Canadian province by its abbreviation.
var regions = pairs(`al:alabama ak:alaska az:arizona ar:arkansas ca:california co:colorado ct:connecticut dc:district_of_columbia de:delaware
	fl:florida ga:georgia hi:hawaii id:idaho il:illinois in:indiana ia:iowa ks:kansas ky:kentucky la:louisiana me:maine md:maryland
	ma:massachusetts mi:michigan mn:minnesota ms:mississippi mo:missouri mt:montana ne:nebraska nv:nevada nh:new_hampshire nj:new_jersey
	nm:new_mexico ny:new_york nc:north_carolina nd:north_dakota oh:ohio ok:oklahoma or:oregon pa:pennsylvania ri:rhode_island
	sc:south_carolina sd:south_dakota tn:tennessee tx:texas ut:utah vt:vermont va:virginia wa:washington wv:west_virginia wi:wisconsin wy:wyoming
	ab:alberta bc:british_columbia mb:manitoba nb:new_brunswick nl:newfoundland_and_labrador ns:nova_scotia nt:northwest_territories
	nu:nunavut on:ontario pe:prince_edward_island qc:quebec sk:saskatchewan yt:yukon`)

func pairs(list string) map[string]string {
	out := map[string]string{}
	for _, pair := range strings.Fields(list) {
		from, to, _ := strings.Cut(pair, ":")
		out[from] = strings.ReplaceAll(to, "_", " ")
	}
	return out
}

// located is the words an owner may add to say where a place is. The state
// goes in both ways of writing it.
func located(city, state, postcode, country string) string {
	out := []string{city, state, postcode, country}
	for short, name := range regions {
		if norm(state) == short || norm(state) == name {
			out = append(out, short, name)
		}
	}
	if country == "" || country == "US" {
		out = append(out, "usa united states")
	}
	return strings.Join(out, " ")
}

// spelled splits text for comparing, with abbreviations written out and a
// leading "the" dropped.
func spelled(text string) []string {
	out := strings.Fields(norm(text))
	for i, w := range out {
		out[i] = cmp.Or(long[w], w)
	}
	if len(out) > 1 && out[0] == "the" {
		out = out[1:]
	}
	return out
}

// unplaced takes the city and state off the end of what was typed:
// "costco portland or" leaves "costco" for a store in Portland, Oregon. When
// the place itself is all that was typed, nothing is taken off.
func unplaced(typed, where []string) []string {
	n := len(typed)
	// "123 main st" does not name the city of St. Clair, nor "5th ave n"
	// North Bend.
	if n > 0 && slices.Contains([]string{"street", "north", "south", "east", "west"}, typed[n-1]) {
		return typed
	}
	for n > 0 && slices.Contains(where, typed[n-1]) {
		n--
	}
	if n == 0 {
		return typed
	}
	return typed[:n]
}

// singular drops the plural s of each word: "hotels" is the kind "hotel".
func singular(words []string) []string {
	out := slices.Clone(words)
	for i, w := range out {
		if len(w) > 3 {
			out[i] = strings.TrimSuffix(w, "s")
		}
	}
	return out
}

// startsWith reports whether text begins with what was typed, whose last
// word may be half typed.
func startsWith(text, typed []string) bool {
	return len(typed) > 0 && strings.HasPrefix(strings.Join(text, " "), strings.Join(typed, " "))
}

// hasWords reports whether every word typed starts a word of the text.
func hasWords(text, typed []string) bool {
	for _, w := range typed {
		if !slices.ContainsFunc(text, func(have string) bool { return strings.HasPrefix(have, w) }) {
			return false
		}
	}
	return len(typed) > 0
}
