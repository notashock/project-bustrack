// node test.mjs — self-check of the departure window, midnight wrap and search.
import assert from "node:assert/strict";
import { buildIndex, departures, nearest, search, hhmm, nowIST } from "./timetable.js";

const b = {
  stops: [["a", "Vijayawada Bus Stand", 16.5, 80.6], ["b", "Guntur", 16.3, 80.4], ["c", "Old Vijayawada", 16.6, 80.7]],
  routes: [
    { id: "1", name: "01", from: "A", to: "B", trips: [{ id: "x", s: [0, 1], t: [23 * 3600 + 1800, 25 * 3600] }] },
    { id: "2", name: "02", from: "A", to: "B", trips: [{ id: "y", s: [0, 1], t: [600, null] }] },
    { id: "3", name: "03", from: "B", to: "A", trips: [{ id: "z", s: [1, 0], t: [25 * 3600 + 600, 26 * 3600] }] },
  ],
};
const v = buildIndex(b);

// 23:00 → 23:30 today and 00:10 tomorrow (wrap); last stops are not departures.
assert.deepEqual(departures(b, v, 0, 23 * 3600).map(d => [d.route, d.wait]), [[0, 1800], [1, 4200]]);
// 00:30 at stop b → route 3 leaves at 25:10 of yesterday's service day = 01:10 today.
assert.deepEqual(departures(b, v, 1, 1800).map(d => [d.route, d.time, d.wait]), [[2, 4200, 2400]]);
// Outside the 3 h window: nothing.
assert.equal(departures(b, v, 0, 12 * 3600).length, 0);

assert.deepEqual(search(b, "vijay"), [0, 2]); // prefix match first
assert.equal(nearest(b, 16.31, 80.41, 1)[0].stop, 1);
assert.equal(hhmm(25 * 3600 + 600), "01:10");
assert.equal(nowIST(Date.UTC(2026, 0, 1, 18, 30)), 0); // 18:30 UTC = midnight IST
console.log("ok");

// Live ETA: bus passed stop 0 of trip x at unix 1000; stop 1 is scheduled 5400 s later.
import { liveEta, approaching } from "./timetable.js";
const trip = b.routes[0].trips[0];
assert.equal(liveEta(trip, { last_pos: 0, last_at: 1000 }, 1, 2000), 4400);
assert.equal(liveEta(trip, { last_pos: 1, last_at: 1000 }, 1, 2000), null);          // already at/after the stop
assert.equal(liveEta(trip, { last_pos: null }, 1, 2000), null);                      // no stop passed yet
assert.equal(liveEta(trip, { last_pos: 0, last_at: 1000 }, 1, 1000 + 5400 + 60), 0); // a minute late: "now"
assert.equal(liveEta(trip, { last_pos: 0, last_at: 1000 }, 1, 1000 + 5400 + 300), null); // stale
assert.deepEqual(approaching([{ route: "1", last_pos: 1 }, { route: "1", last_pos: 0 }, { route: "1" }, { route: "2", last_pos: 0 }], "1", 1)
  .map(v => v.last_pos ?? null), [0, null]);
console.log("live ok");
