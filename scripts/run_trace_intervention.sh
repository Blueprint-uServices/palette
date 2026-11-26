#!/usr/bin/env bash
# Runs the trace intervention experiments (experiments/<app>_trace_intervention.toml) and
# draws their structure figures into each run's structure/. Uber compares two datasets: its actual
# traces as the topology sees them (wiring spec sanitize: clock skew corrected, unusable traces and
# FOLLOWS_FROM-only spans left out, into the run's traces/sanitized/) against the downscaled
# composite with trace intervention and local calls.
#
#   usage: scripts/run_trace_intervention.sh <subdir> [dsb] [uber]   (default: both)
#   NOTE=text adds to each run's note; DRY=1 only prints the plan. Setup as in run_exps.sh.
subdir=${1:?usage: $0 <subdir> [dsb] [uber]}; shift
apps=${*:-dsb uber}
repo=$(cd "$(dirname "$0")/.." && pwd)
analysis=$repo/../palette_results/analysis
note="$(git -C "$repo" branch --show-current)@$(git -C "$repo" rev-parse --short HEAD)${NOTE:+: $NOTE}"
logs=$analysis/../$subdir/logs
mkdir -p "$logs"
cd "$analysis" || exit 1

failed=()
for app in $apps; do
  case $app in
    dsb)  exp=dsb_hotel_trace_intervention results=DSBHotel
          stages=process,downscale,composite,composite_downscale,composite_downscale_ti
          refs="composite=composite_ti_ref" variants="" figs="" ;;
    uber) exp=uber_trace_intervention results=Uber
          stages=process,prune,downscale,composite_downscale_ti_lc
          refs="" variants="local=composite_downscale_ti_lc" figs="--no-trees" ;;
    *) echo "unknown app: $app"; failed+=("$app"); continue ;;
  esac
  log=$logs/${app}_$(date -u +%Y%m%dT%H%M%SZ).log
  [ -n "$DRY" ] || { docker builder prune -af > /dev/null; docker image prune -f > /dev/null; }
  python -u run_experiment.py "$exp" --stages "$stages" --clean --no-copy-traces ${DRY:+--dry-run} \
    --results-subdir "$subdir" --palette-repo "$repo" --note "$note" > "$log" 2>&1 \
    || { failed+=("$app"); echo "$app: failed, see $log"; continue; }
  echo "$app: $(grep -m1 -E '^run:|would write to' "$log")"
  [ -n "$DRY" ] && continue

  run=$analysis/../$subdir/$results/runs/$(grep -m1 '^run:' "$log" | awk '{print $2}')
  t=$run/traces
  # actual is not copied into the run (--no-copy-traces); the manifest says where it is
  actual=$(python -c "import json, sys; a = json.load(open(sys.argv[1]))['artifacts']; print(','.join(a.get('traces_baseline_src') or [sys.argv[2]]))" \
           "$run/manifest.json" "$t/actual")
  if [ "$app" = uber ]; then
    # the actual traces as process parses them, for comparing against
    rm -rf "$run/sanitize-build"
    (cd "$repo/examples/uber/wiring" && go run main.go -w sanitize -o "$run/sanitize-build" \
       -trace_dirs "$actual" -sanitized_dir "$t/sanitized") >> "$log" 2>&1 \
      || { failed+=("$app sanitize"); echo "$app: sanitize failed, see $log"; continue; }
    rm -rf "$run/sanitize-build"
    actual=$(echo "$actual" | tr ',' '\n' | while read -r d; do printf '%s,' "$t/sanitized/$(basename "$d")"; done)
    actual=${actual%,}
    args=(--reference "actual=$actual")
  else
    args=(--reference "actual=$actual")
    for r in $refs; do args+=(--reference "${r%%=*}=$t/${r#*=}"); done
    args+=(--off "$t/composite_downscale_ti_off" --on "$t/composite_downscale_ti_on")
  fi
  for v in $variants; do args+=(--variant "${v%%=*}=$t/${v#*=}"); done
  python -u compare_structure.py "${args[@]}" --out "$run/structure" --no-reports $figs >> "$log" 2>&1 \
    && echo "$app: figures in $run/structure" \
    || { failed+=("$app figures"); echo "$app: figures failed, see $log"; }
done
echo "results: $(cd "$analysis/.." && pwd)/$subdir/<App>/index.csv"
[ ${#failed[@]} -eq 0 ] || { echo "failed: ${failed[*]} (logs in $logs)"; exit 1; }
