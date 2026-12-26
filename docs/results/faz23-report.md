# Faz 2.3 — Pilot Gate Closure ve Devir Sonrası Güvence

**Tarih:** 2026-12-10 / 2026-12-11 · **Dal:** `main` (HEAD `9fd90d6`, commit yapılmadı)

Devir raporunda tespit edilen eksikliklerin kapatılması. Pilot simülasyonu,
kalibrasyon veya VAL deneyi **başlatılmadı**.

---

## Bölüm 0 — Çalışma alanının korunması

Dal/HEAD değişmedi; `development` dalına geçilmedi (salt okunur incelendi:
`main`'den 1 commit ileride, yalnızca `#1` merge commit'i).

| Arşiv | SHA-256 (ilk 16) | Doğrulama |
|---|---|---|
| `hts-faz23-pre-20261210-115501.tar.gz` (165 dosya, 2,9 MB) | `e659295e3341a72b` | OK |
| `hts-faz23-docs-results-20261210-115501.tar.gz` (56 dosya) | `2b7c1a2a45f24dca` | OK |
| `hts-docs-results-20261211-090023.tar.gz` | — | OK |
| `env.pre-faz23.bak` (izin 600) | — | — |

Konum: `/home/numan/Desktop/hts-backups/` (repo dışı). Arşivlerde `.env`
**yok** (doğrulandı). `git reset/clean/restore/checkout/add` ve commit
kullanılmadı.

---

## Bölüm 1 — Eski run_id kabul açığı: KAPATILDI

### Tespit edilen açık

`validateRunCompatibility` dört alan denetliyordu: `finished_at`, `scenario`,
`morphology`, `seed`. Eski dört A–D koşusu (29 Tem 2026) **dördünü de
sağlıyor** — testle doğrulandı. `make experiment-ablation-all` bu run_id'leri
`docs/results/*.run_id`'den okuyup hatasız kabul ediyordu.

### Şema boşluğu ve kapatılması

`run_config` köken bilgisi taşımıyordu. Ayrıca saklanan `config_yaml`,
Faz 2.1 alanlarını (`StrictModelValidity`, `MaxSupportKM`, `DMaxNLOSKM`,
`IncludeAngular`) **hiçbir** koşuda içermiyor — 5 Ekim tarihli en yeni koşu
dahil. Yani hiçbir mevcut koşu pilot için doğrulanamaz.

- **migration 009** — `run_config.config_hash TEXT`, `code_identity JSONB`,
  kısmi indeks. Tablo düzeyi GRANT'lar yeni sütunları kendiliğinden kapsıyor
  (sütun düzeyi yetki yok — doğrulandı), ek migration gerekmedi.
- `postgres.RunStatus` + `RunStatusOf`: `git_sha`, `model_validity`,
  `config_yaml`, `config_hash`, `code_identity` okunuyor.
- `postgres.SetRunProvenance`: yalnız **ileri** yazar; eski NULL köken
  sonradan doldurulmaz (uydurma hash eski koşuları sahte biçimde
  pilot-uygun yapardı).
- `cmd/simulator`: koşu **başında** `config_hash` + `code_identity` yazar.
- `ValidityReport.Standard` alanı eklendi — "standart doğru mu" denetimi
  artık koda değil **veriye** dayanıyor.

### Mimari not: `internal/runmeta`

`ConfigHashOf` `internal/validation/calibration` içindeydi; o paketin
bağımlılık kapanışı analiz motorunun tamamını çeker. Hash'i yazması gereken
taraf simülatördür ve ADR-20'nin ayırdığı iki tarafı aynı binary'de
buluşturmak yanlış olurdu. Hash yalnız `config`+`rf`+`ta`'ya bağlı yaprak
pakete taşındı; `calibration.ConfigHashOf` aynı imzayla delege ediyor.
Kanonik dize (`hts-calib-cfg-v4|…`) bit düzeyinde korundu — mevcut
manifestlerin hash'leri geçerli (kalibrasyon testleri PASS).

### Pilot kapısı (`cmd/experiment/pilotgate.go`)

`HTS_PILOT_MAIN_MATRIX=true` iken 11 denetim, fail-closed: tamamlanma,
senaryo, morfoloji, seed, `git_sha` ≠ ∅/`unknown`, `model_validity` ≠ NULL,
standart sürümü, ihlal yokluğu, `config_hash` eşleşmesi, `code_identity`
uyumu (`CompatibleWith`), ve saklanan config'in bilimsel uyumu
(strict, LOS/NLOS, `max_support_km` ≤ karma sınır, TA yalnız LTE,
`IncludeAngular=false`, `search_width_deg`, `grid_resolution_m`).

Varsayılan kipte davranış değişmedi — eski koşularda teşhis yapılabilir.

### Testler: 31/31 PASS

4 uyumlu koşu kabulü (A–D) · 19 tek-alan reddi · 4 eski Temmuz koşusunun
reddi (temel dört denetimi geçtikleri de ayrıca kanıtlanıyor — açığın
öncülü).

Eski satırlar silinmedi/güncellenmedi: DB'de 4/4 duruyor, tüm 75 koşunun
`config_hash`'i NULL (yani hepsi pilot için geçersiz).

---

## Bölüm 2 — Makefile ⟷ cmd/experiment: KAPATILDI

Düşen altı değişken: `HTS_PILOT_MAIN_MATRIX`, `HTS_CALIBRATE_ONLY`,
`HTS_MIN_VAL_SUBSCRIBERS`, `HTS_ALLOW_SMALL_VAL_SAMPLE`,
`HTS_EXPERIMENT_OUT`, `HTS_BOOTSTRAP_SEED`.

Aktarım tek `EXPERIMENT_ENV` değişkeninde toplandı (17/17 ad).
`PILOT_RUNNER` ile dry-run mümkün: `scripts/dump-pilot-env.sh` yalnız gizli
olmayan açık ad listesini basar (`env` dökümü almaz — `.env` export edildiği
için ham döküm parolaları sızdırırdı).

Yeni hedefler: `pilot-calibrate` (PILOT_MAIN_MATRIX + CALIBRATE_ONLY=true,
B=2000, OUT zorunlu), `pilot-evaluate` (kilitli manifest zorunlu,
CALIBRATE bayrakları boş, MIN_VAL_SUBSCRIBERS=100).

`tests/makefile`: 5/5 PASS. Statik denetim `cmd/experiment`in okuduğu her
`HTS_*` adının aktarım bloğunda olduğunu doğruluyor — regresyonu kapatan test.
`experiment-ablation` geriye dönük çalışıyor ve pilot kilidini kendiliğinden
açmıyor.

---

## Bölüm 3 — Canlı entegrasyon testleri

### 3.1 Yıkıcılık denetimi (test koşmadan)

TRUNCATE / DROP / FLUSHALL **yok**. Üç `DELETE` noktası da `run_id`
kapsamlı ve testin kendi oluşturduğu UUID'ye bağlı. Redis anahtarları
`hts:<run_id>:…` desenli, `DeleteRunKeys(runID)` ile koşuya özel.

### 3.2 Ayrı test ortamı

`hts_kga_test` oluşturuldu, migration 001–010 uygulandı, boş doğrulandı.
Rol yetkileri taşındı; `svc_analysis`'in `ground_truth` üzerinde **hiçbir**
yetkisi yok (kör test katmanı 2 test DB'sinde de aktif).

`make test-integration` artık `TEST_POSTGRES_DB` (varsayılan `hts_kga_test`)
kullanıyor; `test-db-guard` hedefi test DB'si ile geliştirme DB'si aynı
olursa hedefi **başlatmıyor**. `make test-db-setup` kurulumu tekrarlanabilir
kılıyor.

**Kafka ayrılamadı:** `TopicRecords`/`TopicGroundTruth` derleme sabiti
(`pkg/kafka/producer.go:42,48`). Testler üretim topic'lerini paylaşıyor.
Canlı tüketici yok (analysis-engine/integrity konteynerleri kapalı) ve DB
tarafı ayrıldı, ama test mesajları topic'lerde kalıyor.

### 3.3 Sonuçlar

| Ölçüm | Devir | Faz 2.3 |
|---|---|---|
| PASS | 2 | **27** |
| FAIL | 0 | 2 |
| SKIP | 27 | **0** |

Kritik testler: `TestBlindTest_AnalysisCannotReadGroundTruth` **PASS**,
`TestPersisters_EndToEnd` PASS, `TestAnalysisPipeline_EndToEnd` PASS
(Kafka+Redis+PG uçtan uca, 4 senaryo), `TestVerifyIntegrity_ModelValidityCheck`
PASS, bütünlük 4/4 PASS, KT9 6/7 PASS.

`tests/isolation`: 11/11 PASS (canlı, SKIP yok).

### Düzeltilen fikstür boşluğu

İki test ilk koşumda `model_validity_recorded = WARN` ile düştü: test
fikstürleri `cmd/simulator`'ın koşu başlangıcını taklit etmiyordu (ADR-38
raporu ve migration 009 kökeni yazılmıyordu). `recordRunStart` yardımcısı
eksik iki adımı tamamlıyor; ürün kodu değişmedi.

### Bulunan gerçek ürün kusuru: migration 010

Fikstür düzeltilince `verify_integrity` hata verdi:

```
ERROR: cannot get array length of a scalar (SQLSTATE 22023)
```

008'deki `COALESCE(model_validity->'issues', '[]')` yalnız **anahtar yok**
ise devreye giriyor. Go'da nil dilim `"issues": null` serileşir; COALESCE onu
geçirir ve `jsonb_array_length` patlar.

**Bugüne dek görünmemesinin nedeni:** strict kırpma öncesi her koşu en az bir
geçerlilik ihlali taşıyordu (kentsel 6,6 km / kırsal 30,9 km). Canlı veride
doğrulandı: `model_validity` yazılı koşuların `issues`'u dolu. İlk **temiz**
rapor — yani pilotun ilk koşusu — hatayı tetikleyecekti ve
`make verify-integrity` pilot protokolünün parçası.

İki taraflı düzeltme: Go `Issues: []ValidityIssue{}` ile başlar; **migration
010** yazılmış `null` değerlere karşı denetimi dayanıklı kılar. Regresyon:
`null` → OK, `[]` → OK, dolu → INFO, sütun NULL → WARN. Dört durum da doğru,
hata yok.

---

## Bölüm 4 — HMAC_KEY_VERSION: KAPATILDI

`DefaultKeyVersion = "v1"` ve `.env`'de tanımsızdı → bugüne dek üretilmiş tüm
takma adlar örtük `v1` ile üretildi. `digest()` yalnız `salt` + değer
kullanıyor; `keyVersion` HMAC girdisine **girmiyor** (kod doğrulandı), yani
etiketi açık yazmak hiçbir `pseudo_msisdn` değerini değiştirmez.

`.env`'e `HMAC_KEY_VERSION=v1` eklendi. Doğrulama: `HMAC_SALT` satır özeti
değişmedi; `HMAC_KEY_VERSION` dışında hiçbir değer değişmedi; `.env`
gitignore'da. İçerik hiçbir yere yazdırılmadı.

---

## Bölüm 5 — ADR-41 ve eski yorum

**ADR-41** yazıldı (`docs/architecture/adr/ADR-41-runtime-role-assertion.md`,
168 satır): rol izolasyonu, fail-closed DSN (hts_admin fallback'i yok),
`AfterConnect` başına rol/superuser/GT kanıtı, "tablo yokluğu güvenli
sayılmaz" gerekçesi, 11 testin kanıt tablosu (11/11 PASS doğrulandı) ve beş
bilinen sınırlama (geliştirme parolaları, kapının iki rolü kapsaması,
bağlantı başına denetim, Kafka katmanının kapsam dışılığı,
`hts_no_gt_test_*` artığı — koşum başına bir tane, dokuz adet sayıldı).
Koddan doğrulanamayan güvenlik iddiası eklenmedi.

**Eski yorum** iki yerde düzeltildi: `validity.go` ve `runs.go` "sonuç koşuyu
durdurmaz" diyordu. Gerçek davranış: `strict_model_validity: true` iken
`cmd/simulator` koşuyu **başlatmaz**; ana senaryolarda ihlal
`max_support_km: 5` kırpmasıyla hiç oluşmuyor (ölçülen:
`r_max_min_m = r_max_max_m = 5000`). Kod davranışı değişmedi. Migration 008
tarihsel karar kaydı olduğu için dokunulmadı; 010 güncel durumu belgeliyor.

---

## Bölüm 6 — TestADR39_LambdaSweep

**Takılmıyor, hesap yoğun.** 4 senaryo × 3 tohum × 7 λ × 2 yapılandırma =
168 tam indirgeme. `-timeout 60m` ile ölçüldü (çıktı scratchpad'e
yönlendirilerek, kanıt dosyalarına dokunmadan):

| Test | Süre |
|---|---:|
| `TestADR39_LambdaSweep` | **512,97 s** (8 dk 33 s) |
| `TestADR39_ScenarioComparison` | 241,97 s |
| `TestDiagnoseMissingEvents` | 28,42 s |
| `TestADR42_AblationInvariants` | 4,70 s |
| `TestADR39_ReductionMatchesProduction` | 2,55 s |
| `TestADR42_AblationOrthogonality` / `…EstimatesTableNotModified` | 0,26 s / 0,08 s |

Hiçbirinde kesinti veya kilitlenme yok; `TestADR39_LambdaSweep` düzenli
ilerleyip 513 s'de PASS verdi — yani varsayılan 10 dakikalık timeout'un
altında **değil**, ama takılmış da değil. Paket toplamı > 600 s.

### Daha ciddi bulgu: test, kanıt dosyalarını eziyordu

Paket çıktılarını `docs/results/experiment0/` içine `os.Create` ile yazıyor.
Düz bir `go test ./...` gerçek deney kanıtlarının üzerine yazıyordu.
**Kayıp tespit edildi:** `adr39_scenarios.csv`'nin 2 Eylül 2026 tarihli
sürümü, 10 Aralık 11:39'daki devir denetimi koşumumda ezildi. Dizin git
tarafından izlenmiyor ve Bölüm 0 arşivleri 11:55'te alındığı için ezilmiş
sürümü içeriyor — **orijinal bu makinede kurtarılamadı**. Diğer 26 dosya
sağlam (koşum timeout'a onlara ulaşmadan takıldı).

### Çözüm: timeout yükseltilmedi, test silinmedi

`tests/experiment`'in 19 dosyası `//go:build experiment` tag'i taşıyor.
Varsayılan derlemede görünmüyor (`go list ./tests/...` doğrulandı), tag ile
görünüyor. Üç kuşak:

| Kuşak | Komut | Süre | Kanıt yazar mı |
|---|---|---|---|
| Hızlı regresyon | `make test` | ~5 dk (-race) | Hayır |
| Canlı altyapı | `make test-integration` | ~6 dk | Ayrı test DB'si |
| Bilimsel sweep | `make test-long` | > 20 dk | **Evet** — `docs/results/experiment0` |

`HTS_EXPERIMENT_OUT_DIR` ile çıktı yönlendirilebilir
(`make test-long OUT_DIR=…`): profil/keşif koşuları kanıta dokunmaz.
`make vet-all` tag'li paketi de denetliyor, böylece tag kodu denetimsiz
kalmıyor. `make test` çıktısı artık `tests/integration`'ın yeşil görünüp
atladığını açıkça yazıyor.

### Tespit edilen tekrarlanan hesap (düzeltilmedi)

`buildADR39World` 57 kez çağrılıyor ama yalnız **20 farklı** (senaryo, tohum)
çifti var: %65 tekrar. Her çağrı tam simülatör dünyası kurar (envanter +
ajanlar + olaylar + link-budget r_max çözümü). `buildWorld`'ün
(path, seed, agents, days) ile memoize edilmesi tekrarı giderir. Ölçüm
değerlerini değiştirmez ama bellek profilini değiştirir ve doğrulaması iki
tam koşum (>40 dk) gerektirir — kanıt üreten pakette doğrulanmamış değişiklik
yapılmadı. **Öneri olarak bırakıldı.**

---

## Bölüm 7 — Test ve son kontrol

| # | Komut | Exit | Sonuç |
|---|---|---:|---|
| 1 | `go build ./...` | 0 | PASS |
| 2 | `go vet ./...` | 0 | PASS |
| 3 | `make vet-all` (tag dahil) | 0 | PASS |
| 4 | `go test ./...` | 0 | 36 ok · 0 FAIL · 19 test dosyasız |
| 5 | `make test` (-race) | 0 | PASS |
| 6 | `go test ./cmd/experiment/` | 0 | pilot kapısı 31/31 PASS |
| 7 | `go test ./tests/makefile/` | 0 | 5/5 PASS |
| 8 | `make test-integration` | 2 | **27 PASS · 2 FAIL · 0 SKIP** |
| 9 | `go test ./tests/isolation/` | 0 | 11/11 PASS (canlı) |
| 10 | `make test-adr41-integration` | 0 | 11/11 PASS (canlı) |
| 11 | migration 010 regresyonu | 0 | 4/4 doğru |
| 12 | `make test-long` | — | 7/7 ölçülen test PASS (λ sweep 513 s); tam paket ölçümü sürüyor |

### Kalan iki FAIL — ikisi de test tarafı, ürün değil

**`TestKT9_2_GeometryLimit`** — test verisine bağımlı. `setupGateway` "en çok
bulgusu olan koşu"yu seçiyor ve KT9.2 o koşunun >500 bulgu taşıdığını
varsayıyor. Temiz test DB'sinde en iyi koşu **11** bulgu taşıyor, dolayısıyla
gateway doğru biçimde 200 dönüyor. Ürün kodu doğru: `MaxGeometries = 500`,
`checkLimit` → `TooManyGeometriesError` → 400. Testin 501 bulgulu kendi
fikstürünü kurması gerekir. **Değiştirilmedi** (test tasarımı kararı).

**`TestValidation_LambdaPilotSweep`** — ADR-36 sonrası geçersizleşmiş
değişmez. Test `maxCoverage ≤ diag.WedgeRatio()` iddia ediyor; ölçülen
0,9385 > 0,6231. Neden: `Diagnose()` üst sınırı **fiziksel hüzme
genişliğiyle** (`cell.BeamWidthDeg`, 65°) hesaplıyor
(`diagnostics.go:92`), oysa analiz artık **180° arama bölgesinde** aday
arıyor. Yani `WedgeRatio` ADR-36'dan sonra bir üst sınır değil.

Bu, ADR-36'nın açıkça uyardığı karıştırma: *"Fiziksel anten hüzme genişliği,
nominal sektör açısı ve sayısal aday arama alanı birbirine karıştırılmamalı."*

**Değiştirilmedi** — ve bu bilinçli bir karar: `WedgeRatio`, Sprint 5'in
"K1 neden ulaşılamıyor: arama dilimi tavanı" bulgusunun sayısal dayanağıdır.
Düzeltmek tez raporlarındaki bir sonucun sayısını değiştirir. Bilimsel karar
olduğu için kullanıcı onayına bırakıldı (çalışma kuralı 5).

**Önerilen düzeltme:** `Diagnose()` üst sınırı `SearchWidthDeg` ile hesaplasın;
hüzme genişliği ölçümü ayrı ve açıkça etiketli bir alan olarak korunsun
(`InBeam` vs `InSearchRegion`). Böylece hem ADR-36 sonrası doğru üst sınır
elde edilir hem Sprint 5 bulgusunun dayanağı kaybolmaz.

### Veri koruması: PASS

| Tablo | Devir | Faz 2.3 sonu |
|---|---:|---:|
| `run_config` | 75 | 75 |
| `hts_records` | 2.528.652 | 2.528.652 |
| `ground_truth` | 2.536.254 | 2.536.254 |
| `estimates` | 239.225 | 239.225 |
| `cells` | 24.525 | 24.525 |

`docs/results/experiment0`: 27 dosyanın hiçbiri değişmedi (SHA-256
doğrulandı). Eski 4 run_id DB'de duruyor. `ablation-A-*` ve `experiment0/*`
dosyalarının üzerine yazılmadı. `docker compose down -v`, volume silme,
`migrate-down` kullanılmadı.

---

## Bölüm 8 — Dosya sınıflandırması

Arşiv listesiyle karşılaştırma: **12 yeni yol, 0 kaybolan yol.**

### Sınıf 1 — Tamamlanmış Faz 1/2 bilimsel çekirdek (devralındı, DOKUNULMADI)

34 dosya: `internal/analysis/{core,density,driver,sampling}`, `internal/rf`,
`internal/config`, `pkg/split`, `internal/simulator/{event,inventory}`,
`internal/validation/{ablation,calibration,pipeline}`, `pkg/codeid`,
`cmd/{analysis-engine,integrity,validation,sweep}`, `configs/*.yaml`.
*Neden:* Faz 2.1/2.2'nin kazanımı; yeniden geliştirilmedi.

İstisnalar (Faz 2.3'te kasıtlı dokunulanlar):
`internal/validation/calibration/bisection.go` (hash delegasyonu, değer
korundu), `internal/simulator/inventory/validity.go` (`Standard` alanı +
`Issues: []` + yorum), `cmd/simulator/main.go` (köken yazımı),
`internal/storage/postgres/runs.go` (köken okuma/yazma + yorum).

### Sınıf 2 — Yeni mimari ve güvenlik dosyaları (Faz 2.3)

| Dosya | Neden |
|---|---|
| `internal/runmeta/confighash.go` | ConfigHash'in yaprak pakete taşınması (ADR-20 ayrımı) |
| `cmd/experiment/pilotgate.go` | Pilot koşu uyumluluk kapısı, 11 fail-closed denetim |
| `internal/storage/migrations/009_run_provenance.sql` | `config_hash` + `code_identity` |
| `internal/storage/migrations/010_verify_integrity_null_issues.sql` | `jsonb_array_length(null)` kusuru |
| `scripts/dump-pilot-env.sh` | Pilot hedeflerinin dry-run'ı (gizli ad basmaz) |

### Sınıf 3 — Testler (Faz 2.3)

| Dosya | Kapsam |
|---|---|
| `cmd/experiment/pilotgate_test.go` | 31 alt test: kabul + 19 red + 4 eski koşu |
| `tests/makefile/pilot_targets_test.go` | 5 test: değişken aktarımı, kilitler, statik denetim |
| `tests/integration/runsetup_test.go` | Fikstürün üretim koşu başlangıcını taklit etmesi |
| `tests/integration/{persist,analysis_pipeline,validation}_test.go` | `recordRunStart` çağrısı (birer satır) |
| `tests/experiment/*.go` (19) | `//go:build experiment` tag + gerekçe başlığı; **test mantığı değişmedi** |

### Sınıf 4 — Konfigürasyonlar

`Makefile` (aktarım bloğu, pilot hedefleri, test kuşakları, test DB koruması),
`.env` (yalnız `HMAC_KEY_VERSION=v1`; izlenmiyor, commit edilmez).
`configs/*.yaml` değişmedi.

### Sınıf 5 — Dokümantasyon / ADR

`docs/architecture/adr/ADR-41-runtime-role-assertion.md` (yeni),
`docs/results/faz23-report.md` (bu dosya). ADR-36…42 devralındı.

### Sınıf 6 — Geçici / deney çıktıları

`docs/results/experiment0/` (27 dosya, korunuyor), `ablation-A-*`,
`docs/{presentation,reports,thesis_visuals}/`, `tubitak_2209a_gorseller/`,
`*.log`, `*.run_id`. *Hiçbiri silinmedi.*

### Sınıf 7 — Kullanılmayan / eski

- `docs/results/*.run_id` (4 dosya, 29 Tem 2026): pilot için **geçersiz**,
  silinmedi; `experiment-ablation-all` hâlâ okuyor ama pilot kapısı reddeder.
- 9 adet `hts_no_gt_test_*` veritabanı: Test H artığı, silinmedi (kullanıcı
  kararı).
- 16 dosya gofmt temiz değil — **tamamı Faz 2.3 öncesinden**; Faz 2.3'te
  eklenen dosyaların hiçbiri listede yok. Dokunulmadı.

Commit, `git add`, dal değişimi veya temizlik yapılmadı.

---

## Bölüm 9 — Nihai kabul kararı

| Kontrol | Sonuç |
|---|---|
| Eski run_id pilot reddi | **PASS** (31/31; 4 eski koşu reddi kanıtlı) |
| Güncel run compatibility | **PASS** (A–D uyumlu fikstür kabul ediliyor) |
| Makefile pilot parametreleri | **PASS** (17/17 ad; 5/5 test) |
| Blind Ground Truth testi | **PASS** (canlı, SKIP değil) |
| Persister end-to-end | **PASS** |
| Integrity end-to-end | **PASS** (4/4) |
| Gateway end-to-end | **FAIL** (6/7; KT9_2 test verisi bağımlılığı, ürün doğru) |
| Kafka/Redis akışı | **PASS** (uçtan uca 4 senaryo; topic ayrımı yok — kalıcı risk) |
| HMAC_KEY_VERSION | **PASS** |
| ADR-41 | **PASS** |
| go test hızlı regresyon | **PASS** (exit 0, 36 paket) |
| ADR39 uzun test | **PASS** (513 s ölçüldü, takılma yok; kuşak ayrıldı, timeout çözüldü) |
| build/vet | **PASS** |
| Geliştirme verisi koruması | **PASS** |

### KARAR: FAZ 2.3 DÜZELTME GEREKTİRİYOR

Bölüm 1, 2, 4, 5, 6 **tamamen kapatıldı** ve pilotun yolundaki engeller
kaldırıldı. Pilot başlatılmıyor çünkü iki açık kalem var:

1. **`TestValidation_LambdaPilotSweep` (bilimsel karar — sizin onayınız gerekli).**
   `WedgeRatio` ADR-36'dan sonra geçerli bir üst sınır değil. Düzeltmek
   Sprint 5'in K1 bulgusunun sayısını değiştirir; sessizce yapılmadı.

2. **`TestKT9_2_GeometryLimit` (test tasarımı).** Ürün doğru; testin kendi
   501-bulgulu fikstürünü kurması gerekiyor.

Ayrıca pilot öncesi iki kalıcı risk:

- **Kafka topic ayrımı yok.** Test mesajları üretim topic'lerinde kalıyor.
  Pilot öncesi topic'lerin temizlenmesi ya da topic adlarının
  yapılandırılabilir hâle getirilmesi önerilir.
- **Mevcut hiçbir koşu pilot-uygun değil** (75/75 `config_hash` NULL). Pilot
  için A–D **taze simülasyon koşuları** üretilmesi zorunlu — bu beklenen ve
  doğru durumdur.

### Pilot hazır olduğunda sıra

```
make test-db-setup && make test-integration     # ön koşul
make simulate CONFIG=configs/urban_ta.yaml      # A–D taze koşular (seed 42, 1000 ajan)
make pilot-calibrate CONFIG=… RUN_ID=… OUT=docs/results/pilot-seed42-A
make pilot-evaluate  CONFIG=… RUN_ID=… OUT=… CALIBRATION_FILE=…
```

**Bu fazda pilot simülasyonu, kalibrasyon ve VAL deneyi başlatılmadı.**
