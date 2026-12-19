CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE IF NOT EXISTS airport_cache(id boolean PRIMARY KEY CHECK(id), data text NOT NULL, updated timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS tracker_config (id boolean PRIMARY KEY CHECK(id), settings jsonb NOT NULL);
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS airplanes_key text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS opensky_id text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS opensky_secret text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS polling jsonb NOT NULL DEFAULT '{"adsb":12,"airplanes":12,"opensky":24}';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS adsb_key text NOT NULL DEFAULT '';
-- Treat the old 12-second default as automatic once on upgrade.
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS adsb_auto boolean;
UPDATE tracker_config SET adsb_auto=(polling->>'adsb'='12') WHERE adsb_auto IS NULL;
ALTER TABLE tracker_config ALTER COLUMN adsb_auto SET DEFAULT true;
ALTER TABLE tracker_config ALTER COLUMN polling SET DEFAULT '{"adsb":180,"airplanes":12,"opensky":24}';
CREATE TABLE IF NOT EXISTS positions (
  hex text NOT NULL, observed timestamptz NOT NULL, point geography(Point,4326) NOT NULL,
  aircraft jsonb NOT NULL, PRIMARY KEY(hex,observed)
);
CREATE INDEX IF NOT EXISTS positions_geo ON positions USING gist(point);
CREATE INDEX IF NOT EXISTS positions_time ON positions(observed);
CREATE TABLE IF NOT EXISTS events(id bigserial PRIMARY KEY, observed timestamptz NOT NULL, payload jsonb NOT NULL);
