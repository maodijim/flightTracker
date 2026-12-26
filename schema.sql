CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE IF NOT EXISTS backup_admin (
 id boolean PRIMARY KEY CHECK(id), token text NOT NULL CHECK(length(token)=64)
);
CREATE TABLE IF NOT EXISTS web_search(id boolean PRIMARY KEY CHECK(id),token text DEFAULT '' NOT NULL,cap int DEFAULT 0 NOT NULL,used int DEFAULT 0 NOT NULL,day date);
INSERT INTO web_search(id) VALUES(true) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS route_checks(leg text PRIMARY KEY, result jsonb NOT NULL, manual boolean NOT NULL, checked timestamptz DEFAULT now());
CREATE TABLE IF NOT EXISTS aircraft_metadata (
 mode_s text PRIMARY KEY, registration text NOT NULL, manufacturer text NOT NULL,
 type text NOT NULL, icao_type text NOT NULL, operator text NOT NULL,
 country text NOT NULL, operator_code text NOT NULL, updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS daily_traces (
 id bigserial PRIMARY KEY, hex text NOT NULL, day date NOT NULL,
 summaries jsonb NOT NULL, payload bytea NOT NULL, UNIQUE(hex,day)
);
CREATE INDEX IF NOT EXISTS daily_traces_day ON daily_traces(day DESC);
ALTER TABLE daily_traces ADD COLUMN IF NOT EXISTS imported_at timestamptz NOT NULL DEFAULT now();
CREATE TABLE IF NOT EXISTS retention (
 id boolean PRIMARY KEY CHECK(id), positions int NOT NULL CHECK(positions BETWEEN 1 AND 3650),
 events int NOT NULL CHECK(events BETWEEN 1 AND 3650), archives int NOT NULL CHECK(archives BETWEEN 0 AND 3650)
);
INSERT INTO retention(id,positions,events,archives) VALUES(true,7,180,0) ON CONFLICT DO NOTHING;
ALTER TABLE retention ADD COLUMN IF NOT EXISTS weather int CHECK(weather BETWEEN 0 AND 3650);
ALTER TABLE retention ADD COLUMN IF NOT EXISTS radar int CHECK(radar BETWEEN 0 AND 3650);
UPDATE retention SET weather=coalesce(weather,positions), radar=coalesce(radar,positions)
 WHERE weather IS NULL OR radar IS NULL;
CREATE TABLE IF NOT EXISTS airport_cache(id boolean PRIMARY KEY CHECK(id), data text NOT NULL, updated timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS tracker_config (id boolean PRIMARY KEY CHECK(id), settings jsonb NOT NULL);
DROP TRIGGER IF EXISTS remember_areas ON tracker_config;
DROP FUNCTION IF EXISTS remember_replay_areas();
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS record_weather boolean NOT NULL DEFAULT false;
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS weather_layers jsonb NOT NULL DEFAULT '{}';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS weather_limits jsonb;
CREATE TABLE IF NOT EXISTS weather_usage(provider text PRIMARY KEY, day date NOT NULL, used int NOT NULL);
CREATE TABLE IF NOT EXISTS weather_history(observed timestamptz PRIMARY KEY, samples jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS radar_tiles (
 observed timestamptz NOT NULL, x int NOT NULL, y int NOT NULL, png bytea NOT NULL,
 PRIMARY KEY(observed,x,y)
);
DO $$ BEGIN
 IF NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid='radar_tiles'::regclass AND attname='zoom' AND NOT attisdropped) THEN
  ALTER TABLE radar_tiles ADD COLUMN zoom int NOT NULL DEFAULT 7;
  ALTER TABLE radar_tiles DROP CONSTRAINT radar_tiles_pkey;
  ALTER TABLE radar_tiles ADD PRIMARY KEY(observed,zoom,x,y);
 END IF;
END $$;
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS airplanes_key text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS exchange_key text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS fr24_key text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS source_rules jsonb NOT NULL DEFAULT '{}';
CREATE TABLE IF NOT EXISTS request_usage(provider text PRIMARY KEY,day date NOT NULL,today integer NOT NULL,month_count integer NOT NULL);
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS opensky_id text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS opensky_secret text NOT NULL DEFAULT '';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS polling jsonb NOT NULL DEFAULT '{"adsb":12,"airplanes":12,"opensky":24}';
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS adsb_key text NOT NULL DEFAULT '';
-- Treat the old 12-second default as automatic once on upgrade.
ALTER TABLE tracker_config ADD COLUMN IF NOT EXISTS adsb_auto boolean;
UPDATE tracker_config SET adsb_auto=(polling->>'adsb'='12') WHERE adsb_auto IS NULL;
ALTER TABLE tracker_config ALTER COLUMN adsb_auto SET DEFAULT true;
ALTER TABLE tracker_config ALTER COLUMN polling SET DEFAULT '{"adsb":180,"airplanes":12,"opensky":24,"fi":20}';
UPDATE tracker_config SET polling = polling || '{"fi":20}'::jsonb WHERE NOT (polling ? 'fi');
CREATE TABLE IF NOT EXISTS positions (
  hex text NOT NULL, observed timestamptz NOT NULL, point geography(Point,4326) NOT NULL,
  aircraft jsonb NOT NULL, PRIMARY KEY(hex,observed)
);
CREATE INDEX IF NOT EXISTS positions_geo ON positions USING gist(point);
CREATE INDEX IF NOT EXISTS positions_time ON positions(observed);
CREATE INDEX IF NOT EXISTS positions_callsign_time ON positions ((aircraft->>'Flight'),observed DESC);
CREATE TABLE IF NOT EXISTS events(id bigserial PRIMARY KEY, observed timestamptz NOT NULL, payload jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS alert_hooks(channel text PRIMARY KEY,secret text NOT NULL,chat text NOT NULL);
CREATE TABLE IF NOT EXISTS alert_queue(event_id bigint REFERENCES events(id) ON DELETE CASCADE,channel text REFERENCES alert_hooks(channel) ON DELETE CASCADE,attempts int DEFAULT 0,due timestamptz DEFAULT now(),PRIMARY KEY(event_id,channel));
