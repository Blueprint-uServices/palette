#!/usr/bin/env bash
# Stage timings for DSB hotel, actual system included.
#   usage: scripts/run_timings_dsb.sh <subdir>   env: NOTE, DRY=1
subdir=${1:?usage: $0 <subdir>}
repo=$(cd "$(dirname "$0")/.." && pwd)
analysis=$repo/../palette_results/analysis
note="timings dsb, $(git -C "$repo" branch --show-current)@$(git -C "$repo" rev-parse --short HEAD)${NOTE:+: $NOTE}"
logs=$analysis/../$subdir/logs
mkdir -p "$logs"
log=$logs/dsb_$(date -u +%Y%m%dT%H%M%SZ).log
cd "$analysis" || exit 1

[ -n "$DRY" ] || { docker builder prune -af > /dev/null; docker image prune -f > /dev/null; }
python -u run_experiment.py dsb_hotel --stages actual,process,composite,downscale,composite_downscale --clean --no-copy-traces ${DRY:+--dry-run} \
  --results-subdir "$subdir" --palette-repo "$repo" --note "$note" > "$log" 2>&1
rc=$?
[ -n "$DRY" ] || docker builder prune -af > /dev/null
grep -E '^run:|would write to|timings +:' "$log"
echo "log: $log"
exit $rc
