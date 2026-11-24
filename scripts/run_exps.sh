#!/usr/bin/env bash
# Runs the fidelity experiments for Apollo, Uber and DSB hotel on this checkout,
# filing each run under <palette_results>/<subdir>/<App>/runs/.
#
#   usage: scripts/run_exps.sh <subdir> [apollo] [uber] [dsb]   (default: all three)
#   e.g.:  NOTE="first state-level run" nohup scripts/run_exps.sh state_level_models > run.log 2>&1 &
#
#   NOTE=text   added to every run's note, after branch@sha
#   REPEATS=n   extra runs of each app, for a noise band (default 0: one run each)
#   DRY=1       print each command run_experiment.py would run, without running it
#
# Setup, once per machine:
#   - palette_results cloned next to this repo
#   - go.work (keep it uncommitted): to build against a local blueprint checkout
#     instead of the versions pinned in each wiring's go.mod, add its modules to
#     `use`, as paths relative to this repo, e.g. with blueprint next to it:
#         ../blueprint/blueprint
#         ../blueprint/plugins
#         ../blueprint/runtime      (only if your blueprint changes it)
#     and add ./examples/apollo/{wiring,workflow,workloadgen} for Apollo
#   - go 1.25, protoc + protoc-gen-go(-grpc), docker usable without sudo, and the
#     python env with dowhy activated (the pipeline calls `python`)
#   - actual traces, which every run is scored against and this script never records:
#       uber:        the recorded dump at palette_results/analysis/uber/data/traces/actual,
#                    or set traces_src in palette_results/analysis/experiments/uber.toml
#       apollo, dsb: from palette_results/analysis, deploy the real systems once
#                    (DSB's needs a blueprint that sets span.kind tags):
#                    python run_experiment.py apollo    --stages actual --results-subdir baselines --no-copy-traces --note baseline
#                    python run_experiment.py dsb_hotel --stages actual --results-subdir baselines --no-copy-traces --note baseline
subdir=${1:?usage: $0 <subdir> [apollo] [uber] [dsb]}; shift
apps=${*:-apollo uber dsb}
repo=$(cd "$(dirname "$0")/.." && pwd)
analysis=$repo/../palette_results/analysis
note="$(git -C "$repo" branch --show-current)@$(git -C "$repo" rev-parse --short HEAD)${NOTE:+: $NOTE}"
logs=$analysis/../$subdir/logs
mkdir -p "$logs"
cd "$analysis" || exit 1

failed=()
for app in $apps; do
  case $app in   # apollo compares API- and state-level models; uber and dsb, original and downscaled topologies
    apollo) exp=apollo    stages=process,composite,composite_states ;;
    uber)   exp=uber      stages=process,prune,composite,downscale,composite_downscale ;;
    dsb)    exp=dsb_hotel stages=process,composite,downscale,composite_downscale ;;
    *) echo "unknown app: $app"; failed+=("$app"); continue ;;
  esac
  for i in $(seq 0 "${REPEATS:-0}"); do
    log=$logs/${app}_$(date -u +%Y%m%dT%H%M%SZ).log
    # builds fill the disk: start each run from an empty build cache and no dangling images
    [ -n "$DRY" ] || { docker builder prune -af > /dev/null; docker image prune -f > /dev/null; }
    python -u run_experiment.py "$exp" --stages "$stages" --clean --no-copy-traces ${DRY:+--dry-run} \
      --results-subdir "$subdir" --palette-repo "$repo" --note "$note" > "$log" 2>&1 \
      || failed+=("$app#$i")
    echo "$app #$i: $(grep -m1 -E '^run:|would write to' "$log" || echo "no run, see $log")"
  done
done
echo "results: $(cd "$analysis/.." && pwd)/$subdir/<App>/index.csv"
[ ${#failed[@]} -eq 0 ] || { echo "failed: ${failed[*]} (logs in $logs)"; exit 1; }
