#!/usr/bin/env sh
# Pilot hedeflerinin dry-run yardımcısı — Faz 2.3.
#
# Makefile'ın `pilot-calibrate` / `pilot-evaluate` hedefleri gerçekte
# `$(PILOT_RUNNER)` komutunu çağırır; varsayılanı `go run ./cmd/experiment`'tir.
# Bu betik, hedefleri PILOT_RUNNER=scripts/dump-pilot-env.sh ile çağırarak
# **deneyi başlatmadan** hangi ortam değişkenlerinin aktarıldığını görünür
# kılar.
#
# GÜVENLİK: `env` dökümü ALINMAZ. Yalnızca aşağıdaki açık ad listesi basılır.
# `.env` Makefile tarafından export edildiği için ham `env` çıktısı
# POSTGRES_PASSWORD, KAFKA_PW_*, HMAC_SALT ve HTS_*_DB_PASSWORD değerlerini
# sızdırırdı. Liste gizli hiçbir ad içermez.
set -eu

for name in \
    HTS_CONFIG \
    HTS_RUN_ID \
    HTS_PILOT_MAIN_MATRIX \
    HTS_CALIBRATE_ONLY \
    HTS_EXPERIMENT_CALIBRATE \
    HTS_CALIBRATION_FILE \
    HTS_EXPECTED_CALIBRATION_RUN_ID \
    HTS_ALLOW_CROSS_RUN_CALIBRATION \
    HTS_MIN_VAL_SUBSCRIBERS \
    HTS_ALLOW_SMALL_VAL_SAMPLE \
    HTS_BOOTSTRAP_REPLICATES \
    HTS_BOOTSTRAP_SEED \
    HTS_EXPERIMENT_LIMIT \
    HTS_EXPERIMENT_OUT \
    HTS_EXPERIMENT_LAMBDA_M2 \
    HTS_EXPERIMENT_LAMBDA_M3
do
    eval "value=\${$name-}"
    printf '%s=%s\n' "$name" "$value"
done
