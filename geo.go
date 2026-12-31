package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// geocoder looks up addresses in a Photon server. Reverse lookups are kept
// in the database, because a stop's address does not change and the same
// stops are shown on every page load.
type geocoder struct {
	base   string
	db     *pgxpool.Pool
	client *http.Client
}

// Hit is one search result.
type Hit struct {
	Name   string  `json:"name"`
	Detail string  `json:"detail"`
	Lat    float64 `json:"lat"`
	Lon    float64 `json:"lon"`
	// Known for businesses only.
	Phone    string `json:"phone,omitempty"`
	Website  string `json:"website,omitempty"`
	Category string `json:"category,omitempty"`
}

func newGeocoder(base string, db *pgxpool.Pool) *geocoder {
	return &geocoder{base: strings.TrimRight(base, "/"), db: db, client: &http.Client{Timeout: 5 * time.Second}}
}

type photonFeature struct {
	Geometry struct {
		Coordinates [2]float64 `json:"coordinates"`
	} `json:"geometry"`
	Properties struct {
		Name        string `json:"name"`
		HouseNumber string `json:"housenumber"`
		Street      string `json:"street"`
		City        string `json:"city"`
		State       string `json:"state"`
		Country     string `json:"countrycode"`
		Key         string `json:"osm_key"`
		Value       string `json:"osm_value"`
	} `json:"properties"`
}

// A parked car is named after a business only when it is this close to it;
// further away it is more likely next door or across the street.
const businessMeters = 40

// business reports whether a feature is somewhere people go by name: a shop,
// a restaurant, a charger. Street furniture and parking are not.
func (f photonFeature) business() bool {
	p := f.Properties
	if p.Name == "" {
		return false
	}
	switch p.Key {
	case "shop", "tourism", "office", "craft", "healthcare":
		return true
	case "amenity":
		return !slices.Contains([]string{"parking", "parking_space", "parking_entrance", "bicycle_parking", "bench", "waste_basket", "recycling", "toilets", "vending_machine", "post_box", "drinking_water", "shelter", "atm"}, p.Value)
	case "leisure":
		return slices.Contains([]string{"fitness_centre", "sports_centre", "park", "golf_course", "stadium", "bowling_alley", "marina"}, p.Value)
	}
	return false
}

// nearest picks what to call a position from the features around it,
// nearest first: a business right there, else the first street address,
// else whatever is nearest.
func nearest(features []photonFeature, lat, lon float64) (photonFeature, bool) {
	for _, f := range features {
		if f.business() && meters(lat, lon, f.Geometry.Coordinates[1], f.Geometry.Coordinates[0]) <= businessMeters {
			return f, true
		}
	}
	for _, f := range features {
		if f.Properties.HouseNumber != "" && f.Properties.Street != "" {
			return f, true
		}
	}
	if len(features) > 0 {
		return features[0], true
	}
	return photonFeature{}, false
}

// label splits a result into the line that identifies it and the line that
// places it: "19010 107th St E" and "Bonney Lake, Washington".
func (f photonFeature) label() (name, detail string) {
	p := f.Properties
	street := strings.TrimSpace(p.HouseNumber + " " + p.Street)
	var where []string
	for _, part := range []string{p.City, p.State} {
		if part != "" {
			where = append(where, part)
		}
	}
	switch {
	case p.Name != "" && street != "":
		where = append([]string{street}, where...)
		name = p.Name
	case p.Name != "":
		name = p.Name
	default:
		name = street
	}
	if p.Country != "" && p.Country != "US" {
		where = append(where, p.Country)
	}
	return name, strings.Join(where, ", ")
}

func (g *geocoder) get(ctx context.Context, path string, query url.Values) ([]photonFeature, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.base+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geocoder answered %s", resp.Status)
	}
	var out struct {
		Features []photonFeature `json:"features"`
	}
	return out.Features, json.NewDecoder(resp.Body).Decode(&out)
}

// search finds places by name or address, from the geocoder and from the
// businesses table together. near biases results toward a position, and
// view, as west,south,east,north, is the part of the map on screen.
func (g *geocoder) search(ctx context.Context, q string, near *[2]float64, view []float64) ([]Hit, error) {
	query := url.Values{"q": {q}, "limit": {"8"}, "lang": {"en"}}
	if near != nil {
		query.Set("lat", fmt.Sprint(near[0]))
		query.Set("lon", fmt.Sprint(near[1]))
	}
	// The three lookups run side by side: the geocoder takes a second or
	// two on a common word, and the wait is the slowest of them, not the sum.
	var inView, wide []photonFeature
	var shown, beyond []Hit
	var err error
	var wg sync.WaitGroup
	if len(view) == 4 {
		boxed := url.Values{"bbox": {fmt.Sprintf("%g,%g,%g,%g", view[0], view[1], view[2], view[3])}}
		for k, v := range query {
			boxed[k] = v
		}
		boxed.Set("limit", "5")
		wg.Go(func() { inView, _ = g.get(ctx, "/api", boxed) })
	}
	wg.Go(func() { wide, err = g.get(ctx, "/api", query) })
	wg.Go(func() { shown, beyond = g.places(ctx, q, near, view) })
	wg.Wait()
	if err != nil && inView == nil && shown == nil && beyond == nil {
		return nil, err
	}
	hits := []Hit{}
	// The two sources list many of the same businesses, with pins a little
	// apart.
	add := func(found []Hit, most int) {
		for _, at := range found {
			if most > 0 && at.Name != "" && len(hits) < 10 && !slices.ContainsFunc(hits, func(h Hit) bool {
				return norm(h.Name) == norm(at.Name) && meters(h.Lat, h.Lon, at.Lat, at.Lon) < 200
			}) {
				hits = append(hits, at)
				most--
			}
		}
	}
	from := func(features []photonFeature, only func(f photonFeature) bool) (out []Hit) {
		for _, f := range features {
			if name, detail := f.label(); only(f) {
				out = append(out, Hit{Name: name, Detail: detail, Lat: f.Geometry.Coordinates[1], Lon: f.Geometry.Coordinates[0]})
			}
		}
		return out
	}
	any := func(photonFeature) bool { return true }
	// What is on screen comes ahead of the wider search, whose own
	// weighting by distance loses to a famous namesake far away. Only a
	// town or city named exactly as typed goes above the map in view: it is
	// meant even with a street of that name on screen.
	if len(inView)+len(shown) > 0 {
		add(from(wide[:min(len(wide), 2)], func(f photonFeature) bool {
			return f.Properties.Key == "place" && strings.EqualFold(f.Properties.Name, q)
		}), 2)
	}
	// Businesses on screen are capped so a street or town of the same name
	// still gets a line.
	add(shown, 5)
	add(from(inView, any), 5)
	add(beyond, 4)
	add(from(wide, any), 8)
	add(shown, 10)
	add(beyond, 10)
	return hits, nil
}

// cell rounds a position to about 11 m, the key addresses are kept under.
func cell(lat, lon float64) (int, int) {
	return int(math.Round(lat * 1e4)), int(math.Round(lon * 1e4))
}

// known loads the stored addresses of where drives start and end.
func (g *geocoder) known(ctx context.Context, drives []Drive) (map[[2]int]string, error) {
	var lats, lons []int
	for _, d := range drives {
		for _, end := range []End{d.From, d.To} {
			a, b := cell(end.Lat, end.Lon)
			lats, lons = append(lats, a), append(lons, b)
		}
	}
	rows, err := g.db.Query(ctx, `SELECT lat_e4, lon_e4, label FROM addresses WHERE (lat_e4, lon_e4) IN (SELECT * FROM unnest($1::int[], $2::int[]))`, lats, lons)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]int]string{}
	for rows.Next() {
		var k [2]int
		var label string
		if err := rows.Scan(&k[0], &k[1], &label); err != nil {
			return nil, err
		}
		out[k] = label
	}
	return out, rows.Err()
}

// reverse returns what is at a position, a business by name or else the
// nearest street address, and stores it. An empty
// answer is stored too: open road has no address, and asking again would
// not find one.
func (g *geocoder) reverse(ctx context.Context, lat, lon float64) (string, error) {
	features, err := g.get(ctx, "/reverse", url.Values{"lat": {fmt.Sprint(lat)}, "lon": {fmt.Sprint(lon)}, "limit": {"10"}, "lang": {"en"}, "radius": {"0.2"}})
	if err != nil {
		return "", err
	}
	label := ""
	f, ok := nearest(features, lat, lon)
	if ok {
		name, detail := f.label()
		label = strings.Trim(name+", "+detail, ", ")
	}
	// With no business from the geocoder, the businesses table may know one.
	if !ok || !f.business() || meters(lat, lon, f.Geometry.Coordinates[1], f.Geometry.Coordinates[0]) > businessMeters {
		if named, ok := g.businessAt(ctx, lat, lon); ok {
			label = named
		}
	}
	a, b := cell(lat, lon)
	_, err = g.db.Exec(ctx, `INSERT INTO addresses (lat_e4, lon_e4, label) VALUES ($1, $2, $3) ON CONFLICT (lat_e4, lon_e4) DO UPDATE SET label = EXCLUDED.label`, a, b, label)
	return label, err
}

// at returns the address at a position, from the stored ones when it has
// been looked up before. Without a geocoder there is none.
func (g *geocoder) at(ctx context.Context, lat, lon float64) string {
	if g == nil {
		return ""
	}
	a, b := cell(lat, lon)
	var label string
	if g.db.QueryRow(ctx, `SELECT label FROM addresses WHERE lat_e4 = $1 AND lon_e4 = $2`, a, b).Scan(&label) == nil {
		return label
	}
	label, _ = g.reverse(ctx, lat, lon)
	return label
}

// address fills in the addresses of where drives start and end. Lookups not
// already stored are limited per call, so a first view of a long range stays
// quick and the rest fill in on later views.
func (g *geocoder) address(ctx context.Context, drives []Drive) {
	if g == nil {
		return
	}
	known, err := g.known(ctx, drives)
	if err != nil {
		return
	}
	budget := 12
	for i := range drives {
		for _, end := range []*End{&drives[i].From, &drives[i].To} {
			a, b := cell(end.Lat, end.Lon)
			label, ok := known[[2]int{a, b}]
			if !ok && budget > 0 {
				budget--
				if label, err = g.reverse(ctx, end.Lat, end.Lon); err != nil {
					// The geocoder is down or still loading its index.
					budget = 0
					continue
				}
				known[[2]int{a, b}] = label
			}
			end.Address = label
		}
	}
}
