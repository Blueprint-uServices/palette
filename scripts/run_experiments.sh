PALETTE_DIR=/local/mstolet/projects/palette
RATE=100

cd ${PALETTE_DIR}/examples/twoservice/wiring/build_gcm/docker
cp ../.local.env .env
sudo docker compose build
sudo docker compose up -d
sleep 2
cd ../
set -a
. ./.local.env
./wlgen/wlgen_proc/wlgen_proc/wlgen_proc -ServiceAServer_Foo 100 -tput ${RATE}
curl -s 'http://localhost:12346/api/traces?service=unknown_service:servicea_proc&prettyPrint=true&limit=10000' -o traces_gcm_${RATE}.json
cp traces_gcm_${RATE}.json /local/mstolet/projects/palette/data/twoservice/traces_gcm_${RATE}.json
cp stats.csv /local/mstolet/projects/palette/data/twoservice/stats_gcm_${RATE}.csv
cd docker
sudo docker compose down

cd ${PALETTE_DIR}/examples/twoservice/wiring/build_sequential/docker
cp ../.local.env .env
sudo docker compose build
sudo docker compose up -d
sleep 2
cd ../
set -a
. ./.local.env
./wlgen/wlgen_proc/wlgen_proc/wlgen_proc -ServiceAServer_Foo 100 -tput ${RATE}
curl -s 'http://localhost:12346/api/traces?service=unknown_service:servicea_proc&prettyPrint=true&limit=10000' -o traces_sequential_${RATE}.json
cp traces_sequential_${RATE}.json /local/mstolet/projects/palette/data/twoservice/traces_sequential_${RATE}.json
cp stats.csv /local/mstolet/projects/palette/data/twoservice/stats_sequential_${RATE}.csv
cd docker
sudo docker compose down

cd ${PALETTE_DIR}/examples/twoservice/wiring/build_concurrent/docker
cp ../.local.env .env
sudo docker compose build
sudo docker compose up -d
sleep 2
cd ../
set -a
. ./.local.env
./wlgen/wlgen_proc/wlgen_proc/wlgen_proc -ServiceAServer_Foo 100 -tput ${RATE}
curl -s 'http://localhost:12346/api/traces?service=unknown_service:servicea_proc&prettyPrint=true&limit=10000' -o traces_concurrent_${RATE}.json
cp traces_concurrent_${RATE}.json /local/mstolet/projects/palette/data/twoservice/traces_concurrent_${RATE}.json
cp stats.csv /local/mstolet/projects/palette/data/twoservice/stats_concurrent_${RATE}.csv
cd docker
sudo docker compose down

cd ${PALETTE_DIR}/examples/twoservice/wiring/build_pfa/docker
cp ../.local.env .env
sudo docker compose build
sudo docker compose up -d
sleep 2
cd ../
set -a
. ./.local.env
./wlgen/wlgen_proc/wlgen_proc/wlgen_proc -ServiceAServer_Foo 100 -tput ${RATE}
curl -s 'http://localhost:12346/api/traces?service=unknown_service:servicea_proc&prettyPrint=true&limit=10000' -o traces_pfa_${RATE}.json
cp traces_pfa_${RATE}.json /local/mstolet/projects/palette/data/twoservice/traces_pfa_${RATE}.json
cp stats.csv /local/mstolet/projects/palette/data/twoservice/stats_pfa_${RATE}.csv
cd docker
sudo docker compose down

