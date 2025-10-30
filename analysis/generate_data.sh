#!/bin/bash

DOCKER_DIR="docker"  # adjust if needed

cd ../examples/apollo/wiring

rm -rf build

go run main.go -w default -o build

cd build

cd docker

cp ../.local.env .env

docker compose build

docker compose up -d

cd ..

set -a

. ./.local.env

# List of targets
TARGETS=(
  "RunCalls_B"
  "RunCalls_B_Then_Calls_C"
  "RunCalls_B_And_Calls_C_Conc"
  "RunCalls_B_Which_Calls_C"
  "RunCalls_B_Which_Calls_C_Which_Calls_D"
)

# wlgen_proc path
WLGEN_PROC="./wlgen/wlgen_proc/wlgen_proc/wlgen_proc"
# Jaeger API endpoint
JAEGER_API="http://localhost:12346/api/traces?service=unknown_service:servicea_proc&prettyPrint=true&limit=10000"

# Directory to save traces
OUTPUT_DIR="../../../../analysis/data/apollo/single_calls/sleep100"
mkdir -p "$OUTPUT_DIR"

# Throughput value
TPUT=15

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