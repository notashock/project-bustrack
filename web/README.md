# Web app

Plain HTML/CSS/JS, no build step, no dependencies. Scheduled times only (no live tracking yet).
Unofficial — not affiliated with APSRTC.

## Run locally (no backend needed)

```sh
cd web
python make_bundle.py          # reads ../backend/data/gtfs.zip, writes v1/bundles/
python -m http.server 8080     # then open http://localhost:8080
node test.mjs                  # self-check of departure/midnight logic
```

`make_bundle.py` produces the same `latest.json` + `bundle-<version>.json.gz` shape as `backend/export.go`.

## Against the backend

The app reads `v1/bundles/` relative to the page. Serve the app from the same origin as the API
(e.g. a CDN routing `/v1/*` to the backend), or set `window.BUNDLE_BASE = "https://<api>/v1/bundles/"`
in a script before `app.js` (the backend then needs CORS headers for that origin).

## How it works

- `latest.json` is fetched on each start; the bundle is downloaded only when its file name (version) changes,
  and kept in the Cache API. Offline, the last manifest (localStorage) and cached bundle are used.
- `sw.js` caches the app shell, so it opens offline after the first visit (needs https or localhost).
- Times are India time. The feed's calendar has expired, so every service is treated as running daily;
  times past 24:00 and trips crossing midnight are handled in `timetable.js`.
- UI strings are in the `T` table at the top of `app.js`, ready for a Telugu version.

Files: `index.html`, `style.css`, `app.js` (UI), `timetable.js` (pure logic), `sw.js`, `make_bundle.py`, `test.mjs`.
