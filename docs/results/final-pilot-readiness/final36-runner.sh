#!/usr/bin/env bash
cd /home/numan/Desktop/HTS
O=docs/results/final-pilot-readiness
set -a; . ./.env; set +a; export PGPASSWORD="$POSTGRES_PASSWORD"
mask(){ for v in $(env | grep -E '^[A-Z_]*(PASSWORD|_PW_[A-Z]*|_PW|SALT|SECRET)[A-Z_]*=' | cut -d= -f2- | awk 'length>=6' | sort -u); do sed -i "s|$(printf '%s' "$v" | sed 's/[|&\\/.*^$[]/\\&/g')|***|g" "$1"; done; }
state(){ tq(){ psql -h localhost -U "$POSTGRES_USER" -d hts_kga_test -Atc "$1"; }; echo "run_config=$(tq 'select count(*) from run_config') hts_records=$(tq 'select count(*) from hts_records') gt=$(tq 'select count(*) from ground_truth') cells=$(tq 'select count(*) from cells') findings=$(tq 'select count(*) from integrity_findings') redis_db1=$(docker exec hts-redis redis-cli -n 1 dbsize) scratch_db=$(psql -h localhost -U "$POSTGRES_USER" -d postgres -Atc "select count(*) from pg_database where datname like 'hts_test_nogt_%' or datname like 'hts_no_gt_test_%'") test_topic=$(timeout 60 docker exec hts-kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9094 --list 2>/dev/null | grep -c hts.test)"; }
cnt(){ f=$1; echo "PASS=$(grep -c -- '--- PASS' $f) FAIL=$(grep -c -- '--- FAIL' $f) SKIP=$(grep -c -- '--- SKIP' $f) paket_ok=$(grep -cE '^ok\s' $f) paket_FAIL=$(grep -cE '^FAIL\s' $f)"; }
run(){ name=$1; shift; echo "[$name] önce: $(state)" >> $O/state-log.txt; st=$(date +%s); "$@" > $O/$name.log 2>&1; rc=$?; mask $O/$name.log; echo "$name exit=$rc sure=$(( $(date +%s)-st ))s $(cnt $O/$name.log)" | tee -a $O/summary.txt; echo "[$name] sonra: $(state)" >> $O/state-log.txt; }
: > $O/summary.txt; : > $O/state-log.txt
for i in 1 2 3; do run p32-run$i env HTS_RUN_P32_E2E=1 make test-integration GOFLAGS='-run=TestP32_ -timeout=60m -v'; done
run vet go vet ./...
run vet-all make vet-all
run gotest-plain env -i HOME=$HOME PATH=$PATH go test -count=1 -v ./...
run make-test make test GOFLAGS='-v -timeout=30m'
run make-test-adr41 make test-adr41-integration GOFLAGS=-v
run make-test-integration make test-integration
echo DONE >> $O/summary.txt
