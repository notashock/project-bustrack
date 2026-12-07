"""Synthetic user-research panel: 100 fake APSRTC riders answering a validation survey.
Answers are drawn from probabilities set by each persona's traits (assumptions, not data).
Run: python simulate.py  -> writes personas.json + summary.json, prints summary."""
import json, random
from collections import Counter

random.seed(42)

# segment: (share of panel, base traits)
SEGMENTS = {
    "City commuter (Vizag/Vijayawada)": dict(n=22, data=0.85, smart=0.95, freq="daily", pain=0.85, urban=True),
    "College student":                  dict(n=16, data=0.90, smart=0.98, freq="daily", pain=0.80, urban=True),
    "Intercity traveller (Express/Ultra)": dict(n=14, data=0.75, smart=0.90, freq="weekly", pain=0.70, urban=True),
    "Rural/village rider (Palle Velugu)": dict(n=18, data=0.40, smart=0.65, freq="weekly", pain=0.90, urban=False),
    "Woman commuter (Stree Shakti free travel)": dict(n=12, data=0.65, smart=0.80, freq="daily", pain=0.85, urban=None),
    "Senior citizen":                   dict(n=8,  data=0.35, smart=0.50, freq="monthly", pain=0.75, urban=None),
    "Conductor/driver/depot staff":     dict(n=5,  data=0.80, smart=0.90, freq="daily", pain=0.30, urban=None),
    "Tech volunteer / OSS contributor": dict(n=5,  data=1.00, smart=1.00, freq="monthly", pain=0.40, urban=True),
}
CITIES_URBAN = ["Visakhapatnam", "Vijayawada", "Guntur", "Tirupati", "Nellore", "Kakinada", "Rajahmundry"]
CITIES_RURAL = ["Srikakulam mandal", "Anantapur village", "Kurnool village", "West Godavari village",
                "Prakasam village", "Chittoor village", "Kadapa village"]
NAMES = ["Ravi", "Lakshmi", "Suresh", "Padma", "Kiran", "Swathi", "Venkat", "Anitha", "Naveen", "Divya",
         "Srinivas", "Bhavani", "Raju", "Sravani", "Mahesh", "Keerthi", "Prasad", "Haritha", "Gopi", "Sailaja"]
PAINS = ["Don't know if bus already left", "Wait 30-60 min at stop in heat/rain", "Official app shows wrong/no location",
         "No idea which bus goes where", "Bus skips stop when full", "Unsafe waiting at night", "Missed connection at depot"]

def chance(p):
    return random.random() < max(0.0, min(1.0, p))

def make(i, seg, t):
    urban = t["urban"] if t["urban"] is not None else chance(0.6)
    smart = chance(t["smart"])
    data = smart and chance(t["data"])
    telugu_only = chance(0.15 if seg.startswith("Tech") else (0.55 if not urban else 0.25))
    tried_official = smart and chance(0.45 if urban else 0.15)
    official_ok = tried_official and chance(0.30)  # reviews: frequent outages/wrong location
    has_pain = chance(t["pain"])
    # core behaviour questions
    would_install = smart and has_pain and chance(0.80 - 0.25 * official_ok - 0.15 * telugu_only)
    share_bg = would_install and chance(0.55 - (0.20 if seg.startswith("Senior") else 0) - (0.10 if seg.startswith("Woman") else 0))
    share_only_tap = would_install and not share_bg and chance(0.70)  # "I'm on bus X" one-tap
    battery_worry = smart and chance(0.65 if not seg.startswith("Tech") else 0.30)
    privacy_worry = smart and chance(0.50 if seg.startswith("Woman") else 0.30)
    stale_tolerance = random.choice([2, 5, 5, 10, 10, 15]) if would_install else None
    pay = would_install and chance(0.08)
    wants_sms_ivr = (not data) and chance(0.70)
    wants = random.sample(["Live bus position", "ETA at my stop", "Which bus to take", "Seat/crowding level",
                           "Alert before bus arrives", "Offline timetable", "Women safety share-trip"], 3)
    return dict(
        id=i, name=random.choice(NAMES), segment=seg,
        place=random.choice(CITIES_URBAN if urban else CITIES_RURAL), urban=urban,
        smartphone=smart, mobile_data=data, telugu_only=telugu_only,
        tried_official_app=tried_official, official_app_worked=official_ok,
        top_pain=random.choice(PAINS) if has_pain else "None big",
        would_install=would_install, share_location_background=share_bg, share_one_tap_only=share_only_tap,
        battery_worry=battery_worry, privacy_worry=privacy_worry,
        max_stale_minutes=stale_tolerance, would_pay=pay, needs_sms_or_ivr=wants_sms_ivr,
        top_wants=wants,
    )

personas, i = [], 1
for seg, t in SEGMENTS.items():
    for _ in range(t["n"]):
        personas.append(make(i, seg, t)); i += 1
assert len(personas) == 100

def pct(key, pool=personas):
    return round(100 * sum(1 for p in pool if p[key]) / max(1, len(pool)))

installers = [p for p in personas if p["would_install"]]
contributors = [p for p in personas if p["share_location_background"] or p["share_one_tap_only"]]
summary = dict(
    n=len(personas),
    smartphone=pct("smartphone"), mobile_data=pct("mobile_data"), telugu_only=pct("telugu_only"),
    tried_official=pct("tried_official_app"), official_worked=pct("official_app_worked"),
    would_install=pct("would_install"),
    share_background=pct("share_location_background"), share_one_tap=pct("share_one_tap_only"),
    any_contributor=round(100 * len(contributors) / len(personas)),
    battery_worry=pct("battery_worry"), privacy_worry=pct("privacy_worry"),
    would_pay=pct("would_pay"), needs_sms_ivr=pct("needs_sms_or_ivr"),
    pains=Counter(p["top_pain"] for p in personas).most_common(),
    wants=Counter(w for p in personas for w in p["top_wants"]).most_common(),
    stale_tolerance=Counter(p["max_stale_minutes"] for p in installers).most_common(),
    by_segment={s: dict(n=t["n"],
                        install=pct("would_install", [p for p in personas if p["segment"] == s]),
                        contribute=round(100 * sum(1 for p in contributors if p["segment"] == s) / t["n"]))
                for s, t in SEGMENTS.items()},
    urban_install=pct("would_install", [p for p in personas if p["urban"]]),
    rural_install=pct("would_install", [p for p in personas if not p["urban"]]),
)
# self-check: contributors are a subset of installers
assert all(p["would_install"] for p in contributors)

json.dump(personas, open("personas.json", "w"), indent=1)
json.dump(summary, open("summary.json", "w"), indent=1)
print(json.dumps({k: v for k, v in summary.items() if k != "by_segment"}, indent=1))
print(json.dumps(summary["by_segment"], indent=1))
