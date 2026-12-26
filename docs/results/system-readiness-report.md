# HTS-KGA — Sistem Hazırlık Raporu (Faz 3.2)

**Tarih:** 2026-12-12
**Kapsam:** Mevcut sentetik veri altyapısının uçtan uca teknik doğrulaması.
Yeni özellik, büyük veri üretimi, 20 tekrarlı matris ve gerçek veri seti entegrasyonu bu fazın **dışındadır**.
**Kanıt dizini:** `docs/results/readiness-faz32/`
(`regression/`, `regression/p32-steps/`, `evidence/`, `99-end/`)

---

## 1. Yönetici özeti

**Karar: READY WITH LIMITATIONS.**

HTS-KGA mevcut sentetik veriyle uçtan uca doğru çalışıyor. Aşağıdaki zincirin her halkası **gerçek servis ikilileriyle**, izole test veritabanı ve izole Kafka topic'leri üzerinde çalıştırılıp doğrulandı:

> simülatör → Kafka → persister → bütünlük → analiz (svc_analysis) → validation → CAL kalibrasyonu → VAL değerlendirmesi (M0–M3)

Bu fazda kapatılan boşluk şuydu: kalibrasyon ve VAL halkası (`cmd/experiment`) daha önce yalnızca gerçek pilot verisiyle koşulmuştu. Artık küçük bir E2E testi var (`TestP32_…`, PASS). Bu test şunları doğruluyor:
- Yetersiz VAL örneklemi açıkça reddediliyor.
- CAL/VAL aboneleri ayrık.
- λ manifesti doğru taşınıyor.
- Dört model aynı olay kümesinde ölçülüyor.
- M0 tie-inclusive.
- Bootstrap aralıkları tutarlı.

Bulunan iki gerçek yazılım hatası `scripts/run-scenario.sh` içinde, en küçük değişiklikle düzeltildi (§14). Bu dosya CodeIdentity kapsamı dışında, yani kabul edilmiş pilotun köken kimliği değişmedi.

Kalan sınırlamalar (§13, §15) bilimsel zinciri etkilemiyor, ama açıkça bilinmeleri gerekiyor:
- **Gateway `/subscribers`:** uç noktası pilot ölçeğinde zaman aşımına düşüyor.
- **`Makefile:525`:** gerçek admin parolası commit edilmemiş bir satırda duruyor. Repo public olduğu için **commit öncesi kaldırılmalı**.
- **Prometheus:** host'taki UFW nedeniyle servisleri toplayamıyor.
- **Admin rolüyle çalışan servisler:** persister, validation ve simulator veritabanına admin rolüyle bağlanıyor.

Kabul edilmiş seed-42 pilotunun sonuçları değişmedi. 66 çıktı dosyasının SHA-256'sı, 80 koşunun kimlik listesi, üretim DB sayımları, Kafka offset'leri ve CodeIdentity birebir aynı (§11.4).

---

## 2. Çalışma ortamı ve Git durumu

| Öğe | Değer |
|---|---|
| Dizin | `/home/numan/Desktop/HTS` |
| Dal / HEAD | `main` / `9fd90d67c023de58f4beb3cc002fac3934c7165d` |
| Çalışma ağacı | kirli: 69 değiştirilmiş + 73 izlenmeyen giriş (bu fazdan önce 70; +3: P32 testi, bu rapor, `readiness-faz32/`); hiçbir şey stage'lenmedi, commit yapılmadı |
| Go | go1.26.5 |
| CodeIdentity `source_tree_sha256` | `acc576449c8a…` (pilot r2 ile **aynı**) |
| CodeIdentity `tracked_diff_sha256` | `b23351af2dcf…` (pilot r2 ile **aynı**) |
| Disk | 98 GB'ın 90 GB'ı dolu, **3,0 GB boş** (%97) |

Bu fazda değişen ve oluşturulan dosyalar:
- `scripts/run-scenario.sh` — değiştirildi (§14). CodeIdentity allowlist'inde **yok** (`pkg/codeid/codeid.go:277-321`).
- `tests/integration/p32_experiment_e2e_test.go` — yeni. `tests/` CodeIdentity dışında.
- `docs/results/system-readiness-report.md` — bu rapor.
- `docs/results/readiness-faz32/` — kanıtlar (328 KB).

---

## 3. Docker servis sağlık durumu

```
NAME             STATUS
hts-grafana      Up 3 hours
hts-kafka        Up 3 hours (healthy)
hts-postgres     Up 6 hours (healthy)
hts-prometheus   Up 3 hours
hts-redis        Up 3 hours (healthy)
```

| Servis | Kontrol | Sonuç |
|---|---|---|
| PostgreSQL | healthcheck, sorgular | sağlıklı; `hts_kga` 4.037 MB, `hts_kga_test` 141 MB |
| Kafka (KRaft, SASL/SCRAM) | healthcheck, admin dinleyicisi `:9094` | sağlıklı; topic'ler `hts.records`, `hts.groundtruth`, `__consumer_offsets` |
| Redis | `PING` → `PONG` | sağlıklı; `maxmemory 512 MB`, `allkeys-lru`, kullanılan 4 MB |
| Grafana | `/api/health` | `{"database":"ok","version":"11.6.1"}` |
| Prometheus | `/-/ready` | hazır, **ama 5 hedefin 5'i de `down`** (§13 S-3) |

---

## 4. Veri üretimi ve giriş katmanı

**İncelenen dosyalar:**
- `internal/simulator/event/record.go`
- `internal/simulator/run/run.go`
- `internal/simulator/event/pseudonym.go`

**Birim testleri** (`internal/simulator/event/record_test.go`, 10 test, PASS):
- `TestBuild_TAComesFromPkgTA`, `TestBuild_TADisabled`
- `TestBuild_UncoveredProducesNoRecord`, `TestBuild_PairSharesEventID`
- `TestBuild_NoLocationInRecord` — HTS kaydında konum yok.
- `TestBuild_PartitionKeyFromPkgSplit`

**Canlı doğrulama** (E2E, `configs/smoke.yaml`, 100 ajan, 3 gün):
- Simülatör `run_config` satırını açıp kapatıyor; `git_sha`, `config_hash` ve `code_identity` yazılı.
- `published_events` = yazılan `hts_records` (P1 testi: 3060 = 3060).
- `verify_integrity` 6/6 OK. Bu, `hts_records_without_ground_truth = 0` ve `ground_truth_without_hts_records = 0` demek, yani her kaydın GT'si var ve tersi de geçerli.
- **Geçersiz veri:** persister çözümlenemeyen mesajı atlayıp sayıyor (`Failed()`). Bozuk satır bütün partiyi düşürürse satır satır yeniden deniyor (`internal/persist/consumer.go:268-330`). Kayıp sessiz kalmıyor, çünkü `published_vs_stored_records` FAIL verir.
  - Birim testleri: `TestDecodeRow_RejectsGarbage`, `TestDecodeGroundTruthRow_RejectsBadPartition`.
- **Eksik envanter:** pilotta 26 "envanterde yok" uyarısının tamamı tasarım gereği sahte hücre kimliği taşıyan kural-1 enjeksiyon olaylarıydı (`faz3-pilot-remediation-report.md` §5). Bu fazda yeni bir eksik envanter durumu görülmedi.

**Ground Truth analizden izole** (ayrıntı §10):
- Analiz paketi simülatör paketine bağımlı değil (`tests/isolation/import_graph_test.go`, PASS).
- HTS kaydında konum alanı yok.

---

## 5. Kafka ve persister

**Topic ve ACL durumu** (salt-okunur, admin dinleyicisi):

```
== GT topic ACL'leri (hts.groundtruth) ==
principal=User:svc_gt_persister  operation=DESCRIBE/READ  ALLOW
principal=User:svc_simulator     operation=DESCRIBE/WRITE ALLOW
principal=User:svc_test          operation=DESCRIBE       ALLOW
```

`svc_analysis` ve `svc_integrity` için GT topic'inde **hiçbir ACL yok**.

| Soru | Cevap | Kanıt |
|---|---|---|
| Mesajlar doğru run_id ile ilişkileniyor mu? | Evet. Persister her satırın `run_id`'sini `HTS_RUN_ID` ile karşılaştırıyor; yabancıları atıp sayıyor. | `internal/persist/consumer.go:241`; E2E: `yabancı_koşu ≥ 1`, yabancı run DB'de 0 satır |
| Persister yalnız kendi koşusunu mu yazıyor? | Evet (`HTS_RUN_ID` verildiğinde). Verilmezse açık bir WARN log basılıyor. | `cmd/persister/main.go:129-140`; pilot r2: 4 koşuda yabancı sayaçları birikimli olarak tam tuttu (357.003 → 1.251.354) |
| Eski mesajlar yeni koşuya karışabilir mi? | Topic'te kalıyorlar (yeni tüketici grubu topic başından okuyor), ama **DB'ye yazılmıyorlar**. Analiz (`driver/consumer.go:283`) ve bütünlük akışı da run_id süzgeci uyguluyor. | P1 E2E testi + pilot |
| Tüketici grupları | Koşu başına özel grup (`run-records-<id>`, `run-gt-<id>`, `run-integrity-<id>`), otomatik commit kapalı, offset partiden sonra commit ediliyor (`consumer.go:164, 252`). | — |
| Test/üretim topic izolasyonu | Testler `hts.test.integ.<uuid>.*` önekini kullanıyor; `test-kafka-guard` `hts.test.` dışını reddediyor. Test sonunda topic'ler siliniyor (bu faz sonunda 0 test topic'i kaldı). | `Makefile:187`; `tests/integration/kafka_topics_test.go` PASS |

**Bulunan hata (düzeltildi, §14 D-1):**
- Betik üç akış sürecini `wait $PID_REC $PID_GT $PID_INT` ile bekliyordu.
- Bash bu durumda **yalnız sonuncunun** çıkış kodunu döndürür; `set -e`'ye rağmen çöken bir persister fark edilmez. Canlı gösterim:
  ```
  $ bash -c 'set -euo pipefail; (exit 3) & a=$!; (sleep 0.2; exit 0) & b=$!; wait $a $b; echo "devam etti, rc=$?"'
  devam etti, rc=0
  ```
- Aşağı akış bunu yine yakalıyordu ama hatayı yanlış adımda gösteriyordu:
  - toplu bütünlük önkoşulu: `count(hts_records) = published_events`;
  - validation önkoşulu: `ground_truth_yazıldı`.
- Veri bozulması mümkün değildi.

**Not:** testlerden kalan ~280 boş tüketici grubu var (`it-*`, `val-*`, `test-*`, `hts-analysis-test-*`). Zararsız metadata; bu fazda silinmedi.

---

## 6. PostgreSQL ve rol yetkileri

**Migration zinciri:**
- `001_schema.sql` … `011_analysis_counter_grant.sql`, 11 dosya, yalnız ileri yönlü.
- `make migrate-up` / `test-db-setup` bunları `psql -v ON_ERROR_STOP=1` ile sırayla uygular. Test DB'si her `test-db-setup`'ta 001–011'in tamamını yeniden uygular, yani zincir **tekrar uygulanabilir** durumda.
- Uygulama izini tutan bir `schema_migrations` tablosu yok. Uygulanmış durum katalogdan doğrulanıyor.

**Canlı yetki matrisi** (`hts_kga`, salt-okunur katalog sorgusu, tam çıktı `evidence/db-privileges-full.txt`):

| Rol | Tablo yetkileri (public) | SELECT dışı sütun yetkisi |
|---|---|---|
| `svc_analysis` | `cells` S · `estimates` I,S · `hts_records` S · `run_config` S · `audit_log` I | `run_config.analyzed_events` UPDATE (**yalnız bu**) |
| `svc_integrity` | `cells` S · `hts_records` S · `integrity_findings` I,S · `run_config` S · `audit_log` I | `run_config.inspected_records` UPDATE |
| `svc_gateway` | `cells, estimates, hts_records, integrity_findings, integrity_metrics, metrics, run_config` S · `audit_log` I | — |
| `svc_validation` | `ground_truth` S · `metrics` I,S · `integrity_metrics` I,S,U · diğerleri S | `integrity_metrics.*` UPDATE |
| `svc_gt_persister` | `ground_truth` I,S · `run_config` S | — |

**Ground Truth hypertable chunk'larına erişim:**

```
svc_analysis     | 0 | 31
svc_gateway      | 0 | 31
svc_gt_persister | 31 | 31
svc_integrity    | 0 | 31
svc_validation   | 31 | 31
```

- **Rol bayrakları:** beş `svc_*` rolünün hiçbiri superuser değil; hiçbirinde `createrole`, `createdb` veya `bypassrls` yok.
- **Canlı rol testleri** (`tests/integration/p1_analysis_role_test.go`, gerçek `svc_analysis` oturumu, `hts_kga_test`), 6/6 PASS:
  - `analyzed_events` güncellenebiliyor;
  - diğer 14 sütun SQLSTATE 42501 ile reddediliyor;
  - INSERT/DELETE reddediliyor;
  - GT SELECT reddediliyor.
- **Provenance:** `run_config` her koşu için `git_sha`, `config_hash`, `code_identity` (JSON) ve `model_validity` tutuyor. Pilot r2'nin dört koşusunda bu alanlar Faz 2.5 değerleriyle eşleşiyordu.
- **Bütünlük:** `verify_integrity(run_id)` altı kontrol yapıyor. Pilot r2'nin dört koşusu 6/6 OK. P1 E2E koşusu da 6/6 OK.

**Sınırlama (S-4):** persister, validation, simulator ve experiment veritabanına `.env`'deki **admin** kullanıcısıyla bağlanıyor (`dsnFromEnv()` → `POSTGRES_USER`):
- `cmd/persister/main.go:94`
- `cmd/validation/main.go:81`
- `cmd/simulator/main.go:117`
- `cmd/experiment/main.go:121`

`svc_gt_persister` ve `svc_validation` rolleri tanımlı ama bu servisler tarafından kullanılmıyor. GT izolasyonunu bu durum etkilemiyor, çünkü GT görmemesi gereken üç servis kendi rolüyle bağlanıyor ve rolünü çalışma anında doğruluyor:
- analiz ve bütünlük: `NewPoolWithRole` (ADR-41);
- gateway: `svc_gateway`.

En az yetki ilkesi ise GT görmesi zaten gereken servislerde DB katmanında uygulanmamış oluyor. Kafka katmanında bu servisler kendi principal'larını kullanıyor.

---

## 7. Analiz motoru

**İlgili birim, özellik (PBT) ve golden testler:** `go test ./...` içinde, PASS.

| Konu | Testler |
|---|---|
| Model varyantları M0–M3 | `internal/analysis/core/estimate_variant_test.go`: `TestEstimateVariant_AllModelsSumToOne`, `…_AblationOrthogonality`, `…_Deterministic`, `…_InvalidModel`, `…_NoTAInvariants_ScenariosBAndD` |
| HPD konturları | `contour_test.go` (12): `TestContours_PrefixNesting`, `…_MassReachesLevel`, `…_PolygonNesting`, `…_CentroidInsideGeometry` … |
| Komşu hücre baskınlığı | `density/dominance_test.go` (10): `TestDominance_MatchesBruteForce`, `TestPBT_DominanceMatchesBruteForce`, `…_MarginExcludesServing`, `…_ConcurrentReadsAreConsistent` … |
| Radyo yayılımı | `internal/rf/propagation_test.go` (12) + UMa/UMi/RMa testleri |
| Örnekleme / CAL-VAL | `sampling/sampling_test.go` (15): `TestPolicy_CalibrationAndValidationDisjoint`, `TestPolicy_ValidationSelectsOnlyV` … |
| Üretici ⟷ analiz tutarlılığı | `tests/consistency` (race modunda 384 s, PASS) |

**Canlı ve gerçek veri değişmezleri** (pilot r2 doğrulayıcısı, `pilot-seed42-r2/verify/`, bu fazda hash'leri değişmedi):
- **B ve D:** M1 = M0 ve M3 = M2, 66.869 / 66.869 olayda bit-düzeyinde aynı. A ve C'de hiçbir olayda aynı değil, yani kontrol ayırt edici.
- **M0:** dört senaryoda da 50/90/95 konturları tam desteğe eşit ve kütle 1 (tie-inclusive HPD).
- **Aynı olay kümesi:** `equal_evaluated_event_sets = true`. Tüm modellerde payda 67.131 → 66.869. Envanter araması model dallanmasından önce yapıldığı için süzgeç dört modelde ortak (`internal/analysis/core/estimate.go:242`).

**Bu fazdaki küçük E2E** (`TestP32_…`, smoke A, 856 VAL olayı):
- M0: 50/90/95 = 0,9988, alan 39,255 km², kütle 1.
- Dört model 854 / 856 olayda (aynı küme).
- Aynı seed ile iki ayrı koşuda (run `410e952a`, `97a436b7`) **M0 ve M1 sonuçları birebir aynı** çıktı (M@90 0,9988 / 0,9204). Kalibrasyonsuz modeller deterministik.

---

## 8. Kalibrasyon ve VAL

**Birim testleri** (PASS):
- `internal/validation/calibration/bisection_test.go` (12): `TestBisect_FindsKnownRoot`, `…_NeverEarlyStopsOnToleranceBand`, `…_DiscreteStepJump_NeverPicksBelowTarget`, `…_MonotonicityViolationAndMultipleRoots`, `…_FlatCurveDoesNotConverge`, `…_UnreachableRootBelowAndAboveRange`.
- `ablation/ablation_unit_test.go`: `TestVerifyDisjointSubscribers_AllEdgeCases`.
- `stats_bootstrap_test.go`: `TestSubscriberClusterBootstrap_DeterminismB5000AndClusterVariance`.
- `integrity/precision_recall_test.go`: `TestWilsonInterval_KnownValues`.
  - Wilson formülü (`precision_recall.go:392`) standart skor aralığı; [0,1]'e kırpılıyor.

### Yeni uçtan uca test — `TestP32_ExperimentCalibrationAndValidation_EndToEnd`

**Dosya:** `tests/integration/p32_experiment_e2e_test.go`

**Neden gerekliydi:** P1 E2E testi zinciri validation'a kadar götürüyor ama `cmd/experiment`'i çalıştırmıyordu. CAL/VAL halkası yalnızca gerçek pilot verisiyle (saatlerce) koşulmuştu.

**Yöntem:**
- smoke A (100 ajan, 3.060 kayıt), test DB, test topic'leri, gerçek `simulator`, `persister` ve `experiment` ikilileri;
- bootstrap B = 200 (yalnız tutarlılık sınanıyor);
- test sonunda yalnız kendi run_id'si temizleniyor.

**Gerçek çıktı:**

```
CAL: 2204 olay / 73 abone · VAL: 856 olay / 27 abone · kesişim=0
ret yolu: çıkış=exit status 1, mesaj yetersiz VAL'ı (27 abone) adlandırıyor, çıktı yazılmadı
CAL M2: λ=0.981771 kapsama=0.9000 hedef=0.90±0.005 kural=smallest_lambda_at_least_target kabul=true (target_met_within_tolerance) örneklem=200/2204 olay, 69/73 abone
CAL M3: λ=0.838542 kapsama=0.9000 hedef=0.90±0.005 kural=smallest_lambda_at_least_target kabul=true (target_met_within_tolerance) örneklem=200/2204 olay, 69/73 abone
VAL M0: olay=854/856 M@50=0.9988 M@90=0.9988 M@95=0.9988 mikro CI=[0.9964, 1.0000] makro=0.9989 CI=[0.9967, 1.0000] alan90=39.255 km²
VAL M1: olay=854/856 M@50=0.5129 M@90=0.9204 M@95=0.9660 mikro CI=[0.8925, 0.9461] makro=0.9147 CI=[0.8839, 0.9436] alan90=0.115 km²
VAL M2: olay=854/856 M@50=0.7845 M@90=0.8970 M@95=0.9227 mikro CI=[0.8358, 0.9569] makro=0.8910 CI=[0.8356, 0.9530] alan90=8.348 km²
VAL M3: olay=854/856 M@50=0.4766 M@90=0.8747 M@95=0.9145 mikro CI=[0.8226, 0.9192] makro=0.8715 CI=[0.8190, 0.9181] alan90=0.091 km²
--- PASS: TestP32_ExperimentCalibrationAndValidation_EndToEnd (171.86s)
```

**Sınanan özellikler:**

| Özellik | Nasıl sınandı | Sonuç |
|---|---|---|
| Abone sızıntısı yok | CAL/VAL kümeleri üretim yükleyicileriyle (`calibration.LoadCalibrationSet`, `ablation.LoadValidationSet`) **test içinde bağımsız** okunup kesişim sayıldı | kesişim 0 |
| Yetersiz örneklem açıkça raporlanıyor | Varsayılan kabul kontrolüyle deney çalıştırıldı | çıkış 1; mesaj "27 bağımsız abone" diyor; `meta.json` yazılmadı |
| Kalibrasyon sözleşmesi | Manifestte hedef 0,90, tolerans 0,005, kural `smallest_lambda_at_least_target`, kabul gerekçesi | M2 ve M3 `target_met_within_tolerance` |
| CAL alt-örneklemi | `sample_size ≤ |CAL olay|`, `subscriber_count ≤ |CAL abone|` | 200/2204 olay, 69/73 abone |
| VAL kalibrasyondan bağımsız | `HTS_CALIBRATE_ONLY` kipi VAL çıktısı yazmıyor; değerlendirme yalnız manifestteki λ'yı kullanıyor (`meta.model_lambdas` = manifest) | eşit |
| Aynı olay kümesi | `equal_evaluated_event_sets`; dört modelde başarılı/toplam olay | 854/856 × 4 |
| M0 tie-inclusive | M@50 = M@90 = M@95, kütle 1, alan50 = alan90 = alan95 = tam destek | sağlandı |
| Bootstrap tutarlılığı | Her modelde mikro ve makro için `0 ≤ alt ≤ p ≤ üst ≤ 1`; birincil metrik = M@90 | sağlandı |
| Küçük örneklem işaretli | `validation_subscribers_sufficient = false` | sağlandı |
| Rapor katmanı | `summary.csv`'deki `coverage_90` ve `subscriber_count` = `meta.json` | eşit |

**İlk denemede yakalanan test varsayımı hatası:**
- Test ilk çalıştırmada CAL abone sayısının (73) manifestteki `subscriber_count` ile eşit olmasını bekledi ve FAIL verdi (70 ≠ 73).
- İnceleme: kalibrasyon CAL kümesinin tamamını değil, `analysis.sample.calibration_events` kadar deterministik bir alt-örneklemi kullanıyor (`bisection.go:414`, `selectSample`). Pilotta da aynı durum vardı (726 / 775).
- Bu bir sistem hatası değil, testin yanlış varsayımıydı. Eşitlik yerine alt-küme ilişkisi sınanacak şekilde düzeltildi.

**Yeniden üretilebilirlik notu:** aynı seed ile iki ayrı smoke koşusunda M2 λ değeri 0,864583 ve 0,981771 çıktı. Nedeni, CAL alt-örnekleminin ve enjeksiyonların run_id'ye bağlı olması (bilinen durum, `experiment-storage-audit.md` §4). Smoke'ta örneklem yalnız 200 olay olduğu için fark büyük. Pilot ölçeğinde (2000 olay) λ bir koşu içinde deterministik; koşular arası değişkenlik 20 tekrarlı matrisin ölçmesi gereken şeyin bir parçası.

---

## 9. API ve Gateway

**Entegrasyon testleri:** `tests/integration/gateway_test.go`, PASS.

**Canlı kontrol:** gateway ikilisi kısa süreliğine geçici portlarda, `svc_gateway` rolüyle, **salt-okunur** olarak üretim verisine karşı çalıştırıldı (`evidence/gateway.log`).

| İstek | HTTP | Sonuç |
|---|---|---|
| `GET /api/v1/runs?limit=3` | 200 | Son koşular doğru: D `df390f89…` analyzed 3357, inspected = published 298117, seed 42 |
| `GET /runs?limit=-5` | 200 | Geçersiz limit varsayılana (50) düşüyor |
| `GET /estimates` (run_id yok) | 400 | `run_id zorunlu (ADR-13: görselleştirme daima filtrelidir)` |
| `GET /estimates?run_id=bozuk` | 400 | `run_id geçerli bir UUID olmalı` |
| `GET /estimates?run_id=00000000-…` | 400 | Nil UUID reddediliyor |
| `GET /estimates?run_id=<A>&bbox=1,2` | 400 | `bbox 'minLon,minLat,maxLon,maxLat' biçiminde olmalı` |
| `GET /estimates?run_id=<A>` (abone yok) | 400 | `subscriber zorunlu (ADR-13: tek abone, tek zaman aralığı)` |
| `GET /findings?run_id=<A>` | 400 | **Geometri sınırı çalışıyor:** `istek 3150 geometri döndürürdü, üst sınır 500 (ADR-13)` |
| `GET /cells?run_id=<A>` | 200 | 101.806 bayt GeoJSON |
| `GET /metrics?run_id=<A>` | 200 | K1–K3 satırları |
| `GET /integrity-metrics?run_id=<A>` | 200 | Kural metrikleri (ör. kural 1: 1172/1172) |
| `GET /subscribers?run_id=<A>&limit=2` | **500** | `timeout: context deadline exceeded` (15 s) → **S-1** |
| `/metrics` (Prometheus, `:2116`) | — | host'tan okunabiliyor: 49 metrik satırı |

**GT sızıntı taraması:** `cells`, `findings`, `metrics` ve `integrity-metrics` yanıtlarında `true_location`, `partition_key`, `injected_rule`, `agent_id` ve `ground_truth` dizgilerinden **hiçbiri** yok. Gateway rolünün GT tablosunda ve 31 GT chunk'ında yetkisi yok (§6).

**S-1 ayrıntısı:**
- `internal/gateway/query/metrics.go:81` (`Subscribers`) sorgusu bir koşunun tüm `hts_records` satırlarını `estimates` ile LEFT JOIN yapıp gruplandırıyor.
- `svc_gateway` rolüyle `EXPLAIN ANALYZE`: **Execution Time 31.300 ms** (nested loop, 320.577 satır; `evidence/gateway-subscribers-explain.txt`). Sunucu sınırı 15 s.
- Uç nokta küçük test verisinde çalışıyor (entegrasyon testi geçiyor), pilot ölçeğinde (298.117 kayıt) çalışmıyor.
- Etki: kullanıcı arayüzü abone seçme listesini dolduramıyor. `estimates` ucu, takma ad bilinirse çalışıyor.
- **Düzeltilmedi:** `internal/` altında bir değişiklik `source_tree_sha256`'yı değiştirir. Pilot kalibrasyon manifestleri CodeIdentity uyumluluğunu kontrol ettiği için (`internal/validation/calibration/manifest.go:553`) kabul edilmiş manifestler mevcut kodla uyumsuz hâle gelir. Bu karar kullanıcıya ait (§15).
- Önerilen en küçük düzeltme: sorguyu `estimates`'ten başlatmak (yalnız tahmini olan aboneler zaten döndürülüyor), yani `estimates (method='M') → hts_records` yönünde birleştirmek.

---

## 10. Güvenlik ve Ground Truth izolasyonu

**GT izolasyonu (üç katman, hepsi doğrulandı):**

1. **Kafka ACL:** `hts.groundtruth` yalnız `svc_gt_persister` (READ) ve `svc_simulator` (WRITE) için açık (§5).
2. **PostgreSQL:** `svc_analysis`, `svc_integrity` ve `svc_gateway`'in GT tablosunda ve 31 chunk'ın hiçbirinde yetkisi yok (§6). Analiz ve bütünlük servisleri her bağlantıda `current_user` ve GT yasağını doğruluyor (ADR-41). E2E sonunda gerçek `svc_analysis` oturumuyla `SELECT ground_truth` yeniden denendi: 42501.
3. **Kod bağımlılığı:** analiz, simülatör paketlerini içe aktarmıyor (`tests/isolation/import_graph_test.go`). HTS kaydı konum taşımıyor (`TestBuild_NoLocationInRecord`).

Gateway yanıtlarında GT alanı yok (§9).

**Sır taraması** (değerler yazdırılmadan, `.env`'deki 8 parola/tuz değeri aranarak):

| Kapsam | Eşleşme |
|---|---|
| Docker logları (postgres, kafka, redis, grafana, prometheus) | 0 |
| Bu fazın kanıt dizini `docs/results/readiness-faz32/` | 0 |
| Bu fazın gateway logu | 0 |
| `docs/` (csv/json hariç) | 3 dosya. Hepsi ADR-41'de bilinen sınırlama olarak belgelenmiş `*_dev_pw` geliştirme parolaları (`ADR-41` §4/1, `ADR-42-VALIDATION-AUDIT.md`) |
| Git'te izlenen dosyalar | `*_dev_pw` geliştirme parolaları (`.env.example`, `004_roles.sql`, `docker-compose.yml`, `scripts/*.sh`). Bilinen sınırlama. |
| **`Makefile:525`** | **`.env`'deki gerçek admin `POSTGRES_PASSWORD` değeri varsayılan olarak açık metin** → **S-2** |

**`HMAC_SALT`:** `.env`'de özel bir değer tanımlı (64 karakter). Hiçbir log veya izlenen dosyada geçmiyor. `.env` gitignore'da ve izlenmiyor.

**S-2 ayrıntısı:**
- `test-adr41-integration` hedefi `POSTGRES_PASSWORD=$${POSTGRES_PASSWORD:-<gerçek değer>}` biçiminde yazılmış.
- Satır HEAD'de yok, çalışma ağacındaki commit edilmemiş bir değişiklik (`git log -S` sonuç vermedi).
- Repo **public** olduğu için bu satır commit edilirse admin DB parolası yayımlanır.
- Makefile CodeIdentity kapsamında olduğu için bu fazda değiştirilmedi.
- **Commit öncesi kaldırılmalı:** varsayılan değer silinmeli, ör. `$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanımlı değil}`. Parola daha önce başka bir yere sızdıysa değiştirilmesi de önerilir.

**Ağ maruziyeti (S-5):**
- PostgreSQL `5432`, Redis `6379`, Kafka `9092`, Grafana `3000` ve Prometheus `9090` portları `0.0.0.0`'a yayınlanmış.
- Docker yayınlanmış portlarda UFW kurallarını atlar. Bu servisler yerel ağdan erişilebilir olabilir; **Redis parolasız**.
- Tehdit modeli tek makinedeki sentetik veri olduğu için kabul edilebilir, ama paylaşımlı bir ağda risk.

---

## 11. Test sonuçları

Bütün loglar `docs/results/readiness-faz32/regression/` altında, `.env` değerleri maskelenmiş olarak duruyor.

### 11.1 Birinci tur (P32 testi eklendikten hemen sonra)

| Komut | Çıkış | Süre | Sonuç |
|---|---|---|---|
| `go build ./...` | 0 | 6 s | PASS |
| `go vet ./...` | 0 | <1 s | PASS |
| `make vet-all` | 0 | 1 s | PASS (`-tags=experiment` dahil) |
| `go test -count=1 ./...` | 0 | 185 s | 35 paket `ok`, FAIL yok |
| `make test` (`-race`) | **2** | 612 s | 35 paket `ok`. **`tests/consistency` 10 dk varsayılan zaman aşımında kesildi** (`panic: test timed out after 10m0s`, o an çalışan test `TestSearchWidthCeiling`). Test hatası değil, süre aşımı. |
| `make test-integration` | **2** | 602 s | 60 alt test PASS. **`TestP32_…` FAIL** (test varsayımı, §8). Yeni test paketin süresini 10 dk sınırının üstüne çıkardığı için **`TestValidation_FullPipeline` zaman aşımında kesildi.** |

**Birinci turun değerlendirmesi:**
- **Race zaman aşımı:** aynı paket race olmadan 179 s, P-1 fazında race ile 370 s sürdü. Bu turda ağır gateway sorgularıyla eşzamanlı çalıştı (31 s'lik EXPLAIN dahil). Paket tek başına yeniden koşuldu (§11.2).
- **Entegrasyon zaman aşımı:** sorumlusu bu fazda eklenen test. P32 testi `HTS_RUN_P32_E2E=1` ile açılan isteğe bağlı bir teste dönüştürüldü (Makefile değiştirilmedi).
- **Kesilen testin artıkları:** yalnız test kaynaklarından temizlendi:
  - `hts_kga_test`: run `d0426a8f…` için 804 kayıt, 809 GT, 327 hücre, 745 tahmin, 1 `run_config` satırı;
  - Redis db1: 328 anahtar;
  - 2 test topic'i (`hts.test.integ.aab7023d856b.*`).
  - Üretim DB'sine ve topic'lerine dokunulmadı.

### 11.2 İkinci tur (düzeltmelerden sonra)

| Komut | Çıkış | Süre | Sonuç |
|---|---|---|---|
| `make test-integration` | 0 | 478 s | **70 alt test PASS, 0 FAIL**, 1 SKIP (`TestP32_…`, isteğe bağlı; nedeni: `HTS_RUN_P32_E2E=1 ile çalıştırın`) |
| `HTS_RUN_P32_E2E=1 make test-integration GOFLAGS='-run=TestP32_ -timeout=20m -v'` | 0 | 172 s | **`TestP32_…` PASS** |
| `go test -race -count=1 -timeout=30m ./tests/consistency/` | 0 | 384 s | **PASS**, yarış (data race) yok |

**`make test-long` bu fazda çalıştırılmadı.** Bu fazda değişen hiçbir şey uzun bilimsel sweep'leri etkilemiyor (kod CodeIdentity açısından aynı), ve görevde ilgili bir sorun da bulunmadı.

### 11.3 P1 E2E testi

`TestP1_ProductionPipeline_AnalysisRoleEndToEnd`, ikinci turda paketin içinde PASS. Zinciri gerçek ikililerle sınıyor:
- yabancı mesaj süzgeci;
- `analyzed_events` = analiz logu;
- tahmin sayısı = 5 × analiz edilen olay;
- önkoşullar 4/4;
- `verify_integrity` 6/6 OK;
- GT reddi.

P32 bu zinciri CAL/VAL halkasıyla tamamlıyor.

### 11.4 Korunan durum (son anlık görüntü `readiness-faz32/99-end/`, pilot r2 sonuyla karşılaştırma)

```
code_identity.json:     AYNI
experiment0.sha256:     AYNI
old-results.sha256:     AYNI
run_config-ids.sha256:  AYNI   (80 koşu)
db-counts.txt:          AYNI   (hts_records, ground_truth, estimates, cells, run_config)
kafka-offsets.txt:      AYNI
aux-files.sha256:       yalnız scripts/run-scenario.sh farklı (§14, kasıtlı)
pilot-seed42-r2/99-end/outputs.sha256: 66 dosya OK
```

---

## 12. Depolama kullanımının mevcut durumu

| Öğe | Boyut |
|---|---|
| Disk boş alan | **3,0 GB** (98 GB'ın %97'si dolu) |
| `hts_kga` | 4.037 MB (80 koşu; değişmedi) |
| `hts_kga_test` | 141 MB |
| pg_wal | 1,1 GB |
| Kafka verisi (konteyner katmanı `/tmp/kafka-logs`) | 448 MB; `hts.records` retention 7 gün |
| `docs/results/pilot-seed42-r2/` | 519 MB (çoğu `*-meta.json` ve `*-events.csv`) |
| Bu fazın kanıtları `readiness-faz32/` | 328 KB |
| Redis | 4 MB (db0: 5 pilot koşusu; db1: 13 test koşusu) |

Bu faz kalıcı büyük veri **üretmedi**. P32 testinin verisi (3.060 kayıt) test sonunda silindi. Önceki denetimin (`experiment-storage-audit.md`) bulguları geçerli. 20 tekrarlı matristen önce Kafka retention ve koşu sonrası temizlik kararları hâlâ açık.

---

## 13. Tespit edilen sorunlar

| # | Önem | Sorun | Konum | Durum |
|---|---|---|---|---|
| D-1 | Orta | Akış fazı persister hatalarını maskeliyor (`wait p1 p2 p3`) | `scripts/run-scenario.sh` | **Düzeltildi** (§14) |
| D-2 | Orta | `verify_integrity` FAIL olsa da betik "✅ tamamlandı" ile bitiyor | `scripts/run-scenario.sh` | **Düzeltildi** (§14) |
| S-1 | Orta (işlevsel) | Gateway `/subscribers` pilot ölçeğinde 31 s sürüyor ve 15 s'lik sınırda 500 dönüyor | `internal/gateway/query/metrics.go:81` | Açık; düzeltme önerildi (§9) |
| S-2 | **Yüksek (commit öncesi)** | Gerçek admin DB parolası Makefile'da varsayılan olarak açık metin | `Makefile:525` (commit edilmemiş) | Açık; commit öncesi kaldırılmalı (§10) |
| S-3 | Düşük | Prometheus hiçbir servis hedefini toplayamıyor: host UFW etkin, `DEFAULT_INPUT_POLICY="DROP"`. Konteynerden `host.docker.internal:2116` zaman aşımı veriyor, host'tan metrikler okunuyor. | Ortam (`/etc/ufw`) | Açık; sudo gerektirdiği için dokunulmadı |
| S-4 | Düşük | Persister, validation, simulator ve experiment admin DB rolüyle bağlanıyor | `cmd/*/main.go` `dsnFromEnv` | Açık; GT izolasyonunu etkilemiyor |
| S-5 | Düşük | Servis portları `0.0.0.0`'a açık; Redis parolasız | `deployments/compose/docker-compose.yml` | Açık |
| S-6 | Düşük | Test hijyeni: bazı entegrasyon testleri kendi koşusunu silmiyor (test DB'de 63 koşu birikmiş, bu faz +5). Ayrıca Redis db1'de 13 koşu, ~280 boş tüketici grubu, 18 `hts_no_gt_test_*` veritabanı (ADR-41 §4/5'te belgeli). | `tests/integration/*` | Açık; yalnız test kaynakları |
| S-7 | Düşük | Race modunda `tests/consistency` 384–600 s sürüyor, `make test`'in 10 dk varsayılan sınırına yakın; yük altında zaman aşımı oluyor | `Makefile:49` | Açık |
| S-8 | Bilgi | `run-scenario.sh` CodeIdentity kapsamında değil: orkestrasyon değişikliği köken kimliğine yansımıyor | `pkg/codeid/codeid.go:277` | Bilgi |
| S-9 | Bilgi | `verify_integrity` SKIP koşuyu başarısız saymıyor. P-1 türü bir hata (`analyzed_events` NULL) SKIP üretir. Bu durumu validation önkoşulu yakalıyor (pilot 1. deneme betik çıkışı 1 ile durdu). | `scripts/run-scenario.sh` | Bilgi |
| S-10 | Bilgi | `Makefile` `test-db-setup` açıklaması "001-009" diyor, gerçekte 001–011 uygulanıyor | `Makefile:149` | Bilgi |

---

## 14. Yapılan küçük düzeltmeler

### D-1 ve D-2 — `scripts/run-scenario.sh`

**D-1:** akış fazındaki her süreç ayrı bekleniyor. İlk hatada betik kesilmiyor, böylece yetim `go run` süreci kalmıyor; üç süreç bittikten sonra herhangi biri hatalıysa çıkış 1 dönüyor.

```bash
RC_REC=0; RC_GT=0; RC_INT=0
wait $PID_REC || RC_REC=$?
wait $PID_GT || RC_GT=$?
wait $PID_INT || RC_INT=$?
if [ "$RC_REC" -ne 0 ] || [ "$RC_GT" -ne 0 ] || [ "$RC_INT" -ne 0 ]; then
    echo "HATA: akış fazı başarısız (records=$RC_REC groundtruth=$RC_GT integrity=$RC_INT)" | tee -a "$LOG"
    exit 1
fi
```

**D-2:** `verify_integrity` tablosu yazdırıldıktan sonra FAIL satırı sayılıyor; FAIL varsa çıkış 1. WARN ve SKIP günlükte kalıyor, davranış değişmiyor.

**Doğrulama:**
- `bash -n` sözdizimi OK.
- Yeni bekleme mantığı dört durumda sınandı:
  ```
  durum [0 0 0] -> devam
  durum [3 0 0] -> HATA records=3 groundtruth=0 integrity=0
  durum [0 4 0] -> HATA records=0 groundtruth=4 integrity=0
  durum [0 0 5] -> HATA records=0 groundtruth=0 integrity=5
  ```
- FAIL sayım sorgusu kabul edilmiş koşularda 0 döndürüyor, yani geriye dönük ret yok:
  ```
  66382706-…(r2 A) -> FAIL=0
  626a4191-…(1. deneme A) -> FAIL=0
  ```

**Etki:**
- Bilimsel model, kabul kriterleri ve kod kimliği değişmedi; `scripts/` CodeIdentity allowlist'inde yok, `source_tree_sha256` ve `tracked_diff_sha256` aynı (§11.4).
- Değişiklik yalnız gelecekteki koşuların **başarısızlığı doğru adımda bildirmesini** sağlıyor.
- Betik bu fazda tam bir senaryo koşusuyla çalıştırılmadı; seed-42 ve 1.000 ajanlık koşular kapsam dışıydı. Değişen iki blok yukarıdaki gibi ayrı ayrı sınandı.

### Test eklendi — `tests/integration/p32_experiment_e2e_test.go`

CAL/VAL halkasının E2E testi (§8). İsteğe bağlı çalışıyor (`HTS_RUN_P32_E2E=1`), çünkü ~3 dk sürüyor ve varsayılan paketi 10 dk sınırının üstüne çıkarıyordu. `tests/` CodeIdentity dışında.

### Bilinçli olarak **yapılmayanlar**

- **S-1 gateway sorgusu ve S-2 Makefile parolası:** ikisi de CodeIdentity kapsamındaki dosyalarda (`internal/`, `Makefile`). Değişiklik kabul edilmiş pilot manifestlerinin kod kimliğiyle uyumunu bozar; karar kullanıcıya bırakıldı.
- **S-3 UFW:** sudo ve sistem değişikliği gerekiyor.
- **Test kalıntıları, tüketici grupları, `hts_no_gt_test_*` veritabanları:** temizlik bu fazın kapsamı dışında. Yalnız bu fazda kesilen testin artıkları temizlendi.

---

## 15. Kalan riskler

1. **Commit sırasında parola sızıntısı (S-2).** En acil risk. `git add -A` ile Makefile commit edilirse admin parolası public repoya girer.
2. **CodeIdentity ve düzeltme gerilimi.** `internal/` veya `Makefile` değişikliği kaynak hash'ini değiştirir; pilot manifestleri (`*-calibration.json`) mevcut kodla doğrulanamaz hâle gelir. S-1 ve S-2 düzeltmelerinin pilot yeniden değerlendirmesinden önce mi sonra mı yapılacağı, ve yeni bir kod kimliğinin pilot kabulüne nasıl bağlanacağı açık bir karar.
3. **Gözlemlenebilirlik kısmi.** Prometheus host servislerini toplayamıyor (S-3). Metrik uçları çalışıyor ama matris süresince merkezi izleme yok.
4. **Disk.** 3,0 GB boş. Önceki denetime göre, Kafka retention ve koşu sonrası temizlik kararları alınmadan 20 tekrarlı matris sığmaz.
5. **Koşular arası yeniden üretilebilirlik.** Aynı seed bit-düzeyinde aynı CAL alt-örneklemini vermiyor; λ koşudan koşuya değişiyor (smoke'ta 0,8646 / 0,9818). Bu bir hata değil, tasarımın sonucu. Tez metninde "seed 42 tekrar koşulursa aynı λ çıkar" denmemeli.
6. **Sentetik veri sınırları.** Bütün sonuçlar 3GPP TR 38.901 kanal modelleriyle üretilmiş sentetik veriye dayanıyor. Gerçek operatör verisinin dağılımını, hücre envanteri hatalarını ve ölçüm gürültüsünü temsil ettikleri iddia edilmemeli. Gerçek veri seti ayrı bir değerlendirme konusu (görev §8); bu fazda dış bağımlılık veya yeni format eklenmedi.
7. **Test süre payı.** Race modundaki tutarlılık testleri ve entegrasyon paketi 10 dk sınırına yakın (S-7). Yavaş bir makinede ya da eşzamanlı yük altında yalancı zaman aşımı görülebilir.

---

## 16. Nihai sistem hazırlık kararı

### **READY WITH LIMITATIONS**

**Gerekçe:** Temel çalışma zinciri (veri üretimi → Kafka → persister → bütünlük → analiz → validation → CAL kalibrasyonu → VAL değerlendirmesi) gerçek ikililerle ve izole test kaynaklarıyla uçtan uca doğrulandı. Son turda tüm testler PASS:
- birim ve race testleri;
- entegrasyon: 70 alt test;
- P1 ve P32 E2E testleri.

GT izolasyonu üç katmanda sağlam. Bilimsel değişmezler (aynı olay kümesi, M0 tie-inclusive, B/D eşitlikleri, CAL/VAL ayrıklığı) korunuyor. Kabul edilmiş pilot sonuçları değişmedi.

**Sınırlamalar** (zinciri bozmuyor ama bilinmeleri gerekiyor):
- S-2: commit öncesi kaldırılması gereken parola;
- S-1: gateway abone listesinin pilot ölçeğinde çalışmaması;
- S-3: Prometheus'un toplama yapamaması;
- S-4, S-5: DB rolleri ve ağ maruziyeti;
- §15/5–6: sentetik veri ve yeniden üretilebilirlik sınırları.

**Matristen önce kullanıcı kararı gerekenler:**
1. `Makefile:525`'teki varsayılan parolanın kaldırılması ve CodeIdentity etkisinin kabulü.
2. Gateway `/subscribers` sorgusunun düzeltilip düzeltilmeyeceği.
3. UFW'de Docker ağından host metrik portlarına (2112–2116) izin verilip verilmeyeceği.
4. Depolama denetimindeki Kafka retention ve koşu sonrası temizlik önerileri.

20 tekrarlı deney matrisi **başlatılmadı**.
