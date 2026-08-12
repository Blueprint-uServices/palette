#!/usr/bin/env python3
"""One-click experiment runner.

Generates trace data for every configured mode, publishes it into the results
repository as a self-describing run, and produces the figures - in a single
command that can be left unattended.

    ./analysis/run_experiment.py hotelreservation
    ./analysis/run_experiment.py hotelreservation --stages actual,composite
    ./analysis/run_experiment.py --reanalyze latest --app hotelreservation
    ./analysis/run_experiment.py hotelreservation --dry-run
    ./analysis/run_experiment.py hotelreservation --clean

Everything that varies between experiments lives in analysis/experiments/*.toml,
"""

from __future__ import annotations

import argparse
import csv
import json
import os
import shutil
import socket
import statistics
import subprocess
import sys
import time
import tomllib
from contextlib import contextmanager
from datetime import datetime, timezone
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
EXPERIMENTS = REPO / "analysis" / "experiments"
DEFAULT_RESULTS = REPO.parent / "palette_results"

# The stage every other stage is scored against. Shared by collect() and
# compute_metrics() so the two cannot drift apart.
BASELINE_STAGE = "actual"

# Where the Go pipeline stages traces before they are published.
def scratch_traces(app: str) -> Path:
    return REPO / "analysis" / app / "data" / "traces"


# ----------------------------------------------------------------------------
# small helpers
# ----------------------------------------------------------------------------

class Fail(RuntimeError):
    """A stage failed; the message is shown to the user without a traceback."""


def say(msg: str = "") -> None:
    print(msg, flush=True)


def banner(msg: str) -> None:
    say("\n" + "=" * 70)
    say(msg)
    say("=" * 70)


def run(cmd, cwd=None, env=None, log: Path | None = None, check=True, timeout=None):
    """Run a command, tee its output to a log file, and fail loudly.
    Non-zero exit aborts and the log path is reported.
    """
    printable = " ".join(str(c) for c in cmd)
    say(f"  $ {printable}")
    proc = subprocess.run(
        cmd, cwd=cwd, env=env, timeout=timeout,
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
    )
    if log is not None:
        log.parent.mkdir(parents=True, exist_ok=True)
        with log.open("a") as fh:
            fh.write(f"\n$ {printable}\n{proc.stdout}")
    if check and proc.returncode != 0:
        tail = "\n".join(proc.stdout.strip().splitlines()[-25:])
        where = f"\n  full log: {log}" if log else ""
        raise Fail(f"command failed ({proc.returncode}): {printable}\n{tail}{where}")
    return proc


def git_info(repo: Path) -> dict:
    def g(*args):
        try:
            return subprocess.run(["git", *args], cwd=repo, capture_output=True,
                                  text=True, check=True).stdout.strip()
        except Exception:
            return None
    dirty = g("status", "--porcelain")
    return {
        "sha": g("rev-parse", "--short", "HEAD"),
        "branch": g("rev-parse", "--abbrev-ref", "HEAD"),
        "dirty": bool(dirty) if dirty is not None else None,
    }


def tool_version(cmd) -> str | None:
    try:
        out = subprocess.run(cmd, capture_output=True, text=True, timeout=15)
        return out.stdout.strip().splitlines()[0] if out.stdout else None
    except Exception:
        return None


def load_env_file(path: Path) -> dict:
    """Parse the .local.env Blueprint writes, for the workload generator."""
    env = dict(os.environ)
    if not path.exists():
        return env
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        env[k.strip()] = v.strip().strip('"').strip("'")
    return env


# ----------------------------------------------------------------------------
# config
# ----------------------------------------------------------------------------

def load_config(name: str) -> dict:
    path = EXPERIMENTS / f"{name}.toml"
    if not path.exists():
        available = sorted(p.stem for p in EXPERIMENTS.glob("*.toml"))
        raise Fail(f"no experiment config {path}\n  available: {', '.join(available) or '(none)'}")
    with path.open("rb") as fh:
        cfg = tomllib.load(fh)
    cfg["_config_file"] = str(path.relative_to(REPO))
    cfg["_name"] = name
    return cfg


def jaeger_url(cfg: dict) -> str:
    j = cfg["jaeger"]
    return (f"http://localhost:{j['port']}/api/traces"
            f"?service={j['root_service']}&prettyPrint=true&limit={j['limit']}")


# ----------------------------------------------------------------------------
# preflight
# ----------------------------------------------------------------------------

def preflight(cfg: dict, results_root: Path) -> list[str]:
    """Catch the cheap failures before an hour of work is wasted."""
    problems, warnings = [], []

    if shutil.which("docker") is None:
        problems.append("docker not on PATH")
    elif subprocess.run(["docker", "info"], capture_output=True).returncode != 0:
        problems.append("docker daemon not responding - is Docker Desktop running?")

    if shutil.which("go") is None:
        problems.append("go not on PATH")

    # plugins/palette/gcm/script.go shells out to bare `python`; if that is not
    # resolvable the GCM fit fails midway through with a confusing error.
    if shutil.which("python") is None:
        problems.append(
            "`python` not on PATH - plugins/palette/gcm/script.go invokes it "
            "directly to run scripts/fit_gcm.py. Add a `python` shim or alias.")

    if not results_root.exists():
        problems.append(f"results repo not found at {results_root} (use --results-root)")

    port = cfg["jaeger"]["port"]
    with socket.socket() as s:
        s.settimeout(0.4)
        if s.connect_ex(("127.0.0.1", port)) == 0:
            warnings.append(f"port {port} already in use - a stale container may still be up")

    free_gb = shutil.disk_usage(REPO).free / 1e9
    if free_gb < 5:
        problems.append(f"only {free_gb:.1f} GB free; a full run needs several GB")
    elif free_gb < 20:
        warnings.append(f"{free_gb:.1f} GB free - a full run writes ~0.5 GB of traces")

    if git_info(REPO).get("dirty"):
        warnings.append("palette repo has uncommitted changes; manifest will record dirty=true")

    if problems:
        raise Fail("preflight failed:\n  - " + "\n  - ".join(problems))
    return warnings


def clean_wiring(cfg: dict, dry_run: bool = False) -> None:
    """Remove generated build/codegen artifacts from the wiring dir."""
    wiring = REPO / cfg["wiring_dir"]
    dirs = {s["out"] for s in cfg["stages"].values()} | {"workflow", "workloadgen"}
    files = ("topology.json", "causal_data.csv", "causal_info.json", "output.csv", "bmark.csv")

    for name in sorted(dirs):
        path = wiring / name
        if path.exists():
            say(f"  {'[dry-run] would rm -rf' if dry_run else 'rm -rf'} {path.relative_to(REPO)}")
            if not dry_run:
                shutil.rmtree(path)
    for name in files:
        path = wiring / name
        if path.exists():
            say(f"  {'[dry-run] would rm' if dry_run else 'rm'} {path.relative_to(REPO)}")
            if not dry_run:
                path.unlink()


# ----------------------------------------------------------------------------
# docker / stage execution
# ----------------------------------------------------------------------------

@contextmanager
def deployment(build_dir: Path, log: Path):
    """Bring a generated deployment up, and guarantee it comes down.

    The shell version left containers running whenever a stage raised, so the
    next stage would collide on the Jaeger port. Teardown here is in a finally.
    """
    docker_dir = build_dir / "docker"
    shutil.copy(build_dir / ".local.env", docker_dir / ".env")
    run(["docker", "compose", "build"], cwd=docker_dir, log=log)
    run(["docker", "compose", "up", "-d"], cwd=docker_dir, log=log)
    try:
        yield docker_dir
    finally:
        say("  tearing down containers")
        run(["docker", "compose", "stop"], cwd=docker_dir, log=log, check=False)
        run(["docker", "compose", "rm", "-f"], cwd=docker_dir, log=log, check=False)


def wait_for_jaeger(url: str, timeout: int) -> bool:
    """Poll until Jaeger answers, rather than sleeping a fixed interval."""
    import urllib.request
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=3):
                return True
        except Exception:
            time.sleep(1)
    return False


def fetch_traces(url: str, dest: Path) -> int:
    """Download traces and report how many arrived.

    Returns the trace count so an empty result is caught here rather than
    silently producing an empty plot much later.
    """
    import urllib.request
    dest.parent.mkdir(parents=True, exist_ok=True)
    with urllib.request.urlopen(url, timeout=120) as resp:
        payload = resp.read()
    dest.write_bytes(payload)
    try:
        return len(json.loads(payload).get("data", []))
    except json.JSONDecodeError:
        raise Fail(f"Jaeger returned data that is not valid JSON ({dest})")


def named_flag(target: str, cfg: dict) -> str:
    w = cfg["workload"]
    strip, add = w.get("named_flag_strip_prefix", ""), w.get("named_flag_add_prefix", "")
    name = target[len(strip):] if strip and target.startswith(strip) else target
    return add + name


def run_stage(name: str, cfg: dict, args, run_dir: Path) -> dict:
    """Generate, deploy, drive the workload, and collect traces for one stage."""
    stage = cfg["stages"][name]
    wiring = REPO / cfg["wiring_dir"]
    scratch = scratch_traces(cfg["app"])
    log = run_dir / "logs" / f"{name}.log"
    started = time.time()
    banner(f"stage: {name}  (spec={stage['spec']}, work={stage.get('work_mech','-')}, "
           f"noise={stage.get('noise_mech','-')})")

    # ---- codegen -----------------------------------------------------------
    cmd = ["go", "run", "main.go", "-w", stage["spec"], "-o", stage["out"]]
    if stage.get("work_flag"):
        cmd += [stage["work_flag"], stage["work_mech"]]
    if stage.get("noise_flag"):
        cmd += [stage["noise_flag"], stage["noise_mech"]]
    for extra in stage.get("extra", []):
        cmd.append(extra.replace("{traces}", str(scratch)))
    if args.dry_run:
        say(f"  [dry-run] {' '.join(cmd)}")
        return {"name": name, "status": "dry-run"}
    run(cmd, cwd=wiring, log=log)

    if stage["runner"] == "none":
        return {"name": name, "status": "ok", "duration_sec": round(time.time() - started, 1)}

    # ---- deploy + drive ----------------------------------------------------
    build_dir = wiring / stage["out"]
    url = jaeger_url(cfg)
    counts: dict[str, int] = {}
    out_dir = scratch / stage["traces"]

    with deployment(build_dir, log) as docker_dir:
        env = load_env_file(build_dir / ".local.env")
        for target in cfg["targets"]:
            say(f"\n  target: {target}")
            # Restart Jaeger so each target's traces are collected in isolation.
            shutil.copy(build_dir / ".local.env", docker_dir / ".env")
            run(["docker", "compose", "restart", cfg["jaeger"]["container"]],
                cwd=docker_dir, log=log)
            if not wait_for_jaeger(url, cfg["jaeger"]["settle_seconds"] + 30):
                raise Fail(f"Jaeger did not come back after restart (port {cfg['jaeger']['port']})")

            wl = [str(build_dir / cfg["workload"]["proc"]), "-tput", str(cfg["workload"]["tput"])]
            if stage["runner"] == "target":
                wl += ["-target", target]
            else:
                wl += [f"-{named_flag(target, cfg)}", "100"]
            if cfg["workload"].get("duration"):
                wl += ["-duration", cfg["workload"]["duration"]]
            run(wl, cwd=build_dir, env=env, log=log)

            dest = out_dir / f"traces_{target}.json"
            n = fetch_traces(url, dest)
            counts[target] = n
            say(f"    collected {n} traces -> {dest.name}")
            if n == 0:
                say("    WARNING: zero traces collected for this target")

    return {
        "name": name, "status": "ok",
        "duration_sec": round(time.time() - started, 1),
        "traces": counts,
        "total_traces": sum(counts.values()),
    }


# ----------------------------------------------------------------------------
# publishing
# ----------------------------------------------------------------------------

def collect(cfg: dict, run_dir: Path, stages: list[str]) -> dict:
    """Copy traces and model artifacts out of the working tree into the run.
    """
    wiring = REPO / cfg["wiring_dir"]
    scratch = scratch_traces(cfg["app"])
    artifacts = {}

    wanted = {cfg["stages"][s]["traces"] for s in stages
              if cfg["stages"][s].get("traces")}

    # The baseline is deliberately reused rather than regenerated every run,
    # so carry it over when it wasn't part of this run - but record that it
    # was, so it is never mistaken for freshly collected data.
    carried = []
    baseline_sub = cfg["stages"].get(BASELINE_STAGE, {}).get("traces")
    if baseline_sub and baseline_sub not in wanted and (scratch / baseline_sub).exists():
        wanted.add(baseline_sub)
        carried.append(baseline_sub)

    dest_traces = run_dir / "traces"
    if dest_traces.exists():
        shutil.rmtree(dest_traces)
    copied = []
    for sub in sorted(wanted):
        src = scratch / sub
        if src.exists():
            shutil.copytree(src, dest_traces / sub)
            copied.append(sub)
    if copied:
        artifacts["traces_dir"] = str(dest_traces)
        artifacts["traces_stages"] = copied
        if carried:
            artifacts["traces_carried_over"] = carried

    for fname in ("topology.json", "causal_info.json", "causal_data.csv"):
        src = wiring / fname
        if src.exists():
            shutil.copy(src, run_dir / fname)
            artifacts[fname] = True
    return artifacts


def model_summary(run_dir: Path) -> dict:
    """Lift the fitted coefficients into the manifest.

    Recording these per run is what makes a modelling regression visible as a
    diff between two runs rather than something to be re-derived from traces.
    """
    path = run_dir / "causal_info.json"
    if not path.exists():
        return {}
    try:
        info = json.loads(path.read_text())
    except json.JSONDecodeError:
        return {}
    out = {}
    for svc in info.get("services", []):
        for api in svc.get("apis", []):
            out[api["name"]] = {
                "model": api.get("model"),
                "intercept": api.get("intercept"),
                "mean": api.get("mean"),
                "stderr": api.get("stderr"),
                "err_mean": api.get("err_mean"),
                "err_stddev": api.get("err_stddev"),
                "predecessors": {p["name"]: round(p["coeff"], 6)
                                 for p in (api.get("predecessors") or [])},
            }
    return out


def root_latencies(path: Path) -> list[float]:
    """End-to-end latency per request, in milliseconds.

    Deliberately the root span only - the span with no parent. That needs no
    knowledge of client/server pairing or downstream grouping, so this stays
    independent of whatever the notebook does for its plots.
    """
    try:
        data = json.loads(path.read_text())
    except (OSError, json.JSONDecodeError):
        return []
    out = []
    for trace in data.get("data", []):
        for span in trace.get("spans", []):
            if not any(r.get("refType") == "CHILD_OF" for r in span.get("references", [])):
                out.append(span["duration"] / 1000.0)
    return out


def compute_metrics(cfg: dict, run_dir: Path) -> dict:
    """Per-stage, per-target summary stats plus a distance from the real system."""
    from scipy import stats as sps

    traces = run_dir / "traces"
    baseline_stage = BASELINE_STAGE
    metrics = {"unit": "ms", "basis": "root span (end to end)", "targets": {}}

    for target in cfg["targets"]:
        baseline = root_latencies(traces / baseline_stage / f"traces_{target}.json")
        entry = {}
        for stage in cfg["stages"]:
            sub = cfg["stages"][stage].get("traces")
            if not sub:
                continue
            vals = root_latencies(traces / sub / f"traces_{target}.json")
            if not vals:
                continue
            vals_sorted = sorted(vals)
            row = {
                "n": len(vals),
                "mean": round(statistics.mean(vals), 3),
                "p50": round(statistics.median(vals), 3),
                "p90": round(vals_sorted[min(len(vals) - 1, int(0.90 * len(vals)))], 3),
                "p99": round(vals_sorted[min(len(vals) - 1, int(0.99 * len(vals)))], 3),
            }
            if stage != baseline_stage and baseline:
                ks = sps.ks_2samp(baseline, vals)
                row["ks_stat"] = round(float(ks.statistic), 4)
                row["ks_pvalue"] = float(f"{ks.pvalue:.3e}")
                row["wasserstein"] = round(float(sps.wasserstein_distance(baseline, vals)), 4)
            entry[stage] = row
        metrics["targets"][target] = entry
    return metrics


def render_notebook(cfg: dict, results_root: Path, run_dir: Path, log: Path) -> str:
    """Execute the experiment's notebook headlessly against this run.

    The notebook is left as the single place analysis logic lives; it only has
    to read PALETTE_RUN_DIR to know which run to look at. Running it by hand
    still works exactly as before.
    """
    import nbformat
    from nbclient import NotebookClient

    nb_path = app_root(results_root, cfg) / cfg["analysis"]["notebook"]
    if not nb_path.exists():
        return f"skipped - notebook not found at {nb_path}"

    figures = run_dir / "figures"
    figures.mkdir(exist_ok=True)
    # The notebook reads these three; run by hand with none of them set, it
    # behaves exactly as it always did.
    os.environ.update(
        PALETTE_RUNS_DIR=str(run_dir.parent),   # the runs/ folder
        PALETTE_RUN_ID=run_dir.name,            # analyze just this run
        PALETTE_FIGURE_DIR=str(figures),
        PALETTE_SERVICE=cfg["analysis"]["service"],
        MPLBACKEND="Agg",
    )

    nb = nbformat.read(nb_path, as_version=4)
    try:
        NotebookClient(nb, timeout=1800, kernel_name="python3",
                       resources={"metadata": {"path": str(nb_path.parent)}}).execute()
        nbformat.write(nb, run_dir / "executed.ipynb")
        return "ok"
    except Exception as exc:  # notebook errors should not lose the run
        log.parent.mkdir(parents=True, exist_ok=True)
        log.write_text(f"{type(exc).__name__}: {exc}")
        nbformat.write(nb, run_dir / "executed.ipynb")
        return f"failed - {type(exc).__name__}: {str(exc)[:200]}"


def append_index(results_root: Path, cfg: dict, manifest: dict, metrics: dict) -> Path:
    """One row per run, so the history is readable without opening each folder."""
    index = app_root(results_root, cfg) / "index.csv"
    index.parent.mkdir(parents=True, exist_ok=True)

    first_target = next(iter(metrics.get("targets", {})), None)
    per = metrics.get("targets", {}).get(first_target, {}) if first_target else {}
    row = {
        "run_id": manifest["run_id"],
        "date": manifest["started_utc"][:10],
        "app": cfg["app"],
        "status": manifest["status"],
        "work_mech": manifest["config"].get("work_mech_summary", ""),
        "tput": manifest["config"]["workload"]["tput"],
        "stages": ",".join(manifest["config"]["stages_run"]),
        "sha": (manifest["provenance"]["palette"] or {}).get("sha", ""),
        "dirty": (manifest["provenance"]["palette"] or {}).get("dirty", ""),
        "sample_target": first_target or "",
        "actual_p50": per.get("actual", {}).get("p50", ""),
        "composite_p50": per.get("composite", {}).get("p50", ""),
        "note": (manifest.get("note") or "").splitlines()[0][:120] if manifest.get("note") else "",
    }
    exists = index.exists()
    with index.open("a", newline="") as fh:
        w = csv.DictWriter(fh, fieldnames=list(row))
        if not exists:
            w.writeheader()
        w.writerow(row)
    return index


NOTES_TEMPLATE = """# {run_id}

- **When:** {when}
- **App:** {app}  |  **Stages:** {stages}
- **Palette:** `{sha}`{dirty} on `{branch}`
- **Config:** `{config_file}`

## Notes

{note}

## Observations

_(figures are in ./figures, numbers in metrics.json)_

## Follow-ups

"""


def prompt_note() -> str:
    """Ask for notes up front, so the rest of the run needs nobody present."""
    if not sys.stdin.isatty():
        return ""
    say("\nNotes for this run - what are you testing, what changed since last time?")
    say("(finish with Ctrl-D on a blank line; Ctrl-D straight away to skip)\n")
    try:
        lines = sys.stdin.read()
    except (EOFError, KeyboardInterrupt):
        return ""
    return lines.strip()


# ----------------------------------------------------------------------------
# main
# ----------------------------------------------------------------------------

def new_run_id(cfg: dict, stages: list[str]) -> str:
    """Identify a run by its *config name*, not its app.
    """
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%MZ")
    mechs = sorted({cfg["stages"][s].get("work_mech") for s in stages
                    if cfg["stages"][s].get("work_mech")})
    slug = f"{'-'.join(mechs) or 'nomech'}_tput{cfg['workload']['tput']}"
    return f"{cfg['_name']}__{slug}__{stamp}__{git_info(REPO).get('sha') or 'nogit'}"


def app_root(results_root: Path, cfg: dict) -> Path:
    """Folder for this app inside the results repo.
    """
    return results_root / "Experiments" / cfg.get("results_dir", cfg["app"])


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__,
                                formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("experiment", nargs="?", help="name of a config in analysis/experiments")
    p.add_argument("--stages", help="comma-separated subset to run (default: all)")
    p.add_argument("--tput", type=int, help="override workload throughput")
    p.add_argument("--note", help="run note; skips the interactive prompt")
    p.add_argument("--results-root", type=Path, default=DEFAULT_RESULTS)
    p.add_argument("--reanalyze", metavar="RUN_ID",
                   help="recompute metrics and figures for an existing run ('latest' allowed)")
    p.add_argument("--app", help="app name, required with --reanalyze")
    p.add_argument("--dry-run", action="store_true", help="print the plan without running")
    p.add_argument("--clean", action="store_true",
                   help="remove generated build/codegen artifacts from the wiring dir first "
                        "(equivalent to generate_data.sh's -r)")
    args = p.parse_args()

    results_root = args.results_root.resolve()

    # ---- reanalyze --------------------------------------------------------
    if args.reanalyze:
        if not args.app:
            raise Fail("--reanalyze needs --app (e.g. --app hotelreservation)")
        cfg = load_config(args.experiment or args.app)
        base = app_root(results_root, cfg) / "runs"
        run_dir = (base / args.reanalyze).resolve()
        if not run_dir.exists():
            raise Fail(f"no such run: {run_dir}")
        banner(f"reanalyzing {run_dir.name}")
        metrics = compute_metrics(cfg, run_dir)
        (run_dir / "metrics.json").write_text(json.dumps(metrics, indent=2))
        status = render_notebook(cfg, results_root, run_dir, run_dir / "logs" / "notebook.log")
        say(f"  metrics.json rewritten\n  notebook: {status}")
        return 0

    if not args.experiment:
        p.error("experiment name is required (or use --reanalyze --app ...)")

    cfg = load_config(args.experiment)
    if args.tput:
        cfg["workload"]["tput"] = args.tput

    if args.clean:
        banner(f"cleaning {cfg['wiring_dir']}")
        clean_wiring(cfg, dry_run=args.dry_run)
        # --clean on its own (no other run-affecting flag) is a standalone
        run_requested = args.stages is not None or args.tput is not None or args.note is not None
        if not run_requested:
            return 0

    stages = [s.strip() for s in args.stages.split(",")] if args.stages else list(cfg["stage_order"])
    unknown = [s for s in stages if s not in cfg["stages"]]
    if unknown:
        raise Fail(f"unknown stage(s): {', '.join(unknown)}\n  known: {', '.join(cfg['stages'])}")

    banner(f"{cfg['app']}  |  tput {cfg['workload']['tput']}  |  stages: {', '.join(stages)}")
    warnings = preflight(cfg, results_root)
    for w in warnings:
        say(f"  ! {w}")

    note = args.note if args.note is not None else prompt_note()

    run_id = new_run_id(cfg, stages)
    run_dir = app_root(results_root, cfg) / "runs" / run_id
    if args.dry_run:
        say(f"\n[dry-run] would write to {run_dir}")
        for s in stages:
            say(f"[dry-run] stage {s}: spec={cfg['stages'][s]['spec']}")
        return 0
    run_dir.mkdir(parents=True, exist_ok=True)
    say(f"\nrun: {run_id}\n  -> {run_dir}")

    started = time.time()
    started_utc = datetime.now(timezone.utc).isoformat()
    results: list[dict] = []
    status = "ok"
    try:
        for s in stages:
            results.append(run_stage(s, cfg, args, run_dir))
    except Fail as exc:
        status = "failed"
        say(f"\nFAILED during stage '{s}':\n{exc}")
    except KeyboardInterrupt:
        status = "interrupted"
        say("\ninterrupted")

    banner("publishing")
    artifacts = collect(cfg, run_dir, stages)
    metrics = compute_metrics(cfg, run_dir) if status == "ok" else {}
    if metrics:
        (run_dir / "metrics.json").write_text(json.dumps(metrics, indent=2))

    manifest = {
        "run_id": run_id,
        "status": status,
        "started_utc": started_utc,
        "duration_sec": round(time.time() - started, 1),
        "note": note,
        "provenance": {
            "palette": git_info(REPO),
            "results": git_info(results_root),
            "go": tool_version(["go", "version"]),
            "python": sys.version.split()[0],
            "docker": tool_version(["docker", "--version"]),
            "host": socket.gethostname(),
            "cpus": os.cpu_count(),
        },
        "config": {
            **{k: v for k, v in cfg.items() if not k.startswith("_")},
            "config_file": cfg["_config_file"],
            "stages_run": stages,
            "work_mech_summary": ",".join(sorted(
                {cfg["stages"][s].get("work_mech") for s in stages
                 if cfg["stages"][s].get("work_mech")})),
        },
        "stages": results,
        "artifacts": artifacts,
        "model_summary": model_summary(run_dir),
    }
    (run_dir / "manifest.json").write_text(json.dumps(manifest, indent=2))

    gi = git_info(REPO)
    (run_dir / "notes.md").write_text(NOTES_TEMPLATE.format(
        run_id=run_id, when=started_utc, app=cfg["app"], stages=", ".join(stages),
        sha=gi.get("sha"), dirty=" (dirty)" if gi.get("dirty") else "",
        branch=gi.get("branch"), config_file=cfg["_config_file"],
        note=note or "_(none given at launch)_"))

    nb_status = render_notebook(cfg, results_root, run_dir,
                                run_dir / "logs" / "notebook.log") if status == "ok" else "skipped"
    index = append_index(results_root, cfg, manifest, metrics)

    banner(f"run {status}: {run_id}")
    say(f"  duration : {manifest['duration_sec'] / 60:.1f} min")
    say(f"  figures  : {run_dir / 'figures'}")
    say(f"  notes    : {run_dir / 'notes.md'}   <- fill in whenever")
    say(f"  metrics  : {run_dir / 'metrics.json'}")
    say(f"  index    : {index}")
    say(f"  notebook : {nb_status}")
    for st in results:
        if st.get("total_traces") is not None:
            say(f"    {st['name']:<12} {st['total_traces']:>6} traces")
    return 0 if status == "ok" else 1


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Fail as exc:
        print(f"\nerror: {exc}", file=sys.stderr)
        sys.exit(2)
