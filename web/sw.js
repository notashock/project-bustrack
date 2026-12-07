// Offline app shell: network first, fall back to the last copy. The bundle itself is cached by app.js.
self.addEventListener("fetch", e => {
  const url = new URL(e.request.url);
  if (e.request.method !== "GET" || url.origin !== location.origin || url.pathname.includes("/bundle-")
      || /\/v1\/(live|chat|stats)/.test(url.pathname)) return; // never serve stale live data offline
  e.respondWith(fetch(e.request).then(res => {
    if (res.ok) { const copy = res.clone(); caches.open("shell").then(c => c.put(e.request, copy)); }
    return res;
  }).catch(() => caches.match(e.request, { ignoreSearch: true })));
});
// Precache so the very first visit already works offline next time.
self.addEventListener("install", e => e.waitUntil(caches.open("shell")
  .then(c => c.addAll(["./", "index.html", "style.css", "app.js", "timetable.js"])).then(() => self.skipWaiting())));
self.addEventListener("activate", e => e.waitUntil(self.clients.claim()));
