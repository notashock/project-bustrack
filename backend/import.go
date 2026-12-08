package main

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type table struct {
	col  map[string]int
	rows [][]string
}

func (t table) get(r []string, name string) string {
	if i, ok := t.col[name]; ok && i < len(r) {
		return strings.TrimSpace(r[i])
	}
	return ""
}

func readCSV(zr *zip.Reader, name string) (table, error) {
	f, err := zr.Open(name)
	if err != nil {
		return table{}, fmt.Errorf("%s: %w", name, err)
	}
	defer f.Close()
	cr := csv.NewReader(f)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if err != nil {
		return table{}, fmt.Errorf("%s header: %w", name, err)
	}
	t := table{col: map[string]int{}}
	for i, h := range head {
		t.col[strings.TrimPrefix(strings.TrimSpace(h), "FEFF")] = i
	}
	if t.rows, err = cr.ReadAll(); err != nil {
		return table{}, fmt.Errorf("%s: %w", name, err)
	}
	return t, nil
}

// parseGTFSTime turns "25:30:00" into seconds after service-day midnight (may exceed 24h).
func parseGTFSTime(s string) (int, error) {
	p := strings.Split(strings.TrimSpace(s), ":")
	if len(p) != 3 {
		return 0, fmt.Errorf("bad time %q", s)
	}
	var v [3]int
	for i, x := range p {
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 || (i > 0 && n > 59) {
			return 0, fmt.Errorf("bad time %q", s)
		}
		v[i] = n
	}
	return v[0]*3600 + v[1]*60 + v[2], nil
}

// optTime returns nil for a blank GTFS time (allowed for non-timepoint stops).
func optTime(s string) (any, error) {
	if s == "" {
		return nil, nil
	}
	return parseGTFSTime(s)
}

// importGTFS replaces all timetable tables with the feed's contents in one transaction.
func importGTFS(ctx context.Context, db *pgxpool.Pool, path string) error {
	rc, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer rc.Close()
	tabs := map[string]table{}
	for _, n := range []string{"stops.txt", "routes.txt", "trips.txt", "stop_times.txt"} {
		if tabs[n], err = readCSV(&rc.Reader, n); err != nil {
			return err
		}
	}

	st := tabs["stops.txt"]
	stops := make([][]any, 0, len(st.rows))
	for _, r := range st.rows {
		lat, e1 := strconv.ParseFloat(st.get(r, "stop_lat"), 64)
		lon, e2 := strconv.ParseFloat(st.get(r, "stop_lon"), 64)
		if e1 != nil || e2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return fmt.Errorf("stop %q: bad coordinates", st.get(r, "stop_id"))
		}
		stops = append(stops, []any{st.get(r, "stop_id"), st.get(r, "stop_name"), lat, lon})
	}

	rt := tabs["routes.txt"]
	routes := make([][]any, 0, len(rt.rows))
	for _, r := range rt.rows {
		routes = append(routes, []any{rt.get(r, "route_id"), rt.get(r, "route_short_name"), rt.get(r, "route_long_name")})
	}

	tr := tabs["trips.txt"]
	trips := make([][]any, 0, len(tr.rows))
	for _, r := range tr.rows {
		dir, _ := strconv.Atoi(tr.get(r, "direction_id")) // blank means 0
		trips = append(trips, []any{tr.get(r, "trip_id"), tr.get(r, "route_id"), tr.get(r, "service_id"), tr.get(r, "trip_headsign"), dir})
	}

	sti := tabs["stop_times.txt"]
	times := make([][]any, 0, len(sti.rows))
	for _, r := range sti.rows {
		seq, err := strconv.Atoi(sti.get(r, "stop_sequence"))
		if err != nil {
			return fmt.Errorf("trip %q: bad stop_sequence", sti.get(r, "trip_id"))
		}
		arr, err := optTime(sti.get(r, "arrival_time"))
		if err != nil {
			return err
		}
		dep, err := optTime(sti.get(r, "departure_time"))
		if err != nil {
			return err
		}
		times = append(times, []any{sti.get(r, "trip_id"), seq, sti.get(r, "stop_id"), arr, dep})
	}

	meta := map[string]string{"imported_at": time.Now().UTC().Format(time.RFC3339), "source": path}
	if fi, err := readCSV(&rc.Reader, "feed_info.txt"); err == nil && len(fi.rows) > 0 {
		meta["feed_version"] = fi.get(fi.rows[0], "feed_version")
		meta["feed_end_date"] = fi.get(fi.rows[0], "feed_end_date")
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "TRUNCATE stop_times, trips, routes, stops, feed_meta"); err != nil {
		return err
	}
	load := func(name string, cols []string, rows [][]any) error {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{name}, cols, pgx.CopyFromRows(rows)); err != nil {
			return fmt.Errorf("load %s: %w", name, err)
		}
		return nil
	}
	if err := load("stops", []string{"stop_id", "name", "lat", "lon"}, stops); err != nil {
		return err
	}
	if err := load("routes", []string{"route_id", "short_name", "long_name"}, routes); err != nil {
		return err
	}
	if err := load("trips", []string{"trip_id", "route_id", "service_id", "headsign", "direction_id"}, trips); err != nil {
		return err
	}
	if err := load("stop_times", []string{"trip_id", "seq", "stop_id", "arrival_sec", "departure_sec"}, times); err != nil {
		return err
	}
	for k, v := range meta {
		if _, err := tx.Exec(ctx, "INSERT INTO feed_meta (key, value) VALUES ($1, $2)", k, v); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "REFRESH MATERIALIZED VIEW route_stops"); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	log.Printf("imported %d stops, %d routes, %d trips, %d stop_times", len(stops), len(routes), len(trips), len(times))
	// Calendar dates are ignored on purpose: the community feed's validity window lapses between updates.
	if end := meta["feed_end_date"]; end != "" && end < time.Now().Format("20060102") {
		log.Printf("WARNING: feed_end_date %s is in the past; timetable treated as still running", end)
	}
	return nil
}
