CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE IF NOT EXISTS tracker_config (id boolean PRIMARY KEY CHECK(id), settings jsonb NOT NULL);
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS airplanes_key text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS positions (
  hex text NOT NULL, observed timestamptz NOT NULL, point geography(Point,4326) NOT NULL,
  aircraft jsonb NOT NULL, PRIMARY KEY(hex,observed)
);
CREATE INDEX IF NOT EXISTS positions_geo ON positions USING gist(point);
CREATE INDEX IF NOT EXISTS positions_time ON positions(observed);
CREATE TABLE IF NOT EXISTS events(id bigserial PRIMARY KEY, observed timestamptz NOT NULL, payload jsonb NOT NULL);
