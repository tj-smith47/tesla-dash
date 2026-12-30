package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/protomaps/go-pmtiles/pmtiles"
)

const (
	// detailZoom is the zoom level street-level archives are cut to.
	detailZoom = 15
	// worldZoom is the zoom level of the whole-world archive, about 45 MB.
	worldZoom = 6
	// regionZoom is the zoom level of the wide archives that fill in between
	// the world and the street-level cells, each regionDegrees on a side.
	regionZoom    = 11
	regionDegrees = 6
)

// archive is one PMTiles file in the tiles directory.
type archive struct {
	name                           string // file name without .pmtiles
	maxZoom                        uint8
	minLon, minLat, maxLon, maxLat float64
}

func (a archive) contains(lat, lon float64) bool {
	return lat >= a.minLat && lat <= a.maxLat && lon >= a.minLon && lon <= a.maxLon
}

// tiles serves map tiles from every PMTiles archive in a directory as one
// tile set, and downloads street-level tiles for areas the car reaches that
// no archive covers yet.
type tiles struct {
	// regions is held while the wide blocks download.
	regions sync.Mutex
	dir     string
	source  string // base URL of the daily planet builds
	server  *pmtiles.Server

	mu       sync.Mutex
	archives []archive
	tried    map[string]time.Time // download attempts by cell name
}

func newTiles(dir, source string) (*tiles, error) {
	server, err := pmtiles.NewServer("file://"+dir, "", log.New(io.Discard, "", 0), 64, "")
	if err != nil {
		return nil, err
	}
	server.Start()
	t := &tiles{dir: dir, source: source, server: server, tried: map[string]time.Time{}}
	if err := t.scan(); err != nil {
		return nil, err
	}
	// The whole world at low zoom is what the map draws wherever no
	// street-level cell exists, so an empty directory still gives a map.
	if _, err := os.Stat(filepath.Join(dir, "world.pmtiles")); err != nil {
		go t.fetch("world", "", worldZoom)
	}
	return t, nil
}

// scan rereads the directory. Archives are ordered most detailed first so a
// tile comes from the best archive that has it.
func (t *tiles) scan() error {
	paths, err := filepath.Glob(filepath.Join(t.dir, "*.pmtiles"))
	if err != nil {
		return err
	}
	var found []archive
	for _, path := range paths {
		a, err := readArchive(path)
		if err != nil {
			slog.Warn("skipping unreadable tile archive", "path", path, "err", err)
			continue
		}
		found = append(found, a)
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].maxZoom != found[j].maxZoom {
			return found[i].maxZoom > found[j].maxZoom
		}
		return found[i].name < found[j].name
	})
	t.mu.Lock()
	t.archives = found
	t.mu.Unlock()
	return nil
}

func readArchive(path string) (archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return archive{}, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, pmtiles.HeaderV3LenBytes)
	if _, err := io.ReadFull(f, buf); err != nil {
		return archive{}, err
	}
	h, err := pmtiles.DeserializeHeader(buf)
	if err != nil {
		return archive{}, err
	}
	return archive{
		name:    strings.TrimSuffix(filepath.Base(path), ".pmtiles"),
		maxZoom: h.MaxZoom,
		minLon:  float64(h.MinLonE7) / 1e7, minLat: float64(h.MinLatE7) / 1e7,
		maxLon: float64(h.MaxLonE7) / 1e7, maxLat: float64(h.MaxLatE7) / 1e7,
	}, nil
}

// tileCenter returns the position at the middle of a tile.
func tileCenter(z uint8, x, y uint32) (lat, lon float64) {
	n := math.Exp2(float64(z))
	lon = (float64(x)+0.5)/n*360 - 180
	lat = math.Atan(math.Sinh(math.Pi*(1-2*(float64(y)+0.5)/n))) * 180 / math.Pi
	return lat, lon
}

// handle serves GET /tiles/{z}/{x}/{y}.
func (t *tiles) handle(w http.ResponseWriter, r *http.Request) {
	z, errZ := strconv.ParseUint(r.PathValue("z"), 10, 8)
	x, errX := strconv.ParseUint(r.PathValue("x"), 10, 32)
	y, errY := strconv.ParseUint(r.PathValue("y"), 10, 32)
	if errZ != nil || errX != nil || errY != nil || z > 22 {
		http.Error(w, "tile path must be /tiles/{z}/{x}/{y}", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	archives := t.archives
	t.mu.Unlock()
	lat, lon := tileCenter(uint8(z), uint32(x), uint32(y))
	for _, a := range archives {
		// A tile wider than an archive can still be in it, so only tiles
		// small enough to sit inside one (zoom 8 and up) are filtered by
		// position.
		if uint8(z) > a.maxZoom || (z >= 8 && !a.contains(lat, lon)) {
			continue
		}
		status, headers, body := t.server.Get(r.Context(), fmt.Sprintf("/%s/%d/%d/%d.mvt", a.name, z, x, y))
		if status != http.StatusOK {
			continue
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		// Archives are only ever added, so a tile that exists does not change
		// for the life of a page.
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write(body)
		return
	}
	// A 404 makes the map keep drawing the parent tile, scaled up, where an
	// empty 204 would draw nothing. It is not cached, because a download may
	// fill the tile in.
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "no tile", http.StatusNotFound)
}

// cover makes sure street-level tiles exist for a position, downloading the
// one-degree cell around it in the background when they do not.
func (t *tiles) cover(lat, lon float64) {
	go t.coverRegion(lat, lon)
	cellLat, cellLon := math.Floor(lat), math.Floor(lon)
	name := fmt.Sprintf("cell_%d_%d", int(cellLat), int(cellLon))
	t.mu.Lock()
	for _, a := range t.archives {
		if a.maxZoom >= detailZoom && a.contains(lat, lon) {
			t.mu.Unlock()
			return
		}
	}
	// One attempt per cell per hour keeps a failing download from repeating
	// on every position the car reports.
	if last, ok := t.tried[name]; ok && time.Since(last) < time.Hour {
		t.mu.Unlock()
		return
	}
	t.tried[name] = time.Now()
	t.mu.Unlock()

	go t.fetch(name, fmt.Sprintf("%g,%g,%g,%g", cellLon, cellLat, cellLon+1, cellLat+1), detailZoom)
}

// coverBox downloads street-level tiles for every one-degree cell touching
// a "west,south,east,north" box, one cell at a time. It is for the area the
// owner wants whole from the start, where cover only follows the car.
func (t *tiles) coverBox(box string) {
	var w, s, e, n float64
	if c, _ := fmt.Sscanf(box, "%f,%f,%f,%f", &w, &s, &e, &n); c != 4 || e <= w || n <= s || (e-w)*(n-s) > 400 {
		slog.Error("TILES_COVER must be west,south,east,north and at most 400 square degrees", "value", box)
		return
	}
	for lat := math.Floor(s); lat < n; lat++ {
		for lon := math.Floor(w); lon < e; lon++ {
			name := fmt.Sprintf("cell_%d_%d", int(lat), int(lon))
			t.mu.Lock()
			have := slices.ContainsFunc(t.archives, func(a archive) bool { return a.maxZoom >= detailZoom && a.contains(lat+0.5, lon+0.5) })
			if !have {
				t.tried[name] = time.Now()
			}
			t.mu.Unlock()
			if !have {
				t.fetch(name, fmt.Sprintf("%g,%g,%g,%g", lon, lat, lon+1, lat+1), detailZoom)
			}
		}
	}
}

// minFreeBytes is the room a download needs left on the tiles volume. A
// full volume would stop the downloads that matter most, where the car is.
const minFreeBytes = 1 << 30

// coverRegion makes sure the middle zooms exist for the wide blocks around
// a position: its own and the eight next to it, which from western
// Washington is the whole state and its neighbors. Without them, zooming
// out from a street-level cell shows nothing between the cell's edge and
// the whole-world archive's zoom. Blocks download one at a time.
func (t *tiles) coverRegion(lat, lon float64) {
	if !t.regions.TryLock() {
		return
	}
	defer t.regions.Unlock()
	for _, dLat := range []float64{0, -regionDegrees, regionDegrees} {
		for _, dLon := range []float64{0, -regionDegrees, regionDegrees} {
			blockLat, blockLon := math.Floor((lat+dLat)/regionDegrees)*regionDegrees, math.Floor((lon+dLon)/regionDegrees)*regionDegrees
			name := fmt.Sprintf("region_%d_%d", int(blockLat), int(blockLon))
			t.mu.Lock()
			have := slices.ContainsFunc(t.archives, func(a archive) bool { return a.name == name })
			last, tried := t.tried[name]
			if !have && (!tried || time.Since(last) >= time.Hour) {
				t.tried[name] = time.Now()
			} else {
				have = true
			}
			t.mu.Unlock()
			if !have {
				t.fetch(name, fmt.Sprintf("%g,%g,%g,%g", blockLon, blockLat, blockLon+regionDegrees, blockLat+regionDegrees), regionZoom)
			}
		}
	}
}

// fetch downloads one archive and makes it available. An empty bbox means
// the whole world.
func (t *tiles) fetch(name, bbox string, maxZoom int8) {
	if err := t.download(context.Background(), name, bbox, maxZoom); err != nil {
		slog.Error("tile download", "archive", name, "err", err)
		return
	}
	slog.Info("tiles downloaded", "archive", name)
	if err := t.scan(); err != nil {
		slog.Error("tile scan", "err", err)
	}
}

func (t *tiles) download(ctx context.Context, name, bbox string, maxZoom int8) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var disk syscall.Statfs_t
	if err := syscall.Statfs(t.dir, &disk); err == nil && disk.Bavail*uint64(disk.Bsize) < minFreeBytes {
		return fmt.Errorf("under %d MB free on the tiles volume", minFreeBytes>>20)
	}
	build, err := t.latestBuild(ctx)
	if err != nil {
		return err
	}
	// Written under another name first: the server must never read a
	// half-written archive.
	tmp := filepath.Join(t.dir, name+".partial")
	defer func() { _ = os.Remove(tmp) }()
	logger := log.New(io.Discard, "", 0)
	if err := pmtiles.Extract(ctx, logger, "", build, -1, maxZoom, "", bbox, tmp, 4, 0.05, false); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(t.dir, name+".pmtiles"))
}

// latestBuild finds the newest daily planet build. Builds are named by date
// and old ones are deleted, so the name cannot be fixed in config.
func (t *tiles) latestBuild(ctx context.Context) (string, error) {
	for back := 0; back < 10; back++ {
		url := fmt.Sprintf("%s/%s.pmtiles", t.source, time.Now().UTC().AddDate(0, 0, -back).Format("20060102"))
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
		if err != nil {
			return "", err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return url, nil
		}
	}
	return "", fmt.Errorf("no planet build from the last 10 days at %s", t.source)
}
