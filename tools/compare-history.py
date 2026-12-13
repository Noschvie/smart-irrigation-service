#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
"""Compare the watering runs of two backends over the same days (plan 5.9).

Reads GET /api/history of the productive backend (Node) and of the probe
(Go, deploy/probe/compose.yaml) and pairs the automatic zone starts:
same zone, same kind of trigger, start within the tolerance. Lists pairs
with a different duration and starts that only one backend made. Manual
starts are left out unless --include-manual is given: the probe sees
them only through the MQTT bridge.

The script only reads. It needs nothing but Python 3.

Usage:
  python3 tools/compare-history.py --node http://loxberry:8030 \\
      --go http://probe-host:8031 --since "2026-12-10 00:00" [--tolerance 3]
"""

import argparse
import json
import sys
import urllib.request
from datetime import datetime, timedelta

FMT = "%Y-%m-%d %H:%M:%S"


def fetch(base: str) -> list[dict]:
    url = base.rstrip("/") + "/api/history?limit=1000"
    with urllib.request.urlopen(url, timeout=30) as r:
        return json.load(r)


def kind(trigger: str) -> str:
    # Go records schedule_<id> where Node records schedule (BACKEND.md).
    return "schedule" if (trigger or "").startswith("schedule") else (trigger or "")


def starts(rows: list[dict], since: datetime, manual: bool) -> list[dict]:
    out = []
    for r in rows:
        if r.get("action") != "start" or not r.get("start_time"):
            continue
        t = datetime.strptime(r["start_time"], FMT)
        if t < since:
            continue
        k = kind(r.get("trigger_type"))
        if k == "manual" and not manual:
            continue
        out.append({"zone": r.get("zone_id"), "name": r.get("zone_name"), "kind": k,
                    "trigger": r.get("trigger_type"), "time": t,
                    "duration": r.get("duration")})
    return sorted(out, key=lambda s: s["time"])


def pair(node: list[dict], go: list[dict], tol: timedelta):
    left = list(go)
    pairs, only_node = [], []
    for n in node:
        best = None
        for g in left:
            if g["zone"] == n["zone"] and g["kind"] == n["kind"] and abs(g["time"] - n["time"]) <= tol:
                if best is None or abs(g["time"] - n["time"]) < abs(best["time"] - n["time"]):
                    best = g
        if best is None:
            only_node.append(n)
        else:
            left.remove(best)
            pairs.append((n, best))
    return pairs, only_node, left


def line(s: dict) -> str:
    return f"{s['time']:%Y-%m-%d %H:%M}  Zone {s['zone']:>3} {str(s['name'])[:24]:<24} {s['trigger']:<14} {s['duration']} min"


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--node", required=True, help="base URL of the productive Node backend")
    ap.add_argument("--go", required=True, help="base URL of the Go probe")
    ap.add_argument("--since", required=True, help='start of the comparison, local time "YYYY-MM-DD HH:MM"')
    ap.add_argument("--tolerance", type=float, default=3, help="minutes between two starts of a pair (default 3)")
    ap.add_argument("--include-manual", action="store_true", help="also compare manual starts")
    args = ap.parse_args()

    since = datetime.strptime(args.since, "%Y-%m-%d %H:%M")
    node = starts(fetch(args.node), since, args.include_manual)
    go = starts(fetch(args.go), since, args.include_manual)
    pairs, only_node, only_go = pair(node, go, timedelta(minutes=args.tolerance))
    other = [(n, g) for n, g in pairs if n["duration"] != g["duration"]]

    print(f"Vergleich ab {since:%Y-%m-%d %H:%M}: Node {len(node)} Starts, Go {len(go)} Starts, {len(pairs)} Paare")
    for title, items in (("Andere Dauer (Node | Go)", other), ("Nur Node", only_node), ("Nur Go", only_go)):
        print(f"\n{title}: {len(items)}")
        for it in items:
            if isinstance(it, tuple):
                print(f"  {line(it[0])}  |  {it[1]['duration']} min")
            else:
                print(f"  {line(it)}")
    print("\nAbweichungen mit dem Abschnitt 'Abweichungen zum Node-Backend' in docs/BACKEND.md abgleichen.")
    sys.exit(0)


if __name__ == "__main__":
    main()
