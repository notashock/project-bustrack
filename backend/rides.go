package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	maxAccuracyM = 50.0  // worse fixes are noise inside a bus
	maxSpeedMS   = 40.0  // 144 km/h: faster jumps between fixes are spoofs or glitches
	trimM        = 300.0 // privacy: drop pings this close to a trip's first and last point
	maxBatch     = 120
)

// point is one fix from the phone: [unix seconds, lat, lon, accuracy m, speed m/s].
type point [5]float64

func haversineM(lat1, lon1, lat2, lon2 float64) float64 {
	r := math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*r/2), 2) + math.Cos(lat1*r)*math.Cos(lat2*r)*math.Pow(math.Sin((lon2-lon1)*r/2), 2)
	return 12_742_000 * math.Asin(math.Sqrt(a))
}

// cleanPoints keeps plausible fixes, in time order. Server-side because clients can't be trusted.
func cleanPoints(in []point, started, now time.Time) []point {
	var out []point
	for _, p := range in {
		t := time.Unix(int64(p[0]), 0)
		switch {
		case t.Before(started.Add(-time.Minute)) || t.After(now.Add(2*time.Minute)):
			continue
		case p[1] < 6 || p[1] > 38 || p[2] < 68 || p[2] > 98: // outside India
			continue
		case p[3] <= 0 || p[3] > maxAccuracyM:
			continue
		}
		if n := len(out); n > 0 {
			prev := out[n-1]
			dt := p[0] - prev[0]
			if dt <= 0 || haversineM(prev[1], prev[2], p[1], p[2])/dt > maxSpeedMS {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

type ridesAPI struct{ *chat }

func (a *ridesAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/rides", a.start)
	mux.HandleFunc("POST /v1/rides/{id}/points", a.points)
	mux.HandleFunc("GET /v1/stats", a.stats)
}

func (a *ridesAPI) start(w http.ResponseWriter, r *http.Request) {
	dev, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var in struct {
		Route   string `json:"route_id"`
		Battery *int16 `json:"battery"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !a.lim.allow("ride:"+dev, 10, time.Hour, time.Now()) {
		fail(w, http.StatusTooManyRequests, "slow_down")
		return
	}
	var id int64
	err := a.db.QueryRow(r.Context(), `
		INSERT INTO rides (device_hash, route_id, battery_start)
		SELECT $1, $2, $3 WHERE EXISTS (SELECT 1 FROM routes WHERE route_id = $2)
		RETURNING id`, dev, in.Route, in.Battery).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "unknown_route")
		return
	}
	if err != nil {
		log.Printf("trip start: %v", err)
		fail(w, http.StatusInternalServerError, "server")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *ridesAPI) points(w http.ResponseWriter, r *http.Request) {
	dev, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Points  []point `json:"points"`
		Battery *int16  `json:"battery"`
		End     bool    `json:"end"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if !decode(w, r, &in) {
		return
	}
	if len(in.Points) > maxBatch {
		fail(w, http.StatusRequestEntityTooLarge, "too_many_points")
		return
	}
	if !a.lim.allow("pts:"+r.PathValue("id"), 6, time.Minute, time.Now()) {
		fail(w, http.StatusTooManyRequests, "slow_down")
		return
	}
	var owner string
	var started time.Time
	err = a.db.QueryRow(r.Context(), "SELECT device_hash, started_at FROM rides WHERE id = $1 AND ended_at IS NULL", id).Scan(&owner, &started)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && owner != dev) {
		fail(w, http.StatusNotFound, "no_open_ride")
		return
	}
	if err != nil {
		log.Printf("trip load: %v", err)
		fail(w, http.StatusInternalServerError, "server")
		return
	}

	kept := cleanPoints(in.Points, started, time.Now())
	if len(kept) > 0 {
		cols := make([][]float64, 5)
		for _, p := range kept {
			for i := range cols {
				cols[i] = append(cols[i], p[i])
			}
		}
		_, err = a.db.Exec(r.Context(), `
			INSERT INTO pings (ride_id, t, geom, accuracy, speed)
			SELECT $1, to_timestamp(u.t), ST_SetSRID(ST_MakePoint(u.lon, u.lat), 4326)::geography, u.acc, NULLIF(u.spd, -1)
			FROM unnest($2::float8[], $3::float8[], $4::float8[], $5::float8[], $6::float8[]) AS u(t, lat, lon, acc, spd)
			ON CONFLICT DO NOTHING`, id, cols[0], cols[1], cols[2], cols[3], cols[4])
		if err != nil {
			log.Printf("pings insert: %v", err)
			fail(w, http.StatusInternalServerError, "server")
			return
		}
	}
	if in.End {
		if err := a.finish(r.Context(), id, in.Battery); err != nil {
			log.Printf("trip finish %d: %v", id, err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"accepted": len(kept), "dropped": len(in.Points) - len(kept)})
}

// finish closes a trip and trims its ends so traces never reveal where someone lives or works.
func (a *ridesAPI) finish(ctx context.Context, id int64, battery *int16) error {
	if _, err := a.db.Exec(ctx, `
		UPDATE rides SET battery_end = $2,
		       ended_at = GREATEST(started_at, COALESCE((SELECT max(t) FROM pings WHERE ride_id = $1), started_at))
		WHERE id = $1 AND ended_at IS NULL`, id, battery); err != nil {
		return err
	}
	_, err := a.db.Exec(ctx, `
		DELETE FROM pings p USING (
			SELECT (SELECT geom FROM pings WHERE ride_id = $1 ORDER BY t LIMIT 1) AS first,
			       (SELECT geom FROM pings WHERE ride_id = $1 ORDER BY t DESC LIMIT 1) AS last) e
		WHERE p.ride_id = $1 AND (ST_DWithin(p.geom, e.first, $2) OR ST_DWithin(p.geom, e.last, $2))`, id, trimM)
	return err
}

// stats is the production health check for step 3: are traces arriving, and what do they cost in battery?
func (a *ridesAPI) stats(w http.ResponseWriter, r *http.Request) {
	var s struct {
		Trips24h        int64    `json:"rides_24h"`
		OpenTrips       int64    `json:"open_rides"`
		Pings24h        int64    `json:"pings_24h"`
		BatteryPctPerH  *float64 `json:"battery_pct_per_hour_median_7d"`
		BatterySampleSz int64    `json:"battery_samples_7d"`
		Arrivals24h     int64    `json:"stop_arrivals_24h"`
		EtaErrMedian    *float64 `json:"eta_median_abs_error_sec_7d"`
	}
	err := a.db.QueryRow(r.Context(), `
		WITH b AS (
			SELECT (battery_start - battery_end) / (extract(epoch FROM ended_at - started_at) / 3600) AS rate
			FROM rides
			WHERE started_at > now() - interval '7 days' AND ended_at - started_at > interval '15 minutes'
			  AND battery_end <= battery_start) -- charging phones excluded
		SELECT (SELECT count(*) FROM rides WHERE started_at > now() - interval '24 hours'),
		       (SELECT count(*) FROM rides WHERE ended_at IS NULL),
		       (SELECT count(*) FROM pings WHERE t > now() - interval '24 hours'),
		       (SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY rate) FROM b),
		       (SELECT count(*) FROM b),
		       (SELECT count(*) FROM stop_arrivals WHERE observed_at > now() - interval '24 hours'),
		       (SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY abs(error_sec)) FROM stop_arrivals
		        WHERE observed_at > now() - interval '7 days' AND error_sec IS NOT NULL)`).Scan(
		&s.Trips24h, &s.OpenTrips, &s.Pings24h, &s.BatteryPctPerH, &s.BatterySampleSz, &s.Arrivals24h, &s.EtaErrMedian)
	if err != nil {
		log.Printf("stats: %v", err)
		fail(w, http.StatusInternalServerError, "server")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60, s-maxage=60")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}

// cleanup closes abandoned trips (app killed, phone died) and enforces 30-day retention.
func (a *ridesAPI) cleanup(ctx context.Context) {
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		rows, err := a.db.Query(ctx, `
			SELECT id FROM rides tr WHERE ended_at IS NULL AND started_at < now() - interval '1 hour'
			AND NOT EXISTS (SELECT 1 FROM pings WHERE ride_id = tr.id AND t > now() - interval '30 minutes')`)
		if err == nil {
			ids, _ := pgx.CollectRows(rows, pgx.RowTo[int64])
			for _, id := range ids {
				if err := a.finish(ctx, id, nil); err != nil {
					log.Printf("close abandoned trip %d: %v", id, err)
				}
			}
			_, err = a.db.Exec(ctx, "DELETE FROM rides WHERE started_at < now() - interval '30 days'")
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("rides cleanup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
