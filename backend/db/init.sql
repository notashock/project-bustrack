-- Runs once, on first start of an empty database volume.
CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE stops (
  stop_id text PRIMARY KEY,
  name    text NOT NULL,
  lat     double precision NOT NULL,
  lon     double precision NOT NULL,
  geom    geography(Point, 4326) GENERATED ALWAYS AS (ST_SetSRID(ST_MakePoint(lon, lat), 4326)::geography) STORED
);
CREATE INDEX stops_geom_idx ON stops USING gist (geom);

-- In the community feed each "route" is one scheduled service (one trip per route).
CREATE TABLE routes (
  route_id   text PRIMARY KEY,
  short_name text NOT NULL DEFAULT '',
  long_name  text NOT NULL DEFAULT ''
);

CREATE TABLE trips (
  trip_id      text PRIMARY KEY,
  route_id     text NOT NULL REFERENCES routes,
  service_id   text NOT NULL DEFAULT '',
  headsign     text NOT NULL DEFAULT '',
  direction_id smallint NOT NULL DEFAULT 0
);
CREATE INDEX trips_route_idx ON trips (route_id);

-- Seconds after service-day midnight; can exceed 86400 for overnight services.
CREATE TABLE stop_times (
  trip_id       text NOT NULL REFERENCES trips,
  seq           integer NOT NULL,
  stop_id       text NOT NULL REFERENCES stops,
  arrival_sec   integer,
  departure_sec integer,
  PRIMARY KEY (trip_id, seq)
);
CREATE INDEX stop_times_stop_idx ON stop_times (stop_id);

CREATE TABLE feed_meta (
  key   text PRIMARY KEY,
  value text NOT NULL
);

-- Route chat. Messages expire after 48 h; device_hash is sha256 of the anonymous device id.
CREATE TABLE chat_messages (
  id          bigserial PRIMARY KEY,
  route_id    text NOT NULL,
  device_hash text NOT NULL,
  handle      text NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('chip', 'text')),
  body        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  hidden      boolean NOT NULL DEFAULT false
);
CREATE INDEX chat_route_time_idx ON chat_messages (route_id, created_at DESC);

CREATE TABLE chat_reports (
  message_id  bigint NOT NULL REFERENCES chat_messages ON DELETE CASCADE,
  device_hash text NOT NULL,
  PRIMARY KEY (message_id, device_hash)
);

-- Crowd rides (step 3). "rides", not "trips": that name is the GTFS timetable. Raw pings are kept 30 days, then deleted; learning uses aggregates only.
CREATE TABLE rides (
  id            bigserial PRIMARY KEY,
  device_hash   text NOT NULL,
  route_id      text NOT NULL, -- no FK: timetable re-imports truncate routes and must keep crowd rides
  started_at    timestamptz NOT NULL DEFAULT now(),
  ended_at      timestamptz,
  battery_start smallint,
  battery_end   smallint
);
CREATE INDEX rides_started_idx ON rides (started_at);

CREATE TABLE pings (
  ride_id  bigint NOT NULL REFERENCES rides ON DELETE CASCADE,
  t        timestamptz NOT NULL,
  geom     geography(Point, 4326) NOT NULL,
  accuracy real NOT NULL,
  speed    real,
  PRIMARY KEY (ride_id, t)
);
CREATE INDEX pings_t_idx ON pings (t);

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
