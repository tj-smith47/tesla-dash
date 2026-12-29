package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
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
	} `json:"properties"`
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
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geocoder answered %s", resp.Status)
	}
	var out struct {
		Features []photonFeature `json:"features"`
	}
	return out.Features, json.NewDecoder(resp.Body).Decode(&out)
}

// search finds places by name or address. near biases results toward a
// position, so "Main St" finds the one in view first.
func (g *geocoder) search(ctx context.Context, q string, near *[2]float64) ([]Hit, error) {
	query := url.Values{"q": {q}, "limit": {"6"}, "lang": {"en"}}
	if near != nil {
		query.Set("lat", fmt.Sprint(near[0]))
		query.Set("lon", fmt.Sprint(near[1]))
	}
	features, err := g.get(ctx, "/api", query)
	if err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, f := range features {
		name, detail := f.label()
		if name == "" {
			continue
		}
		hits = append(hits, Hit{Name: name, Detail: detail, Lat: f.Geometry.Coordinates[1], Lon: f.Geometry.Coordinates[0]})
	}
	return hits, nil
}

// cell rounds a position to about 11 m, the key addresses are kept under.
func cell(lat, lon float64) (int, int) {
	return int(math.Round(lat * 1e4)), int(math.Round(lon * 1e4))
}

// known loads every stored address.
func (g *geocoder) known(ctx context.Context) (map[[2]int]string, error) {
	rows, err := g.db.Query(ctx, `SELECT lat_e4, lon_e4, label FROM addresses`)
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

// reverse returns the address nearest a position and stores it. An empty
// answer is stored too: open road has no address, and asking again would
// not find one.
func (g *geocoder) reverse(ctx context.Context, lat, lon float64) (string, error) {
	features, err := g.get(ctx, "/reverse", url.Values{"lat": {fmt.Sprint(lat)}, "lon": {fmt.Sprint(lon)}, "limit": {"1"}, "lang": {"en"}, "radius": {"0.2"}})
	if err != nil {
		return "", err
	}
	label := ""
	if len(features) > 0 {
		name, detail := features[0].label()
		label = strings.Trim(name+", "+detail, ", ")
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
	known, err := g.known(ctx)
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
