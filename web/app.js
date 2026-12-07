import { buildIndex, departures, nearest, search, hhmm, nowIST, liveEta, approaching } from "./timetable.js";

// UI strings in one place so a Telugu table can be added later.
const T = {
  nearMe: "Find stops near me", locating: "Finding your location…", noLocation: "Could not get your location",
  search: "Search stop by name", noMatch: "No stop matches", nearby: "Nearest stops", results: "Stops",
  departures: "Next buses (3 hours)", none: "No scheduled buses in the next 3 hours.", scheduled: "scheduled",
  now: "now", min: "min", h: "h", in: "in", back: "← Back", stops: "stops",
  loadFail: "Could not load the timetable. Check your connection and reload.",
  live: "live", liveSeen: "live position", estimated: "estimated", usually: "usually",
  busNear: "Bus seen near", lastSeen: "seen", ago: "ago", riders: "riders sharing",
  chat: "Chat about this bus", chatTitle: "Chat", chatEmpty: "No messages in the last 48 hours.",
  send: "Send", chatHint: "Message (no phone numbers or links)", readOnly: "Under 18: you can read but not post.",
  ageQ: "Posting in chat is for people aged 18 or older. Are you 18 or older?", report: "Report",
  reported: "Reported. Thank you.", reportQ: "Report this message as abusive or spam?",
  chips: { left: "Bus just left", crowded: "Bus is crowded", not_came: "Bus didn't come", where: "Where is the bus?", seats: "Seats available" },
  errors: { slow_down: "Too fast. Wait a few seconds.", chips_only_for_new_devices: "New devices can send quick replies only, for the first hour.",
    no_links: "Links are not allowed.", no_phone_numbers: "Phone numbers are not allowed, for your safety.",
    no_handles: "@names are not allowed.", language: "Please keep it respectful.", too_long: "Too long (200 characters max).",
    adult_only: "Posting is for 18+ only.", network: "Network problem. Try again." },
  status: (m) => `Timetable ${m.feed_version || m.version} · ${m.stops} stops · works offline`,
};

const BASE = new URL(window.BUNDLE_BASE || "v1/bundles/", location.href); // backend: https://<api>/v1/bundles/
const app = document.getElementById("app");
const esc = s => String(s).replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`);
let B, V; // bundle, stop visits index
const API = new URL("../", BASE); // .../v1/
let CFG = { live_enabled: true, chat_enabled: true, live_poll_sec: 15, chat_poll_sec: 10 };
let LIVE = [], LEARNED = {};
const unixNow = () => Math.floor(Date.now() / 1000);
const getJSON = async (url) => { const r = await fetch(url); if (!r.ok) throw new Error(r.status); return r.json(); };

// Small side files; any of them failing just means fewer features, never a broken app.
async function loadExtras() {
  try { CFG = { ...CFG, ...await getJSON(new URL("config.json", BASE)) }; } catch {}
  try { LEARNED = (await getJSON(new URL("learned.json", BASE))).delays || {}; } catch {}
}
async function refreshLive() {
  if (!CFG.live_enabled) return;
  try { LIVE = (await getJSON(new URL("live.json", API))).vehicles || []; } catch {}
}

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
  // Live buses heading here are shown even when far off their schedule (the crowd knows better).
  for (const [ri, ti, pos] of V[i]) {
    const t = B.routes[ri].trips[ti];
    if (pos === t.s.length - 1 || deps.some(d => d.route === ri && d.trip === ti) || !approaching(LIVE, B.routes[ri].id, pos).length) continue;
    deps.unshift({ route: ri, trip: ti, pos, time: (t.t[pos] ?? 0) % 86400, wait: 0, offSchedule: true });
  }
  app.innerHTML = `<a href="#">${T.back}</a><h1>${esc(B.stops[i][1])}</h1>` + (deps.length ? list(T.departures, deps.map(d => {
    const r = B.routes[d.route], trip = r.trips[d.trip];
    let tag = T.scheduled, cls = "tag", line = wait(d.wait);
    const v = approaching(LIVE, r.id, d.pos)[0];
    const eta = v && liveEta(trip, v, d.pos, unixNow(), d.offSchedule);
    const learned = LEARNED[r.id]?.[d.pos];
    if (eta != null) { tag = v.eta_ok ? T.live : `${T.live} · ${T.estimated}`; cls = "tag live"; line = wait(eta); }
    else if (v) { tag = T.liveSeen; cls = "tag live"; }
    else if (learned != null && Math.abs(learned) >= 60) { tag = `${T.usually} ${learned > 0 ? "+" : "−"}${Math.round(Math.abs(learned) / 60)} ${T.min}`; cls = "tag est"; line = wait(Math.max(0, d.wait + learned)); }
    return `<li class="dep"><a href="#r/${d.route}/${d.trip}/${d.pos}">
      <span><span class="svc">${esc(r.name)}</span><br>${esc(r.from)} → ${esc(r.to)}</span>
      <span class="when"><span class="time">${hhmm(d.time)}</span><br>${line}<br><span class="${cls}">${tag}</span></span></a></li>`;
  })) : `<p class="muted">${T.none}</p>`);
}

function route(ri, ti, here) {
  const r = B.routes[ri], t = r.trips[ti];
  app.innerHTML = `<a href="javascript:history.back()">${T.back}</a>
    <h1>${esc(r.name)}</h1><p>${esc(r.from)} → ${esc(r.to)}</p>
    <p class="muted small">${t.s.length} ${T.stops} · ${T.scheduled}</p>
    ${CFG.chat_enabled ? `<a class="button" href="#c/${ri}">${T.chat}</a>` : ""}
    ${LIVE.filter(v => v.route === r.id).map(v => `<p class="tag live">🚌 ${v.last_pos != null ? `${T.busNear} ${esc(B.stops[t.s[v.last_pos]][1])} · ${hhmm(((v.last_at + 19800) % 86400))}` : T.liveSeen}
      · ${T.lastSeen} ${Math.max(0, Math.round((unixNow() - v.seen) / 60))} ${T.min} ${T.ago} · ${v.riders} ${T.riders}</p>`).join("")}
    <ul class="route">${t.s.map((s, p) => `<li${p === here ? ' class="here"' : ""}><a href="#s/${s}">
      <span>${esc(B.stops[s][1])}</span><span class="time">${t.t[p] == null ? "—" : hhmm(t.t[p])}</span></a></li>`).join("")}</ul>`;
  app.querySelector(".here")?.scrollIntoView({ block: "center" });
}

// ---- route chat: one cached file per route, polled only while this view is open ----
let chatTimer;
const chipText = m => m.kind === "chip" ? (T.chips[m.body] || m.body) : m.body;

async function token() {
  if (localStorage.token) return localStorage.token;
  const r = await fetch(new URL("device", API), { method: "POST", body: JSON.stringify({ adult: true }) });
  const j = await r.json();
  if (!r.ok) throw new Error(j.error || "network");
  return (localStorage.token = j.token);
}

async function post(path, body) {
  for (let i = 0; i < 2; i++) {
    const r = await fetch(new URL(path, API), { method: "POST", headers: { Authorization: "Bearer " + await token() }, body: JSON.stringify(body) });
    if (r.status === 401) { delete localStorage.token; continue; } // server secret rotated: get a new token
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || "network");
    return;
  }
  throw new Error("network");
}

function chat(ri) {
  const r = B.routes[ri];
  if (localStorage.adult == null) localStorage.adult = confirm(T.ageQ) ? "1" : "0";
  const adult = localStorage.adult === "1";
  app.innerHTML = `<a href="javascript:history.back()">${T.back}</a>
    <h1>${T.chatTitle} · ${esc(r.name)}</h1><p class="muted small">${esc(r.from)} → ${esc(r.to)}</p>
    <ul id="msgs" class="chat"></ul>
    ${adult ? `<div class="chips">${Object.keys(T.chips).map(k => `<button data-chip="${k}">${T.chips[k]}</button>`).join("")}</div>
      <form id="f"><input id="t" maxlength="200" placeholder="${T.chatHint}" autocomplete="off"><button>${T.send}</button></form>`
      : `<p class="muted">${T.readOnly}</p>`}<p id="err" class="muted small" role="alert"></p>`;
  const msgs = app.querySelector("#msgs"), err = app.querySelector("#err");
  const show = e => err.textContent = T.errors[e.message] || T.errors.network;
  const load = async () => {
    try {
      const j = await getJSON(new URL(`chat/${encodeURIComponent(r.id)}.json`, API));
      const cutoff = unixNow() - 48 * 3600; // a quiet route's file can outlive its messages
      const ms = j.messages.filter(m => m.at > cutoff);
      msgs.innerHTML = ms.length ? ms.map(m => `<li><span class="muted small">${esc(m.handle)} · ${hhmm((m.at + 19800) % 86400)}</span>
        ${adult ? `<button class="link" data-report="${m.id}">${T.report}</button>` : ""}<br>${esc(chipText(m))}</li>`).join("")
        : `<li class="muted">${T.chatEmpty}</li>`;
    } catch {}
  };
  const send = async body => { err.textContent = ""; try { await post(`chat/${encodeURIComponent(r.id)}`, body); setTimeout(load, 1500); return true; } catch (e) { show(e); } };
  app.querySelectorAll("[data-chip]").forEach(b => b.onclick = () => send({ chip: b.dataset.chip }));
  const f = app.querySelector("#f");
  if (f) f.onsubmit = async e => { e.preventDefault(); const t = f.querySelector("#t"); if (t.value.trim() && await send({ text: t.value })) t.value = ""; };
  msgs.onclick = async e => {
    const id = e.target.dataset?.report;
    if (!id || !confirm(T.reportQ)) return;
    try { await post(`chat/${encodeURIComponent(r.id)}/report`, { id: +id }); err.textContent = T.reported; } catch (e) { show(e); }
  };
  load();
  chatTimer = setInterval(load, CFG.chat_poll_sec * 1000);
}

function render() {
  clearInterval(chatTimer);
  const [view, a, b, c] = location.hash.slice(1).split("/");
  if (view === "s" && B.stops[a]) stop(+a);
  else if (view === "r" && B.routes[a]?.trips[b]) route(+a, +b, +c);
  else if (view === "c" && B.routes[a] && CFG.chat_enabled) chat(+a);
  else home();
}

try {
  B = await loadBundle();
  V = buildIndex(B);
  await loadExtras();
  await refreshLive();
  addEventListener("hashchange", () => { scrollTo(0, 0); render(); });
  setInterval(() => location.hash.startsWith("#s/") && render(), 30000); // keep "minutes away" fresh
  // Live positions: one shared CDN-cached file, fetched only while a stop or route is on screen.
  setInterval(async () => {
    if (document.hidden || !/^#[sr]\//.test(location.hash)) return;
    await refreshLive();
    render();
  }, CFG.live_poll_sec * 1000);
  render();
} catch (e) {
  console.error(e);
  app.innerHTML = `<p>${T.loadFail}</p>`;
}
if ("serviceWorker" in navigator) navigator.serviceWorker.register("sw.js");
