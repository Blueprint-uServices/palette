#!/usr/bin/env bash
# Latency injection: the real system with and without the injected delays, the fit, recalibration,
# then the calibrated static composite with and without them; the last run's figures draw them all.
#   usage: scripts/run_latency.sh hotel|apollo <subdir>   env: NOTE, ROUNDS (hotel 5, apollo 3), DRY=1
app=${1:?usage: $0 hotel|apollo <subdir>}
subdir=${2:?usage: $0 hotel|apollo <subdir>}
case $app in
  hotel)  exp=dsb_hotel_latency_injection wiring_dir=hotelreservation rounds=${ROUNDS:-5}
          actual=actual,actual_latency palette=composite_recal,composite_recal_latency ;;
  apollo) exp=apollo_latency_injection wiring_dir=apollo rounds=${ROUNDS:-3}
          actual=actual,actual_b50,actual_d25,actual_d50,actual_d75,actual_d100,actual_d150
          palette=composite_recal,composite_recal_b50,composite_recal_d25,composite_recal_d50,composite_recal_d75,composite_recal_d100,composite_recal_d150 ;;
  *) echo "unknown app: $app"; exit 1 ;;
esac
repo=$(cd "$(dirname "$0")/.." && pwd)
analysis=$repo/../palette_results/analysis
results=$(mkdir -p "$analysis/../$subdir" && cd "$analysis/../$subdir" && pwd)
wiring=$repo/examples/$wiring_dir/wiring
note="latency $app, $(git -C "$repo" branch --show-current)@$(git -C "$repo" rev-parse --short HEAD)${NOTE:+: $NOTE}"
stamp=$(date -u +%Y%m%dT%H%M%SZ)
logs=$results/logs
mkdir -p "$logs"
prune_docker() { [ -n "$DRY" ] || { docker builder prune -af > /dev/null; docker image prune -f > /dev/null; }; }
step() {  # step LOG CMD...: run with output to logs/LOG, stop on failure
  local log=$logs/$1; shift
  echo "$(date +%T) $*" | cut -c1-200
  "$@" > "$log" 2>&1 || { echo "failed, see $log"; prune_docker; exit 1; }
}
experiment() {  # experiment LOG STAGES [ARGS...]
  local log=$1 stages=$2; shift 2
  step "$log" bash -c 'cd "$0" && python -u run_experiment.py "$@"' "$analysis" "$exp" --stages "$stages" --no-copy-traces \
    ${DRY:+--dry-run} --results-subdir "$subdir" --palette-repo "$repo" --note "$note" "$@"
  grep -hE '^run:|would write to' "$logs/$log"
}

prune_docker
experiment "${app}_latency_actual_$stamp.log" "$actual,process" --clean

recal=(-w recalibrate -work_mech_composite sleep -noise_mech_composite empirical -recal_rounds "$rounds")
if [ -n "$DRY" ]; then
  echo "[dry-run] cd $wiring && wiring -o recal ${recal[*]} && ./recal/recalibrator/recalibrator -rounds $rounds"
else
  prune_docker
  step "${app}_latency_compile_$stamp.log" bash -c "cd '$wiring' && rm -rf recal && go build -o '$logs/wiring' ."
  step "${app}_latency_recal_gen_$stamp.log" bash -c 'cd "$0" && "$1" -o recal "${@:2}"' "$wiring" "$logs/wiring" "${recal[@]}"
  rm -f "$logs/wiring"
  step "${app}_latency_recal_$stamp.log" bash -c "cd '$wiring' && ./recal/recalibrator/recalibrator -rounds $rounds -python python"
  [ -f "$wiring/recal/recalibration/calibration.json" ] || { echo "no calibration.json, see $logs/${app}_latency_recal_$stamp.log"; exit 1; }
  grep -hE 'converged|calibration' "$logs/${app}_latency_recal_$stamp.log" | tail -2
fi

prune_docker
experiment "${app}_latency_palette_$stamp.log" "$palette"
grep -hE '^ +figures' "$logs/${app}_latency_palette_$stamp.log"
prune_docker
