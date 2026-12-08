"""Trial-run simulator: fake riders on real routes, talking to the real API exactly like phones.

For LOCAL/STAGING testing only. It signs device tokens with the server's TOKEN_SECRET, so it can't
touch a server whose secret you don't hold.

  python tools/simulate_riders.py --base http://localhost:8080/ --secret dev-only-change-me --buses 4 --minutes 8

Each bus moves along its route's stops at roughly scheduled speed, with 1-2 riders sending a fix every
15 s and uploading every 30 s. One extra rider spoofs a teleport (must be dropped). Riders also post chat chips.
"""
import sys
sys.stdout.reconfigure(encoding="utf-8")
import argparse, base64, gzip, hashlib, hmac, json, math, os, random, threading, time, urllib.request, urllib.error

def b64(b): return base64.urlsafe_b64encode(b).rstrip(b"=").decode()

def token(secret, age_s=7200):
    p = b64(os.urandom(16)) + "." + str(int(time.time()) - age_s)
    return p + "." + b64(hmac.new(secret.encode(), p.encode(), hashlib.sha256).digest())

def call(base, path, body=None, tok=None):
    req = urllib.request.Request(base + path, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json", **({"Authorization": "Bearer " + tok} if tok else {})})
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            raw = r.read()
            return r.status, (json.loads(raw) if raw[:1] in (b"{", b"[") else raw)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()

def dist(a, b):
    r = math.pi / 180
    h = math.sin((b[0] - a[0]) * r / 2) ** 2 + math.cos(a[0] * r) * math.cos(b[0] * r) * math.sin((b[1] - a[1]) * r / 2) ** 2
    return 12742000 * math.asin(math.sqrt(h))

def pick_routes(bundle, n, max_m):
    """Routes with 3+ stops close together (so a short run passes several), real schedule gaps."""
    stops, picks = bundle["stops"], []
    for r in bundle["routes"]:
        t = r["trips"][0]
        for i in range(len(t["s"]) - 3):
            pts = [(stops[s][2], stops[s][3]) for s in t["s"][i:i + 4]]
            times = t["t"][i:i + 4]
            legs = [dist(pts[k], pts[k + 1]) for k in range(3)]
            if None in times or sum(legs) > max_m or min(legs) < 400:
                continue
            gaps = [times[k + 1] - times[k] for k in range(3)]
            if min(gaps) <= 0:
                continue
            picks.append((r, i, pts, gaps))
            break
        if len(picks) == n:
            break
    return picks

def run_bus(args, route, start, pts, gaps, riders, log):
    # Per-leg speed from the schedule (with noise), so ETA error is realistic, clipped to 5-25 m/s.
    legs = [dist(pts[k], pts[k + 1]) for k in range(3)]
    speeds = [min(25, max(5, legs[k] / gaps[k] * random.uniform(0.8, 1.3))) for k in range(3)]
    # Start 150 m before the first stop so its arrival is observed too.
    lead = 150
    toks = [token(args.secret) for _ in range(riders)]
    ids = []
    for tk in toks:
        st, res = call(args.base, "v1/rides", {"route_id": route["id"], "battery": random.randint(60, 95)}, tk)
        if st != 201:
            log(f"ride start failed {st} {res}"); return
        ids.append(res["id"])
    t0, buf = time.time(), [[] for _ in toks]
    last_up = t0

    def position(s):  # metres travelled since start -> (lat, lon)
        s -= lead
        if s < 0:  # approaching the first stop from "behind" along the first leg's direction
            f = s / legs[0]
            return pts[0][0] + (pts[1][0] - pts[0][0]) * f, pts[0][1] + (pts[1][1] - pts[0][1]) * f
        for k in range(3):
            if s <= legs[k]:
                f = s / legs[k]
                return pts[k][0] + (pts[k + 1][0] - pts[k][0]) * f, pts[k][1] + (pts[k + 1][1] - pts[k][1]) * f
            s -= legs[k]
        return pts[3]

    travelled, chip_sent = 0.0, False
    while time.time() - t0 < args.minutes * 60:
        time.sleep(15)
        # distance covered in the last 15 s at the current leg's speed
        leg = 0
        acc = travelled - lead
        for k in range(3):
            if acc < legs[k]:
                leg = k; break
            acc -= legs[k]; leg = min(k + 1, 2)
        travelled += speeds[leg] * 15
        lat, lon = position(travelled)
        for i in range(len(toks)):
            jit = lambda: random.uniform(-0.00008, 0.00008)  # ~9 m GPS noise
            buf[i].append([int(time.time()), lat + jit(), lon + jit(), random.uniform(6, 20), speeds[leg]])
        if time.time() - last_up >= 30:
            for i, tk in enumerate(toks):
                st, res = call(args.base, f"v1/rides/{ids[i]}/points", {"points": buf[i]}, tk)
                log(f"route {route['id']} rider {i}: upload {st} {res}")
                buf[i] = []
            last_up = time.time()
            if not chip_sent:
                st, _ = call(args.base, f"v1/chat/{route['id']}", {"chip": "crowded"}, toks[0])
                chip_sent = st == 201
    for i, tk in enumerate(toks):
        call(args.base, f"v1/rides/{ids[i]}/points", {"points": buf[i], "battery": random.randint(50, 59), "end": True}, tk)
    log(f"route {route['id']} done after {travelled:.0f} m")

def spoofer(args, route, log):
    tk = token(args.secret)
    st, res = call(args.base, "v1/rides", {"route_id": route["id"]}, tk)
    now = int(time.time())
    pts = [[now, 16.50, 80.64, 10, 10], [now + 10, 17.68, 83.21, 10, 10], [now + 20, 13.08, 80.27, 10, 10]]
    st, res = call(args.base, f"v1/rides/{res['id']}/points", {"points": pts, "end": True}, tk)
    log(f"spoofer: {st} {res} (expect accepted 1, dropped 2)")

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://localhost:8080/")
    ap.add_argument("--secret", default="dev-only-change-me")
    ap.add_argument("--buses", type=int, default=4)
    ap.add_argument("--minutes", type=float, default=8)
    ap.add_argument("--max-km", type=float, default=6)
    args = ap.parse_args()
    lock = threading.Lock()
    def log(m):
        with lock: print(time.strftime("%H:%M:%S"), m, flush=True)

    st, latest = call(args.base, "v1/bundles/latest.json")
    with urllib.request.urlopen(args.base + "v1/bundles/" + latest["url"]) as r:
        bundle = json.loads(gzip.decompress(r.read()))
    picks = pick_routes(bundle, args.buses, args.max_km * 1000)
    log(f"simulating {len(picks)} buses: " + ", ".join(f"{r['id']} {r['from']}→{r['to']} from stop {i}" for r, i, _, _ in picks))
    threads = [threading.Thread(target=run_bus, args=(args, r, i, p, g, 2 if n % 2 == 0 else 1, log)) for n, (r, i, p, g) in enumerate(picks)]
    threads.append(threading.Thread(target=spoofer, args=(args, picks[0][0], log)))
    for t in threads: t.start()
    for t in threads: t.join()
    log("stats: " + json.dumps(call(args.base, "v1/stats")[1]))

if __name__ == "__main__":
    main()
