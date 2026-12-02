#!/usr/bin/env bash
# Recalibrates Uber's static composites: fits the model from the actual traces (process, prune and,
# for the downscaled variant, downscale), then for each variant generates the recalibrate spec and
# runs the generated recalibrator, which deploys the composite and nudges its params round by round.
#
#   usage: ACTUAL=<actual trace dir> scripts/run_recalibration.sh <out dir> [composite] [downscaled]   (default: both)
#   env:   ROUNDS (last round, default 5), DRY=1 (print the commands only), SKIP_FIT=1 (reuse the fit
#          already in examples/uber/wiring), PYTHON (default python; needs dowhy, for the fit and the books)
#
# Per variant, <out dir>/<variant>/ holds round_<k>/ (traces), books_<k>.json, params_<k>.json and
# calibration.json (the params of the round that came closest), plus loop.pdf/png when palette_results is next
# to palette. Setup as in run_exps.sh (go, docker without sudo, protoc, Python env with dowhy).
out=${1:?usage: ACTUAL=<dir> $0 <out dir> [composite] [downscaled]}; shift
variants=${*:-composite downscaled}
: "${ACTUAL:?set ACTUAL to the actual trace dir (e.g. /OS/blueprint/nobackup/uber_traces_crisp)}"
rounds=${ROUNDS:-5}
python=${PYTHON:-python}
repo=$(cd "$(dirname "$0")/.." && pwd)
out=$(mkdir -p "$out" && cd "$out" && pwd)
analysis=$repo/../palette_results/analysis
wiring=$repo/examples/uber/wiring
logs=$out/logs
mkdir -p "$logs"
cd "$wiring" || exit 1
# timings (plugins/palette/timing): the specs record topology and fit, the recalibrator docker_build,
# this script learning (process + prune + downscale, wall time), compile_wiring and codegen
export PALETTE_TIMINGS=$out/timings.jsonl
wiring_bin=$out/.wiring

run() {  # run LOG CMD...: print, or run with output to logs/LOG
  local log=$1; shift
  echo "$(date +%T) $*"
  [ -n "$DRY" ] && return 0
  "$@" >> "$logs/$log.log" 2>&1 || { echo "failed, see $logs/$log.log"; exit 1; }
}
timing() {  # timing PHASE STEP START: append a record to PALETTE_TIMINGS (START from date +%s)
  [ -n "$DRY" ] && return 0
  printf '{"phase": "%s", "step": "%s", "seconds": %d, "start": "%s", "host": "%s", "cpus": %d}\n' "$1" "$2" \
    $(( $(date +%s) - $3 )) "$(date -u -r "$3" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d "@$3" +%Y-%m-%dT%H:%M:%SZ)" \
    "$(hostname)" "$(getconf _NPROCESSORS_ONLN)" >> "$PALETTE_TIMINGS"
}
gen() {  # gen OUT FLAGS...: Blueprint will not write into an existing output. -o first: Go stops
  [ -n "$DRY" ] || rm -rf "$1"  # parsing flags at the first non-flag argument
  local o=$1; shift
  run generate "$wiring_bin" -o "$o" "$@"
}

t0=$(date +%s)  # the wiring program, compiled once, so codegen does not include Go compiling it
run compile go build -o "$wiring_bin" .
timing compile_wiring uber "$t0"

if [ -z "$SKIP_FIT" ]; then
  t0=$(date +%s)  # learning: the whole fit, its topology and fit steps (timed inside) and the I/O between them
  gen build -w process -trace_dirs "$ACTUAL" -topo_file topology.json -causal_data_file causal_data.csv \
    -causal_info_file causal_info.json -filter_report_file trace_filter.json -max_filtered_share 0.5 -fit_gcm=true
  gen prune-build -w prune -pr_topo_in topology.json -pr_topo_out topology_pruned.json -pr_entry_service Service43
  case " $variants " in *" downscaled "*)
    gen downscale-build -w downscale -ds_topo_in topology_pruned.json -ds_topo_out topology_downscaled.json \
      -ds_services 14 -ds_max_apis 300 -ds_entry_service Service43 -ds_causal_data_file causal_data.csv \
      -ds_causal_info_file causal_info_downscaled.json ;;
  esac
  timing learning uber "$t0"
fi

common=(-w recalibrate -entry_service Service43 -recal_targets Service43_Operation102 -recal_tput 5 -recal_duration 5m
        -recal_rounds "$rounds" -work_mech_composite sleep -noise_mech_composite empirical -trace_local_calls)
for v in $variants; do
  t0=$(date +%s)
  case $v in
    composite)  gen "recal_$v" "${common[@]}" -topo_file topology_pruned.json -causal_info_file causal_info.json ;;
    downscaled) gen "recal_$v" "${common[@]}" -topo_file topology_downscaled.json -causal_info_file causal_info_downscaled.json \
                  -trace_intervention ;;
    *) echo "unknown variant: $v"; exit 1 ;;
  esac
  timing codegen "recal_$v" "$t0"
  [ -n "$DRY" ] || { docker builder prune -af > /dev/null; docker image prune -af > /dev/null; }
  run "recalibrator_$v" "./recal_$v/recalibrator/recalibrator" -rounds "$rounds" -python "$python" -out "$out/$v"
  [ -n "$DRY" ] || docker builder prune -af > /dev/null
  if [ -z "$DRY" ] && [ -f "$analysis/plot_loop.py" ]; then
    labels=()
    for d in "$out/$v"/round_*; do labels+=("$(basename "$d" | sed 's/^round_//')=$d"); done
    (cd "$analysis" && "$python" plot_loop.py "$out/$v/loop" --actual "$ACTUAL" \
       --recalibrator "$wiring/recal_$v/recalibrator" --rounds "${labels[@]}") >> "$logs/plot_$v.log" 2>&1 \
      && echo "$(date +%T) $v: plot in $out/$v/loop.png" || echo "$v: plot failed, see $logs/plot_$v.log"
  fi
  echo "$(date +%T) $v: $(grep -h 'converged\|calibration:' "$logs/recalibrator_$v.log" 2>/dev/null | tail -2 | tr '\n' ' ')"
done
[ -n "$DRY" ] || rm -f "$wiring_bin"
# timings summary: seconds per phase and per step (rounds with their parts) -> timings_summary.json
[ -n "$DRY" ] || [ ! -f "$PALETTE_TIMINGS" ] || "$python" - "$PALETTE_TIMINGS" "$out/timings_summary.json" <<'PY'
import json, sys
def hms(s):  # for reading: seconds stay seconds in the JSON
    s = float(s)
    if s < 60:
        return f"{s:.1f} s"
    m, sec = divmod(round(s), 60)
    return f"{m}m {sec:02d}s" if m < 60 else f"{m // 60}h {m % 60:02d}m"
recs = [json.loads(l) for l in open(sys.argv[1]) if l.strip()]
phases, steps = {}, {}
for r in recs:
    if r["step"].rsplit("/", 1)[-1] != "total":  # a total already sums its rounds
        phases[r["phase"]] = round(phases.get(r["phase"], 0) + r["seconds"], 3)
    steps[f'{r["phase"]}/{r["step"]}'] = {"seconds": round(r["seconds"], 3), **({"detail": r["detail"]} if r.get("detail") else {})}
json.dump({"phases": phases, "steps": steps}, open(sys.argv[2], "w"), indent=1)
print("timings: " + ", ".join(f"{p} {hms(s)}" for p, s in phases.items()))
for k, v in steps.items():
    if k.startswith("recalibration/"):
        parts = ", ".join(f"{p} {hms(x)}" for p, x in v.get("detail", {}).items()
                          if p in ("deploy", "workload", "collect", "nudge", "stop"))
        print(f"  {k}: {hms(v['seconds'])}" + (f" ({parts})" if parts else ""))
PY
