"""Build the same bundle the backend exports (backend/export.go), straight from the GTFS zip.

For local dev without Postgres:  python make_bundle.py [path/to/gtfs.zip]
Writes v1/bundles/latest.json and v1/bundles/bundle-<version>.json.gz next to this script.
"""
import csv, gzip, hashlib, io, json, sys, zipfile
from datetime import datetime, timezone
from pathlib import Path

HERE = Path(__file__).resolve().parent
src = Path(sys.argv[1]) if len(sys.argv) > 1 else HERE.parent / "backend" / "data" / "gtfs.zip"
out = HERE / "v1" / "bundles"


def rows(z, name):
    with z.open(name) as f:
        yield from csv.DictReader(io.TextIOWrapper(f, "utf-8-sig"))


def secs(hms):
    if not hms or not hms.strip():
        return None
    h, m, s = (int(x) for x in hms.strip().split(":"))
    return h * 3600 + m * 60 + s  # may exceed 86400 for trips past midnight


with zipfile.ZipFile(src) as z:
    feed = next(rows(z, "feed_info.txt"), {}) if "feed_info.txt" in z.namelist() else {}
    stops = sorted(rows(z, "stops.txt"), key=lambda r: r["stop_id"])
    idx = {r["stop_id"]: i for i, r in enumerate(stops)}
    name = {r["stop_id"]: r["stop_name"] for r in stops}
    short = {r["route_id"]: r.get("route_short_name") or r["route_id"] for r in rows(z, "routes.txt")}
    trip_route = {r["trip_id"]: r["route_id"] for r in rows(z, "trips.txt")}
    times = {}
    for r in rows(z, "stop_times.txt"):
        t = secs(r["arrival_time"])
        times.setdefault(r["trip_id"], []).append(
            (int(r["stop_sequence"]), r["stop_id"], t if t is not None else secs(r["departure_time"])))

by_route = {}
for trip_id in sorted(times):
    by_route.setdefault(trip_route[trip_id], []).append(trip_id)

routes = []
for rid in sorted(by_route):
    r = {"id": rid, "name": short.get(rid, rid), "from": "", "to": "", "trips": []}
    for tid in by_route[rid]:
        st = sorted(times[tid])
        r["trips"].append({"id": tid, "s": [idx[s] for _, s, _ in st], "t": [t for _, _, t in st]})
        r["from"] = r["from"] or name[st[0][1]]
        r["to"] = name[st[-1][1]]  # same rule as export.go: last stop of the last trip
    routes.append(r)

bundle = {
    "format": 1,
    "feed_version": feed.get("feed_version", ""),
    "stops": [[s["stop_id"], s["stop_name"], round(float(s["stop_lat"]), 5), round(float(s["stop_lon"]), 5)] for s in stops],
    "routes": routes,
}
raw = json.dumps(bundle, separators=(",", ":"), ensure_ascii=False).encode()
version = hashlib.sha256(raw).hexdigest()[:12]
gz = gzip.compress(raw, 9, mtime=0)
out.mkdir(parents=True, exist_ok=True)
for old in out.glob("bundle-*.json.gz"):
    old.unlink()
fname = f"bundle-{version}.json.gz"
(out / fname).write_bytes(gz)
(out / "latest.json").write_text(json.dumps({
    "version": version, "url": fname, "bytes": len(gz), "sha256": hashlib.sha256(gz).hexdigest(),
    "feed_version": bundle["feed_version"], "feed_end": feed.get("feed_end_date", ""),
    "stops": len(stops), "routes": len(routes),
    "generated_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
}, indent=1))
print(f"{fname}: {len(stops)} stops, {len(routes)} routes, {len(gz) // 1024} KB gzipped ({len(raw) // 1024} KB raw)")
