#!/usr/bin/env bash
# v2: C-103 kurtarma (aynı run_id) + kalan 7 koşu: sıralı, ilk hatada durur, yeniden denemez, hiçbir şey silmez.
set -uo pipefail
H=/home/numan/hts-small; REPO=/home/numan/Desktop/HTS; O=$REPO/docs/results/small-final; S=$O/series2
mkdir "$S" || exit 3
set -a; . "$REPO/.env"; set +a; export PGPASSWORD="$POSTGRES_PASSWORD"
stop(){ echo "$(date -Is) SERİ DURDU: $1" | tee -a "$S/series.log"; exit 1; }
for r in "C 103 --recover-calibration" "C 104" "C 105" "A 101" "A 102" "A 103" "A 104" "A 105"; do
  set -- $r; K=$1-s$2
  echo "$(date -Is) BAŞLA $K" >> "$S/series.log"
  "$H/run-one.sh" "$1" "$2" ${3:-} > "$S/$K.console" 2>&1 || stop "$K run-one: $(tail -1 "$S/$K.console")"
  python3 "$H/tools/post_check.py" "$O/runs/$K" > "$S/$K-postcheck.txt" 2>&1 || stop "$K postcheck: $(grep -m1 FAIL "$S/$K-postcheck.txt")"
  for d in "$O"/runs/*/; do (cd "$d" && sha256sum -c --quiet SHA256SUMS) || stop "$(basename "$d") dosyaları değişti ($K sonrası)"; done
  echo "$(date -Is) TAMAM $K" >> "$S/series.log"
done
(cd "$REPO" && sha256sum -c --quiet docs/results/matrix20/00-setup/protected-before.sha256) || stop "pilot/experiment0 dosyaları değişti"
(cd "$REPO/docs/results/matrix20/runs/A-s42" && sha256sum -c --quiet SHA256SUMS) || stop "A-s42 dosyaları değişti"
echo "$(date -Is) SERİ TAMAM" | tee -a "$S/series.log"
