package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	liveTick    = 15 * time.Second
	arriveM     = 100.0 // a ping this close to a route stop counts as passing it
	mergeM      = 300.0 // rides on the same route this close are the same bus
	gateMaxErrS = 180   // a route earns "live ETA" when its median ETA error is at most 3 min...
	gateMinN    = 5     // ...over at least this many arrivals in 7 days
)

// Vehicle is one bus as the crowd sees it. LastPos/LastAt is the last stop it was seen passing
// (an index into the bundle trip's stop list); clients compute ETAs from it plus scheduled segment times.
type Vehicle struct {
	Route   string  `json:"route"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Seen    int64   `json:"seen"`
	Riders  int     `json:"riders"`
	LastPos *int    `json:"last_pos,omitempty"`
	LastAt  *int64  `json:"last_at,omitempty"`
	EtaOK   bool    `json:"eta_ok"`
}

type rideFix struct {
	route    string
	lat, lon float64
	seen     int64
	lastPos  *int
	lastAt   *int64
}

// mergeRides folds rides that are on the same route and within mergeM of each other into one vehicle.
func mergeRides(fixes []rideFix) []Vehicle {
	var out []Vehicle
	for _, f := range fixes {
		merged := false
		for i := range out {
			v := &out[i]
			if v.Route != f.route || haversineM(v.Lat, v.Lon, f.lat, f.lon) > mergeM {
				continue
			}
			n := float64(v.Riders)
			v.Lat, v.Lon = (v.Lat*n+f.lat)/(n+1), (v.Lon*n+f.lon)/(n+1)
			v.Riders++
			v.Seen = max(v.Seen, f.seen)
			if f.lastPos != nil && (v.LastPos == nil || *f.lastPos > *v.LastPos) {
				v.LastPos, v.LastAt = f.lastPos, f.lastAt
			}
			merged = true
			break
		}
		if !merged {
			out = append(out, Vehicle{Route: f.route, Lat: f.lat, Lon: f.lon, Seen: f.seen, Riders: 1, LastPos: f.lastPos, LastAt: f.lastAt})
		}
	}
	return out
}

type live struct {
	db  *pgxpool.Pool
	dir string
}

func (l *live) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/live.json", func(w http.ResponseWriter, r *http.Request) {
		// shortcut: one statewide file (~60 bytes per bus) is fine for hundreds of buses; split into geohash tiles past ~2,000.
		w.Header().Set("Cache-Control", "public, max-age=10, s-maxage=10")
		w.Header().Set("Content-Type", "application/json")
		b, err := os.ReadFile(filepath.Join(l.dir, "live.json"))
		if err != nil {
			w.Write([]byte(`{"vehicles":[]}`))
			return
		}
		w.Write(b)
	})
}

func (l *live) run(ctx context.Context) {
	t := time.NewTicker(liveTick)
	defer t.Stop()
	for {
		if err := l.tick(ctx); err != nil && ctx.Err() == nil {
			log.Printf("live tick: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (l *live) tick(ctx context.Context) error {
	// 1. Arrivals: the line between consecutive fixes passes near a stop of the ride's route
	// (fixes are ~15 s apart, so a bus can jump past a stop between them). Time is interpolated.
	if _, err := l.db.Exec(ctx, `
		WITH seg AS (
			SELECT p.ride_id, r.route_id, lag(p.geom) OVER w AS g0, p.geom AS g1, lag(p.t) OVER w AS t0, p.t AS t1
			FROM pings p JOIN rides r ON r.id = p.ride_id
			WHERE r.ended_at IS NULL AND p.t > now() - interval '3 minutes'
			WINDOW w AS (PARTITION BY p.ride_id ORDER BY p.t))
		INSERT INTO stop_arrivals (ride_id, pos, route_id, stop_id, observed_at, scheduled_sec)
		SELECT DISTINCT ON (s.ride_id, rs.pos) s.ride_id, rs.pos, rs.route_id, rs.stop_id,
		       s.t0 + (s.t1 - s.t0) * ST_LineLocatePoint(ST_MakeLine(s.g0::geometry, s.g1::geometry), rs.geom::geometry),
		       rs.sched
		FROM seg s JOIN route_stops rs ON rs.route_id = s.route_id
		     AND ST_DWithin(ST_MakeLine(s.g0::geometry, s.g1::geometry)::geography, rs.geom, $1)
		WHERE s.g0 IS NOT NULL AND s.t1 - s.t0 < interval '3 minutes'
		ORDER BY s.ride_id, rs.pos, 5
		ON CONFLICT DO NOTHING`, arriveM); err != nil {
		return err
	}
	// 2. Accuracy: what would "previous arrival + scheduled segment time" have predicted?
	if _, err := l.db.Exec(ctx, `
		UPDATE stop_arrivals a SET error_sec = x.err FROM (
			SELECT a2.ride_id, a2.pos,
			       extract(epoch FROM a2.observed_at - p.observed_at) - (a2.scheduled_sec - p.scheduled_sec) AS err
			FROM stop_arrivals a2
			JOIN LATERAL (SELECT observed_at, scheduled_sec FROM stop_arrivals
			              WHERE ride_id = a2.ride_id AND pos < a2.pos ORDER BY pos DESC LIMIT 1) p ON true
			WHERE a2.error_sec IS NULL AND a2.observed_at > now() - interval '10 minutes'
			  AND a2.scheduled_sec IS NOT NULL AND p.scheduled_sec IS NOT NULL) x
		WHERE a.ride_id = x.ride_id AND a.pos = x.pos`); err != nil {
		return err
	}
	// 3. Latest fix of every active ride, with the last stop it passed.
	rows, err := l.db.Query(ctx, `
		SELECT DISTINCT ON (r.id) r.route_id, ST_Y(p.geom::geometry), ST_X(p.geom::geometry),
		       extract(epoch FROM p.t)::bigint, a.pos, extract(epoch FROM a.observed_at)::bigint
		FROM rides r JOIN pings p ON p.ride_id = r.id
		LEFT JOIN LATERAL (SELECT pos, observed_at FROM stop_arrivals WHERE ride_id = r.id ORDER BY pos DESC LIMIT 1) a ON true
		WHERE r.ended_at IS NULL AND p.t > now() - interval '3 minutes'
		ORDER BY r.id, p.t DESC`)
	if err != nil {
		return err
	}
	var fixes []rideFix
	for rows.Next() {
		var f rideFix
		if err := rows.Scan(&f.route, &f.lat, &f.lon, &f.seen, &f.lastPos, &f.lastAt); err != nil {
			return err
		}
		fixes = append(fixes, f)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// 4. Accuracy gate per route.
	ok := map[string]bool{}
	rows, err = l.db.Query(ctx, `
		SELECT route_id FROM stop_arrivals
		WHERE observed_at > now() - interval '7 days' AND error_sec IS NOT NULL
		GROUP BY route_id HAVING count(*) >= $1 AND percentile_cont(0.5) WITHIN GROUP (ORDER BY abs(error_sec)) <= $2`,
		gateMinN, gateMaxErrS)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return err
		}
		ok[r] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	vehicles := mergeRides(fixes)
	for i := range vehicles {
		vehicles[i].EtaOK = ok[vehicles[i].Route]
	}
	if vehicles == nil {
		vehicles = []Vehicle{}
	}
	b, err := json.Marshal(map[string]any{"generated_at": time.Now().Unix(), "vehicles": vehicles})
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.dir, "live.json"), b)
}
