#!/usr/bin/env python3
"""Learns the corrections of a static Palette composite, one round at a time. The generated recalibrator
runs it after every round.

    recalibrate.py nudge ROUND_DIR [--current params.json] --out next.json --books books.json [--alpha 0.5]
    recalibrate.py stop --noise R1A_DIR R1B_DIR --rounds PREV_DIR LAST_DIR --books books.json

nudge moves each API's local exec correction against its overrun, the time the API took for its own work
beyond what it was asked for. It moves only part of the way (alpha) because the harness's error changes
as the corrections change. Exit 0 when converged (stop) or nudged (nudge), 1 otherwise.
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
STATE_COST_LEVELS = 101  # the fit's quantile levels
MIN_STATE_COSTS = 100
MIN_CALLS = 10
FIELDS = ("model_us", "local_exec_us", "request_us", "got_us")

CONFIG = Path(__file__).parent / "config.json"
_config = json.loads(CONFIG.read_text()) if CONFIG.exists() else {}
NETWORK = _config.get("network") or {}
OVERHEADS = {o["name"]: o for o in _config.get("overheads") or []}


def network(api: str, slow: bool) -> float:
    n = NETWORK.get(api)
    return 0.0 if n is None else n["slow" if slow else "fast"]


def parent_of(span: dict, by_id: dict) -> dict | None:
    for ref in span.get("references", []):
        if ref["refType"] == "CHILD_OF":
            return by_id.get(ref["spanID"])
    return None


def caller_view(span: dict, by_id: dict, calls: dict) -> tuple[float, float]:
    """A call as its caller saw it, which includes the network both ways."""
    w, p = span, parent_of(span, by_id)
    while p is not None and p["spanID"] not in calls:
        if next((t["value"] for t in p.get("tags", []) if t["key"] == "span.kind"), "server") == "client":
            w = p
            break
        p = parent_of(p, by_id)
    return w["startTime"], w["startTime"] + w["duration"]


def concurrent(ks: list[str], views: dict) -> list[list[str]]:
    groups, end = [], -np.inf
    for k in sorted(ks, key=lambda k: views[k]):
        a, b = views[k]
        if a < end:
            groups[-1].append(k)
        else:
            groups.append([k])
        end = max(end, b)
    return groups


def incomplete(trace: dict) -> bool:
    """A span whose parent the export dropped would make the parent look slower. The topology leaves such
    traces out too."""
    ids = {s["spanID"] for s in trace["spans"]}
    return any(r["refType"] == "CHILD_OF" and r["spanID"] not in ids for s in trace["spans"] for r in s.get("references", []))


def events(span: dict):
    for log in span.get("logs") or []:
        yield {x["key"]: x["value"] for x in log["fields"]}


def records(d: Path) -> pd.DataFrame:
    rows = []
    for f in sorted(d.glob("*.json")):
        for t in json.load(open(f)).get("data", []):
            if incomplete(t):
                continue
            calls, correction, slow = {}, collections.Counter(), False
            for s in t["spans"]:
                for kv in events(s):
                    if kv.get("event") == "palette.work" and "model_us" in kv:
                        calls[s["spanID"]] = (s, kv["api"], {k: float(kv[k]) for k in FIELDS})
                    elif kv.get("event") == "palette.state_cost":
                        correction[s["spanID"]] += float(kv["correction_us"])
                        # a request has one class, so a call without state cost events takes it from its trace
                        slow = slow or bool(kv.get("slow", False))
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
                hop_excess = 0.0
                if parent[sid] is not None:
                    a, b = caller_view(s, by_id, calls)
                    hop_excess = b - a - took - network(api, slow)
                real_local_exec = took - children
                asked = e["local_exec_us"] + correction[sid]
                # the caller sees the callee and its hop as one, and only the callee's work can make up
                # for a slow hop, so the hop's excess counts against the callee
                rows.append({"api": api, "depth": depth(sid), "root": parent[sid] is None, "model": e["model_us"],
                             "local_exec": e["local_exec_us"], "request": e["request_us"], "took": took,
                             "real_local_exec": real_local_exec, "hop_excess": hop_excess,
                             "overrun": real_local_exec - asked + hop_excess, "slow": slow})
    return pd.DataFrame(rows)


def state_cost_corrections(d: Path, frame: pd.DataFrame, current: dict, alpha: float) -> dict:
    seen = collections.defaultdict(list)
    for f in sorted(d.glob("*.json")):
        for t in json.load(open(f)).get("data", []):
            for s in t["spans"]:
                for kv in events(s):
                    if kv.get("event") == "palette.state_cost":
                        slow = bool(kv.get("slow", False))
                        seen[(kv["api"], kv["state"], slow)].append((float(kv["real_cost_us"]), float(kv["model_cost_us"])))
    levels = np.linspace(0, 1, STATE_COST_LEVELS)
    states = collections.Counter(api for api, _ in {(api, state) for api, state, _ in seen})
    out = {}
    for (api, state, slow), v in seen.items():
        if len(v) < MIN_STATE_COSTS:
            continue
        key = f"{api}|{state}" + ("|slow" if slow else "")
        model = np.quantile([m for _, m in v], levels)
        # the harness also errs outside the calls (a sleep waking late), so each level's model cost carries
        # a correction learned across rounds from the API's end to end
        correction = np.asarray((current.get(key) or {}).get("correction") or np.zeros(STATE_COST_LEVELS))
        g = frame[(frame["api"] == api) & (frame["slow"] == slow)]
        # with more states the end to end gap could not be split among them
        if states[api] == 1 and len(g) >= MIN_STATE_COSTS:
            k = np.clip(levels, 0.02, 0.98)  # the extreme levels are too noisy
            gap = np.quantile(g["took"], k) - np.quantile(g["model"], k)
            correction = correction - alpha * gap
            print(f"{api}{' (slow)' if slow else ''}: end to end gap p50 {gap[50]:.0f} p75 {gap[75]:.0f} p90 {gap[90]:.0f} µs; "
                  f"correction p50 {correction[50]:.0f} p75 {correction[75]:.0f} p90 {correction[90]:.0f} µs")
        target = np.maximum.accumulate(np.maximum(model + correction, 0))  # the lookup needs it increasing
        out[key] = {"real": np.quantile([r for r, _ in v], levels).round(1).tolist(),
                    "model": target.round(1).tolist(), "correction": correction.round(1).tolist()}
    return out


def median_overrun(g: pd.DataFrame, at: np.ndarray) -> np.ndarray:
    """The median, not the mean, because the harness's error is mostly near 0 with a long tail, and
    correcting the mean would make every call pay for the few that wait."""
    scm = gcm.StructuralCausalModel(nx.DiGraph([("local_exec", "overrun")]))
    scm.set_causal_mechanism("local_exec", gcm.EmpiricalDistribution())
    reg = gcm.ml.SklearnRegressionModel(HistGradientBoostingRegressor(loss="quantile", quantile=0.5) if len(g) >= 200
                                        else QuantileRegressor(quantile=0.5, alpha=0, solver="highs"))
    scm.set_causal_mechanism("overrun", gcm.AdditiveNoiseModel(reg))
    gcm.fit(scm, g[["local_exec", "overrun"]])
    return scm.causal_mechanism("overrun").prediction_model.predict(at[:, None]).ravel()


def network_draws(api: str, slow: np.ndarray, rng: np.random.Generator) -> np.ndarray:
    o = OVERHEADS.get(api)
    if not o or len(o["quantiles"]) < 2:
        return np.zeros(len(slow))
    fast_table = np.asarray(o["quantiles"])
    slow_table = np.asarray(o.get("slow_quantiles") or o["quantiles"])
    u = rng.random(len(slow))
    pick = lambda q: np.interp(u * (len(q) - 1), np.arange(len(q)), q)  # as gcm's sampleQuantiles draws
    return np.where(slow, pick(slow_table), pick(fast_table))


def quantile_overrun(g: pd.DataFrame, api: str, levels: np.ndarray) -> np.ndarray:
    """Compares whole distributions, so the correction reshapes the API's time rather than only shifting it."""
    k = np.clip(levels, 0.02, 0.98)
    slow = g["slow"].to_numpy()
    median_network = np.where(slow, network(api, True), network(api, False))
    achieved = g["local_exec"] + g["overrun"] + median_network  # overrun took the median network off the hop
    model = g["local_exec"].to_numpy() + network_draws(api, slow, np.random.default_rng(0))
    return np.quantile(achieved, k) - np.quantile(model, k)


def correction_at(c: dict | None, x: np.ndarray) -> np.ndarray:
    if not c or not c["local_execs"]:
        return np.zeros_like(x)
    return np.interp(x, c["local_execs"], c["corrections"])


def worst_bin_overrun(g: pd.DataFrame) -> float | None:
    m = g.groupby(pd.qcut(g["local_exec"], POINTS, duplicates="drop"), observed=True)["overrun"].agg(["median", "size"])
    m = m[m["size"] >= 30]
    return float(m["median"].abs().max()) if len(m) else None


def nudge(args) -> int:
    previous = json.loads(args.current.read_text()) if args.current and args.current.exists() else {}
    current = previous.get("local_exec") or {}
    frame = records(args.round)
    if frame.empty:
        print("no palette.work events (static mode with -record_work?)")
        return 1
    gcm.config.disable_progress_bars()
    params, books = {}, {}
    for api, g in frame.groupby("api"):
        local_execs, first = np.unique(np.quantile(g["local_exec"], np.linspace(0, 1, POINTS)), return_index=True)
        levels = np.linspace(0, 1, POINTS)[first]
        corrections = correction_at(current.get(api), local_execs)
        overrun = float(g["overrun"].median())
        last_overrun = (current.get(api) or {}).get("last_overrun")
        alpha = (current.get(api) or {}).get("alpha", args.alpha)
        if last_overrun is not None and np.sign(overrun) != np.sign(last_overrun):
            alpha /= 2  # it overshot
        if len(g) >= MIN_CALLS:
            step = quantile_overrun(g, api, levels) if args.stat == "quantile" else median_overrun(g, local_execs)
            corrections = np.maximum(corrections - alpha * step, -local_execs)  # no work below 0
        params[api] = {"local_execs": local_execs.round(1).tolist(), "corrections": corrections.round(1).tolist(),
                       "alpha": alpha, "last_overrun": round(overrun, 1)}
        books[api] = {"depth": int(g["depth"].max()), "calls": len(g), "local_exec": g["local_exec"].mean(),
                      "real_local_exec": g["real_local_exec"].mean(), "hop_excess": g["hop_excess"].mean(),
                      "overrun": g["overrun"].median(), "overrun_mean": g["overrun"].mean(),
                      "worst_bin_overrun": worst_bin_overrun(g), "floored": float((g["request"] <= 0).mean()),
                      "took": g["took"].mean(), "model": g["model"].mean()}
        root = g[g["root"]]
        if len(root) >= MIN_CALLS:
            k = np.linspace(0.01, 0.99, 99)
            books[api]["e2e_w1"] = float(np.abs(np.quantile(root["took"], k) - np.quantile(root["model"], k)).mean())
    state_cost = state_cost_corrections(args.round, frame, previous.get("state_cost") or {}, args.alpha)
    args.out.write_text(json.dumps({"local_exec": params, "state_cost": state_cost}, indent=1))
    args.books.write_text(json.dumps({"apis": books}, indent=1))
    t = pd.DataFrame(books).T.sort_values("depth")
    with pd.option_context("display.width", 250, "display.max_columns", 20, "display.float_format", "{:.0f}".format):
        print(t.assign(floored=t["floored"].map("{:.0%}".format)).to_string())
    roots = frame[frame["root"]]
    print(f"{len(params)} APIs, {len(frame)} calls; roots took {roots['took'].mean():.0f} µs, model {roots['model'].mean():.0f} µs")
    return 0


def gaps(d: Path) -> tuple[dict, dict]:
    f = records(d)
    roots = {a: stats.ks_2samp(g["took"], g["model"]).statistic for a, g in f[f["root"]].groupby("api")}
    return roots, f.groupby("api")["real_local_exec"].mean().to_dict()


def stop(args) -> int:
    """Converged once nothing moves by more than the noise between two rounds without corrections."""
    (ka, oa), (kb, ob) = gaps(args.noise[0]), gaps(args.noise[1])
    root_band = {r: max(abs(ka[r] - kb.get(r, ka[r])), 0.02) for r in ka}
    api_band = {a: max(abs(oa[a] - ob.get(a, oa[a])), 30.0) for a in oa}
    (prev, _), (last, _) = gaps(args.rounds[0]), gaps(args.rounds[1])
    for r in last:
        print(f"{r:45s} KS(took, model) {prev.get(r, float('nan')):.3f} -> {last[r]:.3f}  (band {root_band.get(r, 0.02):.3f})")
    roots_ok = all(abs(last[r] - prev.get(r, np.inf)) <= root_band.get(r, 0.02) for r in last)
    books = json.loads(args.books.read_text())["apis"]
    # an API that does no work on most calls cannot be corrected further
    open_apis = [a for a, b in books.items() if b["floored"] < 0.9 and b["worst_bin_overrun"] is not None
                 and b["worst_bin_overrun"] > api_band.get(a, 30.0)]
    for a in open_apis:
        print(f"  open: {a} worst median overrun per bin {books[a]['worst_bin_overrun']:.0f} µs (band {api_band.get(a, 30.0):.0f})")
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
                   help="median: the median overrun per local exec size; quantile: the composite's quantiles against the model's")
    s = sub.add_parser("stop")
    s.add_argument("--noise", type=Path, nargs=2, required=True)
    s.add_argument("--rounds", type=Path, nargs=2, required=True)
    s.add_argument("--books", type=Path, required=True)
    args = ap.parse_args()
    return nudge(args) if args.cmd == "nudge" else stop(args)


if __name__ == "__main__":
    sys.exit(main())
