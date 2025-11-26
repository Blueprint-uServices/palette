#!/bin/bash

RUN_A=0 #actual
RUN_G=0 #gcm
RUN_P=0 #pfa
RUN_C=0 #do cleanup

# Parse flags
while getopts "agpc" opt; do
  case "$opt" in
    a) RUN_A=1 ;;
    g) RUN_G=1 ;;
    p) RUN_P=1 ;;
    c) RUN_C=1 ;;
  esac
done

# List of targets
TARGETS=(
  "RunSingle_Downstream"
  "RunMultiple_MuEx_Downstream"
  "RunMultiple_Conc_Downstream"
  "RunMultiple_Serial_Downstream"
)

DOCKER_DIR="docker"  # adjust if needed

# wlgen_proc path
WLGEN_PROC="./wlgen/wlgen_proc/wlgen_proc/wlgen_proc"
# Jaeger API endpoint
JAEGER_API="http://localhost:12346/api/traces?service=unknown_service:servicea_proc&prettyPrint=true&limit=10000"

# Directory to save traces
OUTPUT_DIR="../../../../analysis/apollo/data/traces/sleep_a200b100c50d25_p50_I"

# Throughput value
TPUT=15

cd ../../examples/apollo/wiring

if [ "$RUN_C" -eq 1 ]; then

echo "PWD = $(pwd)"
ls -a

#ADJUSTED_OUTPUT_DIR="${OUTPUT_DIR#../}"
#
#rm -rf "$ADJUSTED_OUTPUT_DIR"
#mkdir -p "$ADJUSTED_OUTPUT_DIR"

rm -rf build
rm -rf gcm-build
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

if [ "$RUN_A" -eq 1 ]; then

go run main.go -w default -o build

cd build

cd docker

cp ../.local.env .env

docker compose build

docker compose up -d

cd ..

set -a

. ./.local.env

for TARGET in "${TARGETS[@]}"; do
    echo "=============================="
    echo "Running target: $TARGET"

    # Step 1: cd into Docker directory and restart Jaeger container using Docker Compose
    echo "Restarting Jaeger container using Docker Compose..."
    pushd "$DOCKER_DIR" > /dev/null
    cp ../.local.env .env
    docker-compose restart jaeger_ctr
    popd > /dev/null

    # Step 2: wait 10 seconds for Jaeger to be ready
    echo "Waiting 10 seconds for Jaeger to be ready..."
    sleep 10

    # Step 3: run wlgen_proc
    echo "Running workload generator for $TARGET..."
    $WLGEN_PROC -tput $TPUT -target "$TARGET"

    # Step 4: download traces from Jaeger
    OUTPUT_FILE="${OUTPUT_DIR}/traces_${TARGET}.json"
    echo "Downloading traces to $OUTPUT_FILE..."
    curl -s "$JAEGER_API" -o "$OUTPUT_FILE"

    echo "Finished target: $TARGET"
    echo "=============================="
    echo
done

cd docker

docker compose stop
docker compose rm -f

cd ../../

fi

if { [ "$RUN_G" -eq 1 ] || [ "$RUN_P" -eq 1 ]; } && [ "$RUN_C" -eq 1 ]; then
    go run main.go -w process -o process-build -trace_dir "${OUTPUT_DIR#../}"
fi

# GCM Workflow

if [ "$RUN_G" -eq 1 ]; then

echo "PWD = $(pwd)"
ls -a

go run main.go -w process -o process-build -trace_dir "${OUTPUT_DIR#../}"

go run main.go -w gcm -o gcm-build -work_mech sleep

cd ./gcm-build

cd ./docker

cp ../.local.env .env

docker compose build

docker compose up -d

cd ..

set -a

. ./.local.env

GCM_DIR="$OUTPUT_DIR/gcm"
mkdir -p "$GCM_DIR"

for TARGET in "${TARGETS[@]}"; do
    echo "=============================="
    echo "Running target: $TARGET"

    # Step 1: cd into Docker directory and restart Jaeger container using Docker Compose
    echo "Restarting Jaeger container using Docker Compose..."
    pushd "$DOCKER_DIR" > /dev/null
    cp ../.local.env .env
    docker-compose restart jaeger_ctr
    popd > /dev/null

    # Step 2: wait 10 seconds for Jaeger to be ready
    echo "Waiting 10 seconds for Jaeger to be ready..."
    sleep 10

    FLAG_NAME=$(echo "$TARGET" | sed 's/^Run/ServiceAServer_/')

    # Step 3: run wlgen_proc
    echo "Running workload generator for $TARGET..."
    $WLGEN_PROC -tput $TPUT -"${FLAG_NAME}" 100

    # Step 4: download traces from Jaeger
    OUTPUT_FILE="${GCM_DIR}/traces_${TARGET}.json"
    echo "Downloading traces to $OUTPUT_FILE..."
    curl -s "$JAEGER_API" -o "$OUTPUT_FILE"

    echo "Finished target: $TARGET"
    echo "=============================="
    echo
done

cd docker

docker compose stop
docker compose rm -f

cd ../../

fi

# PFA Workflow
if [ "$RUN_P" -eq 1 ]; then

echo "PWD = $(pwd)"
ls -a

go run main.go -w pfa -o pfa-build -work_mech_pfa sleep

cd ./pfa-build

cd ./docker

cp ../.local.env .env

docker compose build

docker compose up -d

cd ..

set -a

. ./.local.env

PFA_DIR="$OUTPUT_DIR/pfa"
mkdir -p "$PFA_DIR"

for TARGET in "${TARGETS[@]}"; do
    echo "=============================="
    echo "Running target: $TARGET"

    # Step 1: cd into Docker directory and restart Jaeger container using Docker Compose
    echo "Restarting Jaeger container using Docker Compose..."
    pushd "$DOCKER_DIR" > /dev/null
    cp ../.local.env .env
    docker-compose restart jaeger_ctr
    popd > /dev/null

    # Step 2: wait 10 seconds for Jaeger to be ready
    echo "Waiting 10 seconds for Jaeger to be ready..."
    sleep 10

    FLAG_NAME=$(echo "$TARGET" | sed 's/^Run/ServiceAServer_/')

    # Step 3: run wlgen_proc
    echo "Running workload generator for $TARGET..."
    $WLGEN_PROC -tput $TPUT -"${FLAG_NAME}" 100

    # Step 4: download traces from Jaeger
    OUTPUT_FILE="${PFA_DIR}/traces_${TARGET}.json"
    echo "Downloading traces to $OUTPUT_FILE..."
    curl -s "$JAEGER_API" -o "$OUTPUT_FILE"

    echo "Finished target: $TARGET"
    echo "=============================="
    echo
done

cd docker

docker compose stop
docker compose rm -f

fi
