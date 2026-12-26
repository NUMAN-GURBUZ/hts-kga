#!/usr/bin/env bash
# HTS-KGA küçük final deney seti — TEK koşu.   run-one.sh <A|C> <101..105> [--check]
#   --recover-calibration : yalnız FAILED ve kalibrasyon manifesti OLMAYAN koşu; aynı run_id,
#             yeniden simülasyon yok, ilk deneme kayıtları *attempt1* olarak korunur.
# v2 (2026-12-25): kalibrasyondan önce ANALYZE hts_records, ground_truth (yalnız planlayıcı istatistiği).
#   --check : yalnız ön kontroller; hiçbir deney başlatmaz, sonuç dizini oluşturmaz.
# İlk hatada durur; yeniden denemez; PostgreSQL/Kafka/Redis verisi SİLMEZ.
# Yalnız approved-runs.txt içindeki koşuları çalıştırır.
set -uo pipefail
SCEN="${1:?senaryo}"; SEED="${2:?seed}"; MODE="${3:-}"
case "$SCEN" in A) LBL=urban_ta;; C) LBL=rural_ta;; *) echo "senaryo A veya C olmalı"; exit 2;; esac
case "$SEED" in 101|102|103|104|105) ;; *) echo "seed 101-105 olmalı"; exit 2;; esac
H=/home/numan/hts-small; REPO=/home/numan/Desktop/HTS; OUT=$REPO/docs/results/small-final
EXPECT_CODEID=dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597
PREFIX=hts.matrix20.
KEY="$SCEN-s$SEED"; RD=$OUT/runs/$KEY; LOG=$OUT/state-log.tsv; RUN_ID=""
CFG=$H/configs/${LBL}-s${SEED}.yaml
grep -qx "$SCEN $SEED" "$H/approved-runs.txt" || { echo "$KEY onaylı değil"; exit 2; }
cd "$REPO"; set -a; . ./.env; set +a
export PGPASSWORD="$POSTGRES_PASSWORD" HTS_KAFKA_TOPIC_PREFIX="$PREFIX"
unset HTS_ALLOW_CROSS_RUN_CALIBRATION HTS_ALLOW_SMALL_VAL_SAMPLE HTS_CALIBRATE
q(){ psql -h localhost -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -tAX -c "$1"; }
k(){ docker exec hts-kafka /opt/kafka/bin/"$1" --bootstrap-server localhost:9094 "${@:2}"; }
freemb(){ df --output=avail -BM / | tail -1 | tr -dc 0-9; }
case "$MODE" in ''|--check|--recover-calibration) ;; *) echo "geçersiz kip"; exit 2;; esac
if [ "$MODE" = --check ]; then RD=$(mktemp -d); LOG=/dev/null
elif [ "$MODE" = --recover-calibration ]; then
  [ "$(cat "$RD/STATE")" = FAILED ] || { echo "kurtarma yalnız FAILED koşu için"; exit 3; }
  [ -z "$(ls "$RD/exp" | grep -v -- '-calibrate.log$')" ] || { echo "kısmi kalibrasyon çıktısı var; kurtarma yapılmaz"; exit 3; }
  [ -e "$RD/attempt1" ] && { echo "bu koşu zaten bir kez kurtarılmış"; exit 3; }
  RUN_ID=$(cat "$RD/run_id"); [ ${#RUN_ID} = 36 ] || { echo "run_id yok"; exit 3; }
  mkdir "$RD/attempt1" && cp -a "$RD"/{STATE,exp,verify,tools,preflight.txt,config-diff.txt,codeid-before.json,storage.txt,prod-offsets-before.txt,prod-offsets-after.txt} "$RD/attempt1/" || exit 3
else
  [ -e "$RD" ] && { echo "$KEY dizini zaten var; tekrar çalıştırılmaz"; exit 3; }
  mkdir -p "$RD"/{sim,exp,verify}
  [ -f "$LOG" ] || printf 'time\tscenario\tseed\trun_id\tstate\tnote\n' > "$LOG"
fi
state(){ printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$(date -Is)" "$SCEN" "$SEED" "${RUN_ID:--}" "$1" "${2:-}" | tee -a "$LOG"; echo "$1" > "$RD/STATE"; }
fail(){ state FAILED "$1"; echo "HATA: $1"; exit 1; }
mask(){ local v e f; for v in $(env | grep -E '^[A-Z_]*(PASSWORD|_PW_|SALT|SECRET)[A-Z_]*=' | cut -d= -f2- | awk 'length>=6' | sort -u); do
  e=$(printf '%s' "$v" | sed 's/[|&\\/.*^$[]/\\&/g'); for f in "$@"; do [ -f "$f" ] && sed -i "s|$e|***|g" "$f"; done; done; }
sizes(){ echo "$(date -Is) $1 free_mb=$(freemb) pg_db_mb=$(q "SELECT pg_database_size(current_database())/1048576") outdir_kb=$(du -sk "$RD" | cut -f1)" >> "$RD/storage.txt"; }
codeid(){ "$H/bin/codeid-probe" "$REPO" > "$1"; grep -oP '"source_tree_sha256": "\K[0-9a-f]+' "$1"; }
prodoff(){ for t in hts.records hts.groundtruth; do k kafka-get-offsets.sh --topic $t; done; }
others(){ for t in hts_records ground_truth estimates; do q "SELECT '$t', count(*) FROM $t WHERE run_id::text <> '${RUN_ID:-none}'"; done; }

PRE=PREFLIGHT; [ "$MODE" = --recover-calibration ] && PRE=RECOVERY
state $PRE "$MODE"
# ── 0. Ön kontroller ──
{ timedatectl | grep synchronized
  echo "free_mb=$(freemb)"
  echo "heartbeat_errors_since_start=$(docker logs --since "$(docker inspect hts-kafka --format '{{.State.StartedAt}}')" hts-kafka 2>&1 | grep -c 'Unable to send a heartbeat')"
  k kafka-metadata-quorum.sh describe --status | grep -E "LeaderId|MaxFollowerLag:"
  for t in records groundtruth; do k kafka-topics.sh --describe --topic $PREFIX$t | head -1; done
} > "$RD/preflight.txt" 2>&1
grep -q "synchronized: yes" "$RD/preflight.txt" || fail "saat senkron değil"
[ "$(freemb)" -ge 1024 ] || fail "boş disk < 1 GB"
grep -qx "heartbeat_errors_since_start=0" "$RD/preflight.txt" || fail "Kafka heartbeat hatası"
grep -q "LeaderId" "$RD/preflight.txt" || fail "Kafka quorum yanıt vermedi"
[ "$(grep -c "PartitionCount: 4" "$RD/preflight.txt")" = 2 ] || fail "deney topic'leri yok"
[ "$(codeid "$RD/codeid-before.json")" = "$EXPECT_CODEID" ] || fail "CodeIdentity değişmiş"
sed -E "s/^(  seed: )42( .*)?$/\1${SEED}\2/" "$H/configs/$LBL.yaml" > "$CFG"
python3 "$H/tools/check_config.py" "configs/$LBL.yaml" "$CFG" "$SEED" > "$RD/config-diff.txt" || fail "config izin verilenden farklı"
prodoff > "$RD/prod-offsets-before.txt" && [ "$(wc -l < "$RD/prod-offsets-before.txt")" = 8 ] || fail "üretim offset'leri okunamadı"
if [ "$MODE" = --check ]; then cat "$RD/preflight.txt" "$RD/config-diff.txt" "$RD/prod-offsets-before.txt"; echo "ÖN KONTROL TAMAM"; exit 0; fi
if [ "$MODE" = --recover-calibration ]; then cmp -s "$CFG" "$RD/config.yaml" || fail "config ilk denemeden farklı"
  cmp -s "$RD/prod-offsets-before.txt" "$RD/attempt1/prod-offsets-before.txt" || fail "üretim offset'leri ilk denemeden farklı"; fi
cp "$CFG" "$RD/config.yaml"; mkdir -p "$RD/tools"; cp "$H"/run-one.sh "$H"/tools/* "$RD/tools/"
sha256sum "$H"/bin/* > "$RD/tools/bin.sha256"
if [ "$MODE" != --recover-calibration ]; then others > "$RD/verify/other-runs-before.txt" || fail "satır sayımı"; fi
sizes before

# ── 1. Simülasyon + kalıcılaştırma + bütünlük + analiz ──
if [ "$MODE" != --recover-calibration ]; then
state RUNNING run-scenario
bash scripts/run-scenario.sh "$CFG" "$RD/sim" > "$RD/sim/console.log" 2>&1; rc=$?
mask "$RD"/sim/*.log
else rc=0; state RUNNING "mevcut veri doğrulanıyor (yeniden simülasyon yok)"; fi
SIMLOG="$RD/sim/${LBL}-s${SEED}.log"
RUN_ID=$(grep -oP 'run_id=\K[0-9a-f-]{36}' "$SIMLOG" | head -1); echo "$RUN_ID" > "$RD/run_id"
[ "$rc" = 0 ] && [ -n "$RUN_ID" ] || fail "run-scenario.sh exit=$rc"
grep -q "${PREFIX}records" "$SIMLOG" || fail "deney topic adı günlükte yok"
prodoff > "$RD/prod-offsets-after.txt"; cmp -s "$RD"/prod-offsets-{before,after}.txt || fail "üretim Kafka offset'leri değişti"
q "SELECT row_to_json(r) FROM (SELECT run_id, scenario, morphology, seed, git_sha, config_hash, code_identity, published_events, analyzed_events, inspected_records, started_at, finished_at FROM run_config WHERE run_id='$RUN_ID') r" > "$RD/verify/run_config.json"
[ "$(q "SELECT scenario||'|'||seed||'|'||(code_identity->>'source_tree_sha256') FROM run_config WHERE run_id='$RUN_ID'")" = "$SCEN|$SEED|$EXPECT_CODEID" ] || fail "run_config kökeni uyuşmuyor"
q "SELECT check_name||'|'||status||'|'||count FROM verify_integrity('$RUN_ID')" > "$RD/verify/verify_integrity.txt"
[ "$(grep -c '|OK|' "$RD/verify/verify_integrity.txt")" = 6 ] && [ "$(wc -l < "$RD/verify/verify_integrity.txt")" = 6 ] || fail "verify_integrity 6/6 OK değil"
# Kayıtlar eksiksiz ve mükerrersiz mi?
[ "$(q "SELECT (count(*)=count(DISTINCT event_id)) AND count(*)=(SELECT published_events FROM run_config WHERE run_id='$RUN_ID') FROM hts_records WHERE run_id='$RUN_ID'")" = t ] || fail "hts_records eksik veya mükerrer"
[ "$(q "SELECT count(*)>0 AND count(*)=count(DISTINCT event_id) FROM ground_truth WHERE run_id='$RUN_ID'")" = t ] || fail "ground_truth boş veya mükerrer"
# ── 1b. Planlayıcı istatistikleri (veri değişmez) ──
state RUNNING analyze
[ "$(q "SELECT current_database()||'|'||string_agg(hypertable_schema||'.'||hypertable_name, ',' ORDER BY hypertable_name) FROM timescaledb_information.hypertables WHERE hypertable_name IN ('hts_records','ground_truth')")" = "hts_kga|public.ground_truth,public.hts_records" ] || fail "ANALYZE hedefi beklenen tablolar değil"
{ echo "start $(date -Is)"; q "ANALYZE hts_records, ground_truth"; rc=$?; echo "end $(date -Is) rc=$rc"; } > "$RD/verify/analyze.txt" 2>&1; [ "$rc" = 0 ] || fail "ANALYZE rc=$rc"
for p in C V; do q "EXPLAIN SELECT h.event_id FROM hts_records h JOIN ground_truth g ON g.run_id=h.run_id AND g.event_id=h.event_id WHERE h.run_id='$RUN_ID'::uuid AND g.partition_key='$p' AND g.covered ORDER BY h.time, h.event_id" > "$RD/verify/plan-$p.txt"
  est=$(grep -oPm1 'rows=\K[0-9]+' "$RD/verify/plan-$p.txt"); echo "plan $p tahmini_satir=$est" >> "$RD/verify/analyze.txt"
  grep -q "Nested Loop" "$RD/verify/plan-$p.txt" && fail "ANALYZE sonrası plan hâlâ nested loop ($p)"; done
# CAL/VAL: kalibrasyondan ÖNCE denetlenir
q "WITH x AS (SELECT g.partition_key p, g.agent_id a, h.pseudo_msisdn s FROM ground_truth g JOIN hts_records h ON h.run_id=g.run_id AND h.event_id=g.event_id WHERE g.run_id='$RUN_ID' AND h.run_id='$RUN_ID')
 SELECT count(DISTINCT a) FILTER (WHERE p='C')||'|'||count(DISTINCT a) FILTER (WHERE p='V')||'|'||
 (SELECT count(*) FROM (SELECT a FROM x WHERE p='C' INTERSECT SELECT a FROM x WHERE p='V') i)||'|'||
 (SELECT count(*) FROM (SELECT s FROM x WHERE p='C' INTERSECT SELECT s FROM x WHERE p='V') j)||'|'||
 count(*) FILTER (WHERE p='C')||'|'||count(*) FILTER (WHERE p='V') FROM x" > "$RD/verify/cal-val-split.txt" || fail "CAL/VAL sorgusu"
IFS='|' read -r CA VA AO PO CR VR < "$RD/verify/cal-val-split.txt"
echo "# cal_agents|val_agents|agent_overlap|pseudo_overlap|cal_records|val_records" >> "$RD/verify/cal-val-split.txt"
[ "$AO" = 0 ] && [ "$PO" = 0 ] || fail "CAL/VAL kesişimi var"
[ "$VA" -ge 100 ] || fail "VAL abone < 100 ($VA)"
state COMPLETED "simulation+integrity CAL=$CA VAL=$VA"

# ── 2. Kalibrasyon (yalnız CAL) ──
CAL="$RD/exp/$SCEN-calibration.json"
state RUNNING pilot-calibrate
make pilot-calibrate CONFIG="$CFG" RUN_ID="$RUN_ID" OUT="$RD/exp/$SCEN" > "$RD/exp/$SCEN-calibrate.log" 2>&1; rc=$?
mask "$RD/exp/$SCEN-calibrate.log"
[ "$rc" = 0 ] && [ -s "$CAL" ] || fail "pilot-calibrate exit=$rc"
python3 -c "import json,sys; m=json.load(open(sys.argv[1]))['models']; sys.exit(0 if sorted(m)==['M2','M3'] and all(x['target_met'] and x['acceptable_for_experiment'] for x in m.values()) else 1)" "$CAL" || fail "kalibrasyon kabul edilmedi"
( cd "$RD/exp" && sha256sum "$SCEN-calibration.json" > "$SCEN-calibration.json.sha256" )

# ── 3. Değerlendirme (kilitli manifest, yalnız VAL) ──
state RUNNING pilot-evaluate
make pilot-evaluate CONFIG="$CFG" RUN_ID="$RUN_ID" OUT="$RD/exp/$SCEN" CALIBRATION_FILE="$CAL" > "$RD/exp/$SCEN-evaluate.log" 2>&1; rc=$?
mask "$RD/exp/$SCEN-evaluate.log"
[ "$rc" = 0 ] || fail "pilot-evaluate exit=$rc"
( cd "$RD/exp" && sha256sum -c --quiet "$SCEN-calibration.json.sha256" ) || fail "manifest değişti"
for f in meta.json events.csv summary.csv baselines.csv; do [ -s "$RD/exp/$SCEN-$f" ] || fail "çıktı eksik: $f"; done

# ── 4. Son doğrulamalar ──
state RUNNING verify
python3 "$H/tools/check_results.py" "$RD/exp/$SCEN-meta.json" "$CAL" "$RUN_ID" "$SEED" "$EXPECT_CODEID" > "$RD/verify/meta-contract.txt" 2>&1 || fail "meta sözleşmesi"
"$H/bin/invariant-verify" "$CFG" "$RUN_ID" "$CAL" > "$RD/verify/invariants.txt" 2>&1 || fail "değişmez doğrulayıcı"
EV=$(grep -oP ' evaluated=\K[0-9]+' "$RD/verify/invariants.txt" | head -1)
grep -q "manifest_digest_match=true" "$RD/verify/invariants.txt" || fail "manifest özeti"
grep -q "uniform_mass=$EV/$EV contours50_90_95_equal_full_support_mass1=$EV/$EV" "$RD/verify/invariants.txt" || fail "M0 değişmezi"
grep -q "evaluated_event_count=$EV " "$RD/verify/meta-contract.txt" || fail "olay sayısı uyuşmuyor"
others > "$RD/verify/other-runs-after.txt"; cmp -s "$RD"/verify/other-runs-{before,after}.txt || fail "başka koşuların satır sayısı değişti"
prodoff > "$RD/prod-offsets-after.txt"; cmp -s "$RD"/prod-offsets-{before,after}.txt || fail "üretim Kafka offset'leri değişti"
[ "$(codeid "$RD/codeid-after.json")" = "$EXPECT_CODEID" ] || fail "CodeIdentity koşu sırasında değişti"
for t in hts_records ground_truth estimates; do echo "$t=$(q "SELECT count(*) FROM $t WHERE run_id='$RUN_ID'")"; done > "$RD/verify/run-db-counts.txt"
sizes after
state VERIFIED "ham veri korunuyor"
( cd "$RD" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS && sha256sum -c --quiet SHA256SUMS ) || fail "SHA256SUMS"
echo "TAMAM $KEY run_id=$RUN_ID"
