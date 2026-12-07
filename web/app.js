import { buildIndex, departures, nearest, search, hhmm, nowIST } from "./timetable.js";

// UI strings in one place so a Telugu table can be added later.
const T = {
  nearMe: "Find stops near me", locating: "Finding your location…", noLocation: "Could not get your location",
  search: "Search stop by name", noMatch: "No stop matches", nearby: "Nearest stops", results: "Stops",
  departures: "Next buses (3 hours)", none: "No scheduled buses in the next 3 hours.", scheduled: "scheduled",
  now: "now", min: "min", h: "h", in: "in", back: "← Back", stops: "stops",
  loadFail: "Could not load the timetable. Check your connection and reload.",
  status: (m) => `Timetable ${m.feed_version || m.version} · ${m.stops} stops · works offline`,
};

const BASE = new URL(window.BUNDLE_BASE || "v1/bundles/", location.href); // backend: https://<api>/v1/bundles/
const app = document.getElementById("app");
const esc = s => String(s).replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`);
let B, V; // bundle, stop visits index

// latest.json is tiny; the bundle is downloaded only when its version (and so its file name) changes.
async function loadBundle() {
  let m;
  try {
    const r = await fetch(new URL("latest.json", BASE), { cache: "no-cache" });
    if (!r.ok) throw new Error(r.status);
    m = await r.json();
    localStorage.manifest = JSON.stringify(m);
  } catch (e) {
    m = JSON.parse(localStorage.manifest || "null"); // offline: use the last known version
    if (!m) throw e;
  }
  const url = new URL(m.url, BASE).href, cache = await caches.open("bundles");
  let res = await cache.match(url);
  if (!res) {
    res = await fetch(url);
    if (!res.ok) throw new Error(res.status);
    await cache.put(url, res.clone());
    for (const k of await cache.keys()) if (k.url !== url) cache.delete(k);
  }
  try {
    const buf = await res.arrayBuffer(), head = new Uint8Array(buf, 0, 2);
    let body = new Blob([buf]).stream();
    // The file is gzip; skip decompressing if a server already decoded it via Content-Encoding.
    if (head[0] === 0x1f && head[1] === 0x8b) body = body.pipeThrough(new DecompressionStream("gzip"));
    const b = await new Response(body).json();
    if (b.format !== 1) throw new Error("unknown bundle format " + b.format);
    document.getElementById("status").textContent = T.status(m);
    return b;
  } catch (e) {
    await cache.delete(url); // never keep a broken copy around
    throw e;
  }
}

const wait = s => s < 60 ? T.now : s < 3600 ? `${T.in} ${Math.floor(s / 60)} ${T.min}` :
  `${T.in} ${Math.floor(s / 3600)} ${T.h} ${Math.floor(s / 60) % 60} ${T.min}`;
const stopItem = (i, extra = "") => `<li><a href="#s/${i}"><span>${esc(B.stops[i][1])}</span><span class="muted small">${extra}</span></a></li>`;
const list = (title, items) => `<h2>${title}</h2><ul>${items.join("")}</ul>`;

function home() {
  app.innerHTML = `<button id="near">${T.nearMe}</button>
    <input id="q" type="search" placeholder="${T.search}" aria-label="${T.search}" autocomplete="off">
    <div id="results"></div>`;
  const q = app.querySelector("#q"), out = app.querySelector("#results");
  q.value = sessionStorage.q || "";
  const run = () => {
    sessionStorage.q = q.value;
    const hits = search(B, q.value);
    out.innerHTML = !q.value.trim() ? "" : hits.length ? list(T.results, hits.map(i => stopItem(i))) : `<p class="muted">${T.noMatch}</p>`;
  };
  q.oninput = run;
  run();
  app.querySelector("#near").onclick = () => {
    out.innerHTML = `<p class="muted">${T.locating}</p>`;
    navigator.geolocation.getCurrentPosition(
      p => out.innerHTML = list(T.nearby, nearest(B, p.coords.latitude, p.coords.longitude)
        .map(n => stopItem(n.stop, n.dist < 1000 ? `${Math.round(n.dist)} m` : `${(n.dist / 1000).toFixed(1)} km`))),
      e => out.innerHTML = `<p class="muted">${T.noLocation} (${esc(e.message)})</p>`,
      { enableHighAccuracy: true, timeout: 15000, maximumAge: 60000 });
  };
}

function stop(i) {
  const deps = departures(B, V, i, nowIST());
  app.innerHTML = `<a href="#">${T.back}</a><h1>${esc(B.stops[i][1])}</h1>` + (deps.length ? list(T.departures, deps.map(d => {
    const r = B.routes[d.route];
    return `<li class="dep"><a href="#r/${d.route}/${d.trip}/${d.pos}">
      <span><span class="svc">${esc(r.name)}</span><br>${esc(r.from)} → ${esc(r.to)}</span>
      <span class="when"><span class="time">${hhmm(d.time)}</span><br>${wait(d.wait)}<br><span class="tag">${T.scheduled}</span></span></a></li>`;
  })) : `<p class="muted">${T.none}</p>`);
}

function route(ri, ti, here) {
  const r = B.routes[ri], t = r.trips[ti];
  app.innerHTML = `<a href="javascript:history.back()">${T.back}</a>
    <h1>${esc(r.name)}</h1><p>${esc(r.from)} → ${esc(r.to)}</p>
    <p class="muted small">${t.s.length} ${T.stops} · ${T.scheduled}</p>
    <ul class="route">${t.s.map((s, p) => `<li${p === here ? ' class="here"' : ""}><a href="#s/${s}">
      <span>${esc(B.stops[s][1])}</span><span class="time">${t.t[p] == null ? "—" : hhmm(t.t[p])}</span></a></li>`).join("")}</ul>`;
  app.querySelector(".here")?.scrollIntoView({ block: "center" });
}

function render() {
  const [view, a, b, c] = location.hash.slice(1).split("/");
  if (view === "s" && B.stops[a]) stop(+a);
  else if (view === "r" && B.routes[a]?.trips[b]) route(+a, +b, +c);
  else home();
}

try {
  B = await loadBundle();
  V = buildIndex(B);
  addEventListener("hashchange", () => { scrollTo(0, 0); render(); });
  setInterval(() => location.hash.startsWith("#s/") && render(), 30000); // keep "minutes away" fresh
  render();
} catch (e) {
  console.error(e);
  app.innerHTML = `<p>${T.loadFail}</p>`;
}
if ("serviceWorker" in navigator) navigator.serviceWorker.register("sw.js");
