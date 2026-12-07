// Pure timetable logic (no DOM), shared by app.js and test.mjs.

export const DAY = 86400;

// Seconds since midnight in India time, whatever the device timezone.
export const nowIST = (ms = Date.now()) => Math.floor((ms / 1000 + 19800) % DAY);

// stopIndex -> [[routeIdx, tripIdx, pos], ...] for every stop visit.
export function buildIndex(bundle) {
  const visits = bundle.stops.map(() => []);
  bundle.routes.forEach((r, ri) => r.trips.forEach((t, ti) => t.s.forEach((s, pos) => visits[s].push([ri, ti, pos]))));
  return visits;
}

// Scheduled departures from a stop within `windowSec` from `now` (seconds after midnight).
// The feed's calendar has expired, so every trip is treated as running daily; trip times may exceed 86400,
// so yesterday's late trips and tomorrow's early ones are checked too.
export function departures(bundle, visits, stop, now, windowSec = 3 * 3600) {
  const out = [];
  for (const [ri, ti, pos] of visits[stop]) {
    const trip = bundle.routes[ri].trips[ti];
    const t = trip.t[pos];
    if (t == null || pos === trip.s.length - 1) continue; // unknown time, or the last stop (arrival only)
    for (const k of [-1, 0, 1]) {
      const wait = t + k * DAY - now;
      if (wait >= 0 && wait <= windowSec) out.push({ route: ri, trip: ti, pos, time: t % DAY, wait });
    }
  }
  return out.sort((a, b) => a.wait - b.wait);
}

export function distanceM(lat1, lon1, lat2, lon2) {
  const r = Math.PI / 180, a = Math.sin((lat2 - lat1) * r / 2) ** 2 +
    Math.cos(lat1 * r) * Math.cos(lat2 * r) * Math.sin((lon2 - lon1) * r / 2) ** 2;
  return 12742000 * Math.asin(Math.sqrt(a));
}

export function nearest(bundle, lat, lon, n = 5) {
  return bundle.stops.map((s, i) => ({ stop: i, dist: distanceM(lat, lon, s[2], s[3]) }))
    .sort((a, b) => a.dist - b.dist).slice(0, n);
}

export function search(bundle, q, n = 20) {
  q = q.trim().toLowerCase();
  if (!q) return [];
  const hits = [];
  bundle.stops.forEach((s, i) => {
    const at = s[1].toLowerCase().indexOf(q);
    if (at >= 0) hits.push([at > 0, s[1].length, i]); // names starting with the query first, then shorter
  });
  return hits.sort((a, b) => a[0] - b[0] || a[1] - b[1]).slice(0, n).map(h => h[2]);
}

export const hhmm = sec => {
  const h = Math.floor(sec / 3600) % 24, m = Math.floor(sec / 60) % 60;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`;
};

// Live ETA for a bus that last passed stop `v.last_pos` at unix `v.last_at`, to stop `pos` of the same trip:
// observed time plus the scheduled time between the two stops. null if it can't say (already passed, unknown times).
export function liveEta(trip, v, pos, nowUnix, keepLate = false) {
  if (v.last_pos == null || v.last_pos >= pos) return null;
  const a = trip.t[v.last_pos], b = trip.t[pos];
  if (a == null || b == null) return null;
  const wait = v.last_at + (b - a) - nowUnix;
  return wait < -120 && !keepLate ? null : Math.max(0, wait); // > 2 min "late": stale estimate (unless that's all we have)
}

// Vehicles of a route that have not yet passed `pos`, nearest first (highest last_pos).
export function approaching(live, routeId, pos) {
  return live.filter(v => v.route === routeId && (v.last_pos == null || v.last_pos < pos))
    .sort((x, y) => (y.last_pos ?? -1) - (x.last_pos ?? -1));
}
