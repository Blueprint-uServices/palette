#!/bin/bash

##### Configuration #####

# List of targets (APIS) to run workload generator against.
# The workload generator will be invoked with the flag corresponding
# to the target name, e.g., for "RunSingle_Downstream", the flag will be "-RunSingle_Downstream".
TARGETS=(
  "RunSingle_Downstream"
  "RunMultiple_MuEx_Downstream"
  "RunMultiple_Conc_Downstream"
  "RunMultiple_Serial_Downstream"
)

# Directory with tracing data. Traces of actual implementation are expected to be
# present on the root of the path, while generated traces will be stored in subdirectories
# named after the workflow type (gcm, pfa, concurrent, sequential).
TRACE_DIR="../../../analysis/apollo/data/experiments/sleep_a200b100c50d25_p100_I/traces"

DOCKER_DIR="docker"

#### Jaeger Configuration ####
ROOT_SERVICE="unknown_service:servicea_proc" # root service name for Jaeger API query
JAEGER_API="http://localhost:12346/api/traces?service=${ROOT_SERVICE}&prettyPrint=true&limit=10000"

#### Workload generator configuration ####
WLGEN_PROC="./wlgen/wlgen_proc/wlgen_proc/wlgen_proc" ## Workload generator executable path
TPUT=15 # Throughput value for workload generator

#########################


RUN_A=0 #actual
RUN_C=0 #concurrent only
RUN_S=0 #sequential only
RUN_G=0 #gcm
RUN_P=0 #pfa
RUN_V=0 #pfa + gcm
RUN_R=0 #do cleanup

# Parse flags
while getopts "agpcsrv" opt; do
  case "$opt" in
    a) RUN_A=1 ;;
    g) RUN_G=1 ;;
    p) RUN_P=1 ;;
    r) RUN_R=1 ;;
    c) RUN_C=1 ;;
    s) RUN_S=1 ;;
    v) RUN_V=1 ;;
  esac
done

cd ../../examples/apollo/wiring

if [ "$RUN_R" -eq 1 ]; then

  echo "PWD = $(pwd)"
  ls -a

  rm -rf build
  rm -rf gcm-build
  rm -rf composite
  rm -rf conc-build
  rm -rf seq-build
  rm -rf process-build
  rm -rf causal_data.csv
  rm -rf causal_info.json
  rm -rf output.csv
  rm -rf topology.json
  rm -rf pfa-build
  rm -rf workflow
  rm -rf workloadgen
  rm -rf bmark.csv

fi

echo "Press Enter to start..."
read  # waits for user to press Enter

run_target_default() {
    local target="$1"

    echo "Running workload generator for $target..."
    "$WLGEN_PROC" -tput "$TPUT" -target "$target"
}

run_target_servicea() {
    local target="$1"

    FLAG_NAME=$(echo "$target" | sed 's/^Run/ServiceAServer_/')
    ls -l
    echo "Running workload generator for $target..."
    "$WLGEN_PROC" -tput "$TPUT" -"${FLAG_NAME}" 100
}

run_workflow() {
    local build_dir="$1"
    local trace_dir="../$2"
    local runner="$3"
    shift 3

    go run main.go "$@"

    cd "$build_dir" || exit 1

    cd docker || exit 1
    cp ../.local.env .env
    docker compose build
    docker compose up -d

    cd ..
    set -a
    . ./.local.env

    mkdir -p "$trace_dir"

    for TARGET in "${TARGETS[@]}"; do
        echo "=============================="
        echo "Running target: $TARGET"

        pushd "$DOCKER_DIR" >/dev/null
        cp ../.local.env .env
        docker compose restart jaeger_ctr
        popd >/dev/null

        sleep 10

        "$runner" "$TARGET"

        OUTPUT_FILE="${trace_dir}/traces_${TARGET}.json"

        echo ${OUTPUT_FILE}

        curl -s "$JAEGER_API" -o "$OUTPUT_FILE"

        echo "Finished target: $TARGET"
        echo "=============================="
        echo
    done

    cd docker || exit 1
    docker compose stop
    docker compose rm -f

    cd ../..
}


if [ "$RUN_A" -eq 1 ]; then
    run_workflow \
        build \
        "$TRACE_DIR" \
        run_target_default \
        -w default -o build
fi

if { [ "${RUN_G:-0}" -eq 1 ] || \
     [ "${RUN_C:-0}" -eq 1 ] || \
     [ "${RUN_S:-0}" -eq 1 ] || \
     [ "${RUN_V:-0}" -eq 1 ] || \
     [ "${RUN_P:-0}" -eq 1 ]; } && \
     [ "${RUN_R:-0}" -eq 1 ]; then

    go run main.go -w process -o process-build -trace_dir "${TRACE_DIR}/actual"
fi


if [ "$RUN_G" -eq 1 ]; then
    run_workflow \
        gcm-build \
        "$TRACE_DIR/gcm" \
        run_target_servicea \
        -w gcm -o gcm-build -work_mech sleep
fi

if [ "$RUN_P" -eq 1 ]; then
    run_workflow \
        pfa-build \
        "$TRACE_DIR/pfa" \
        run_target_servicea \
        -w pfa -o pfa-build -work_mech_pfa sleep
fi

if [ "$RUN_C" -eq 1 ]; then
    run_workflow \
        conc-build \
        "$TRACE_DIR/concurrent" \
        run_target_servicea \
        -w concurrent -o conc-build -work_mech_conc sleep
fi

if [ "$RUN_S" -eq 1 ]; then
    run_workflow \
        seq-build \
        "$TRACE_DIR/sequential" \
        run_target_servicea \
        -w sequential -o seq-build -work_mech_seq sleep
fi

if [ "$RUN_V" -eq 1 ]; then
    run_workflow \
        composite \
        "$TRACE_DIR/composite" \
        run_target_servicea \
        -w composite -o composite -work_mech_composite sleep
fi