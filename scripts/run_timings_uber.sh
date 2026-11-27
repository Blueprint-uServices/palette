#!/usr/bin/env bash
# Stage timings for Uber on one dataset: learning ablation, then the workload stages and
# recalibration on the full model.
#   usage: scripts/run_timings_uber.sh <subdir> <trace dir> [label]   env: NOTE, ROUNDS (default 5), DRY=1
subdir=${1:?usage: $0 <subdir> <trace dir> [label]}
traces=${2:?usage: $0 <subdir> <trace dir> [label]}
traces=$(cd "$traces" && pwd) || exit 1
label=${3:-$(basename "$traces")}
repo=$(cd "$(dirname "$0")/.." && pwd)
analysis=$repo/../palette_results/analysis
results=$(mkdir -p "$analysis/../$subdir" && cd "$analysis/../$subdir" && pwd)
note="timings uber $label, $(git -C "$repo" branch --show-current)@$(git -C "$repo" rev-parse --short HEAD)${NOTE:+: $NOTE}"
logs=$results/logs
mkdir -p "$logs"
stamp=$(date -u +%Y%m%dT%H%M%SZ)
log=$logs/uber_${label}_$stamp.log
prune_docker() { [ -n "$DRY" ] || { docker builder prune -af > /dev/null; docker image prune -f > /dev/null; }; }

# process (the full model) runs last of the four: the later stages use its fit
stages=process_base,process_transitions,process_work,process,prune,composite,downscale,composite_downscale
echo "$(date +%T) uber $label: learning ablation and workload ($stages), log $log"
prune_docker
(cd "$analysis" && python -u run_experiment.py uber --stages "$stages" --traces-src "$traces" --clean --no-copy-traces \
   ${DRY:+--dry-run} --results-subdir "$subdir" --palette-repo "$repo" --note "$note") > "$log" 2>&1
rc=$?
grep -E '^run:|would write to|timings +:' "$log"
[ $rc -eq 0 ] || { echo "uber $label: run failed, see $log; recalibration skipped"; prune_docker; exit $rc; }

echo "$(date +%T) uber $label: recalibration, output $results/Uber/recal_$label"
SKIP_FIT=1 ACTUAL=$traces ROUNDS=${ROUNDS:-5} DRY=$DRY "$repo/scripts/run_recalibration.sh" "$results/Uber/recal_$label" composite downscaled \
  > "$logs/uber_${label}_recal_$stamp.log" 2>&1
rc=$?
grep -E 'converged|calibration:|timings:|recalibration/' "$logs/uber_${label}_recal_$stamp.log"
[ $rc -eq 0 ] || echo "uber $label: recalibration failed, see $logs/uber_${label}_recal_$stamp.log"
prune_docker
exit $rc
