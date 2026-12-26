# FlightTracker Flight Radar

English | [简体中文](README.zh-CN.md)

**FlightTracker** is a self-hosted flight tracker that combines live aircraft positions from multiple providers on an OpenStreetMap map. Follow flights by callsign, monitor traffic around several airports at once, and get takeoff and landing alerts in your browser or through Telegram, Slack, or Discord.

You can search and replay flights recorded on your server or import daily archives from adsb.lol to explore earlier flights. [Get started with Docker Compose](#getting-started) using adsb.lol without an API key.

![Aircraft tracking for ADB0B4 flying as AAL491 over San Francisco Bay](docs/dashboard.png)

Choose **Flight** to follow a callsign or **Aircraft** to follow the same airframe through callsign changes. The watchlist holds five targets in total. Enter a six-digit ICAO hex address or a registration. FlightTracker resolves registrations through ADSBDB. If the unofficial FR24 SDK cannot find a registration, the watchlist shows a warning and other providers continue tracking by hex.

The map distinguishes planes, helicopters and balloons in live tracking, predictions and replay. Balloons stay upright. FlightTracker uses available aircraft type and ADS-B category data, recognizes `HBAL` callsigns such as `HBAL846`, and defaults to a plane when the type is unknown.

### Airport activity

Hover over an airport for a 24-hour preview. Click or tap the marker to choose a range in hours or days, up to the event retention limit. Drag the slider to inspect any of 24 equal intervals in your device’s local time. **Peak** marks the interval with the most landings and takeoffs combined.

Choose **Airport** and type at least two characters of a name, IATA code or ICAO code for suggestions. Expand **Flights** in the airport popup to search recorded movements by callsign, registration or hex. Select a row to open its flight details.

![SFO activity chart and searchable list of recorded flights](docs/airport-summary.png)

*SFO snapshot · Map © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright).*

Counts use events recorded within 3 km of the airport. Repeated events of the same type for one aircraft within 30 minutes count once. Gaps in coverage can appear as zero activity. New databases retain events for 180 days; upgrades keep your current settings.

## Weather layers

Open **Weather** on the map to show rain radar, surface temperature and wind, or airport METAR reports. Enable **Record weather** to save surface conditions and radar imagery for flight replay.

![San Francisco Bay on the dark map with rain radar, temperature and wind readings, and color-coded airport reports](docs/weather.png)

### Airport replay

Open an airport’s flight list and select **Airport replay**. This 10-second loop shows an hour of traffic around San Francisco International Airport (SFO), with recorded radar, temperature, and wind updating as the aircraft move.

![Aircraft moving around SFO as rain radar changes over the Bay Area](docs/airport-replay.gif)

*Map © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright) · Radar: [RainViewer](https://www.rainviewer.com/) · Surface conditions: [Open-Meteo](https://open-meteo.com/) · METAR: [AviationWeather.gov](https://aviationweather.gov/).*

### Flight routes

The flight card reuses routes from the unofficial FR24 SDK. When you select or follow a live flight without a recent SDK route, FlightTracker may send the aircraft registration to FR24. Lookups share SDK quotas and cooldowns. Set `FR24_FALLBACK=false` to disable SDK requests. The card flags routes that conflict with the aircraft’s position and preserves manual corrections.

### Import adsb.lol daily archives

Download all parts of one [daily release](https://www.adsb.lol/docs/open-data/historical) from a single instance. In **History → Import daily archive**, select the parts together, a joined `.tar`, or a gzip-compressed `trace_full_*.json`. Choose all aircraft, one hex address, tracked callsigns, or saved monitoring areas. One matching sample selects the aircraft's entire day. Filters use settings at import start. Keep the tab open; you can close History. Cancellation preserves saved traces. Progress measures archive bytes scanned. Search **Imported archives** by callsign, registration or hex to replay.

For all aircraft, build the current Compose project and stream the parts in order (example):

```sh
cat v2026.12.18-planes-readsb-prod-0.tar.?? | docker compose run --rm -T tracker import-archive
```

Allow several GB per day plus PostgreSQL overhead. Each aircraft is committed separately; rerunning replaces the same aircraft and UTC day. Imports survive the seven-day cleanup and do not generate live events. Only aircraft traces are loaded. Source: [adsb.lol](https://www.adsb.lol/) · [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/).

FlightTracker uses Go 1.27, PostgreSQL with PostGIS, and Leaflet. The Go binary includes the frontend assets. Both map themes use OpenStreetMap tiles. The browser applies the dark theme locally.

*Example dashboard with simulated flight data. Map © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright).*

## Getting started

### Run with Docker Compose

Install Docker Engine and Compose v2. On macOS, you can use Docker Desktop. From the project directory, run:

```sh
cp -n .env.example .env
# Edit .env to set POSTGRES_PASSWORD and, optionally, AIRPLANES_API_KEY
docker compose up -d --wait
docker compose ps
```

Open http://localhost:8080. Set `TRACKER_PORT` to change the host port. The app listens only on localhost, and Compose does not publish the database port to the host.

Compose waits for the database to be ready before starting the app, then calls `/api/state` to check HTTP connectivity and database reads. On Apple Silicon, the database image runs under amd64 emulation.

- Follow the logs with `docker compose logs -f tracker`.
- Stop the services with `docker compose down` to keep the `flightdata` volume. **`docker compose down -v` deletes the data.**
- For an existing volume, use the password set during initialization. Editing `.env` does not reset the database password. A blank password defaults to `tracker_local`, which is suitable only for local testing.

### Configure data sources

You can create `.env` before the first startup:

```dotenv
POSTGRES_PASSWORD=replace_with_a_random_password
AIRPLANES_API_KEY=
ADSBEXCHANGE_API_KEY=
FR24_API_TOKEN=
FR24_FALLBACK=true
ADSB_LOL_API_KEY=
OPENSKY_CLIENT_ID=
OPENSKY_CLIENT_SECRET=
```

`FR24_FALLBACK` defaults to `true`, independently of official FR24 polling. The [unofficial SDK](https://github.com/JeanExtreme002/FlightRadarAPI/tree/main/go) defaults to fallback after 120 seconds without a fix. It sends tracked callsigns and matching registrations to FR24. Fresh SDK positions reset the shared fallback timer. The SDK requests non-estimated positions but cannot independently verify the receiver type. Reported ground status enables local predictions, ground events and parked-aircraft backoff. Polling settings include daily and monthly limits. The SDK is intended for personal educational use. Set `FR24_FALLBACK=false` to disable it.

**Adaptive tracking and landing recovery** applies to all active callsigns, even with fallback or the unofficial SDK disabled. Enabled tracking providers can check more often during descent and approach, as often as every 15 seconds on final. Up to 30 minutes after a final approach report, providers can search a 16 NM airport area for the same ICAO address. Paid area checks require permission. Provider limits, deduplication and cooldowns still apply. The watchlist may show **Likely landed** after 10 minutes of signal loss. This estimate creates no landing event or notification. Disable adaptive tracking in Polling to use fixed timing.

Open **API key** to manage adsb.lol, Airplanes.live, ADS-B Exchange, Flightradar24 and OpenSky independently. Saved credentials override the corresponding environment variables until cleared.

**[Flightradar24](https://fr24api.flightradar24.com/docs)** uses Live Flight Positions Light. Enter the API token without `Bearer` or set `FR24_API_TOKEN`. In **Polling**, set 10–3600 seconds (default 0 disables all FR24 queries). Tracked callsigns are batched; new callsigns trigger an extra lookup. Optional area monitoring includes temporary focus areas, with up to 50 results per bounding box. Queries consume credits; check your plan and retention terms before enabling. Only recent ADSB/MLAT observations with ICAO hex are used. Estimated positions are excluded; this endpoint alone cannot confirm landings.

[adsb.fi](https://adsb.fi/) is enabled by default and polls every 20 seconds without an API key. Under **Polling**, enter 10–3600 seconds or 0 to disable it. Its [terms](https://github.com/adsbfi/opendata) restrict use to personal, non-commercial purposes and one request per second.

**ADS-B Exchange** requires a [direct v2 key](https://adsbexchange.com/api/aircraft/v2/docs) (`X-API-Key`). Default polling is 30 seconds. Each area uses one request, plus one batch for remaining callsigns. Adjust **Polling** to your plan before enabling it.

FlightTracker stores the key in plain text in PostgreSQL. The API reports only whether a key is configured. Restrict access to the dashboard, database, and backups.

Click **Polling** to set batch intervals. adsb.lol defaults to 180 seconds without a key or 12 with a key. Airplanes.live defaults to 12 seconds and OpenSky to 24. Saving the current default enables automatic switching for adsb.lol; other values remain fixed. On upgrade the old 12-second setting is treated as automatic. Check your quota: one area at 180 seconds costs 480 requests per day, before extra lookups. After 60 seconds, positions leave the live list and their icons fade. The map keeps icons for at least two minutes from the last observation, or longer if the shortest online polling interval exceeds two minutes. The browser refreshes every 12 seconds.

Each adsb.lol and Airplanes.live batch queries each area and each missing tracked callsign. These queries share coordinates and callsigns with the providers. Check your account quotas and each provider's terms of use.

### OpenSky Network

Create an OAuth API client in your [OpenSky account](https://opensky-network.org/my-opensky/account). Enter both credentials under **API key → OpenSky** or use the environment variables above. The server refreshes bearer tokens automatically. OpenSky receives bounding boxes and known ICAO24 addresses for tracked flights outside those areas. It cannot look up a new callsign directly. The original sources handle the immediate lookup.

OpenSky runs eligible areas and one grouped address query in the same cycle. The combined credit cost controls pacing. Larger boxes cost more. The dashboard shows the states balance from `X-Rate-Limit-Remaining` when available. Low balances slow polling. A 429 or zero balance pauses requests until `X-Rate-Limit-Retry-After-Seconds`, `Retry-After`, or the next UTC day if neither is provided. The cooldown is in memory. See [OpenSky credit rules](https://openskynetwork.github.io/opensky-api/rest.html#api-credits).

### Run with an existing PostgreSQL database

Install PostGIS on the database server and make sure the database user can create tables. Run `CREATE EXTENSION postgis` in the target database or grant the user permission to do so. Then run:

```sh
export DATABASE_URL='postgres://tracker:password@localhost:5432/tracker?sslmode=disable'
go run .
```

The app listens on `127.0.0.1:8080` by default. Set `ADDR` to change the listening address.

Set `HTTPS=true` to serve HTTPS on the same port. Open https://127.0.0.1:8080 with the default settings. The self-signed certificate covers `127.0.0.1` plus the bound IP, or all local unicast IPv4 addresses for a wildcard listener. Browsers will warn about the untrusted certificate. Compose sees container addresses; for host LAN access, supply a certificate covering the host IP.

FlightTracker keeps the certificate and private key together in `~/.config/flighttracker/tls/self-signed.pem` (override the directory with `TLS_DIR`; Compose uses the `flighttls` volume). Keep this file private. At startup the app replaces missing or invalid credentials, certificates with 30 days or less remaining, and certificates whose IPs have changed.

Setting both `TLS_CERT_FILE` and `TLS_KEY_FILE` enables HTTPS with your own PEM files. In Compose, mount them read-only and use paths inside the container.

**Do not expose FlightTracker directly to the public internet.** It runs as a single instance with shared settings and no user authentication. Configure HTTPS and access controls for remote access.

### Request budgets

**Polling** supports callsigns and areas, tracking only, areas only, fallback only, or disabled per provider. The base interval schedules tracking; an area interval of 0 follows it. Fallback checks only callsigns without a recent measured position, after 120 seconds by default. The timer starts again on restart or when adding a callsign. OpenSky tracking requires a known aircraft address. Smart polling shares recent fixes across providers and checks for coverage drops against each area's recent peak. Stationary aircraft on the ground are queried less often.

Click an airport pin to monitor nearby traffic. Focus shows aircraft within 30 NM. Dragging pauses automatic centering until you select the flight again. During signal loss, the orange aircraft follows the projected route at the last measured speed, stopping at the automatic or manual destination without confirming arrival. Without a plausible destination, prediction lasts up to 30 minutes.

Daily and monthly limits (0 = unlimited) count position request attempts, including new callsigns, temporary focus areas and retries. PostgreSQL keeps counters across restarts. Limits reset at UTC day/month boundaries. Estimates assume continuous polling; actual requests depend on coverage, batching, focus, retries, credits and cooldowns. A request can cost multiple provider credits. OAuth token requests and use outside this installation are excluded.

### Backup admin token

When `BACKUP_ADMIN_TOKEN` is empty or absent, FlightTracker generates a random token on startup and keeps it in PostgreSQL. Existing Compose files work unchanged. Retrieve the active token privately with `docker compose exec tracker /tracker backup-token`. An explicit override takes precedence and must contain 32–1000 printable ASCII characters without spaces.

Save the token separately from the ZIP before replacing a database volume. Credential backup is opt-in; only the credentials are encrypted. To restore them on a new database, configure the original token as `BACKUP_ADMIN_TOKEN` on the destination and enter it in the restore form. Use localhost or HTTPS.

## Usage

Adding a callsign triggers one immediate lookup for that callsign. Subsequent updates follow each provider’s configured schedule. If the initial lookup fails, the callsign stays on the watchlist.

- **Flight times** use the device time zone. The card shows observed ADS-B transitions and a rough airborne ETA based on direct distance and ground speed, excluding routing and holding. Missing times appear as `—`. ADSBDB provides no timing data. Optionally set `AEROAPI_KEY` in `.env` and recreate the container to enable manual FlightAware lookups of estimated runway times by callsign. Each confirmed lookup may incur charges. Results are displayed for five minutes. Restrict access to protect your quota.

The server downloads the OurAirports directory in the background at startup and every 24 hours. It caches the latest validated snapshot in PostgreSQL. If the update fails, the last good snapshot remains active, with the bundled CSV as a fallback.

- **Explore an airport.** Enter an IATA or ICAO airport code such as `HKG` or `VHHH`. Selecting a commercial flight sends its callsign to ADSBDB for route information. Click an airport to focus its area or add one with the first area’s radius, preserving your watchlist. Nearby aircraft include overflights. Coordinates come from a public-domain [OurAirports](https://ourairports.com/data/) snapshot.

- **Monitor an area.** By default, FlightTracker monitors a 35-nautical-mile radius around Hong Kong International Airport. Keep 1–4 areas. Click **+ Add area** or **Edit** to use your current location, enter coordinates, or select the map center. Set the radius from 1 to 250 nautical miles. Browser geolocation and system notifications require localhost or HTTPS.
- **Track a flight.** Add up to five ADS-B callsigns such as `CPA100` one at a time. Select a callsign to follow it on the map, even outside all monitored areas. FlightTracker does not currently convert IATA flight numbers printed on tickets. Area monitoring continues during tracking. FlightTracker merges reports by aircraft address, uses the latest position, and fills in missing identification details. Aircraft disappear from the live list after more than 60 seconds without an update.
- **View a flight path.** Click an aircraft to see the past 24 hours. Dotted yellow lines bridge gaps over five minutes.
- **History → Database retention** sets separate limits for positions and events (1–3650 days, default 7 days for positions and 180 days for events) and archives (days since latest import, 0 for unlimited by default). Settings apply to everyone. Hourly cleanup permanently deletes expired records.
- **Review takeoffs and landings.** The latest 50 events use ground-state changes within 90 seconds. After a longer gap (up to 30 minutes), a ground report from the same aircraft can recover a landing when the previous callsign was known, the new callsign matches or is absent, and the displacement is plausible (up to 100 NM). The timestamp is when ground status was observed. Missing or incorrect reports can still cause missed or false alerts.
- **Webhooks** sends server alerts independently of the browser. Select Telegram (bot token from @BotFather and chat ID; start the bot in your chat first), Slack (Incoming Webhook URL), or Discord (channel webhook URL). Save each separately, then use **Send test**. All enabled channels receive tracked callsigns, or events in saved areas with an empty watchlist. The server retries failed deliveries up to five total attempts; duplicates are possible. Credentials are shared and stored unencrypted in PostgreSQL. Keep the dashboard private.
- **Receive notifications.** Keep the page open after enabling notifications. Alerts cover all tracked callsigns, or all monitoring areas when the watchlist is empty. If the browser suspends the page, alerts may arrive late or be missed.

## GitHub Packages container image

The `.github/workflows/container.yml` workflow runs Go and PostGIS tests on pull requests. It publishes images to `ghcr.io/maodijim/flighttracker` with the following tags:

- Pushes to `main`: `:main` and `:sha-<short-commit-hash>`.
- Stable release tags such as `v1.2.3`: `:1.2.3` and `:latest`.
- Prerelease tags such as `v1.2.3-rc.1`: `:1.2.3-rc.1`, leaving `:latest` unchanged.

You can also run the workflow manually under **Actions → Container image**. Publishing uses the built-in `GITHUB_TOKEN` and requires no personal access token.

The application image supports Linux on amd64 and arm64. New GitHub Container Registry (GHCR) packages are usually private. Grant read access in the package settings or run `docker login ghcr.io` with a token that has the `read:packages` scope.

Compose defaults to `ghcr.io/maodijim/flighttracker:latest`. For production, set `TRACKER_IMAGE` in `.env` to a specific release image. To pull updates, run:

```sh
docker compose up -d --pull always --no-build --wait
```

For local development, run `docker build -t flighttracker:local .` followed by `TRACKER_IMAGE=flighttracker:local docker compose up -d --wait`.

## Testing

Run `go test ./...` and `go vet ./...`. Setting `TEST_DATABASE_URL` also enables SQL tests for takeoff and landing events. Use a dedicated PostGIS test database for these tests.
