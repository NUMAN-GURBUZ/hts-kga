set -euo pipefail
cd /home/numan/Desktop/HTS
set -a; . ./.env; set +a
export POSTGRES_DB=hts_kga_test
LOG=/tmp/claude-1000/s/015757130415/scratchpad/rs/block2.log
RUN_ID=c120433f-adec-41c8-adcd-c1ee69315203
# ---- scripts/run-scenario.sh satır 119-130 (değiştirilmeden) ----
echo "→ bütünlük denetimi" | tee -a "$LOG"
PGPASSWORD="$POSTGRES_PASSWORD" psql -h localhost -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
    -c "SELECT * FROM verify_integrity('$RUN_ID');" 2>&1 | tee -a "$LOG"

# Tablo yalnızca YAZDIRILIYORDU (Faz 3.2): FAIL satırı olsa da betik "✅"
# ile bitiyordu. FAIL varsa koşu başarılı sayılmaz; WARN/SKIP günlükte kalır.
N_FAIL=$(PGPASSWORD="$POSTGRES_PASSWORD" psql -h localhost -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
    -v ON_ERROR_STOP=1 -tAc "SELECT count(*) FROM verify_integrity('$RUN_ID') WHERE status = 'FAIL';")
if [ "$N_FAIL" != "0" ]; then
    echo "HATA: verify_integrity $N_FAIL FAIL satırı döndürdü (run_id=$RUN_ID)" | tee -a "$LOG"
    exit 1
fi
echo "BLOK SONRASI DEVAM ETTİ"
