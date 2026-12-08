-- Live engine (step 4) and learning (step 5).
-- Position of each stop within its route's trip; the community feed has one trip per route.
-- Materialized (refreshed by import) because the live engine queries it every 15 s.
CREATE MATERIALIZED VIEW route_stops AS
SELECT t.route_id, (row_number() OVER (PARTITION BY st.trip_id ORDER BY st.seq) - 1)::int AS pos,
       st.stop_id, s.geom, COALESCE(st.arrival_sec, st.departure_sec) AS sched
FROM stop_times st JOIN trips t USING (trip_id) JOIN stops s USING (stop_id);
CREATE UNIQUE INDEX route_stops_pk ON route_stops (route_id, pos);
CREATE INDEX route_stops_geom_idx ON route_stops USING gist (geom);

-- A ride passing a stop: ground truth for ETAs. error_sec = observed minus what the previous arrival predicted.
CREATE TABLE stop_arrivals (
  ride_id       bigint NOT NULL REFERENCES rides ON DELETE CASCADE,
  pos           int NOT NULL,
  route_id      text NOT NULL,
  stop_id       text NOT NULL,
  observed_at   timestamptz NOT NULL,
  scheduled_sec int,
  error_sec     real,
  PRIMARY KEY (ride_id, pos)
);
CREATE INDEX stop_arrivals_time_idx ON stop_arrivals (observed_at);

-- Aggregates survive the 30-day raw-data retention.
CREATE TABLE learned_delays (
  route_id   text NOT NULL,
  pos        int NOT NULL,
  delay_sec  int NOT NULL,
  samples    int NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (route_id, pos)
);
