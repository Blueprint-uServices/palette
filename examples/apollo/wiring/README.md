# Generating GCM workflow

```sh
  go run main.go -w process -o build -trace_dir ../../../analysis/data/apollo/single_calls/sleep60/gen
```

```sh
  go run main.go -w gcm -o gcm-build -work_mech sleep
```

# Running generated GCM workflow

```sh
 cd gcm-build/docker
 cp ../.local.env .env
 docker compose build
 docker compose up -d 
```

## Workload generation (open new terminal)

```sh
 cd gcm-build
 set -a
 . ./.local.env
 ./wlgen/wlgen_proc/wlgen_proc/wlgen_proc
```

NOTE: for wlgen command, set appropriate args
example:
```sh
./wlgen/wlgen_proc/wlgen_proc/wlgen_proc -ServiceAServer_Calls_B 100
```