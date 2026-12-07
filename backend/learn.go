package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Remote config: clients read it at start, so thresholds change without an app release.
// Edit BUNDLE_DIR/config.json on the server; this default is written only if it is missing.
//
//go:embed config.default.json
var defaultConfig []byte

func ensureConfig(dir string) error {
	p := filepath.Join(dir, "config.json")
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return writeAtomic(p, defaultConfig)
	}
	return nil
}

// learn turns 14 days of observed arrivals into a typical delay per route stop (needs 3+ sightings),
// then publishes learned.json so clients show "estimated" times instead of bare schedules.
func learn(ctx context.Context, db *pgxpool.Pool, dir string) error {
	if _, err := db.Exec(ctx, `
		INSERT INTO learned_delays (route_id, pos, delay_sec, samples, updated_at)
		SELECT route_id, pos, percentile_cont(0.5) WITHIN GROUP (ORDER BY d)::int, count(*), now() FROM (
			SELECT route_id, pos,
			       ((extract(epoch FROM observed_at)::bigint + 19800) % 86400 - scheduled_sec % 86400 + 129600) % 86400 - 43200 AS d
			FROM stop_arrivals WHERE scheduled_sec IS NOT NULL AND observed_at > now() - interval '14 days') x
		GROUP BY route_id, pos HAVING count(*) >= 3
		ON CONFLICT (route_id, pos) DO UPDATE SET delay_sec = EXCLUDED.delay_sec, samples = EXCLUDED.samples, updated_at = now()`); err != nil {
		return err
	}
	rows, err := db.Query(ctx, "SELECT route_id, pos, delay_sec FROM learned_delays WHERE updated_at > now() - interval '30 days'")
	if err != nil {
		return err
	}
	delays := map[string]map[int]int{}
	n := 0
	for rows.Next() {
		var route string
		var pos, d int
		if err := rows.Scan(&route, &pos, &d); err != nil {
			return err
		}
		if delays[route] == nil {
			delays[route] = map[int]int{}
		}
		delays[route][pos] = d
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	b, err := json.Marshal(map[string]any{"generated_at": time.Now().Unix(), "delays": delays})
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, "learned.json"), b); err != nil {
		return err
	}
	log.Printf("learned delays for %d route stops on %d routes", n, len(delays))
	return ensureConfig(dir)
}

func learnDaily(ctx context.Context, db *pgxpool.Pool, dir string) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if err := learn(ctx, db, dir); err != nil && ctx.Err() == nil {
			log.Printf("learn: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
