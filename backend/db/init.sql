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
