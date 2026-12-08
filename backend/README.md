# backend

This is the Go API with Postgres/PostGIS. Step 1 imports the community GTFS feed and serves it to the app as a single cached timetable bundle.

## Run

```sh
docker compose up -d --build                                   # db + api on :8080
docker compose run --rm api import /data/gtfs/gtfs.zip         # load timetable (replaces old one)
docker compose run --rm api export                             # write bundle + latest.json
curl localhost:8080/v1/bundles/latest.json
```

Set `POSTGRES_PASSWORD` in a `.env` file before deploying anywhere other than your own machine.

## Endpoints

| Path | Cache | Purpose |
|---|---|---|
| `GET /healthz` | none | DB ping |
| `GET /v1/bundles/latest.json` | 60 s browser, 300 s CDN | Manifest: version, file name, size, sha256 |
| `GET /v1/bundles/bundle-<hash>.json.gz` | 1 year, immutable | Timetable. The file name is a content hash, so it never changes. |
| `POST /v1/device` `{"adult":true}` | none | Anonymous device token (HMAC-signed, no account). 5 per IP per hour. |
| `GET /v1/chat/<route_id>.json` | 5 s | Last 50 messages from the past 48 h: `{route, messages:[{id,handle,kind,body,at}]}` |
| `POST /v1/chat/<route_id>` `{"chip":"left"}` or `{"text":"..."}` | none | Bearer token. Max 1 per 10 s. Text: 200 characters max, no links, phone numbers, @names or blocklisted words. New tokens (under 1 h old) can send chips only. |
| `POST /v1/chat/<route_id>/report` `{"id":1}` | none | 3 reports from different devices hide a message. |

| `POST /v1/rides` `{"route_id","battery"}` | none | Bearer token. Start a crowd ride (max 10 per device per hour). |
| `POST /v1/rides/<id>/points` `{"points":[[unix,lat,lon,acc,speed]],"end","battery"}` | none | Up to 120 fixes. The server drops fixes before the ride, in the future, outside India, with accuracy worse than 50 m, or implying more than 144 km/h. `end` closes the ride and trims 300 m from both ends. |
| `GET /v1/live.json` | 10 s | Live buses: `{route, lat, lon, seen, riders, last_pos, last_at, eta_ok}`. `last_pos` indexes the bundle trip's stops. |
| `GET /v1/bundles/config.json` | 5 min | Remote config (poll intervals, feature switches). Edit the file on the server. |
| `GET /v1/bundles/learned.json` | 5 min | Typical delay (seconds) per route stop, from 14 days of observed arrivals (3+ sightings). |
| `GET /v1/stats` | 60 s | Rides, pings, arrivals, median ETA error, median battery %/h. This is the production health check. |

The live engine runs every 15 s. It records stop arrivals along the line between consecutive fixes, logs ETA error per arrival (what "previous arrival + scheduled segment time" predicted), merges rides within 300 m on the same route into one bus, and sets `eta_ok` per route when the median error over 7 days is at most 3 min with 5+ samples. Abandoned rides close after 1 h of silence. Raw rides and pings are deleted after 30 days; learned delays are kept.
Migrations for existing databases, in order: `db/migrations/002_chat.sql`, `003_rides.sql`, `004_live.sql`, `005_rides_no_fk.sql`.

Chips: `left`, `crowded`, `not_came`, `where`, `seats`. Clients translate them.
Set `TOKEN_SECRET` (long random string) in production; changing it invalidates all device tokens.
Behind Cloudflare, set `CLIENT_IP_HEADER=CF-Connecting-IP`. Leave it unset otherwise, because clients could spoof it.
Existing databases: `docker compose exec -T db psql -U bus -d bus < db/migrations/002_chat.sql`.
`blocklist.txt` needs Telugu terms added by native speakers.

Bundle JSON: `{format, feed_version, stops:[[id,name,lat,lon]], routes:[{id,name,from,to,trips:[{id,s:[stopIdx],t:[sec|null]}]}]}`.
Times are seconds after service-day midnight and can be over 86400 for overnight buses.

## Data notes (community feed `data/gtfs.zip`, from github.com/Neo2308/apsrtc-gtfs)

- It has 1,871 stops and 2,929 routes. Each "route" is one scheduled service with exactly one trip. Route names are service numbers only, so the app shows From → To instead.
- `shapes.txt` contains only straight stop-to-stop lines, so it is not imported. Road geometry will come from OpenStreetMap later.
- The calendar ended on 2026-09-30. The importer warns about this and treats every service as running daily.
- 9 stops are in Tamil Nadu (interstate services). That is expected.

## Dev

Go is not required on the host:

```sh
docker run --rm -v "$PWD:/src" -w /src golang:1-alpine go test ./...
```
