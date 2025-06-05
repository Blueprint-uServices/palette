PALETTE_DIR=/local/mstolet/projects/palette
RATE=100

python3 generate_e2e_cdf.py ${PALETTE_DIR}/data/twoservice/ ${PALETTE_DIR}/data/twoservice/cdf_${RATE}.pdf 

echo "100 Requests"
echo "KS TEST SEQUENTIAL"
python3 kstest.py ${PALETTE_DIR}/data/twoservice/traces_original.json ${PALETTE_DIR}/data/twoservice/traces_sequential_${RATE}.json

echo ""
echo "KS TEST CONCURRENT"
python3 kstest.py ${PALETTE_DIR}/data/twoservice/traces_original.json ${PALETTE_DIR}/data/twoservice/traces_concurrent_${RATE}.json

echo ""
echo "KS TEST PFA"
python3 kstest.py ${PALETTE_DIR}/data/twoservice/traces_original.json ${PALETTE_DIR}/data/twoservice/traces_pfa_${RATE}.json

echo ""
echo "KS TEST GCM"
python3 kstest.py ${PALETTE_DIR}/data/twoservice/traces_original.json ${PALETTE_DIR}/data/twoservice/traces_gcm_${RATE}.json