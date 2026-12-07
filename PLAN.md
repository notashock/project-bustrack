# Crowdsourced APSRTC Bus Tracker — Build Plan (v2)

Constraints this plan is built around:
1. **No hired-tester phase.** Production users are the test set. The app must be useful on day 1, before any crowd exists, and must measure its own accuracy.
2. **Free servers first.** The request count stays flat as users grow; reads are served from a CDN cache, not the origin.
3. **Chat per bus route.** It must be lightweight, safe and cheap.

---

## 1. Production-first strategy (replaces the "silent phase")

### Day-1 value without a crowd
- Ship with the **community GTFS** (Neo2308/apsrtc-gtfs) bundled as the starting timetable. Every route shows **"scheduled"** times from the first install.
- Crowd data then upgrades routes one by one: scheduled → estimated (learned) → live → confirmed.
- Chat works from day 1 and gives people a reason to open the app before tracking is good.

### Production is the test lab
| Mechanism | What it does |
|---|---|
| **Self-measured accuracy** | Every boarding event ("phone at stop starts moving with a bus") is ground truth. The server logs predicted ETA vs. actual arrival, then computes error per route and hour automatically. |
| **Accuracy gate** | A route shows the "live" badge only when its measured median error is under 3 min over the last 7 days. Otherwise it stays on "estimated" or "scheduled". There is no manual approval. |
| **Shadow mode** | New algorithms (detector thresholds, merge rules, ETA models) run alongside the current one and are logged without being shown. One is promoted only if its measured error beats the current one. |
| **Remote config** | All thresholds (dwell seconds, merge distance, confidence decay, poll interval) live in one JSON on the CDN, so they can be tuned without an app update. Includes a kill switch per feature. |
| **Labels for free** | One-tap "Which bus?" answers and boarding events are the labelled data for tuning the bus vs. auto detector. Ship conservative: when unsure, don't show it. |
| **Crash reports** | ACRA (open source, self-hosted on the same VM), so no third-party SDK. |
| **Staged rollout** | Google Play staged release: 5% → 20% → 100% per version. Halt automatically if the crash rate rises. |

### Unavoidable: Google Play closed test
New **personal** Play developer accounts must run a closed test with **at least 12 opted-in testers for 14 days** before publishing to production. These don't need to be hired; friends or classmates are enough. Alternatives:
- an organisation developer account (needs a D-U-N-S number), which is exempt;
- also publishing the APK on GitHub Releases from day 1 (the closed test is still required for Play).

Verify the current Play policy when you create the account; it has changed twice since 2023.

---

## 2. Free-tier infrastructure with a flat request count

### Hosting
| Piece | Free option | Why |
|---|---|---|
| Origin server | **Oracle Cloud Always Free**: Ampere VM, 4 cores, 24 GB RAM, Hyderabad region | No per-request quotas. Runs Postgres+PostGIS, Redis, the Go service, nightly jobs and ACRA. |
| Edge cache + protection | **Cloudflare free** (proxied DNS + Cache Rules + 1 rate-limit rule) | Absorbs all read traffic. Proxied traffic has no request cap. |
| Static bundles | **Cloudflare R2** (zero egress) or Pages | Timetable/stop bundles, remote config. |
| Push alerts | **Firebase Cloud Messaging** | Free, no message cap. |
| Uptime | UptimeRobot free | Alerts when the origin is down. |

**Avoid on hot paths:** Cloudflare Workers (100k req/day cap), Firestore (daily read/write caps), Supabase Realtime (connection/message caps). These are fine for side jobs only.

**Risks:** Oracle can reclaim idle Always Free VMs, and ARM capacity in Indian regions is sometimes unavailable at signup. Keep everything in Docker Compose plus a nightly DB backup to R2, so a move to a ~€4/month Hetzner VM takes one hour. Free-tier limits change, so recheck them at signup.

### Request budget rules
1. **Readers never hit the origin per user.** Every 15 s the server writes **snapshot files**:
   - `live/tile/{geohash5}.json`: all live and estimated vehicles in that ~5 km cell. Generated only for cells with activity; empty cells return a cached 404.
   - `chat/route/{route_id}.json`: the last 50 messages (see section 3).
   - Served with `Cache-Control: public, s-maxage=10, max-age=5` plus an ETag. With 1,000 users watching one area, the origin sees **1 request per 10 s**.
2. **ETAs are computed on the phone** from the tile snapshot and the local timetable bundle. There is no per-user ETA API.
3. **Static data is downloaded once**: a versioned, brotli-compressed bundle of stops, routes and the learned timetable, with weekly delta updates from R2.
4. **Polling only when it matters**: only while the screen is visible. 15 s when live buses are near, 60 s when only estimated, stopped when the app is in the background. Responses use `If-None-Match`, so an unchanged file returns a 304 with no body.
5. **Contributor uploads are batched**: one POST every 60 s carrying 2–4 points in compact delta-encoded form (~200 bytes). Nothing is sent while stationary. 1,000 concurrent contributors means ~17 writes/s, which one Go process handles easily.
6. **No WebSockets.** A persistent connection per user is what breaks free tiers.
7. **No accounts.** Each install gets an anonymous signed device token. Rate limits use it: Cloudflare's rule plus a server-side token bucket.
8. **Background alerts** ("bus 5 min away") are evaluated on the server on each snapshot cycle for subscribed stops, then pushed via FCM. The phone doesn't poll in the background.

### Rough capacity on the free VM
| Load | Origin cost |
|---|---|
| 10k active viewers in one city | ~50–100 req/s at the edge, ~5–10 req/s at the origin |
| 1k concurrent contributors | ~17 writes/s |
| Chat sends | Rate-limited to 1 per 10 s per device |

This fits comfortably. The first real limit will be Postgres disk (200 GB block storage), which is managed by deleting raw traces after 30 days.

---

## 3. Route chat

### Shape
- **One chat room per route** (e.g. "2Z Benz Circle ↔ PNBS"), reachable from the route and bus screens.
- A **"🟢 on this bus" badge** appears on messages from devices currently contributing on that route. This builds trust and counters fake reports.
- **Quick-reply chips** keep input simple: "Bus just left", "Bus crowded", "Bus didn't come", "Where is the bus?", "Seats available". Each chip is also a low-weight data signal. Under rule #41 of the failure analysis, chips never override passive data.
- Free text: 200 characters max, Telugu or English.

### Cheap delivery
- Sending is a `POST /chat/{route_id}`, rate-limited to 1 message per 10 s per device.
- On each write the server rewrites `chat/route/{route_id}.json` (the last 50 messages). Readers poll that cached file every 10 s **only while the chat screen is open**.
- Messages **expire after 48 h**. Storage stays tiny, and old content creates no liability.

### Safety (non-negotiable for an anonymous public chat)
| Risk | Control |
|---|---|
| Harassment, especially of women | No DMs, no profiles, auto handles ("Rider 4821", rotating daily), **block phone numbers, links and @handles** in messages, no images, no location sharing in chat. |
| Abuse and profanity | Telugu + English blocklist filter. Each message has a report button; a message reported by 3 or more distinct reputable devices is auto-hidden. Repeat offenders are shadowbanned by device token. |
| Spam and private-operator promotion | Rate limit; new devices can post chips only until they have 1 verified trip; filters for links and numbers. |
| Fake "bus cancelled" campaigns | Chips are low-weight signals that need consensus; the "on this bus" badge marks credible messages. |
| Minors | Posting is 18+ (the same age gate as contributing). Reading is open to everyone. |
| Indian IT Rules 2021 (intermediary due diligence) | Publish community rules and a privacy policy, name a **grievance officer** (you) with contact details, act on complaints within the required timelines (24 h for some content categories), and keep a takedown log. |
| Volunteer moderation | Trusted regulars per route can get a hide button later. |

---

## 4. Updated architecture

```
Android app (Kotlin, <5 MB)
 ├─ trip detector: activity transitions → "On a bus? Tap to help" → foreground service
 ├─ uploader: batched pings every 60 s
 ├─ reader: polls CDN tile + chat files only while visible
 └─ local: timetable bundle, on-device ETA, remote config
        │ (reads)                         │ (writes)
   Cloudflare cache (s-maxage 10)     Cloudflare rate limit
        │                                 │
   Oracle VM: Go service ── Redis (live state) ── Postgres+PostGIS
        ├─ every 15 s: vehicle merge → tile JSONs, FCM alerts
        ├─ on write: chat JSON rewrite
        └─ nightly: stop clustering, route patterns, segment times,
                    accuracy report, GTFS + GTFS-RT export, backup to R2
```

---

## 5. Build order

| Step | Scope | Done when |
|---|---|---|
| 1 | Backend skeleton: Docker Compose (Postgres+PostGIS, Redis, Go), GTFS import, static bundle export to R2 | The app can download the stop/route/timetable bundle |
| 2 | App v0.1: nearest stop, scheduled times, route chat with chips, age gate, consent screens | Useful with zero contributors. Enter the 14-day closed test. |
| 3 | Trip detector + uploader (tap-to-help, foreground service, OEM battery guide) | Traces arrive; battery use under 3%/h on a Xiaomi or Realme |
| 4 | Vehicle merge + tile snapshots + live/estimated badges + accuracy logging | Accuracy gate computed per route |
| 5 | Nightly learning (stops, routes, segment times) + shadow mode + remote config | Learned timetable replaces GTFS where it is better |
| 6 | Arrival alerts via FCM, reputation, anti-spoof (Play Integrity, mock-location check) | Production release at 5% |

Launch in one city first (Vijayawada or Visakhapatnam). The app works statewide on scheduled times; live tracking grows where users are.
