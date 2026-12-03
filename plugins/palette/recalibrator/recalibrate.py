#!/usr/bin/env python3
"""Recalibration of a static Palette composite, one round at a time (run by the generated
recalibrator; see plugins/palette/ir_recalibrator.go).

    recalibrate.py nudge ROUND_DIR [--current params.json] --out next.json --books books.json [--alpha 0.5]
    recalibrate.py stop --noise R1A_DIR R1B_DIR --rounds PREV_DIR LAST_DIR --books books.json

Every API reports its model latency to its caller, so an API's model latency (recorded per call as
model_us) is the Monte Carlo latency of that call, and its own part (own_part_us) is that minus its
children's. Each call does own part + param(own part) of work. Per call:
  took      its observed latency (the span carrying the palette.work event)
  own time  took - its children's spans as it saw them (per concurrent group the longest)
  hop in    its caller's view of it - took - the model's median network for that hop (config.json's
            network; the caller's model input adds a network draw to the reported model latency):
            the real hop's excess over the model's. The caller sees the call as one input, the callee
            plus its hop, so the excess is the call's, and only the callee's work can make up for it
A trace with a missing span (its export dropped it) is left out, as the topology leaves it out.
  own diff  own time - (own part - hop in): what the harness adds to (or takes from) the API, its
            incoming hop's excess included. Its own server span then runs short of its own part by
            the hop excess (own vs part, reported), so the call lands on the caller's model input
nudge: per API, median[own diff | own part] is an SCM own part -> own diff fitted with gcm.fit (a
quantile regressor at 0.5); the param moves against it at POINTS quantiles of the own part,
param(p) -= alpha * median[own diff | p]. The median, not the mean: the harness's excess is mostly ~0
with a long tail, and correcting its mean would move every call to pay for the few that wait. A parent's
own diff leaves its children's out, so each API corrects only its own. An API whose mean own diff
changed sign since the last round overshot: its alpha halves (kept in the params with that diff).
No param takes an own part below 0. With --stat quantile the step at the point of quantile level k is
instead Q_k(own time + hop) - Q_k(own part + network draw): the composite's k-th quantile of what the API
and its incoming hop did against the model's, its network drawn from the fit's tables (config.json's
overheads and slow_share) as the composite draws it, so the param reshapes the distribution rather
than shifting it.
Windows: the nudge also learns, per state with enough calls, its calls' real window against the model's state cost at
the same WINDOW_LEVELS quantile levels (the round's palette.window events), written next to the params; static mode
then adds g(window) - window to the API's own work, so each state's calls count as the model's window at their
level. The own diff leaves that change out. Each level's model window also carries a correction learned across rounds
from the API's end to end: correction_k -= alpha * (Q_k(took) - Q_k(model latency)), so the harness's error outside
the window (a late wake from its sleep) is made up in distribution, at each level. Only an API with one window state
is corrected (with more, its end to end could not be split among them). A state's slow requests (the request level,
the event's slow) get their own mapping (api|state|slow), onto the model's windows and end to end in slow requests,
so a request's window is slow with its own work as in the model.
Books: per root also e2e_w1, the mean |Q_k(took) - Q_k(model latency)| over k = 1..99%; the driver keeps the round
with the smallest.
stop: converged when every root's KS(took, model latency) moved by less than its noise band
(|KS in 1a - KS in 1b|, at least 0.02) and every API's own diff, per own part bin, is within its band
(|own time in 1a - own time in 1b|, at least 30 µs), or the API does no work on >= 90% of its calls.
Own diffs are medians throughout (books, bins, the overshoot test).
Exit 0: converged, 1: not yet.
"""

import argparse
import collections
import json
import sys
from pathlib import Path

import networkx as nx
import numpy as np
import pandas as pd
from dowhy import gcm
from scipy import stats
from sklearn.ensemble import HistGradientBoostingRegressor
from sklearn.linear_model import QuantileRegressor

POINTS = 10
WINDOW_LEVELS = 101  # a state's window mapping: the fit's base quantile levels
MIN_WINDOWS = 100    # fewer windows of a state in a round: no mapping learned for it
MIN_CALLS = 10  # fewer calls of an API in a round: its param is not nudged
FIELDS = ("model_us", "own_part_us", "request_us", "got_us")


def parent_of(span: dict, by_id: dict) -> dict | None:
    for ref in span.get("references", []):
        if ref["refType"] == "CHILD_OF":
            return by_id.get(ref["spanID"])
    return None


def caller_view(span: dict, by_id: dict, calls: dict) -> tuple[float, float]:
    """A call's interval as its caller saw it: up through wrapper spans to its client span."""
    w, p = span, parent_of(span, by_id)
    while p is not None and p["spanID"] not in calls:
        if next((t["value"] for t in p.get("tags", []) if t["key"] == "span.kind"), "server") == "client":
            w = p
            break
        p = parent_of(p, by_id)
    return w["startTime"], w["startTime"] + w["duration"]


def concurrent(ks: list[str], views: dict) -> list[list[str]]:
    """Child calls grouped by overlapping caller views: a group runs concurrently."""
    groups, end = [], -np.inf
    for k in sorted(ks, key=lambda k: views[k]):
        a, b = views[k]
        if a < end:
            groups[-1].append(k)
        else:
            groups.append([k])
        end = max(end, b)
    return groups


CONFIG = Path(__file__).parent / "config.json"  # the recalibrator's: the model's median network per callee
_config = json.loads(CONFIG.read_text()) if CONFIG.exists() else {}
NETWORK = _config.get("network") or {}
OVERHEADS = {o["name"]: o for o in _config.get("overheads") or []}  # the fit's network tables per callee
SLOW_SHARE = _config.get("slow_share") or 0.0


def incomplete(trace: dict) -> bool:
    """A span's CHILD_OF parent is missing (a span the export dropped): its parent would look slower.
    The topology leaves such a trace out too (markUnusableTraces)."""
    ids = {s["spanID"] for s in trace["spans"]}
    return any(r["refType"] == "CHILD_OF" and r["spanID"] not in ids for s in trace["spans"] for r in s.get("references", []))


def records(d: Path) -> pd.DataFrame:
    """Per recorded call: api, depth, root, model latency, own part, request, took, own time, hop in, own diff."""
    rows = []
    for f in sorted(d.glob("*.json")):
        for t in json.load(open(f)).get("data", []):
            if incomplete(t):
                continue
            calls, adjust, slow = {}, collections.Counter(), {}
            for s in t["spans"]:
                for log in s.get("logs") or []:
                    kv = {x["key"]: x["value"] for x in log["fields"]}
                    if kv.get("event") == "palette.work" and "model_us" in kv:
                        calls[s["spanID"]] = (s, kv["api"], {k: float(kv[k]) for k in FIELDS})
                    elif kv.get("event") == "palette.window":
                        adjust[s["spanID"]] += float(kv["adjust_us"])
                        slow[s["spanID"]] = bool(kv.get("slow", False))
            by_id = {s["spanID"]: s for s in t["spans"]}
            parent, kids = {}, collections.defaultdict(list)
            for sid, (s, _, _) in calls.items():
                p = parent_of(s, by_id)
                while p is not None and p["spanID"] not in calls:
                    p = parent_of(p, by_id)
                parent[sid] = None if p is None else p["spanID"]
                if p is not None:
                    kids[p["spanID"]].append(sid)

            def depth(sid):
                return 0 if parent[sid] is None else depth(parent[sid]) + 1

            for sid, (s, api, e) in calls.items():
                views = {k: caller_view(calls[k][0], by_id, calls) for k in kids[sid]}
                children = sum(max(views[k][1] - views[k][0] for k in g) for g in concurrent(kids[sid], views))
                took = float(s["duration"])
                hop = 0.0
                if parent[sid] is not None:
                    a, b = caller_view(s, by_id, calls)
                    hop = b - a - took - NETWORK.get(api, 0.0)
                own = took - children
                part = e["own_part_us"] + adjust[sid]  # what it was asked to do: the window mapping's change included
                rows.append({"api": api, "depth": depth(sid), "root": parent[sid] is None, "model": e["model_us"],
                             "own_part": e["own_part_us"], "request": e["request_us"], "took": took, "own": own,
                             "hop_in": hop, "own_diff": own - part + hop, "slow": slow.get(sid, False)})
    return pd.DataFrame(rows)


def windows(d: Path, frame: pd.DataFrame, current: dict, alpha: float) -> dict:
    """Per state (api|state) with enough calls: its calls' real window and the model's state cost at the same
    WINDOW_LEVELS quantile levels, the mapping static mode applies (gcm.Window), the model's plus its correction."""
    seen = collections.defaultdict(list)
    for f in sorted(d.glob("*.json")):
        for t in json.load(open(f)).get("data", []):
            for s in t["spans"]:
                for log in s.get("logs") or []:
                    kv = {x["key"]: x["value"] for x in log["fields"]}
                    if kv.get("event") == "palette.window":
                        level = bool(kv.get("slow", False))
                        seen[(kv["api"], kv["state"], level)].append((float(kv["window_us"]), float(kv["cost_us"])))
    levels = np.linspace(0, 1, WINDOW_LEVELS)
    states = collections.Counter(api for api, _ in {(api, state) for api, state, _ in seen})
    out = {}
    for (api, state, level), v in seen.items():
        if len(v) < MIN_WINDOWS:
            continue
        key = f"{api}|{state}" + ("|slow" if level else "")
        model = np.quantile([c for _, c in v], levels)
        correction = np.asarray((current.get(key) or {}).get("correction") or np.zeros(WINDOW_LEVELS))
        g = frame[(frame["api"] == api) & (frame["slow"] == level)]
        if states[api] == 1 and len(g) >= MIN_WINDOWS:
            k = np.clip(levels, 0.02, 0.98)  # the ends read at 2% and 98%
            gap = np.quantile(g["took"], k) - np.quantile(g["model"], k)
            correction = correction - alpha * gap
            print(f"{key.split('|')[0]}{' (slow)' if level else ''}: end to end gap p50 {gap[50]:.0f} p75 {gap[75]:.0f} p90 {gap[90]:.0f} µs; "
                  f"correction p50 {correction[50]:.0f} p75 {correction[75]:.0f} p90 {correction[90]:.0f} µs")
        target = np.maximum.accumulate(np.maximum(model + correction, 0))  # a window map stays increasing
        out[key] = {"composite": np.quantile([w for w, _ in v], levels).round(1).tolist(),
                    "model": target.round(1).tolist(), "correction": correction.round(1).tolist()}
    return out


def median_diff(g: pd.DataFrame, at: np.ndarray) -> np.ndarray:
    """median[own diff | own part] at the given own parts, from an SCM own part -> own diff (gcm.fit)."""
    scm = gcm.StructuralCausalModel(nx.DiGraph([("own_part", "own_diff")]))
    scm.set_causal_mechanism("own_part", gcm.EmpiricalDistribution())
    reg = gcm.ml.SklearnRegressionModel(HistGradientBoostingRegressor(loss="quantile", quantile=0.5) if len(g) >= 200
                                        else QuantileRegressor(quantile=0.5, alpha=0, solver="highs"))
    scm.set_causal_mechanism("own_diff", gcm.AdditiveNoiseModel(reg))
    gcm.fit(scm, g[["own_part", "own_diff"]])
    return scm.causal_mechanism("own_diff").prediction_model.predict(at[:, None]).ravel()


def network_draws(api: str, n: int, rng: np.random.Generator) -> np.ndarray:
    """The model's network for n calls of api as the composite draws it: the slow table in a slow request, else the
    other, each a position along the table, linear in between; 0 without a table (no incoming hop)."""
    o = OVERHEADS.get(api)
    if not o or len(o["quantiles"]) < 2:
        return np.zeros(n)
    fast, slow = np.asarray(o["quantiles"]), np.asarray(o.get("slow_quantiles") or o["quantiles"])
    u, in_slow = rng.random(n), rng.random(n) < SLOW_SHARE
    pick = lambda q: np.interp(u * (len(q) - 1), np.arange(len(q)), q)
    return np.where(in_slow, pick(slow), pick(fast))


def quantile_diff(g: pd.DataFrame, api: str, levels: np.ndarray) -> np.ndarray:
    """Q_k(own time + hop) - Q_k(own part + network draw) at the points' quantile levels; the ends read at 2% and 98%."""
    k = np.clip(levels, 0.02, 0.98)
    achieved = g["own_part"] + g["own_diff"] + NETWORK.get(api, 0.0)  # own diff took the network's median off the hop
    model = g["own_part"].to_numpy() + network_draws(api, len(g), np.random.default_rng(0))
    return np.quantile(achieved, k) - np.quantile(model, k)


def param_at(p: dict | None, x: np.ndarray) -> np.ndarray:
    """gcm.Param.At: linear between points, flat past either end; no param: 0."""
    if not p or not p["points"]:
        return np.zeros_like(x)
    return np.interp(x, p["points"], p["adjust"])


def binned_diff(g: pd.DataFrame) -> float | None:
    """The largest |median own diff| over the own part's quantile bins (bins of >= 30 calls)."""
    m = g.groupby(pd.qcut(g["own_part"], POINTS, duplicates="drop"), observed=True)["own_diff"].agg(["median", "size"])
    m = m[m["size"] >= 30]
    return float(m["median"].abs().max()) if len(m) else None


def nudge(args) -> int:
    previous = json.loads(args.current.read_text()) if args.current and args.current.exists() else {}
    current = previous.get("apis") or {}
    frame = records(args.round)
    if frame.empty:
        print("no palette.work events with model_us (static mode with -record_work?)")
        return 1
    gcm.config.disable_progress_bars()
    params, books = {}, {}
    for api, g in frame.groupby("api"):
        points, first = np.unique(np.quantile(g["own_part"], np.linspace(0, 1, POINTS)), return_index=True)
        levels = np.linspace(0, 1, POINTS)[first]
        adjust = param_at(current.get(api), points)
        diff = float(g["own_diff"].median())
        last_diff = (current.get(api) or {}).get("last_diff")
        alpha = (current.get(api) or {}).get("alpha", args.alpha)
        if last_diff is not None and np.sign(diff) != np.sign(last_diff):
            alpha /= 2
        if len(g) >= MIN_CALLS:  # too few calls to fit: the param stays as it is
            step = quantile_diff(g, api, levels) if args.stat == "quantile" else median_diff(g, points)
            adjust = np.maximum(adjust - alpha * step, -points)
        params[api] = {"points": points.round(1).tolist(), "adjust": adjust.round(1).tolist(),
                       "alpha": alpha, "last_diff": round(diff, 1)}
        books[api] = {"depth": int(g["depth"].max()), "calls": len(g), "own_part": g["own_part"].mean(),
                      "own": g["own"].mean(), "hop_in": g["hop_in"].mean(), "own_vs_part": (g["own"] - g["own_part"]).mean(),
                      "own_diff": g["own_diff"].median(), "own_diff_mean": g["own_diff"].mean(), "max_bin_diff": binned_diff(g),
                      "floored": float((g["request"] <= 0).mean()), "took": g["took"].mean(), "model": g["model"].mean()}
        root = g[g["root"]]
        if len(root) >= MIN_CALLS:  # how far its end to end is from the model's: mean |Q_k(took) - Q_k(model)|
            k = np.linspace(0.01, 0.99, 99)
            books[api]["e2e_w1"] = float(np.abs(np.quantile(root["took"], k) - np.quantile(root["model"], k)).mean())
    args.out.write_text(json.dumps({"apis": params, "windows": windows(args.round, frame, previous.get("windows") or {}, args.alpha)}, indent=1))
    args.books.write_text(json.dumps({"apis": books}, indent=1))
    t = pd.DataFrame(books).T.sort_values("depth")
    with pd.option_context("display.width", 250, "display.max_columns", 20, "display.float_format", "{:.0f}".format):
        print(t.assign(floored=t["floored"].map("{:.0%}".format)).to_string())
    roots = frame[frame["root"]]
    print(f"{len(params)} APIs, {len(frame)} calls; roots took {roots['took'].mean():.0f} µs, model {roots['model'].mean():.0f} µs")
    return 0


def gaps(d: Path) -> tuple[dict, dict]:
    """Per root its KS(took, model latency); per API its mean own time."""
    f = records(d)
    roots = {a: stats.ks_2samp(g["took"], g["model"]).statistic for a, g in f[f["root"]].groupby("api")}
    return roots, f.groupby("api")["own"].mean().to_dict()


def stop(args) -> int:
    (ka, oa), (kb, ob) = gaps(args.noise[0]), gaps(args.noise[1])
    root_band = {r: max(abs(ka[r] - kb.get(r, ka[r])), 0.02) for r in ka}
    api_band = {a: max(abs(oa[a] - ob.get(a, oa[a])), 30.0) for a in oa}
    (prev, _), (last, _) = gaps(args.rounds[0]), gaps(args.rounds[1])
    for r in last:
        print(f"{r:45s} KS(took, model) {prev.get(r, float('nan')):.3f} -> {last[r]:.3f}  (band {root_band.get(r, 0.02):.3f})")
    roots_ok = all(abs(last[r] - prev.get(r, np.inf)) <= root_band.get(r, 0.02) for r in last)
    books = json.loads(args.books.read_text())["apis"]
    open_apis = [a for a, b in books.items() if b["floored"] < 0.9 and b["max_bin_diff"] is not None
                 and b["max_bin_diff"] > api_band.get(a, 30.0)]
    for a in open_apis:
        print(f"  open: {a} max |own diff| per bin {books[a]['max_bin_diff']:.0f} µs (band {api_band.get(a, 30.0):.0f})")
    done = roots_ok and not open_apis
    print("converged" if done else "not converged")
    return 0 if done else 1


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    n = sub.add_parser("nudge")
    n.add_argument("round", type=Path)
    n.add_argument("--current", type=Path)
    n.add_argument("--out", type=Path, required=True)
    n.add_argument("--books", type=Path, required=True)
    n.add_argument("--alpha", type=float, default=0.5)
    n.add_argument("--stat", choices=("median", "quantile"), default="median",
                   help="median: median[own diff | own part]; quantile: the composite's quantiles against the model's")
    s = sub.add_parser("stop")
    s.add_argument("--noise", type=Path, nargs=2, required=True)
    s.add_argument("--rounds", type=Path, nargs=2, required=True)
    s.add_argument("--books", type=Path, required=True)
    args = ap.parse_args()
    return nudge(args) if args.cmd == "nudge" else stop(args)


if __name__ == "__main__":
    sys.exit(main())
