# Faz 3 — P-1 Düzeltmesi ve Seed-42 Pilotunun Yeniden Başlatılması

**Tarih:** 2026-12-12 · **Dal:** `main` · **HEAD:** `9fd90d67c023de58f4beb3cc002fac3934c7165d` (commit yapılmadı)
**Kanıt dizini:** `docs/results/pilot-seed42-r2/`
(`00-remediation/` düzeltme kanıtları · `00-baseline/` başlangıç · `sim/` A–D koşuları · `exp/` CAL/VAL · `99-end/` son)

İlk (başarısız) deneme ve kanıtları `docs/results/pilot-seed42/` altında **değiştirilmeden** duruyor.

---

## 1. P-1 kök nedeni

Commit edilmemiş ADR-41 değişikliği analiz motorunu en-az-yetkili `svc_analysis` rolüne geçirdi:

```
cmd/analysis-engine/main.go:168-172   AnalysisDSNFromEnv() + NewPoolWithRole(..., RoleAnalysis)
internal/storage/postgres/runs.go:61  UPDATE run_config SET analyzed_events = $2 WHERE run_id = $1
internal/storage/migrations/004_roles.sql:41
                                      GRANT SELECT ON cells, hts_records, run_config TO svc_analysis;
```

Bu role `run_config` üzerinde yazma yetkisi hiç verilmemişti. Bütünlük rolü için eşdeğer
yetki ise vardı (`006_integrity_detection.sql:187` →
`GRANT UPDATE (inspected_records) ON run_config TO svc_integrity`). Sonuç:

1. Analiz motoru kapanışta sayacı yazamadı: `permission denied for table run_config (SQLSTATE 42501)`.
   `cmd/analysis-engine/main.go:246` hatayı yalnız logluyor, süreç exit 0 veriyor.
2. `analyzed_events` NULL kaldı → `internal/validation/pipeline/precondition.go:158`
   (`analiz_tamamlandı`) koşuyu reddetti → `cmd/validation` exit 1.
3. `scripts/run-scenario.sh` (`set -euo pipefail`) durdu; `verify_integrity` 4. denetimi SKIP.

Analiz hesabının kendisi tamamlanmıştı: ilk A koşusunda 5.601 olay işlenmiş, 28.005 tahmin
yazılmıştı (= 5 × 5.601). Kusur yalnız defter tutmadaydı, ama hattı deterministik olarak
durduruyordu.

**Faz 2.5 bunu neden görmedi:** canlı köken testi yalnız `run_config` satırını yazıyordu;
analiz motorunu üretim rolüyle hiç çalıştırmamıştı.

## 2. Migration ve verdiği yetki

Yeni, yalnız ileri yönlü migration: [`internal/storage/migrations/011_analysis_counter_grant.sql`](../../internal/storage/migrations/011_analysis_counter_grant.sql)
(mevcut en yüksek numara 010 idi).

```sql
GRANT UPDATE (analyzed_events) ON run_config TO svc_analysis;
```

- **Yalnız tek sütun:** tablo düzeyinde UPDATE yok; INSERT, DELETE veya başka bir sütun yok.
- **Yalnız `svc_analysis`;** başka rolün yetkisi değişmedi; `ground_truth`'a dokunulmadı.
- Eski migration'lar **değiştirilmedi**. GRANT idempotent olduğu için yeniden uygulanabilir.

Uygulama:

| Veritabanı | Yöntem | Sonuç |
|---|---|---|
| `hts_kga_test` | `make test-db-setup` (mevcut migration döngüsü 001–011'i sırayla uygular) | exit 0, `→ 011_analysis_counter_grant.sql` |
| `hts_kga` (üretim) | `migrate-up`'ın kullandığı psql komutunun aynısı, **yalnız 011 dosyası için** (001–010'u yeniden koşmamak için) | `GRANT` |

Üretim veritabanında katalog (`00-remediation/prod-migrate-011.log`):

```
tbl_update | col_update | n_upd_cols | ins | del | gt_sel | gt_col
f          | t          | 1          | f   | f   | f      | f
```

## 3. Canlı rol testleri (izole `hts_kga_test`, gerçek `svc_analysis` girişi)

Test dosyası: [`tests/integration/p1_analysis_role_test.go`](../../tests/integration/p1_analysis_role_test.go).
Bağlantı, analiz motorunun üretimde kullandığı `postgres.AnalysisDSNFromEnv()` ile **gerçek
`svc_analysis` girişi** olarak açılıyor (SET ROLE yok, süper kullanıcı yok). Her testte şu
satır doğrulanıyor:

```
oturum: current_user=svc_analysis session_user=svc_analysis db=hts_kga_test superuser=false
```

**Migration'dan ÖNCE** (`00-remediation/role-tests-before-011.log`): P-1 yeniden üretildi.
`UpdateAnalyzedEventsAllowed`, `ProductionSetterWorks` ve `OtherColumnsDenied`
(katalog: `analyzed_events_UPDATE=false`) **FAIL**; diğer üçü PASS.

**Migration'dan SONRA** (`00-remediation/role-tests-after-011.log`): **6/6 PASS**.

| Test | Beklenen | Sonuç |
|---|---|---|
| `analyzed_events` UPDATE (ham SQL) | PASS | **PASS** → 4242 yazıldı, yönetici bağlantısından geri okundu |
| `analyzed_events` UPDATE (üretim yolu: `NewPoolWithRole(RoleAnalysis)` + `SetAnalyzedEvents`) | PASS | **PASS** → 777 |
| `run_config`'in diğer **14 sütununun tamamı** (katalogdan okunur) | RED | **RED** ×14, hepsi SQLSTATE 42501 |
| Katalog: tablo düzeyinde UPDATE / UPDATE yetkili sütun sayısı | false / 1 | **false / 1** |
| `run_config` INSERT | RED | **RED** (42501) |
| `run_config` DELETE | RED | **RED** (42501); seed satırı silinmedi |
| `ground_truth` SELECT / INSERT / UPDATE ve katalog | RED | **RED** ×3; `has_*_privilege` = false |
| Mevcut okumalar: `run_config`, `cells`, `hts_records`, `estimates`; `estimates`/`audit_log` INSERT | PASS | **PASS** |

## 4. Uçtan uca analiz testi

Test dosyası: [`tests/integration/p1_pipeline_e2e_test.go`](../../tests/integration/p1_pipeline_e2e_test.go).
`scripts/run-scenario.sh` ile aynı sırada, **gerçek üretim ikililerini** (`go build ./cmd/{simulator,persister,integrity,analysis-engine,validation}`)
alt süreç olarak çalıştırıyor. Kullanılan kaynakların hepsi izole: `hts_kga_test`, teste özel
`hts.test.integ.<uuid>.records/groundtruth` topic'leri (svc_test, `HTS_KAFKA_TEST_MODE=1`) ve
Redis DB 1. Test sayaçlara **hiç yazmıyor**, yalnız okuyup karşılaştırıyor.

Persister'lar başlamadan önce topic'lere **başka bir koşuya ait** bir kayıt ve bir GT mesajı
yazılıyor (süzgeç sınaması).

Regresyon koşumundaki kanıt (`00-remediation/regression/integration.log`; alt süreç logları
`00-remediation/e2e-steps/`):

| # | Adım | Kanıt |
|---|---|---|
| 1 | Benzersiz run_id | `19ac9440-0e61-4855-9c7e-26afec810071` (yabancı: `8f517551-…`) |
| 2 | Simülasyon (smoke: 100 ajan, 3 gün) | 3.060 kayıt yayınlandı; `git_sha` ve `config_hash` dolu |
| 3–4 | Kafka → persister, yalnız ilgili run_id | records yazılan=3.060, **yabancı=1** · gt yazılan=3.073, **yabancı=1** · yabancı run_id'nin DB satırı = **0** |
| 5 | Analiz motoru gerçek `svc_analysis` rolüyle | `NewPoolWithRole` her bağlantıda `current_user=svc_analysis`'i doğruluyor; motor exit 0, `analiz sayacı yazılamadı` **yok** |
| 6 | Analiz tamamlandı | motor logu `işlenen_olay=248, tahmin_satırı=1240` |
| 7 | **`analyzed_events` analiz kodunca yazıldı** | `run_config.analyzed_events = 248` = motorun işlediği; `estimates = 1240 = 5 × 248` |
| 8 | `cmd/validation` koşuyu hazır kabul ediyor | `CheckPreconditions`: 4/4 passed (`analiz_tamamlandı: 248 olay, 1240 tahmin satırı`); `cmd/validation` exit 0 |
| 9 | `verify_integrity(run_id)` | **6/6 OK** (estimates_per_analyzed_event OK 1240) |
| 10 | GT izolasyonu | aynı rolle `SELECT ground_truth` → RED (42501) |

Test kendi verisini temizliyor (test DB'de iki run_id için 0 satır kaldığı doğrulandı) ve
teste özel topic'leri siliyor.

**Testin kendisinde düzeltilen iki hata** (koşumlar logda): (a) Kafka önek türetmesi
(`TopicsForPrefix` sözleşmesi `<önek>records`); (b) `defer pool.Close()` temizlikten önce
çalışıyordu → `t.Cleanup` sırasına alındı. İkisi de üretim koduna dokunmadı.

### Regresyon seti (`00-remediation/regression/summary.txt`)

| Komut | Exit | Sonuç |
|---|---:|---|
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `make vet-all` | 0 | `experiment` tag'li paketler dahil |
| `go test ./...` | 0 | 36 paket ok, 0 FAIL |
| `make test` (race) | 0 | 36 paket ok, 0 FAIL, veri yarışı yok (381 s) |
| `make test-integration` | 0 | **43 PASS · 0 FAIL · 0 SKIP** (önceki 36 + 7 yeni P-1 testi; 417 s) |

## 5. 26 "hücre envanterde yok" uyarısının analizi

İlk A koşusunun (626a4191…) logundaki 26 uyarı tek tek çıkarıldı ve GT etiketleriyle
eşleştirildi (salt-okuma):

```
injected_rule | partition_key | covered | n  | cell_in_run_inventory | cell_in_any_inventory | record_cell_matches
            1 | V             | t       | 26 |                     0 |                     0 |                  26
```

- **Hepsi enjekte bütünlük kuralı 1** olayları: 26 olay, 26 farklı hücre, hepsi VAL'de.
- Kayıttaki `cell_id` uyarıdaki kimlikle birebir aynı, yani **eşleme veya ID hatası değil**.
- Hücre **hiçbir koşunun envanterinde yok**. Bu, kural 1'in tanımı gereği böyle:
  `internal/simulator/event/injector/injector.go:236-244`, sahte hücre kimliğini envanterin
  hiç kullanmadığı ayrı bir UUID namespace'inden üretiyor.

**Modeller arası etki:** `core.EstimateVariant` envanter aramasını model dalına girmeden önce
yapıyor (`internal/analysis/core/estimate.go:242-244`). Bu yüzden bilinmeyen hücre M0, M1, M2
ve M3'te **aynı hatayla** reddediliyor; hiçbir model diğerlerinden farklı olay kaybetmiyor.
Ablation, `VerifyEqualEvaluatedEventSets` ile dört modelin birebir aynı sıralı olay listesini
değerlendirmesini her deneyde zorunlu kılıyor; liste farklıysa deney hata ile duruyor
(`internal/validation/ablation/ablation.go:377`).

Bu, bütün modelleri aynı şekilde etkileyen **ortak bir filtre**. Paydadaki etkisi §10'da
senaryo bazında sayısal olarak gösteriliyor. Envanter, olay veya model verisi değiştirilmedi.

Yeni koşulardaki uyarı sayıları: A 22 · B 22 · C 18 · D 15 (aynı sınıf; sayı neden değişiyor → §6).

## 6. İlk A koşusu ile yeniden çalıştırılan A koşusunun ayrımı

| | İlk deneme (RET) | Yeniden çalıştırma |
|---|---|---|
| run_id | `626a4191-ef11-4e9b-8adb-a3374e7180ed` | `66382706-812d-4059-b70c-2b40bc4ba536` |
| Çıktı dizini | `docs/results/pilot-seed42/` | `docs/results/pilot-seed42-r2/` |
| `source_tree_sha256` | `ef1462f0…` | `acc57644…` (011 + iki test dosyası) |
| `tracked_diff_sha256` | `b23351af…` | `b23351af…` (izlenen dosyalar değişmedi; yeni dosyaların hepsi izlenmiyor) |
| `analyzed_events` | **NULL** | **5.615** |
| Betik | exit 1 | exit 0 |
| `verify_integrity` | 5 OK · 1 SKIP | **6 OK** |

İlk A koşusu **silinmedi, değiştirilmedi, başarılı olarak işaretlenmedi**. r2 başında ve
sonunda alınan parmak izi aynı (`00-baseline/failed-A-fingerprint.txt` ↔ `99-end/`):
`run_config` satır md5'i `910d3d0e…`, `analyzed_events=NULL`, 298.117 / 299.296 / 28.005 / 327 / 3.153.
(Not: 011 artık `svc_analysis`'in bu satırın sayacını yazmasına teknik olarak izin veriyor;
hiçbir süreç bu run_id ile başlatılmadı.)

### Aynı seed iki koşuda aynı veriyi mi üretti?

Run_id'den bağımsız alanlarla karşılaştırıldı (salt-okuma):

| Alan | Sonuç |
|---|---|
| GT konumları, C/V ayrımı, enjeksiyon etiketleri (C 231.877 / V 67.419; enjekte 4.531 / 1.323) | **bit düzeyinde aynı** (md5 eşit) |
| Kayıt zamanları, TA değerleri | **aynı** |
| Temiz olaylarda hizmet veren hücre konumu + azimut + TA, olay başına (zaman, ajan) | **0 fark** |
| Enjekte olaylarda hücre/TA | 290 olay farklı (kural 1: 106 · kural 2: 119 · kural 3: 64 · kural 5: 1) |
| `event_type` | **farklı** (ör. MOC 74.493 → 73.945) |

Enjekte olayların içeriği run_id'ye tuzlanmış olay kimliğinden türetiliyor (ADR-35 deseni);
bu, iki koşu arasındaki 5.601 ↔ 5.615 analiz edilen olay ve 26 ↔ 22 uyarı farkını açıklıyor.
`event_type` ise seed'e bağlı deterministik üretilmiyor. Analiz, kalibrasyon ve ablation
paketleri `event_type`'ı **hiç okumuyor** (grep ile doğrulandı); konum tahminini
etkilemiyor. Yine de K10 (tekrarlanabilirlik) için açık bir bulgu (§13).

---

## 7. A–D yeni koşu sonuçları

Her senaryo `scripts/run-scenario.sh configs/<s>.yaml docs/results/pilot-seed42-r2/sim` ile,
**sırayla ve dur-kuralıyla** koşturuldu (A önce ve tek başına; B→C→D zinciri ilk hatada ve
boş disk 2,3 GB'ın altına inerse duracak şekilde kuruldu). `make simulate` kullanılmadı.
Senaryo özetleri: `sim/<s>.summary.txt`.

| | A urban_ta | B urban_no_ta | C rural_ta | D rural_no_ta |
|---|---|---|---|---|
| run_id | `66382706-812d-4059-b70c-2b40bc4ba536` | `4945107d-b7b1-47b9-bd6d-1b57d89dee9c` | `d9baed7e-9cab-4fb1-9047-eba0bdfa0838` | `df390f89-62a7-4a2b-a98b-d8d028b9fc58` |
| Betik exit / ERROR satırı | 0 / 0 | 0 / 0 | 0 / 0 | 0 / 0 |
| Süre | 3 dk 50 s | 4 dk 43 s | 1 dk 46 s | 1 dk 47 s |
| `config_hash` | `ecfe7ab5…` | `c18a4981…` | `43af3375…` | `369a7529…` |
| (= Faz 2.5 canlı testindeki hash) | ✔ | ✔ | ✔ | ✔ |
| `git_sha` | `9fd90d67…` | `9fd90d67…` | `9fd90d67…` | `9fd90d67…` |
| `code_identity.source_tree_sha256` | `acc57644…` | `acc57644…` | `acc57644…` | `acc57644…` |
| Yayınlanan = `hts_records` | 298.117 | 298.117 | 298.117 | 298.117 |
| `ground_truth` (GT persister yazılan) | 299.296 | 299.296 | 299.296 | 299.296 |
| Records persister: yabancı atılan | 357.003 | 655.120 | 953.237 | 1.251.354 |
| GT persister: yabancı atılan | 355.022 | 654.318 | 953.614 | 1.252.910 |
| Analiz: işlenen olay | 5.615 | 5.618 | 3.340 | 3.357 |
| Tahmin satırı (= 5 × işlenen) | 28.075 | 28.090 | 16.700 | 16.785 |
| **`analyzed_events`** | **5.615** | **5.618** | **3.340** | **3.357** |
| `cmd/validation` | geçti (F.1–F.5) | geçti | geçti | geçti |
| `verify_integrity` | **6/6 OK** | **6/6 OK** | **6/6 OK** | **6/6 OK** |
| Kural-1 "hücre envanterde yok" uyarısı | 22 | 22 | 18 | 15 |
| Boş disk (koşu sonu) | 5,3 GB | 4,6 GB | 4,3 GB | 3,9 GB |

**Persister izolasyonu, sayısal kanıt:** her koşuda atılan yabancı mesaj sayısı, bir önceki
koşudaki sayı artı o koşunun kendi mesajları kadar artıyor
(records: 58.886 [eski] + 298.117 [ilk A] = 357.003; +298.117 = 655.120; … GT için de aynı).
Yani her persister topic'teki **bütün** geçmişi okudu ve **yalnız** kendi run_id'sini yazdı.

Üretim analizinin (`cmd/validation`, kalibrasyonsuz, `estimates` tablosu) M@90 özeti tanısal
amaçlı `sim/<s>.summary.txt` içinde duruyor. Pilotun bilimsel sonuçları değil; bunlar §10–11.

## 8. CAL/VAL abone sayıları

`verify/cal-val-split.txt` (veritabanından; `subscriber-sha256-v2`, `split_ratio=0,80`):

| | CAL aboneleri | VAL aboneleri | Ajan kesişimi | Takma ad kesişimi | CAL kayıt | VAL kayıt |
|---|---:|---:|---:|---:|---:|---:|
| A, B, C, D (her biri) | 775 | **225** | **0** | **0** | 230.986 | 67.131 |

- Ayrım hash tabanlı olduğu için gerçek oran %77,5 / %22,5. Faz 2.5'in ~811/189 öngörüsü bir
  tahmindi; ölçülen değer bu.
- 225 VAL abonesi ≥ 100 asgari şartını karşılıyor; dört meta dosyasında da
  `validation_subscribers_sufficient=true`.
- Deney koşturucusu `VerifyDisjointSubscribers` ile ayrıklığı zorunlu kılıyor.
- Kalibrasyonun kullandığı CAL alt-örneklemi: kentselde 5.000 olay / 774 abone, kırsalda
  2.000 olay / 726 (C) ve 712 (D) abone. Değerler config'teki `sample` sınırından geliyor.

## 9. Lambda kalibrasyon sonuçları (yalnız CAL)

Komut: `make pilot-calibrate` (`HTS_PILOT_MAIN_MATRIX=true`, `HTS_CALIBRATE_ONLY=true`, B=2000).
Pilot köken kapısı dört senaryoda da geçti. Yöntem Guarded Coarse-Bracket + Fixed-Precision
Bisection; ε = 0,01; hedef 0,90 ± 0,005; seçim kuralı `smallest_lambda_at_least_target`.

| Senaryo | Model | λ\* | CAL kapsama @λ\* | bir alt λ'da | TargetMet | SearchConverged | Bracketed | DiscreteStraddle | LocalMonotone | MonotonicityWarning | Kabul | Değerlendirme | Süre |
|---|---|---:|---:|---:|---|---|---|---|---|---|---|---:|---:|
| A | M2 | 0,981771 | 0,90034 | 0,89834 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 13 | 56 dk (A toplam) |
| A | M3 | 1,053385 | 0,90014 | 0,89994 | ✔ | ✔ | ✔ | ✘ | ✔ | **✔ (uyarı)** | ✔ | 18 | |
| B | M2 | 0,968750 | 0,90171 | 0,89990 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 13 | 58 dk |
| B | M3 | 0,968750 | 0,90171 | 0,89990 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 13 | |
| C | M2 | 1,229167 | 0,90065 | 0,89814 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 13 | 5,7 dk |
| C | M3 | 1,027344 | 0,90015 | 0,89965 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 18 | |
| D | M2 | 1,229167 | 0,90070 | 0,89920 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 13 | 5,6 dk |
| D | M3 | 1,229167 | 0,90070 | 0,89920 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | ✔ | 13 | |

Sekiz kalibrasyonun tamamı `acceptance_reason = target_met_within_tolerance`.
**DiscreteStraddle hiç oluşmadı**, dolayısıyla Faz 1.3'ün straddle protokolüne başvurmak
gerekmedi. Manifestler `exp/<L>-calibration.json` dosyalarında; SHA-256'ları `99-end/outputs.sha256`'da.

**A·M3 monotonluk uyarısı:** kaba taramada kapsama eğrisi λ = 2,17'de 0,9354'e çıkıp
λ = 3,0'da 0,9278'e iniyor; yani küresel olarak monoton değil. Seçilen noktada
`local_monotone=true` ve hedef bandı içeriden sağlanıyor (alt komşu 0,89994 < 0,90 ≤ 0,90014).
Kabul kuralı gevşetilmedi; uyarı burada olduğu gibi raporlanıyor.

**İlk deneme (C):** C kalibrasyonu ilk denemede **121 s sonra** `timeout: context deadline exceeded`
ile durdu (`exp/C-calibrate.attempt1-timeout.log`). Neden: B, C ve D'yi paralel başlattım ve
üç süreç aynı anda DB'den veri yüklerken `cmd/experiment/main.go:117`'deki 120 saniyelik
başlangıç sınırı aşıldı. Kalibrasyon hiç başlamamıştı; λ, manifest veya sonuç üretilmemişti.
Aynı komutla yeniden çalıştırıldı (exit 0). Bu bir altyapı zaman aşımı; bilimsel bir ret değil
ve sonucu seçerek tekrar koşturma değil.

**B/D λ tutarlılığı:** TA'sız senaryolarda M2 = M3 λ'ları birebir eşit (B: 0,96875; D: 1,229167).

## 10. M0–M3 VAL karşılaştırması

Komut: `make pilot-evaluate` (kilitli manifest; `HTS_CALIBRATE_ONLY` ve
`HTS_EXPERIMENT_CALIBRATE` boş; `HTS_MIN_VAL_SUBSCRIBERS=100`). Dört meta dosyasında da:

- `lambda_source = calibration_file:…`, `calibration_manifest_sha256` manifestle eşleşiyor;
- `cross_seed_evaluation = false`, `equal_evaluated_event_sets = true`;
- `search_width_deg = 180`, `include_angular = false`, `strict_model_validity = true`.

**Payda (her senaryoda aynı):** 67.131 kapsanmış VAL olayı → **66.869 değerlendirildi**.
Atılan 262 olayın **tamamı** kural-1 olayları (hücresi envanterde yok; `verify/denominators.txt`).
Dört model **birebir aynı 66.869 olayı** değerlendirdi: ablation `VerifyEqualEvaluatedEventSets`
ile, ayrıca olay CSV'lerinden bağımsız olarak (`equal_event_lists_from_csv = true`).

**Birincil metrik: event-micro kapsama @90**, abone-kümeli bootstrap %95 CI (sistemin
kendisi, B = 2000, 225 bağımsız abone, 2000/2000 geçerli replika):

| Senaryo | M0 | M1 | M2 | M3 |
|---|---|---|---|---|
| A urban + TA | 99,58 [99,53; 99,64] | 90,32 [89,49; 91,12] | 89,82 [88,03; 91,52] | **90,26 [89,03; 91,41]** |
| B urban, TA yok | 99,58 [99,53; 99,64] | = M0 | 89,53 [87,69; 91,28] | = M2 |
| C rural + TA | 99,48 [99,19; 99,64] | 88,86 [87,24; 90,31] | 90,82 [88,46; 92,88] | **89,04 [87,16; 90,88]** |
| D rural, TA yok | 99,48 [99,19; 99,64] | = M0 | 90,82 [88,46; 92,88] | = M2 |

**İkincil (tanısal): subscriber-macro @90**, sistem CI'si: A M3 90,23 [88,99; 91,39] ·
B M2 89,51 [87,65; 91,28] · C M3 89,05 [87,20; 90,88] · D M2 90,85 [88,48; 92,89].
Micro ile macro arasındaki fark her model ve senaryoda < 0,1 puan; `heavy_caller_skew_warning`
16/16 false.

**Kalibre edilmiş her model (M2, M3) için VAL @90 CI'si 0,90'ı içeriyor.** M1 kalibre edilmiyor
(λ yok); C'de 0,90'ın altında kalıyor, CI üst sınırı 90,31.

**Ayrı tutulan taban çizgileri** (M0–M3 ile karıştırılmadı; kalibrasyonsuz, TA'sız):
B0 (360° r_max diski) kapsama 99,6 %, alan 78,9 km² · B1 (65° fiziksel sektör) kapsama 58,5–58,9 %, alan 14,2 km².

## 11. M@50 / M@90 / M@95 ve güven aralıkları

İki tür aralık var ve bunlar **aynı şeyi ölçmüyor**:

- **Bootstrap:** abone-kümeli, olay ağırlıklı oran, B = 2000. @90 için sistemin değeri; @50 ve
  @95 için aynı yöntem rapor tarafında olay CSV'lerinden yeniden üretildi. Yeniden üretilen @90
  aralıkları sistemle 0,3 puan içinde örtüşüyor; bu yöntemin çapraz doğrulaması.
- **Wilson:** olayları bağımsız varsayıyor (i.i.d.). Aynı abonenin olayları korele olduğu için
  Wilson aralıkları bootstrap'ten **~10–20 kat dar**. Faz 1.3 bu yüzden bootstrap'i birincil
  seçti. Wilson yalnız karşılaştırma için veriliyor ve çıkarımda kullanılmamalı.

Tam tablo: `verify/summary-table.txt` ve `verify/pilot-summary.json`.

| Sen. | Model | M@50 | boot CI | Wilson | M@90 | boot CI | Wilson | M@95 | boot CI | Wilson |
|---|---|---:|---|---|---:|---|---|---:|---|---|
| A | M0 | 99,58 | [99,53; 99,64] | [99,53; 99,63] | 99,58 | [99,53; 99,64] | [99,53; 99,63] | 99,58 | [99,53; 99,64] | [99,53; 99,63] |
| A | M1 | 51,04 | [48,92; 53,36] | [50,66; 51,42] | 90,32 | [89,49; 91,12] | [90,09; 90,54] | 94,94 | [94,38; 95,49] | [94,77; 95,10] |
| A | M2 | 74,73 | [71,70; 77,70] | [74,40; 75,06] | 89,82 | [88,03; 91,52] | [89,59; 90,04] | 92,24 | [90,70; 93,74] | [92,03; 92,44] |
| A | M3 | 50,78 | [48,33; 53,33] | [50,40; 51,16] | 90,26 | [89,03; 91,41] | [90,03; 90,48] | 94,90 | [94,04; 95,74] | [94,73; 95,06] |
| B | M0=M1 | 99,58 | [99,53; 99,64] | [99,53; 99,63] | 99,58 | [99,53; 99,64] | [99,53; 99,63] | 99,58 | [99,53; 99,64] | [99,53; 99,63] |
| B | M2=M3 | 74,30 | [71,13; 77,25] | [73,97; 74,63] | 89,53 | [87,69; 91,28] | [89,29; 89,76] | 92,12 | [90,46; 93,63] | [91,91; 92,32] |
| C | M0 | 99,48 | [99,16; 99,64] | [99,42; 99,53] | 99,48 | [99,19; 99,64] | [99,42; 99,53] | 99,48 | [99,16; 99,64] | [99,42; 99,53] |
| C | M1 | 50,41 | [47,24; 53,49] | [50,03; 50,79] | 88,86 | [87,24; 90,31] | [88,62; 89,10] | 95,11 | [94,24; 95,96] | [94,94; 95,27] |
| C | M2 | 63,64 | [59,71; 67,66] | [63,27; 64,00] | 90,82 | [88,46; 92,88] | [90,60; 91,04] | 94,24 | [92,28; 95,93] | [94,06; 94,41] |
| C | M3 | 50,96 | [47,52; 54,54] | [50,58; 51,34] | 89,04 | [87,16; 90,88] | [88,80; 89,27] | 94,86 | [93,53; 96,05] | [94,69; 95,03] |
| D | M0=M1 | 99,48 | [99,19; 99,64] | [99,42; 99,53] | 99,48 | [99,19; 99,64] | [99,42; 99,53] | 99,48 | [99,19; 99,64] | [99,42; 99,53] |
| D | M2=M3 | 63,64 | [59,38; 67,48] | [63,27; 64,00] | 90,82 | [88,46; 92,88] | [90,60; 91,04] | 94,24 | [92,39; 96,06] | [94,06; 94,41] |

**HPD alanları ve konum hatası** (medyan; hata = @90 bölgesinin posterior ortalaması (centroid)
ile gerçek konum arasındaki mesafe):

| Sen. | Model | Alan @50 km² | Alan @90 km² | Alan @95 km² | Ort. alan @90 | Hata medyan / ort. / p90 / p95 (m) |
|---|---|---:|---:|---:|---:|---|
| A | M0 | 39,25 | 39,25 | 39,25 | 39,28 | 1.823 / 1.773 / 2.012 / 2.053 |
| A | M1 | 0,046 | 0,100 | 0,115 | 0,139 | 199 / 308 / 516 / 855 |
| A | M2 | 0,418 | 5,733 | 8,108 | 6,807 | 1.201 / 1.427 / 2.847 / 2.942 |
| A | M3 | **0,033** | **0,082** | **0,097** | 0,088 | **163 / 279 / 475 / 809** |
| B | M0=M1 | 39,25 | 39,25 | 39,25 | 39,28 | 1.823 / 1.773 / 2.012 / 2.053 |
| B | M2=M3 | 0,398 | 5,491 | 7,883 | 6,691 | 1.174 / 1.419 / 2.847 / 2.943 |
| C | M0 | 39,44 | 39,44 | 39,44 | 39,29 | 1.376 / 1.463 / 1.941 / 2.155 |
| C | M1 | 0,351 | 0,741 | 0,838 | 0,813 | 813 / 1.031 / 1.593 / 1.852 |
| C | M2 | 3,546 | 11,633 | 14,887 | 12,551 | 1.041 / 1.318 / 2.322 / 2.690 |
| C | M3 | **0,214** | **0,565** | **0,682** | 0,567 | **629 / 892 / 1.512 / 1.958** |
| D | M0=M1 | 39,44 | 39,44 | 39,44 | 39,29 | 1.376 / 1.463 / 1.941 / 2.155 |
| D | M2=M3 | 3,546 | 11,633 | 14,887 | 12,551 | 1.041 / 1.318 / 2.322 / 2.690 |

**Temiz ve enjekte olaylar** (tanısal; birincil metrik değişmedi; `verify/clean-vs-injected.txt`):
değerlendirilen 66.869 olayın 773'ü kural 2/3/5 ile enjekte edilmiş, bozulmuş kayıt
(266 uzak hücre, 245 zaman kaydırma, 262 cihaz kimliği). Bunlarda kapsama ~%58–66. Yalnız
66.096 temiz olay üzerinde M@90: A M3 90,62 · B M2 89,90 · C M3 89,39 · D M2 91,19
(toplamdan +0,35–0,4 puan).

## 12. TA değişmezleri ve M0 tie-inclusive (hücre olasılık vektörü düzeyinde)

Doğrulayıcı ablation ile **aynı seçeneklerle** (`ablation.go:478-520`) her VAL olayında
`core.EstimateVariant` çağırıyor ve kütle vektörlerini hücre hücre karşılaştırıyor. Repo
dışında, `go run -overlay` ile derlendi; repoya dosya eklenmedi ve CodeIdentity bozulmadı.
Kaynak: `verify/tools/invariant_verifier.go.txt`; çıktılar: `verify/<L>-invariants.txt`.

| Senaryo | TA | Değerlendirilen | M1 vs M0: aynı olay / maks \|Δ\| | M3 vs M2: aynı olay / maks \|Δ\| | Beklenen | Sonuç |
|---|---|---:|---|---|---|---|
| A | var | 66.869 | 0 / 0,346 | 0 / 0,399 | farklı | ✔ (kontrol ayırt edici) |
| **B** | **yok** | 66.869 | **66.869 / 0** | **66.869 / 0** | **eşit** | **✔ bit düzeyinde** |
| C | var | 66.869 | 0 / 0,634 | 0 / 0,682 | farklı | ✔ |
| **D** | **yok** | 66.869 | **66.869 / 0** | **66.869 / 0** | **eşit** | **✔ bit düzeyinde** |

**M0 tie-inclusive** (dört senaryo): kütle tekbiçimli 66.869/66.869; 50/90/95 konturlarının
üçü de tam desteği kapsıyor ve kütle tam olarak 1 (asgari kontur kütlesi 1,000000000000)
66.869/66.869 olayda. Ablation çıktısı bununla uyumlu: M0 için M@50 = M@90 = M@95 ve
`mean_contour_mass_90 = 1,0000`. **Tam destek alanı** (A/B 39,25 km², C/D 39,44 km²) ile
**gerçek kapsama** (A/B %99,58, C/D %99,48) ayrı raporlanıyor. Analitik rastgeleleştirilmiş
@90 referansı (A/B 35,33 km², C/D 35,49 km²) yalnız skaler bir değer, poligon değil.
`centroid_semantics = posterior_mean_over_full_support_not_MAP`: M0 centroid'i bir MAP tahmini
olarak sunulmuyor.

**Ek tutarlılık:** C ile D yalnız TA bakımından farklı. TA kullanmayan M0 ve M2 sonuçları
C ile D'de **rakamı rakamına aynı**; A ile B'de M0 da aynı.

## 13. Veri bütünlüğü ve CodeIdentity

| Kontrol (r2 başı ↔ sonu) | Sonuç |
|---|---|
| `code_identity` (git_head `9fd90d67`, dirty, tracked_diff `b23351af…`, source_tree `acc57644…`) | **aynı**; pilot boyunca kod değişmedi |
| Makefile, `scripts/*.sh`, `configs/*.yaml`, compose, migration hash'leri | **aynı** |
| Dört koşunun `code_identity` alanı ve dört meta dosyası | hepsi `acc57644…` |
| `experiment0` 27 dosya · eski `*.run_id`/`*.log`/`ablation-A-*` 21 dosya | **aynı** |
| `HMAC_SALT` özeti · `HMAC_KEY_VERSION=v1` | **aynı** |
| Eski 75 koşu (run_id listesi SHA-256) | **aynı** (`057e44cf…`) |
| İlk A koşusu parmak izi | **aynı** |
| `run_config` / `hts_records` / `ground_truth` / `estimates` / `cells` | +4 / +1.192.468 (4×298.117) / +1.197.184 (4×299.296) / +89.650 / +1.308 (4×327) |
| Kafka `hts.records` / `hts.groundtruth` uç offset toplamı | +1.192.468 / +1.197.184; earliest offset'ler değişmedi |
| Consumer group'lar | 12 yeni `run-*` grubu; silinen yok |
| Yetim `hts_records` (run_config'siz) | 17.072 → 17.072 (yeni bulaşma yok) |
| Boş disk | 5,7 GB → 3,4 GB (≥ 1,5 GB) |
| Kanıt dosyalarında parola/tuz taraması | temiz (make'in yankıladığı DSN'ler maskelendi) |

Çıktı SHA-256 manifesti: `99-end/outputs.sha256` (66 dosya).

## 14. Açık sorunlar

| # | Sorun | Etki | Öneri |
|---|---|---|---|
| 1 | **`event_type` seed'e bağlı deterministik değil** (aynı seed, iki koşu: MOC 74.493 ↔ 73.945) | Konum metriklerine etkisi yok (analiz okumuyor). K10 tekrarlanabilirlik iddiası için kusur | Simülatörde olay tipi RNG'sinin kaynağı incelenmeli |
| 2 | **Enjekte olay içeriği ve kalibrasyon alt-örneklemi run_id'ye tuzlu** | Aynı seed'de kentsel M2 λ\* 0,9818 (A) ↔ 0,9688 (B); fark ≈ bir ikiye bölme adımı. Kırsalda λ aynı | 20 tekrarda λ'nın senaryo-içi dağılımı raporlanmalı |
| 3 | 773 enjekte (bozulmuş) kayıt VAL ve CAL kümelerinde kalıyor | Kapsamayı ~0,35–0,4 puan düşürüyor; protokol bunu öngörüyor | Tez metninde ölçüm kümesinin tanımı açıkça yazılmalı; temiz-alt-küme tanısı ek olarak verilebilir |
| 4 | M2'nin seviyeler arası kalibrasyonu zayıf (@50 fazla, @95 eksik) | λ yalnız @90'ı hizalıyor | Bilimsel bulgu (§17 / ana rapor); kod değişikliği önerilmiyor |
| 5 | `cmd/experiment` 120 s başlangıç zaman aşımı paralel yükte aşılabiliyor | 20 tekrarlı matriste paralel koşum düşebilir | Matris koşturucusu yüklemeleri sıraya koymalı ya da sınır yapılandırılabilir olmalı (kod değişikliği; bu fazda yapılmadı) |
| 6 | `analysis-engine` sayaç hatasını yalnız logluyor, exit 0 veriyor (`main.go:246`) | P-1 gibi bir hata yine geç (validation'da) yakalanır | Fail-closed çıkış önerilir (kod değişikliği; yapılmadı) |
| 7 | Çıktı boyutu: meta JSON ~93 MB/senaryo, toplam 519 MB | GitHub'ın 100 MB dosya sınırına çok yakın; public repo | Commit'ten önce LFS veya arşiv kararı (kullanıcı) |
| 8 | Disk %97 dolu (3,4 GB) | 20 tekrar × 4 senaryo ≈ 0,5 GB DB + 0,13 GB çıktı / koşu → ~50 GB | Matris öncesi alan açılmalı (kullanıcı kararı; bu fazda temizlik yapılmadı) |
| 9 | Kalibrasyon süresi: kentsel ~55 dk, kentsel VAL ~79 dk (tek çekirdek) | 80 koşuda ~170 saat seri | Senaryolar arası paralellik (yükleme sırayla) |
| 10 | `worktree_dirty=true`; 011 ve testler commit edilmedi | Sonuç bir commit'e değil diff özetine bağlı | Kullanıcı onayıyla commit |

## 15. Pilotun bilimsel kabul/ret kararı

| Kriter | Sonuç |
|---|---|
| Dört senaryo tamamlandı | ✔ A–D, betik exit 0 |
| Her senaryoda M0–M3 değerlendirildi | ✔ 16/16 |
| Run provenance eksiksiz | ✔ git_sha, config_hash, code_identity, model_validity, `analyzed_events` |
| Kafka persister yalnız ilgili run_id | ✔ sayısal olarak tam |
| CAL/VAL abone bazında ayrık | ✔ kesişim 0 (ajan ve takma ad) |
| Kalibrasyon kabul kurallarına uygun | ✔ 8/8 `target_met_within_tolerance`; straddle yok; 1 monotonluk uyarısı raporlandı |
| VAL kalibrasyondan bağımsız | ✔ kilitli manifest, SHA eşleşmesi, VAL'de λ ayarı yok |
| VAL ≥ 100 abone | ✔ 225 |
| M0 tie-inclusive | ✔ 4 × 66.869 olay |
| B/D TA değişmezi (hücre vektörü) | ✔ 2 × 66.869 olay, bit düzeyinde |
| M0–M3 aynı olay kümesi | ✔ |
| Ground Truth izolasyonu | ✔ (rol testleri, E2E, ACL) |
| Koşu bazında veri bütünlüğü | ✔ 4 × 6/6 OK |
| Çıktılar eksiksiz ve incelenebilir | ✔ SHA-256 manifestli |

### KARAR: PİLOT KABUL — 20 tekrarlı matrise geçmek için yeterli (açık sorunlar §14 koşuluyla)

Başarısız kriter yok; hiçbir kriter gevşetilmedi. Matris **başlatılmadı**.
