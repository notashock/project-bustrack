package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Bundle is the offline timetable the app downloads once and refreshes when latest.json changes.
type Bundle struct {
	Format      int     `json:"format"`
	FeedVersion string  `json:"feed_version"`
	Stops       [][]any `json:"stops"` // [stop_id, name, lat, lon]
	Routes      []Route `json:"routes"`
}

type Route struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	From  string `json:"from"`
	To    string `json:"to"`
	Trips []Trip `json:"trips"`
}

type Trip struct {
	ID    string `json:"id"`
	Stops []int  `json:"s"` // indexes into Bundle.Stops
	Times []*int `json:"t"` // seconds after service-day midnight, null if unknown
}

// Manifest is latest.json: tiny, short-cached, points at the immutable bundle file.
type Manifest struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	Bytes       int    `json:"bytes"`
	SHA256      string `json:"sha256"`
	FeedVersion string `json:"feed_version"`
	FeedEnd     string `json:"feed_end"`
	Stops       int    `json:"stops"`
	Routes      int    `json:"routes"`
	GeneratedAt string `json:"generated_at"`
}

func round5(f float64) float64 { return math.Round(f*1e5) / 1e5 } // ~1 m

func exportBundle(ctx context.Context, db *pgxpool.Pool, dir string) error {
	meta := map[string]string{}
	rows, err := db.Query(ctx, "SELECT key, value FROM feed_meta")
	if err != nil {
		return err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return err
		}
		meta[k] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}

	b := Bundle{Format: 1, FeedVersion: meta["feed_version"], Stops: [][]any{}, Routes: []Route{}}
	stopIdx, stopName := map[string]int{}, map[string]string{}
	rows, err = db.Query(ctx, "SELECT stop_id, name, lat, lon FROM stops ORDER BY stop_id")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, name string
		var lat, lon float64
		if err := rows.Scan(&id, &name, &lat, &lon); err != nil {
			return err
		}
		stopIdx[id], stopName[id] = len(b.Stops), name
		b.Stops = append(b.Stops, []any{id, name, round5(lat), round5(lon)})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(b.Stops) == 0 {
		return errors.New("no stops in database; run import first")
	}

	rows, err = db.Query(ctx, `
		SELECT r.route_id, COALESCE(NULLIF(r.short_name, ''), r.route_id), t.trip_id, st.stop_id,
		       COALESCE(st.arrival_sec, st.departure_sec)
		FROM stop_times st JOIN trips t USING (trip_id) JOIN routes r USING (route_id)
		ORDER BY r.route_id, t.trip_id, st.seq`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var routeID, name, tripID, stopID string
		var sec *int
		if err := rows.Scan(&routeID, &name, &tripID, &stopID, &sec); err != nil {
			return err
		}
		if n := len(b.Routes); n == 0 || b.Routes[n-1].ID != routeID {
			b.Routes = append(b.Routes, Route{ID: routeID, Name: name, From: stopName[stopID]})
		}
		r := &b.Routes[len(b.Routes)-1]
		if n := len(r.Trips); n == 0 || r.Trips[n-1].ID != tripID {
			r.Trips = append(r.Trips, Trip{ID: tripID})
		}
		t := &r.Trips[len(r.Trips)-1]
		t.Stops = append(t.Stops, stopIdx[stopID])
		t.Times = append(t.Times, sec)
		r.To = stopName[stopID] // last stop of the route's last trip wins
	}
	if err := rows.Err(); err != nil {
		return err
	}

	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	version := hex.EncodeToString(sum[:])[:12] // same content -> same file -> CDN cache stays warm
	var gz bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	zw.Write(raw)
	if err := zw.Close(); err != nil {
		return err
	}
	gzSum := sha256.Sum256(gz.Bytes())

	name := "bundle-" + version + ".json.gz"
	if err := writeAtomic(filepath.Join(dir, name), gz.Bytes()); err != nil {
		return err
	}
	m := Manifest{Version: version, URL: name, Bytes: gz.Len(), SHA256: hex.EncodeToString(gzSum[:]),
		FeedVersion: meta["feed_version"], FeedEnd: meta["feed_end_date"], Stops: len(b.Stops), Routes: len(b.Routes),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	mj, _ := json.MarshalIndent(m, "", " ")
	if err := writeAtomic(filepath.Join(dir, "latest.json"), mj); err != nil {
		return err
	}
	log.Printf("bundle %s: %d stops, %d routes, %d KB gzipped (%d KB raw)", name, len(b.Stops), len(b.Routes), gz.Len()/1024, len(raw)/1024)
	return nil
}

// writeAtomic avoids readers ever seeing a half-written file.
func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
