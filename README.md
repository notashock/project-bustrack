# AP Bus Times (unofficial, crowdsourced)

Open-source, crowdsourced live tracking for APSRTC buses. Riders tap "I'm on this bus" and their phone shares the bus's position; everyone else sees live buses, ETAs and a chat per bus service. Not affiliated with APSRTC.

Design and reasoning: [PLAN.md](PLAN.md). Research: [research/](research/). Deploy: [deploy/README.md](deploy/README.md) (Oracle Cloud free VM).

## Architecture

```
Android app (41 KB, no Play Services)   Web app (static, offline)
  tap-to-help ride service ──POST pings──┐      │ reads cached files only
                                         ▼      ▼
                         Cloudflare cache (free) in front of
                         Go API  ── Postgres + PostGIS   (one free VM, Docker Compose)
   every 15 s: stop arrivals → ETA error → merge riders into buses → live.json
   daily:      learned delays per route stop → learned.json
   static:     timetable bundle (content-hashed), config.json (remote config), chat/<route>.json
```

Readers never hit the database: timetable, live positions, chat and config are files with cache headers. 1,000 people watching cost the server about one request per file per 10 s.

| Folder | What |
|---|---|
| [backend/](backend/) | Go API, schema, GTFS import/export, live engine, learning job |
| [web/](web/) | Plain HTML/JS app: stops, departures, live ETAs, route chat |
| [android/](android/) | Kotlin app: same features plus tap-to-help location sharing |
| [tools/simulate_riders.py](tools/simulate_riders.py) | Trial-run simulator: fake riders on real routes through the real API |

## Trial run locally

```sh
cd backend
docker compose up -d --build                       # set DB_PORT=55432 if 5432 is taken
docker compose run --rm api import /data/gtfs/gtfs.zip
docker compose run --rm api export
cd .. && python tools/simulate_riders.py --buses 4 --minutes 8
# open http://localhost:8080 → pick a stop or route the simulator printed → live buses, ETAs, chat
curl localhost:8080/v1/stats                       # rides, pings, arrivals, ETA error, battery use
```

## Status

| Step | State |
|---|---|
| 1 Timetable import + bundle | done |
| 2 App v0.1 + route chat | done |
| 3 Tap-to-help rides, phone-maker battery guide, battery measurement | done (not yet tested on a real phone) |
| 4 Live engine: arrivals, merging, accuracy gate, live.json | done, trial-run with the simulator |
| 5 Learned delays, remote config | done; shadow mode for new models not built |
| 6 Push alerts (FCM), Play Integrity | not started: needs your Firebase / Google Cloud project |

Unofficial — not affiliated with APSRTC. Timetable from the community feed [Neo2308/apsrtc-gtfs](https://github.com/Neo2308/apsrtc-gtfs).
