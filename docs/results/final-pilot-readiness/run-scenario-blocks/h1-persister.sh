set -euo pipefail
cd /home/numan/Desktop/HTS
set -a; . ./.env; set +a
export POSTGRES_DB=hts_kga_test HTS_KAFKA_TEST_MODE=1 HTS_KAFKA_TOPIC_PREFIX=hts.test.integ.faz36probe. HTS_REDIS_DB=1 HTS_IDLE_TIMEOUT=5s
CONFIG=configs/smoke.yaml
LOG=/tmp/claude-1000/s/015757130415/scratchpad/rs/block.log
RUN_ID=gecersiz-kimlik
# ---- scripts/run-scenario.sh satır 68-92 (değiştirilmeden) ----
HTS_PERSIST_MODE=records HTS_GROUP="run-records-$RUN_ID" HTS_RUN_ID="$RUN_ID" \
    KAFKA_SASL_USER=svc_records_persister KAFKA_SASL_PASSWORD="${KAFKA_PW_RECORDS:-***}" \
    go run ./cmd/persister >>"$LOG" 2>&1 &
PID_REC=$!
HTS_PERSIST_MODE=groundtruth HTS_GROUP="run-gt-$RUN_ID" HTS_RUN_ID="$RUN_ID" \
    KAFKA_SASL_USER=svc_gt_persister KAFKA_SASL_PASSWORD="${KAFKA_PW_GT:-***}" \
    go run ./cmd/persister >>"$LOG" 2>&1 &
PID_GT=$!
HTS_INTEGRITY_MODE=stream HTS_CONFIG="$CONFIG" HTS_RUN_ID="$RUN_ID" \
    HTS_GROUP="run-integrity-$RUN_ID" \
    KAFKA_SASL_USER=svc_integrity KAFKA_SASL_PASSWORD="${KAFKA_PW_INTEGRITY:-***}" \
    go run ./cmd/integrity >>"$LOG" 2>&1 &
PID_INT=$!
# Her süreç AYRI beklenir (Faz 3.2): `wait p1 p2 p3` yalnızca SONUNCUNUN çıkış
# kodunu döndürür, yani çöken bir persister `set -e`'ye rağmen fark edilmezdi.
# `|| rc=$?` ilk hatada betiği kesmez; böylece üç süreç de biter, sonra karar
# verilir (yetim `go run` süreci kalmaz).
RC_REC=0; RC_GT=0; RC_INT=0
wait $PID_REC || RC_REC=$?
wait $PID_GT || RC_GT=$?
wait $PID_INT || RC_INT=$?
if [ "$RC_REC" -ne 0 ] || [ "$RC_GT" -ne 0 ] || [ "$RC_INT" -ne 0 ]; then
    echo "HATA: akış fazı başarısız (records=$RC_REC groundtruth=$RC_GT integrity=$RC_INT)" | tee -a "$LOG"
    exit 1
fi
echo "BLOK SONRASI DEVAM ETTİ (olmamalı)"
