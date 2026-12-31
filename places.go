package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode"
)

// The businesses table holds Overture Maps places, loaded by places/load.py.
// It lists many that OpenStreetMap, which the geocoder searches, does not.
// Until the first load the table is absent and these lookups find nothing.

// placeConfidence is how sure Overture must be that a place exists before a
// parked car is named after it. Search shows less certain ones too.
const placeConfidence = 0.75

// norm lower-cases text, drops apostrophes and turns other punctuation into
// spaces, the way places/load.py prepared the search column.
func norm(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == '\'' || r == '’' || r == '`':
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// patterns are one regular expression per word typed, each of which a
// place must match. A word matches whole, with or without a plural s, so
// "tacos" finds a taco restaurant by its category and not everything in
// Springfield. The last word may still be half typed, so it also matches as the
// start of a longer word.
func patterns(q string) []string {
	words := strings.Fields(norm(q))
	for i, w := range words {
		stem := w
		if len(w) > 3 {
			stem = strings.TrimSuffix(w, "s")
		}
		words[i] = `\m` + stem + `s?\M`
		if i == len(words)-1 {
			words[i] = `\m(` + stem + `s?|` + w + `\w*)\M`
		}
	}
	return words
}

// places finds businesses matching every word typed: those inside the view
// first, then the rest, each nearest first. view is west,south,east,north.
func (g *geocoder) places(ctx context.Context, q string, near *[2]float64, view []float64) (inView, beyond []Hit) {
	typed := norm(q)
	// A leading number is a street address, which this table does not
	// hold. Shorter than three letters, the index is no help.
	if near == nil || len(typed) < 3 || unicode.IsDigit([]rune(typed)[0]) {
		return nil, nil
	}
	words := patterns(q)
	args := []any{near[0], near[1], -1.0, -1.0, -1.0, -1.0}
	if len(view) == 4 {
		args = []any{near[0], near[1], view[0], view[1], view[2], view[3]}
	}
	where := make([]string, len(words))
	for i, w := range words {
		args = append(args, w)
		where[i] = fmt.Sprintf("search ~ $%d", len(args))
	}
	// Twice what is shown, so that folding records of one address together
	// still leaves a full list.
	rows, err := g.db.Query(ctx, `SELECT name, address, city, region, phone, website, category, lat, lon, confidence,
			lon BETWEEN $3 AND $5 AND lat BETWEEN $4 AND $6 AS shown
		FROM businesses WHERE `+strings.Join(where, " AND ")+`
		ORDER BY shown DESC, (lat - $1) ^ 2 + ((lon - $2) * cos(radians($1))) ^ 2 LIMIT 24`, args...)
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	var found []business
	for rows.Next() {
		var b business
		var city, region string
		if rows.Scan(&b.Name, &b.address, &city, &region, &b.Phone, &b.Website, &b.Category, &b.Lat, &b.Lon, &b.confidence, &b.shown) != nil {
			break
		}
		b.Detail = joined(b.address, city, region)
		found = append(found, b)
	}
	for i, b := range onePerAddress(found, typed) {
		if i == 12 {
			break
		}
		if b.shown {
			inView = append(inView, b.Hit)
		} else {
			beyond = append(beyond, b.Hit)
		}
	}
	return inView, beyond
}

// business is a search hit with what choosing between records of one
// address needs.
type business struct {
	Hit
	address    string
	confidence float32
	shown      bool
}

// sameAddressMeters is how far apart two records with one street address
// can be placed and still be one business. Overture's sources put the same
// storefront as much as two kilometers apart.
const sameAddressMeters = 3000

// addressKey is a street address's house number and first street word,
// which is as far as sources agree: "16918 Meridian Ave E" and
// "16918 MERIDIAN E" are one address. Without a leading house number there
// is no key.
func addressKey(address string) string {
	words := strings.Fields(norm(address))
	if len(words) < 2 || !unicode.IsDigit([]rune(words[0])[0]) {
		return ""
	}
	return words[0] + " " + words[1]
}

// onePerAddress folds records that share a street address into one, in the
// place of the first. Overture lists a business once per source and lists
// a counter inside a store as a business of its own. The record kept is the
// one whose name is what was typed, then the one Overture is surest of.
func onePerAddress(found []business, typed string) []business {
	better := func(a, b business) bool {
		if x, y := norm(a.Name) == typed, norm(b.Name) == typed; x != y {
			return x
		}
		return a.confidence > b.confidence
	}
	var out []business
next:
	for _, b := range found {
		if key := addressKey(b.address); key != "" {
			for i, kept := range out {
				if addressKey(kept.address) == key && meters(kept.Lat, kept.Lon, b.Lat, b.Lon) <= sameAddressMeters {
					if better(b, kept) {
						// Shown in the view if any record of it is.
						b.shown = b.shown || kept.shown
						out[i] = b
					} else {
						out[i].shown = kept.shown || b.shown
					}
					continue next
				}
			}
		}
		out = append(out, b)
	}
	return out
}

// businessAt names the business a parked car is at, if Overture is sure of
// one within the same reach the geocoder's own businesses get.
func (g *geocoder) businessAt(ctx context.Context, lat, lon float64) (string, bool) {
	// One degree of latitude is about 111 km.
	const reach = businessMeters / 111000.0
	var name, address, city, region string
	var plat, plon float64
	err := g.db.QueryRow(ctx, `SELECT name, address, city, region, lat, lon FROM businesses
		WHERE lat BETWEEN $1::float8 - $3::float8 AND $1 + $3 AND lon BETWEEN $2::float8 - 2 * $3 AND $2 + 2 * $3 AND confidence >= $4
		ORDER BY (lat - $1) ^ 2 + ((lon - $2) * cos(radians($1))) ^ 2 LIMIT 1`, lat, lon, reach, placeConfidence).Scan(&name, &address, &city, &region, &plat, &plon)
	if err != nil || meters(lat, lon, plat, plon) > businessMeters {
		return "", false
	}
	return joined(name, address, city, region), true
}

// joined is the parts that are present, comma separated.
func joined(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

// businessSpan is the widest view, in degrees of longitude, that businesses
// are listed for. The page asks only when zoomed in to a neighborhood; this
// bounds what any caller can ask for.
const businessSpan = 0.4

// handleBusinesses serves GET /api/businesses?bbox=west,south,east,north:
// the businesses Overture is surest of inside a neighborhood-sized view,
// for the map's businesses overlay.
func (a *api) handleBusinesses(w http.ResponseWriter, r *http.Request) {
	var box [4]float64
	if n, _ := fmt.Sscanf(r.URL.Query().Get("bbox"), "%f,%f,%f,%f", &box[0], &box[1], &box[2], &box[3]); n != 4 {
		http.Error(w, "bbox must be west,south,east,north", http.StatusBadRequest)
		return
	}
	out := []Hit{}
	if a.geo == nil || box[2]-box[0] > businessSpan || box[2] <= box[0] || box[3] <= box[1] {
		writeJSON(w, out)
		return
	}
	// Uncategorized entries are mostly home offices and duplicates.
	rows, err := a.db.Query(r.Context(), `SELECT name, address, city, region, phone, website, category, lat, lon FROM businesses
		WHERE lat BETWEEN $2 AND $4 AND lon BETWEEN $1 AND $3 AND category <> '' AND confidence >= $5
		ORDER BY confidence DESC, id LIMIT 80`, box[0], box[1], box[2], box[3], placeConfidence)
	if err != nil {
		writeJSON(w, out)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var h Hit
		var address, city, region string
		if rows.Scan(&h.Name, &address, &city, &region, &h.Phone, &h.Website, &h.Category, &h.Lat, &h.Lon) != nil {
			break
		}
		h.Detail = joined(address, city, region)
		out = append(out, h)
	}
	writeJSON(w, out)
}
