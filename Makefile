# ==============================================================================
# HTS-KGA — Makefile
# Sprint 0 / T-E01-01 · T-E01-12
# ==============================================================================

MODULE     := github.com/NUMAN-GURBUZ/hts-kga
GO         := go
GOFLAGS    :=

# Docker Compose kısayolu
DC         := docker compose -f deployments/compose/docker-compose.yml

# ==============================================================================
# .env koruması — sıfırdan klonlayan biri için (DX)
#
# `include .env` .env yoksa Make'i anlaşılmaz bir parse hatasıyla durdururdu
# ("No rule to make target '.env'"). `help`, `env-init` ve `demo` .env
# olmadan da çalışabilmeli (env-init'i tam olarak bunun için var); geri kalan
# her hedef .env'in POSTGRES_*/KAFKA_PW_* değerlerine ihtiyaç duyar, bu yüzden
# açık ve eyleme geçirilebilir bir hatayla durur.
# ==============================================================================
ifeq (,$(wildcard .env))
  ifneq (,$(filter-out help env-init demo up down,$(MAKECMDGOALS)))
    $(error .env dosyasi bulunamadi. Once calistirin: make env-init  (ya da elle: cp .env.example .env, sonra HMAC_SALT'i degistirin))
  endif
else
  include .env
  export
endif

PGDSN      ?= postgres://$(POSTGRES_USER):$(POSTGRES_PASSWORD)@localhost:5432/$(POSTGRES_DB)?sslmode=disable
HTS_ANALYSIS_DB_USER     ?= svc_analysis
HTS_ANALYSIS_DB_PASSWORD ?= analysis_dev_pw
HTS_INTEGRITY_DB_USER     ?= svc_integrity
HTS_INTEGRITY_DB_PASSWORD ?= integrity_dev_pw

# ==============================================================================
# Ana hedefler
# ==============================================================================

.PHONY: all build test lint clean

all: build

build: ## Tüm cmd/* ikilileri derle
	$(GO) build $(GOFLAGS) ./cmd/...

test: ## Hızlı regresyon: birim + PBT + golden + tutarlılık (altyapı ve uzun sweep'ler hariç)
	$(GO) test $(GOFLAGS) -race -count=1 ./...
	@echo ""
	@echo "NOT: tests/integration bu kusakta 'ok' yazar ama HTS_TEST_* tanimli"
	@echo "     olmadigi icin TESTLERI ATLAR — yesil satiri PASS sayma."
	@echo "     Canli dogrulama:  make test-integration   (ayri $(TEST_POSTGRES_DB) DB'sinde)"
	@echo "     Bilimsel sweep'ler: make test-long        (> 20 dk, kanit uretir)"

# ──────────────────────────────────────────────────────────────────────────────
# Test kuşakları — Faz 2.3 Bölüm 6
#
# SORUN: `go test ./...` varsayılan 10 dakikalık timeout'a takılıp FAIL
# dönüyordu (`tests/experiment` paketi > 600 s; TestADR39_LambdaSweep tek
# başına ~5,5 dk). Test takılmıyordu — hesap yoğundu: 4 senaryo × 3 tohum ×
# 7 λ × 2 yapılandırma = 168 tam indirgeme.
#
# DAHA CİDDİSİ: o paket çıktılarını `docs/results/experiment0/` içine
# `os.Create` ile yazar. Yani düz bir `go test ./...` gerçek deney
# kanıtlarının üzerine yazıyordu. Faz 2.3 denetiminde `adr39_scenarios.csv`
# dosyasının 2 Eylül 2026 tarihli sürümünün bu yolla kaybedildiği tespit
# edildi (dizin git tarafından izlenmiyor, geri alınamadı).
#
# KARAR: timeout YÜKSELTİLMEDİ ve hiçbir test silinmedi/daraltılmadı.
# Üç kuşağa ayrıldı:
#
#   make test            hızlı regresyon  — ~2 dk   · kanıt dosyası YAZMAZ
#                        51 paket: birim, PBT, golden, izolasyon, Makefile,
#                        tutarlılık. `tests/experiment` build tag ile dışarıda.
#
#   make test-integration canlı altyapı   — ~6 dk   · AYRI test DB'sine yazar
#                        PostgreSQL + Kafka + Redis uçtan uca; kör test burada.
#
#   make test-long       bilimsel sweep   — > 20 dk · docs/results/experiment0
#                        λ/α taramaları, ADR-39/42 kabul testleri, Faz 2.1
#                        kabul koşulları. KANIT ÜRETİR; kasıtlı çalıştırılır.
#
# `tests/experiment` `//go:build experiment` tag'i taşır: varsayılan derlemede
# hiç görünmez, `-tags=experiment` ile görünür. Bu yüzden vet/lint o paketi
# atlamasın diye aşağıda ayrıca tag'li denetim hedefi var.
# ──────────────────────────────────────────────────────────────────────────────
.PHONY: test-long vet-all

# LONG_OUT_DIR, uzun sweep testlerinin çıktı dizinidir.
#
# Varsayılan KANIT DİZİNİ DEĞİLDİR (Faz 2.4): `docs/results/experiment0/`
# içindeki 2 Eylül 2026 tarihli ölçümler tarihî kayıttır ve bir test koşumu
# onları kazara yeniden üretmemelidir. Üzerine yazmak için hem OUT_DIR'ı
# oraya göstermek hem ALLOW_OVERWRITE_EVIDENCE=1 vermek gerekir.
LONG_OUT_DIR ?= docs/results/experiment0-latest

test-long: ## Uzun bilimsel sweep testleri (> 20 dk) — çıktı: $(LONG_OUT_DIR)
	@case "$(LONG_OUT_DIR)" in \
		*docs/results/experiment0) \
			if [ "$(ALLOW_OVERWRITE_EVIDENCE)" != "1" ]; then \
				echo "DURDURULDU: $(LONG_OUT_DIR) tarihi kanit dizinidir."; \
				echo "Uzerine yazmak icin: make test-long LONG_OUT_DIR=docs/results/experiment0 ALLOW_OVERWRITE_EVIDENCE=1"; \
				echo "Normal kosum: make test-long   (cikti: docs/results/experiment0-latest)"; \
				exit 1; \
			fi; \
			echo "UYARI: tarihi kanit dizinine YAZILIYOR (ALLOW_OVERWRITE_EVIDENCE=1)." ;; \
		*) echo "cikti dizini: $(LONG_OUT_DIR) (tarihi kanit docs/results/experiment0 korunuyor)" ;; \
	esac
	@mkdir -p "$(LONG_OUT_DIR)"
	HTS_EXPERIMENT_OUT_DIR="$(LONG_OUT_DIR)" $(GO) test $(GOFLAGS) \
		-tags=experiment -count=1 -timeout 60m -v ./tests/experiment/

vet-all: ## go vet — `experiment` tag'li paketler dahil (tag'li kod denetimsiz kalmasın)
	$(GO) vet ./...
	$(GO) vet -tags=experiment ./tests/experiment/

# ──────────────────────────────────────────────────────────────────────────────
# Entegrasyon testleri AYRI bir veritabanında koşar — Faz 2.3 Bölüm 3
#
# SORUN: Bu hedef `$(PGDSN)` ile GELİŞTİRME veritabanına (`$(POSTGRES_DB)`)
# bağlanıyordu. O veritabanında 75 koşu, ~2,5 milyon HTS kaydı, 2,5 milyon
# ground truth satırı ve geçmiş deney çıktıları var. Testlerin temizliği
# run_id kapsamlıdır (TRUNCATE/DROP yok) — yani kayıp riski düşüktü — ama
# "düşük risk" ile "ayrılmış" aynı şey değildir: testler şemayı paylaştığı
# sürece yanlış bir cleanup, bir FK zinciri veya bir migration denemesi
# üretim verisine dokunabilirdi.
#
# KARAR: testler `$(TEST_POSTGRES_DB)` (varsayılan `hts_kga_test`) üzerinde
# koşar. Aşağıdaki koruma, hedefin geliştirme veritabanına düşmesini
# fail-closed engeller: ikisi aynı adı gösterirse hedef hiç başlamaz.
#
# Test veritabanını kurmak için: make test-db-setup
# ──────────────────────────────────────────────────────────────────────────────
TEST_POSTGRES_DB ?= hts_kga_test
# Parola Make aşamasında DEĞİL, tarif kabuğunda açılır (Faz 3.3): `$${...}`
# yazımı `make` ve `make -n` çıktısına değişken ADINI basar, değerini değil.
# `.env` `include` + `export` ile yüklendiği için değer kabukta zaten vardır;
# `:?` tanımsız/boş parolada komutu durdurur (varsayılan parolaya düşmez).
TEST_PGDSN        = postgres://$(POSTGRES_USER):$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}@localhost:5432/$(TEST_POSTGRES_DB)?sslmode=disable
TEST_GATEWAY_DSN  = postgres://svc_gateway:gateway_dev_pw@localhost:5432/$(TEST_POSTGRES_DB)?sslmode=disable

.PHONY: test-db-guard test-db-setup

test-db-guard: ## Entegrasyon testlerinin geliştirme DB'sine bakmadığını doğrular
	@if [ "$(TEST_POSTGRES_DB)" = "$(POSTGRES_DB)" ]; then \
		echo "DURDURULDU: TEST_POSTGRES_DB ($(TEST_POSTGRES_DB)) gelistirme veritabani ($(POSTGRES_DB)) ile ayni."; \
		echo "Entegrasyon testleri veri uretir ve run_id kapsamli siler; gelistirme verisi uzerinde kosmaz."; \
		exit 1; \
	fi
	@echo "✅ test veritabani: $(TEST_POSTGRES_DB) (gelistirme: $(POSTGRES_DB))"

test-db-setup: check-psql test-db-guard ## Ayrı test veritabanını oluştur ve 001-009 migration'larını uygula
	@PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d postgres -tAc \
		"SELECT 1 FROM pg_database WHERE datname='$(TEST_POSTGRES_DB)'" | grep -q 1 || \
		PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d postgres -c \
		"CREATE DATABASE $(TEST_POSTGRES_DB) OWNER \"$(POSTGRES_USER)\";"
	@for f in internal/storage/migrations/*.sql; do \
		echo "  → $$f"; \
		PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d $(TEST_POSTGRES_DB) \
			-q -f "$$f" -v ON_ERROR_STOP=1; \
	done
	@echo "✅ $(TEST_POSTGRES_DB) hazir."

# Kafka test topic öneki — Faz 2.4 Bölüm 3.
#
# `HTS_KAFKA_TEST_MODE=1` ile birlikte verilir. O bayrak açıkken
# `kafka.TopicsFromEnv` öneği ZORUNLU kılar ve `hts.test.` ile başlamasını
# ister; aksi hâlde hata döner. Yani entegrasyon testleri üretim
# topic'lerine (`hts.records` / `hts.groundtruth`) geri düşemez.
#
# Her test bu öneğin altına kendi benzersiz parçasını ekler
# (`hts.test.integ.<uuid>.`) ve kendi topic'lerini oluşturup siler.
TEST_KAFKA_TOPIC_PREFIX ?= hts.test.integ.

test-integration: test-db-guard test-kafka-guard ## Altyapı gerektiren testleri AYRI test DB'si ve AYRI Kafka topic'lerinde çalıştır (T-E02-06)
	HTS_TEST_PG_DSN="$(TEST_PGDSN)" \
	HTS_TEST_REDIS_ADDR="localhost:6379" \
	HTS_TEST_KAFKA_BROKERS="localhost:9092" \
	HTS_TEST_GATEWAY_DSN="$(TEST_GATEWAY_DSN)" \
	POSTGRES_DB="$(TEST_POSTGRES_DB)" \
	HTS_KAFKA_TEST_MODE=1 \
	HTS_KAFKA_TOPIC_PREFIX="$(TEST_KAFKA_TOPIC_PREFIX)" \
	HTS_REDIS_DB=1 \
	KAFKA_SASL_USER=svc_test \
	KAFKA_SASL_PASSWORD="$(KAFKA_PW_TEST)" \
	$(GO) test $(GOFLAGS) -count=1 -v ./tests/integration/...

.PHONY: test-kafka-guard

test-kafka-guard: ## Entegrasyon testlerinin üretim Kafka topic'lerine bakmadığını doğrular
	@case "$(TEST_KAFKA_TOPIC_PREFIX)" in \
		hts.test.*) echo "✅ kafka test topic oneki: $(TEST_KAFKA_TOPIC_PREFIX)" ;; \
		*) echo "DURDURULDU: TEST_KAFKA_TOPIC_PREFIX ($(TEST_KAFKA_TOPIC_PREFIX)) 'hts.test.' ile baslamiyor."; \
		   echo "Entegrasyon testleri uretim topic'lerine (hts.records / hts.groundtruth) yazmaz."; \
		   exit 1 ;; \
	esac

# NOT (ADR-32): entegrasyon testleri hem üretir hem tüketir ve S3b rolünü de
# oynar (F.5 ground truth okur), bu yüzden `svc_test` kimliğiyle koşarlar.
# svc_test bir SERVİS kimliği değildir ve üretim topolojisinde hiçbir zaman
# koşmaz; K6'nın iddiası svc_analysis/svc_integrity üzerinedir ve
# make verify-isolation onu bu kimliklerle sınar.

lint: ## golangci-lint (CI'da zorunlu)
	golangci-lint run ./...

clean: ## Derlenmiş ikileri temizle
	rm -f bin/*

# ==============================================================================
# İlk kurulum — DX (sıfırdan klonlayan biri için)
# ==============================================================================

.PHONY: env-init check-psql

env-init: ## .env'i .env.example'dan oluşturur; tuzu, PostgreSQL ve Grafana parolalarını üretir
	@if [ -f .env ]; then \
		echo "ℹ️  .env zaten var, dokunulmadı."; \
	else \
		rnd() { openssl rand -hex $$1 2>/dev/null || head -c$$1 /dev/urandom | od -An -tx1 | tr -d ' \n'; }; \
		umask 077; \
		sed -e "s/^HMAC_SALT=.*/HMAC_SALT=$$(rnd 32)/" \
			-e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$$(rnd 16)/" \
			-e "s/^GRAFANA_ADMIN_PASSWORD=.*/GRAFANA_ADMIN_PASSWORD=$$(rnd 12)/" \
			.env.example > .env; \
		echo "✅ .env oluşturuldu; HMAC_SALT, POSTGRES_PASSWORD ve GRAFANA_ADMIN_PASSWORD rastgele üretildi."; \
		echo "   *_dev_pw servis parolaları yalnız yerel geliştirme içindir. .env commit edilmez."; \
	fi

check-psql: ## psql (PostgreSQL istemcisi) kurulu mu diye denetler
	@command -v psql >/dev/null 2>&1 || { \
		echo "❌ HATA: 'psql' komutu bulunamadı."; \
		echo ""; \
		echo "   Bu proje, migration ve doğrulama hedefleri için host'ta kurulu bir"; \
		echo "   PostgreSQL istemcisine ihtiyaç duyar (sunucu Docker'da çalışıyor,"; \
		echo "   istemci değil). Kurmak için:"; \
		echo ""; \
		echo "     Debian/Ubuntu : sudo apt install postgresql-client"; \
		echo "     macOS         : brew install libpq && brew link --force libpq"; \
		echo "     Fedora/RHEL   : sudo dnf install postgresql"; \
		echo ""; \
		exit 1; \
	}

# ==============================================================================
# Altyapı kurulumu — T-E01-02..08
# ==============================================================================

.PHONY: infra-up infra-down infra-logs setup

infra-up: ## Docker Compose altyapısını başlat ve sağlıklı olana kadar bekle
	$(DC) up -d --wait --wait-timeout 120
	@echo "✅ Beş servis de sağlıklı."
	@$(DC) ps

infra-down: ## Altyapıyı durdur (volume'lar korunur)
	$(DC) down

infra-destroy: ## Altyapıyı ve tüm volume'ları sil — DİKKATLİ KUL
	$(DC) down -v --remove-orphans

infra-logs: ## Servis loglarını izle
	$(DC) logs -f

setup: infra-up migrate-up seed-kafka ## Tam altyapı kurulumu (T-E01-12)
	@echo ""
	@echo "✅ Sprint 0 altyapısı hazır."
	@echo "   PostgreSQL   : localhost:5432"
	@echo "   Kafka        : localhost:9092"
	@echo "   Redis        : localhost:6379"

.PHONY: demo

demo: ## TEK KOMUT: .env yoksa oluştur + altyapıyı kur + örnek senaryo koştur
	@if [ ! -f .env ]; then \
		echo "→ .env bulunamadı, otomatik oluşturuluyor..."; \
		$(MAKE) env-init; \
	fi
	@echo "→ altyapı kuruluyor (postgres/kafka/redis/prometheus/grafana + migration + kafka ACL)"
	@$(MAKE) setup
	@echo ""
	@echo "→ örnek senaryo koşuluyor (configs/smoke.yaml, ölçülen süre ~1 dakika)"
	@bash scripts/run-scenario.sh configs/smoke.yaml
	@echo ""
	@echo "✅ Demo verisi hazır. Şimdi:"
	@echo ""
	@echo "     make gateway"
	@echo ""
	@echo "   çalıştırın (ayrı bir terminalde) ve http://localhost:8080/ adresini açın."
	@echo "   Grafana   : http://localhost:3000 (kullanıcı admin, parola .env: GRAFANA_ADMIN_PASSWORD)"
	@echo "   Prometheus: http://localhost:9090/targets"

.PHONY: up down

up: ## TEK KOMUT: her şeyi kurar + gateway'i arka planda başlatır (make down ile eşleşir)
	@$(MAKE) demo
	@$(MAKE) --no-print-directory gateway-stop >/dev/null 2>&1; true
	@echo ""
	@echo "→ gateway arka planda başlatılıyor..."
	@mkdir -p .run
	@nohup $(GO) run ./cmd/gateway > .run/gateway.log 2>&1 &
	@sleep 4
	@if curl -sf -o /dev/null http://localhost:8080/; then \
		echo "✅ Hazır — http://localhost:8080/  ·  Grafana: http://localhost:3000"; \
		echo "   Durdurmak için:  make down"; \
	else \
		echo "⚠️  Gateway 4 saniyede yanıt vermedi. Günlük:"; \
		tail -20 .run/gateway.log; \
	fi

down: ## TEK KOMUT: gateway'i güvenli durdurur (Docker altyapısı ve veriler korunur)
	@fuser -k -KILL 8080/tcp 8086/tcp 50051/tcp 2116/tcp 2>/dev/null; true
	@rm -f .run/gateway.pid
	@echo "✅ Gateway durduruldu. Docker altyapısı ve veriler korunuyor (make up ile devam edin)."
	@echo "   Altyapıyı da kapatmak isterseniz:  make infra-down"

# ==============================================================================
# Veritabanı migration — T-E01-05..07
# ==============================================================================

.PHONY: migrate-up migrate-down migrate-status

migrate-up: check-psql ## Tüm migration'ları uygula
	@echo "Migration uygulanıyor..."
	@for f in internal/storage/migrations/*.sql; do \
		echo "  → $$f"; \
		PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d $(POSTGRES_DB) -f "$$f" -v ON_ERROR_STOP=1; \
	done
	@echo "✅ Migration tamamlandı."

migrate-down: check-psql ## Şemayı sıfırla (DROP SCHEMA public CASCADE — DİKKATLİ)
	@echo "⚠️  Şema sıfırlanıyor..."
	@PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d $(POSTGRES_DB) \
		-c "DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;"

migrate-status: check-psql ## Mevcut tablo listesini göster
	@PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d $(POSTGRES_DB) \
		-c "\dt public.*"

# ==============================================================================
# Kafka topic + ACL kurulumu — T-E01-08
# ==============================================================================

seed-kafka: ## Kafka topic'lerini ve ACL'leri oluşturur
	@bash scripts/kafka-setup.sh

kafka-list: ## Topic listesini göster
	@$(DC) exec -T kafka /opt/kafka/bin/kafka-topics.sh \
		--bootstrap-server localhost:9092 --list


# ==============================================================================
# Simülasyon ve doğrulama koşuları — Sprint 5
# ==============================================================================

.PHONY: simulate

CONFIG ?= configs/urban_ta.yaml

simulate: ## Bir senaryo koşusu başlat (CONFIG=configs/<senaryo>.yaml)
	HTS_CONFIG=$(CONFIG) $(GO) run ./cmd/simulator

.PHONY: sweep sweep-all

sweep: ## Arama bölgesi süpürmesi (ADR-36) — CONFIG=... RUN_ID=... [WIDTHS=65,90,120,180,360] [LIMIT=0]
	@test -n "$(RUN_ID)" || (echo "RUN_ID gerekli: make sweep CONFIG=configs/urban_ta.yaml RUN_ID=..." && exit 1)
	@test -n "$(CONFIG)" || (echo "CONFIG gerekli" && exit 1)
	HTS_CONFIG=$(CONFIG) HTS_RUN_ID=$(RUN_ID) \
	HTS_SWEEP_WIDTHS=$(WIDTHS) HTS_SWEEP_LIMIT=$(LIMIT) HTS_SWEEP_LAMBDA=$(LAMBDA) \
	$(GO) run ./cmd/sweep

sweep-all: ## Dört senaryonun süpürmesi — docs/results/*.run_id dosyalarından okur
	@for s in urban_ta urban_no_ta rural_ta rural_no_ta; do \
		f=docs/results/$$s.run_id; \
		if [ ! -f $$f ]; then echo "atlanıyor: $$f yok"; continue; fi; \
		echo "=== $$s ($$(cat $$f)) ==="; \
		$(MAKE) sweep CONFIG=configs/$$s.yaml RUN_ID=$$(cat $$f) || exit 1; \
	done

# ==============================================================================
# Deney parametrelerinin TEK aktarım noktası — Faz 2.3
#
# SORUN: `cmd/experiment` on yedi HTS_* değişkeni okuyor, Makefile ise bunların
# altısını hiç aktarmıyordu: HTS_PILOT_MAIN_MATRIX, HTS_CALIBRATE_ONLY,
# HTS_MIN_VAL_SUBSCRIBERS, HTS_ALLOW_SMALL_VAL_SAMPLE, HTS_EXPERIMENT_OUT ve
# HTS_BOOTSTRAP_SEED. Yani pilot ana matris kilitlerini `make` üzerinden
# devreye sokmak mümkün değildi: değişken sessizce düşüyor, deney kilitler
# KAPALI hâlde koşuyordu.
#
# KARAR: aktarım tek bir değişkende toplanır. Yeni bir HTS_* okuması eklenirse
# tek yerde güncellenir ve üç hedef (`experiment-ablation`, `pilot-calibrate`,
# `pilot-evaluate`) onu kendiliğinden taşır.
#
# Boş bırakılan değişkenler boş string olarak geçer; `cmd/experiment`
# `envOr`/`envInt` ile varsayılanına düşer (mevcut davranış korunur).
# ==============================================================================
EXPERIMENT_ENV = \
	HTS_CONFIG=$(CONFIG) \
	HTS_RUN_ID=$(RUN_ID) \
	HTS_EXPERIMENT_LIMIT=$(LIMIT) \
	HTS_EXPERIMENT_OUT=$(OUT) \
	HTS_CALIBRATION_FILE=$(CALIBRATION_FILE) \
	HTS_EXPERIMENT_CALIBRATE=$(CALIBRATE) \
	HTS_CALIBRATE_ONLY=$(CALIBRATE_ONLY) \
	HTS_PILOT_MAIN_MATRIX=$(PILOT_MAIN_MATRIX) \
	HTS_MIN_VAL_SUBSCRIBERS=$(MIN_VAL_SUBSCRIBERS) \
	HTS_ALLOW_SMALL_VAL_SAMPLE=$(ALLOW_SMALL_VAL) \
	HTS_EXPERIMENT_LAMBDA_M2=$(LAMBDA_M2) \
	HTS_EXPERIMENT_LAMBDA_M3=$(LAMBDA_M3) \
	HTS_BOOTSTRAP_REPLICATES=$(BOOTSTRAP_B) \
	HTS_BOOTSTRAP_SEED=$(BOOTSTRAP_SEED) \
	HTS_ALLOW_CROSS_RUN_CALIBRATION=$(ALLOW_CROSS_RUN) \
	HTS_EXPECTED_CALIBRATION_RUN_ID=$(CALIBRATION_RUN_ID)

# PILOT_RUNNER, deney hedeflerinin gerçekte çalıştırdığı komuttur.
#
# Dry-run için `PILOT_RUNNER=scripts/dump-pilot-env.sh` verilir: hedef aynı
# ortamı kurar ama deneyi BAŞLATMAZ, yalnızca aktarılan HTS_* değerlerini
# basar. `tests/makefile` paketi kilitleri bu yolla doğrular.
PILOT_RUNNER ?= $(GO) run ./cmd/experiment

.PHONY: experiment-ablation experiment-ablation-all

experiment-ablation: ## M0-M3 ablation deneyi (ADR-42, Faz 1.3) — CONFIG=... RUN_ID=... [CALIBRATE=true | CALIBRATION_FILE=...] [BOOTSTRAP_B=2000]
	@test -n "$(RUN_ID)" || (echo "RUN_ID gerekli: make experiment-ablation CONFIG=configs/urban_ta.yaml RUN_ID=..." && exit 1)
	@test -n "$(CONFIG)" || (echo "CONFIG gerekli" && exit 1)
	$(EXPERIMENT_ENV) \
	$(PILOT_RUNNER)

experiment-ablation-all: ## Dört senaryonun M0-M3 ablation deneyi (ADR-42) — docs/results/*.run_id dosyalarından okur
	@for s in urban_ta urban_no_ta rural_ta rural_no_ta; do \
		f=docs/results/$$s.run_id; \
		if [ ! -f $$f ]; then echo "atlanıyor: $$f yok"; continue; fi; \
		echo "=== $$s ($$(cat $$f)) ==="; \
		$(MAKE) experiment-ablation CONFIG=configs/$$s.yaml RUN_ID=$$(cat $$f) LIMIT=$(LIMIT) || exit 1; \
	done

# ==============================================================================
# Seed 42 pilotu — açık kilitli hedefler (Faz 2.3)
#
# Protokol sırası bozulamaz:
#   1) make pilot-calibrate  → yalnız 'C' (CAL) kümesi, λ seçimi, manifest üretimi
#   2) make pilot-evaluate   → yalnız 'V' (VAL) kümesi, KİLİTLİ manifestle ölçüm
#
# `pilot-calibrate` HTS_CALIBRATE_ONLY=true verir: hedef λ manifesti üretmekle
# biter, VAL değerlendirmesine geçmez. `pilot-evaluate` ise CALIBRATION_FILE'ı
# zorunlu kılar ve CALIBRATE/CALIBRATE_ONLY'yi boş bırakır — böylece VAL
# sonucuna bakarak λ yeniden ayarlanamaz (§8 protokolü).
#
# İkisi de PILOT_MAIN_MATRIX=true verir: ADR-39 (IncludeAngular=false),
# 3GPP V19.5.0 strict geçerlilik, max_support_km <= 5 km, TA yalnız LTE ve
# Faz 2.3 koşu kökeni kapısı (pilotgate.go) zorunlu hâle gelir.
#
# Bu hedefler büyük deney başlatır; dry-run için PILOT_RUNNER override edilir.
# ==============================================================================
.PHONY: pilot-calibrate pilot-evaluate

pilot-calibrate: ## Pilot CAL kalibrasyonu (yalnız λ + manifest) — CONFIG=... RUN_ID=... OUT=docs/results/pilot-seed42-A
	@test -n "$(CONFIG)" || (echo "CONFIG gerekli: make pilot-calibrate CONFIG=configs/urban_ta.yaml RUN_ID=... OUT=docs/results/pilot-seed42-A" && exit 1)
	@test -n "$(RUN_ID)" || (echo "RUN_ID gerekli" && exit 1)
	@test -n "$(OUT)"    || (echo "OUT gerekli (ör. docs/results/pilot-seed42-A) — mevcut ablation-* ve experiment0/* cikti onekleri korunmalidir" && exit 1)
	$(EXPERIMENT_ENV) \
	HTS_PILOT_MAIN_MATRIX=true \
	HTS_CALIBRATE_ONLY=true \
	HTS_EXPERIMENT_CALIBRATE=true \
	HTS_BOOTSTRAP_REPLICATES=$(or $(BOOTSTRAP_B),2000) \
	$(PILOT_RUNNER)

pilot-evaluate: ## Pilot VAL değerlendirmesi (KİLİTLİ manifestle) — CONFIG=... RUN_ID=... CALIBRATION_FILE=... OUT=...
	@test -n "$(CONFIG)" || (echo "CONFIG gerekli" && exit 1)
	@test -n "$(RUN_ID)" || (echo "RUN_ID gerekli" && exit 1)
	@test -n "$(OUT)"    || (echo "OUT gerekli (or. docs/results/pilot-seed42-A)" && exit 1)
	@test -n "$(CALIBRATION_FILE)" || (echo "CALIBRATION_FILE gerekli: VAL degerlendirmesi KILITLI manifest ister; lambda burada yeniden ayarlanamaz (Bolum 8)" && exit 1)
	$(EXPERIMENT_ENV) \
	HTS_PILOT_MAIN_MATRIX=true \
	HTS_CALIBRATE_ONLY= \
	HTS_EXPERIMENT_CALIBRATE= \
	HTS_MIN_VAL_SUBSCRIBERS=$(or $(MIN_VAL_SUBSCRIBERS),100) \
	HTS_BOOTSTRAP_REPLICATES=$(or $(BOOTSTRAP_B),2000) \
	$(PILOT_RUNNER)

.PHONY: test-consistency bench-region

test-consistency: ## Üretici ⟷ analiz tutarlılık ve λ monotonluk testleri (yavaş, ~2 dk)
	$(GO) test $(GOFLAGS) -count=1 -v ./tests/consistency/

bench-region: ## Arama bölgesi ve baskınlık haritası başarım karşılaştırması
	$(GO) test -run=XXX -bench=BenchmarkEstimate -benchtime=30x ./internal/analysis/core/
	$(GO) test -run=XXX -bench='BenchmarkNeighbour|BenchmarkDominance' -benchtime=200000x ./internal/analysis/density/

.PHONY: test-fusion bench-fusion experiment-fusion

test-fusion: ## Çok-olaylı birleştirme motorunun birim/özellik/golden testleri (ADR-40)
	$(GO) test $(GOFLAGS) -count=1 -v -run 'Fuse|Alpha' ./internal/analysis/core/

bench-fusion: ## Birleştirme maliyeti: N'den bağımsız, d ile ölçekleniyor (ADR-40)
	$(GO) test -run=XXX -bench=BenchmarkFuse -benchtime=300x ./internal/analysis/core/

experiment-fusion: ## Üretim motorunun sentetik entegrasyon ölçümü (yavaş, ~4 dk)
	$(GO) test $(GOFLAGS) -count=1 -v -timeout 120m \
		-run 'TestProductionFuse|TestPhase3A2_AlphaAtProductionWindow' ./tests/experiment/

# ==============================================================================
# Bütünlük ve izolasyon doğrulama — T-E01-12 / ADR-01, ADR-09
# ==============================================================================

.PHONY: verify-integrity verify-isolation

verify-integrity: check-psql ## ADR-01: hts_records ↔ ground_truth eşleşme kontrolü
	@echo "=== verify-integrity ==="
	@PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d $(POSTGRES_DB) \
		-t -A -c "\
		SELECT CASE WHEN count(*) = 0 THEN '✅ OK: eşleşmeyen kayıt yok' \
		       ELSE '❌ HATA: ' || count(*) || ' eşleşmeyen kayıt' END \
		FROM hts_records h \
		LEFT JOIN ground_truth g USING (run_id, event_id) \
		WHERE g.event_id IS NULL;"

verify-isolation: ## K6: S2/S4 rollerinin ground_truth'a erişemediğini doğrula (gerçek ACL testi)
	@bash scripts/verify-isolation.sh

.PHONY: test-adr41-integration
test-adr41-integration: ## ADR-41: Analysis ve Integrity motorlarının veritabanı rol ve GT izolasyonunu canlı test et
	@echo "=== ADR-41 Gerçek PostgreSQL Entegrasyon Doğrulaması ==="
	HTS_REQUIRE_LIVE_DB=1 \
	POSTGRES_HOST=$${POSTGRES_HOST:-localhost} \
	POSTGRES_PORT=$${POSTGRES_PORT:-5432} \
	POSTGRES_DB=$${POSTGRES_DB:-hts_kga} \
	POSTGRES_USER=$${POSTGRES_USER:-hts_admin} \
	POSTGRES_PASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" \
	HTS_ANALYSIS_DB_USER=$${HTS_ANALYSIS_DB_USER:-svc_analysis} \
	HTS_ANALYSIS_DB_PASSWORD=$${HTS_ANALYSIS_DB_PASSWORD:-analysis_dev_pw} \
	HTS_INTEGRITY_DB_USER=$${HTS_INTEGRITY_DB_USER:-svc_integrity} \
	HTS_INTEGRITY_DB_PASSWORD=$${HTS_INTEGRITY_DB_PASSWORD:-integrity_dev_pw} \
	$(GO) test $(GOFLAGS) -count=1 -v ./tests/isolation/ -run "Test[A-K]_.*"

# ==============================================================================
# Yardım
# ==============================================================================

.PHONY: help
help: ## Bu yardım metnini göster
	@echo "HTS-KGA — kullanılabilir komutlar:"
	@echo ""
	@echo "  Hızlı başlangıç: make demo   (tek komut — .env oluşturur, altyapıyı kurar, örnek senaryo koşturur)"
	@echo ""
	@grep -E '^[a-zA-Z_-]+:.*?##' Makefile | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2}'

.DEFAULT_GOAL := help

# ==============================================================================
# Bütünlük denetimi — Sprint 6 (E05, ADR-27..31)
# ==============================================================================

.PHONY: integrity-stream integrity-batch verify-k7

integrity-stream: ## Bütünlük akış fazı (kural 1, 3) — RUN_ID=... CONFIG=...
	HTS_INTEGRITY_MODE=stream HTS_CONFIG=$(CONFIG) HTS_RUN_ID=$(RUN_ID) \
		$(GO) run ./cmd/integrity

integrity-batch: ## Bütünlük toplu fazı (kural 5, 2) — RUN_ID=... CONFIG=...
	HTS_INTEGRITY_MODE=batch HTS_CONFIG=$(CONFIG) HTS_RUN_ID=$(RUN_ID) \
		$(GO) run ./cmd/integrity

verify-k7: check-psql ## K7 ölçümünü göster (integrity_metrics) — RUN_ID=...
	@PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql -h localhost -U $(POSTGRES_USER) -d $(POSTGRES_DB) -c "\
		SELECT rule_id, rule_name, findings, true_positives, injected, \
		       round(precision::numeric,4) AS precision, \
		       round(recall::numeric,4)    AS recall, \
		       sufficient, \
		       CASE WHEN precision IS NULL THEN 'ölçülemedi' \
		            WHEN NOT sufficient    THEN 'yetersiz' \
		            WHEN precision >= 0.90 THEN 'geçti' \
		            ELSE 'tutmadı' END AS k7 \
		  FROM integrity_metrics WHERE run_id = '$(RUN_ID)' ORDER BY rule_id;"

# ==============================================================================
# Tekrarlanabilirlik — Sprint 8 (ADR-34/K10, ADR-35)
# ==============================================================================

.PHONY: verify-k10

verify-k10: check-psql ## K10 ölçümünü göster — RUN_A=... RUN_B=... (aynı seed, iki run_id)
	@bash scripts/verify-k10.sh $(RUN_A) $(RUN_B)

# ==============================================================================
# API Gateway — Sprint 7 (E06/E07, ADR-12, ADR-13, ADR-33)
# ==============================================================================

.PHONY: gateway gateway-stop proto

gateway: ## API Gateway'i başlat (REST :8080 · gRPC :50051 · health :8086)
	$(GO) run ./cmd/gateway

gateway-stop: ## Gateway'in portlarını (8080/8086/50051/2116) zorla boşaltır
	@fuser -k -KILL 8080/tcp 8086/tcp 50051/tcp 2116/tcp 2>/dev/null; \
	echo "✅ Portlar boşaltıldı (zaten boşsa bu normaldir)."
	@echo "   Not: 'pkill -f cmd/gateway' güvenilmez olabilir — 'go run' sarmalayıcısını"
	@echo "   yakalar ama derlenmiş ikili farklı bir süreç olarak hayatta kalabilir."
	@echo "   Bu hedef bunun yerine PORTA göre kapatır."

proto: ## proto/ sözleşmesinden Go kodu üret (protoc + eklentiler gerekli)
	protoc --go_out=. --go_opt=module=$(MODULE) \
	       --go-grpc_out=. --go-grpc_opt=module=$(MODULE) \
	       proto/hts/v1/hts.proto
