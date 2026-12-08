-- Crowd rides (step 3). "rides", not "trips": that name is the GTFS timetable. Raw pings are kept 30 days, then deleted; learning uses aggregates only.
CREATE TABLE rides (
  id            bigserial PRIMARY KEY,
  device_hash   text NOT NULL,
  route_id      text NOT NULL, -- no FK: see 005_rides_no_fk.sql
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
