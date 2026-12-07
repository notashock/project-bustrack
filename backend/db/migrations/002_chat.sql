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
