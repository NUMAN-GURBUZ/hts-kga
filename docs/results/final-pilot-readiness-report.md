# HTS-KGA — Son Pilot Hazırlık Raporu (Faz 3.6)

**Tarih:** 2026-12-16
**Kanıt dizini:** `docs/results/final-pilot-readiness/` (740 KB). Loglar maskelendi; `.env`'deki gizli değerlerle tarandı, eşleşme 0.

## Karar: **READY WITH LIMITATIONS**

**Kritik testlerin hepsi geçti ve sonuçlar gerçek koşumlardan:**
- `make test` (race): 1101 PASS / 0 FAIL.
- `make test-integration`: 70 / 0 / 1.
- `make test-adr41-integration`: 12 / 0.
- P32 (CAL kalibrasyonu ve VAL): 3 tekrarda **birebir aynı sonuçla** PASS.

**Veri izolasyonu doğrulandı:**
- TestH yalnız izole test DB'sinden çalışıyor.
- Hiçbir test koşumu PostgreSQL'de, Redis'te, Kafka'da veya sunucuda geçici DB olarak artık bırakmadı.
- Onaylı temizlik manifestle birebir yapıldı.
- Pilot ve üretim verileri değişmedi.

**Kalan sınırlamalar 20 tekrarlı matrisin yürütülmesini engellemiyor, ama matristen önce bilinmeli** (§9):
- **Disk:** 3,0 GB boş; matris depolama kararları hâlâ açık.
- **Yeni kalibrasyon gerekli:** kod kimliği pilottan farklı, bu yüzden matrisin yeni kalibrasyon üretmesi zorunlu.
- **`run-scenario.sh`:** tam senaryo olarak izole ortamda koşulamıyor.
- **Kafka healthcheck:** saat atlamasını yakalamıyor.
- **Faz 3.2'den kalan açık maddeler.**

---

## 1. Temizlenen kaynaklar

Silmeden önce her kaynak yeniden doğrulandı ve tam kimliğiyle bir manifeste yazıldı. "DURDUR" durumunda kaynak çıkmadı.

### 1.1 Sunucu düzeyinde 19 veritabanı (`manifest-databases.txt`, `cleanup-databases.log`)

**Silme gerekçesi, her biri için ayrı ayrı doğrulandı:**
- **Sahiplik ve yetki:** sahip `hts_admin`; erişim listesinde `svc_analysis=c` var (eski TestH'nin `GRANT CONNECT` izi).
- **İçerik:**
  - tablo listesi `template1` ile aynı (hash `8db82215ea7103ee`);
  - `ground_truth`, `hts_records`, `run_config`, `estimates` veya `cells` tablosu yok;
  - kullanıcı tablolarında 0 satır;
  - istemci bağlantısı yok.
- **Ad deseni:** `hts_no_gt_test_` deseni kodda yalnız eski TestH'yi anlatan iki yorumda geçiyor.

**Silinenler** (`DROP DATABASE "<ad>" WITH (FORCE)`, tek tek; her silmeden sonra `pg_database`'de 0 satır):

```
hts_no_gt_test_24234 hts_no_gt_test_24391 hts_no_gt_test_24835 hts_no_gt_test_33806
hts_no_gt_test_34462 hts_no_gt_test_34993 hts_no_gt_test_40218 hts_no_gt_test_42193
hts_no_gt_test_4502  hts_no_gt_test_51273 hts_no_gt_test_55092 hts_no_gt_test_5926
hts_no_gt_test_72062 hts_no_gt_test_74421 hts_no_gt_test_81466 hts_no_gt_test_9156
hts_no_gt_test_94993 hts_no_gt_test_95315 hts_no_gt_test_99335
```

Sonuç 19/19. Sunucuda yalnız `hts_kga`, `hts_kga_test` ve `postgres` kaldı. TimescaleDB zamanlayıcı sayısı 15'ten 3'e indi (işçi havuzu 16; artık dolu değil).

### 1.2 Test DB'sinde 70 integrity koşusu (`manifest-testdb-runs.txt`, `cleanup-testdb-runs.sql/.log`)

**Seçim ölçütü:**
- `config_yaml.Simulation`: 40 ajan × 2 gün, senaryo A, seed 42, `published_events=856`, tamamlanmış.
- Bu profil, temizlik kaydetmeyen `setupIntegrityRun` (smoke.yaml, 40, 2) ile birebir eşleşiyor.
- Bu koşuların üretim `hts_kga` ile kesişimi 0.

**Silme yöntemi:**
- Her koşu ayrı bir işlemde siliniyor; `run_id` sütunu taşıyan 9 tablonun her birinden tek bir `run_id` ile.
- Betik `current_database() = 'hts_kga_test'` değilse duruyor.
- Toplam 630 DELETE, 70 işlem.

**Silinen satırlar, beklenenle birebir** (`expected-deletions.txt`):

| tablo | silinen |
|---|---|
| hts_records | 59.920 |
| ground_truth | 60.060 |
| cells | 22.890 |
| audit_log | 196 |
| integrity_findings | 416 |
| integrity_metrics | 70 |
| run_config | 70 |
| estimates / metrics | 0 |
| **toplam** | **143.622 (beklenen 143.622)** |

**Korunanlar** (`manifest-excluded-runs.txt`):
- kaynağı belirsiz 2 koşu: `c120433f-adec-41c8-adcd-c1ee69315203` (80 ajan × 1 gün, 804 olay) ve `31a0ab02-9aa6-4a8a-8b3a-cf6d0a4b276e` (bitmemiş);
- 74 yetim `hts_records` koşusu ve 46 yetim GT koşusu.

### 1.3 Redis db1'de 7 koşu (`manifest-redis-db1.txt`, `cleanup-redis.log`)

| run_id | kaynak kanıtı | silinen anahtar |
|---|---|---|
| `067469d9-c0c2-478a-a798-ef0d4346a352` | 70'lik integrity manifestinde | 328 |
| `1e8faf18-ca74-4568-a7ec-32ac2589069b` | 〃 | 328 |
| `20747954-6348-4740-9aa1-b15028ba4619` | 〃 | 328 |
| `cc0ae094-af73-4544-8b4d-f832414d74fe` | 〃 | 328 |
| `fbcdf320-40e7-4d88-8c8b-0db09a6c5794` | 〃 | 328 |
| `a36cc6f2-6110-406f-bd9d-139c1bf02587` | Faz 3.4 P1 E2E logunda `run_id=` | 328 |
| `d7dcc9b3-ccb1-40c9-a60e-73e2c40e4fb7` | Faz 3.5 P1 E2E logunda `run_id=` | 328 |

- **Yöntem:** yalnız `hts:<run_id>:*` deseni (`SCAN` + `DEL`); her koşudan sonra kalan 0.
- **Yasak komutlar kullanılmadı:** FLUSHDB/FLUSHALL yok.
- **db0'a dokunulmadı:** zaten 0 anahtardı; Redis kalıcılığı tasarım gereği kapalı.

### 1.4 Bu fazda kesilen testlerin artıkları

P32 koşumu iki kez yarıda durduruldu (adım zaman aşımı düzeltmesi ve bilgisayarın kapatılması). Bıraktığı kaynaklar, test loguyla ve geçici yapılandırmayla (`CalibrationEvents=100000`) eşleştirilip yalnız kendi kimlikleriyle silindi (`cleanup-interrupted-p32*.sql/.txt`):

- `4e6b7dfb-9770-41db-8262-b4bf25d6ba48`: 3.060 kayıt, 3.073 GT, 327 hücre, 328 Redis anahtarı, topic'ler `hts.test.integ.35836e5fdbc7.*`.
- `d381c547-3299-4105-a25a-1d5c7dd85462`: aynı sayımlar, topic'ler `hts.test.integ.6f9ee3f12ae7.*`.

## 2. Temizlik öncesi ve sonrası sayımlar

`counts-before-cleanup.txt` ↔ `counts-after-cleanup.txt`:

| Ölçü | Önce | Sonra |
|---|---|---|
| Sunucudaki uygulama DB'leri | 21 | **2** |
| `hts_no_gt_test_*` | 19 | **0** |
| test `run_config` | 72 | **2** |
| test `hts_records` / `ground_truth` | 88.330 / 85.237 | 28.410 / 25.177 |
| test `cells` / `integrity_findings` / `integrity_metrics` | 23.544 / 416 / 70 | 654 / 0 / 0 |
| test `estimates` | 745 | 745 (korunan `c120433f…`) |
| yetim koşu (hts_records / GT) | 74 / 46 | **74 / 46** (korundu) |
| Redis db1 anahtarı | 2.296 | **0** |
| TimescaleDB zamanlayıcısı | 15 | 3 |
| Boş disk | 2,6 GB | 2,8 GB |

## 3. P32 düzeltmesi ve tekrar sonuçları

**Kök neden** (Faz 3.5 bulgusu, yeniden incelendi):
- `configs/smoke.yaml`'da `calibration_events: 200`.
- Kalibrasyon CAL kümesinden bu kadar olayı `event_id` üzerinden seçiyor (`internal/validation/calibration/bisection.go:510`, `selectSample`).
- `event_id` koşuya özel olduğu için 200'lük küme koşudan koşuya değişiyor; kapsama ≈0,01'lik basamaklarla ilerlediği için ±0,005 toleransa her koşuda ulaşılamıyordu.

**Düzeltme** (`tests/integration/p32_experiment_e2e_test.go`):
- **Geçici yapılandırma:** test, `smoke.yaml`'ın yalnız `calibration_events` satırı 100000 yapılmış geçici bir kopyasını kullanıyor (`p32Config`). Sınır CAL kümesinden büyük olduğu için `selectSample` bütün CAL olaylarını (2.204) kullanıyor; basamak ≈0,00045 oluyor ve seçim koşudan bağımsızlaşıyor.
  - **Değişmeyenler:** kabul kriteri (`smallest_lambda_at_least_target`, hedef 0,90, tolerans 0,005, `acceptable_for_experiment`) ve seed 42.
  - **`smoke.yaml`'a dokunulmadı:** dosya CodeIdentity kapsamında.
- **Yeni doğrulama:** kalibrasyonun bütün CAL olaylarını kullandığı ayrıca sınanıyor (`SampleSize == |CAL|`).
- **Adım süre sınırı:** 10 dk → 30 dk (`p32StepTimeout`). Bütün olaylarla kentsel kalibrasyon ölçüldü: olay × değerlendirme başına ~18 ms, toplam ~16 dk. İlk deneme eski 10 dk sınırına takıldı (`p32-attempt0-run1-step-timeout.log`).
  - Bu bir çalıştırma parametresi, kabul kriteri değil.
  - Çalıştırma komutu `-timeout=60m` olarak güncellendi (test başlığı ve README).

**Üç tekrar** (`p32-run{1,2,3}.log`):

| Tekrar | Çıkış | Süre | Sonuç |
|---|---|---|---|
| 1 | 0 | 1075 s | PASS |
| 2 | 0 | 1068 s | PASS |
| 3 | 0 | 960 s | PASS |

Her tekrarda değerler **birebir aynı**:

```
CAL: 2204 olay / 73 abone · VAL: 856 olay / 27 abone · kesişim=0
ret yolu: çıkış=exit status 1, mesaj yetersiz VAL'ı (27 abone) adlandırıyor, çıktı yazılmadı
CAL M2: λ=0.975260 kapsama=0.9009 hedef=0.90±0.005 … kabul=true (target_met_within_tolerance) örneklem=2204/2204 olay, 73/73 abone
CAL M3: λ=1.014323 kapsama=0.9036 hedef=0.90±0.005 … kabul=true (target_met_within_tolerance) örneklem=2204/2204 olay, 73/73 abone
VAL M0: olay=854/856 M@50=0.9988 M@90=0.9988 M@95=0.9988 (tie-inclusive) alan90=39.255 km²
VAL M1: M@90=0.9204 mikro CI=[0.8925, 0.9461]
VAL M2: M@90=0.8946 mikro CI=[0.8300, 0.9552] alan90=8.266 km²
VAL M3: M@90=0.8946 mikro CI=[0.8418, 0.9338] alan90=0.100 km²
```

**Temizlik:** her tekrarın öncesi ve sonrası aynı (`state-log.txt`): `run_config=2 hts_records=28410 gt=25177 cells=654 findings=0 redis_db1=0 scratch_db=0 test_topic=0`.

## 4. `run-scenario.sh` doğrulaması

**Yöntem:**
- İki düzeltilmiş blok betikten **değiştirilmeden** çıkarıldı:
  - satır 68–92: akış fazı ve süreçlerin ayrı ayrı beklenmesi;
  - satır 119–130: `verify_integrity` FAIL kontrolü.
- `diff` ile betikle birebir aynı oldukları doğrulandı.
- Gerçek servis ikilileri ve izole test DB'siyle çalıştırıldı (`run-scenario-blocks/`).

| Durum | Ortam | Çıkış | Çıktı |
|---|---|---|---|
| H1: persister/integrity süreçleri hata veriyor (geçersiz `HTS_RUN_ID`; gerçek `go run ./cmd/persister` ×2 ve `./cmd/integrity`) | `POSTGRES_DB=hts_kga_test`, test topic öneki, Redis db1 | **1** | `HATA: akış fazı başarısız (records=1 groundtruth=1 integrity=1)`; blok sonrası satıra ulaşılmadı |
| H2a: `verify_integrity` FAIL döndürüyor (test DB'sinde `published_events=5`, kayıt yok fikstürü) | `hts_kga_test` | **1** | `HATA: verify_integrity 1 FAIL satırı döndürdü` |
| H2b: FAIL yok (korunan koşu `c120433f…`: 5 OK + 1 SKIP) | `hts_kga_test` | **0** | devam etti (geriye dönük yanlış ret yok) |

H2 fikstürü kendi `run_id`'si ve `git_sha='faz36-verify-probe'` koşuluyla silindi (kalan 0).

**Tam senaryo doğrulaması yapılamadı (açıkça):** `run-scenario.sh` başında `.env`'i `set -a; . ./.env` ile yüklüyor. Bu, dışarıdan verilen `POSTGRES_DB=hts_kga_test`'i eziyor. Kafka kimlikleri de üretim principal'larına sabit (`svc_simulator`, `svc_records_persister` …); bunların test topic'lerine yetkisi yok. Betik bu hâliyle yalnız üretim DB'si ve topic'lerine karşı uçtan uca koşulabiliyor. Bu faz üretime yazmayı yasakladığı için tam koşum yapılmadı. Uçtan uca zincirin kendisi gerçek ikililerle P1 ve P32 testlerinde doğrulanıyor; betiğin iki karar noktası yukarıdaki gibi gerçek süreçlerle sınandı.

## 5. Bütün testler

Bu fazdaki son koşumlar (`summary.txt`):

| Komut | Çıkış | Süre | PASS | FAIL | SKIP |
|---|---|---|---|---|---|
| P32 ×3 (`HTS_RUN_P32_E2E=1 … -timeout=60m`) | 0 / 0 / 0 | 1075 / 1068 / 960 s | 1 / 1 / 1 | 0 | 0 |
| `go vet ./...` | 0 | — | — | — | — |
| `make vet-all` | 0 | — | — | — | — |
| `env -i … go test -count=1 -v ./...` | 0 | 63 s | 1097 | 0 | 54 |
| `make test GOFLAGS='-v -timeout=30m'` (`-race`) | 0 | 318 s | 1101 | 0 | 50 |
| `make test-adr41-integration` | 0 | — | 12 | 0 | 0 |
| `make test-integration` (ilk) | 0 | 412 s | **55** | 0 | **7** |
| `make test-integration` (KT9 fikstür düzeltmesinden sonra) | 0 | 423 s | **70** | **0** | **1** |

- **Race:** `make test` logunda `DATA RACE` yok.
- **TestB, TestG, TestH:** `make test` ve `make test-adr41-integration`'da TestB, TestG, TestH ve `TestH_CleanupAfterForcedFailure` PASS. Düz `go test`'te ayar olmadığı için gerekçeli SKIP.

**Temizlikle ortaya çıkan gizli bağımlılık:**
- **Belirti:** ilk `make test-integration` 55/0/7 verdi. 6 gateway testi (KT9.1 ve KT9.3–7) "bulgu içeren koşu yok" diyerek atlandı.
- **Neden:** `setupGateway` kendi verisini oluşturmuyor, test DB'sindeki "en çok bulgusu olan koşuyu" seçiyordu. Önceki fazlardaki 70/0/1 sonucu, bu fazda silinen sızmış integrity koşularına dayanıyordu.
- **Kapsam kaybı:** KT9.7 (API katmanında GT kör testi) ve KT9.5 (k-anonimlik) dahil bu testler fiilen koşulmuyordu.
- **Düzeltme** (`tests/integration/gateway_test.go`, `seedGatewayRun`): her test kendi koşusunu yazıyor. Temizlik oluşturmadan önce, yalnız o `run_id` için kaydediliyor.
  - **Hücreler:** gerçek envanterden (smoke.yaml).
  - **k-anonimlik:** k=5 eşiğinin üstünde (6 abone) ve altında (2 abone) birer hücre; KT9.5 artık boş yanıtla değil, gerçek bir ayrımla sınanıyor.
  - **Bulgular:** kural 2 bulguları.
- **Sonuç:** KT9 tek başına 7/7 PASS (19 alt test dahil). Loglar: `bbox süzgeci: 327 → 15 hücre`, `k=5 · döndürülen 1 hücre · bastırılan 1`, `kör test korunuyor: permission denied for table ground_truth`. Tam paket 70/0/1. Paket öncesi ve sonrası sayımlar aynı.

**Artık kontrolü:** `state-log.txt`'te her koşumun öncesi ve sonrası birebir aynı: `run_config=2 hts_records=28410 gt=25177 cells=654 findings=0 redis_db1=0 scratch_db=0 test_topic=0`.

**TestH üretime bağlanmıyor:**
```
make-test:       scratch_db=hts_test_nogt_99fb93910a8d (izole test sunucusu, bağlantı DB'si hts_kga_test) → silindi
make-test:       başarısız TestH (alt süreç çıkışı: exit status 1) sonrası hts_test_nogt_76045b132450 silinmiş
make-test-adr41: scratch_db=hts_test_nogt_8fea8dbd1d12 (… bağlantı DB'si hts_kga_test) → silindi
```
`POSTGRES_DB` bozuk değere çevrildiğinde de PASS, `TEST_POSTGRES_DB=hts_kga` verildiğinde FAIL (Faz 3.5 kanıtı; bu fazda kod değişmedi).

## 6. Disk

| Öğe | Değer |
|---|---|
| Boş alan | **3,0 GB** (%97 dolu) |
| `hts_kga` | 4.037 MB (değişmedi) |
| `hts_kga_test` | 152 MB (189 MB'tan indi) |
| Silinen 19 DB | ~190 MB |
| BuildKit önbelleği | 3,0 GB (paylaşımlı; silinmedi) |
| Bu fazın kanıtları | 740 KB |

## 7. CodeIdentity

```
source_tree_sha256  = dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597
tracked_diff_sha256 = 5e2646e0a78292b437641ba768088d069cd1179537cfd8ad8bc340c2b2b561d2
```

- **Değişmedi.** Faz 3.3'teki Makefile parola düzeltmesinden sonraki değerle aynı. Bu fazda değişen dosyaların hepsi `tests/` altında ve CodeIdentity allowlist'i dışında.
- **Uyumluluk kuralı korunuyor.** Pilot manifestleri (`source_tree` `acc576449c8a…`), üretim `CompatibleWith` kontrolüne göre mevcut kodla **UYUMSUZ** (A–D, 4/4). Bunu uyumlu göstermeye yönelik bir değişiklik yapılmadı.

**Bu fazda değişen dosyalar:**
- `tests/integration/p32_experiment_e2e_test.go` (geçici yapılandırma, CAL tamlık kontrolü, adım süresi)
- `tests/integration/gateway_test.go` (`seedGatewayRun`)
- `README.md` (P32 çalıştırma satırı: `-timeout=60m`, ~20 dk)

`git add` veya commit yapılmadı.

## 8. Pilot ve üretim verilerinin korunması

`protection-checks.txt`:

| Kontrol | Sonuç |
|---|---|
| `pilot-seed42-r2/99-end/outputs.sha256` | **66 / 66 OK** |
| Pilot kalibrasyon manifestleri A–D | `code_identity.source_tree_sha256 = acc576449c8a…` (değişmedi) |
| `experiment0` | AYNI |
| `run_config` kimlikleri (80 koşu, `hts_kga`) | AYNI |
| Üretim DB sayımları (`run_config`, `hts_records`, `ground_truth`, `estimates`, `cells`, boyut) | AYNI |
| Üretim Kafka offset'leri | AYNI (Faz 3.4 restart öncesi kaydıyla) |
| `configs/*.yaml` ve migration SHA-256 (A–D senaryo parametreleri) | Faz 3.2 sonuyla AYNI |
| M0–M3 modelleri ve CAL/VAL ayrımı | Ürün kodu değişmedi (CodeIdentity aynı). P32: CAL/VAL abone kesişimi 0; M0 tie-inclusive. |

## 9. Açık kalan sorunlar

| # | Önem | Sorun | Öneri |
|---|---|---|---|
| 1 | Orta | **Disk:** 3,0 GB boş. Depolama denetimine göre 80 koşu, Kafka retention (~6,8 GB birikim) ve koşu sonrası ham veri temizliği karar verilmeden sığmaz. | Matristen önce: Kafka `segment.ms`/`retention.ms` ve run_id kapsamlı koşu sonrası temizlik kararı (depolama denetimi §2, §5). |
| 2 | Orta | **Kafka healthcheck** yalnız `kafka-broker-api-versions` (admin port). 2026-12-16 saat atlamasında broker kontrolöre heartbeat gönderemezken "healthy" döndü. | En küçük güvenilir çözüm, koşudan önce iki komutlu bir ön kontrol: (a) `docker logs hts-kafka` içinde son N dakikada `Unable to send a heartbeat` satırı olmaması (arıza sırasında 391 satır görüldü; **doğrulanmış sinyal**); (b) `kafka-metadata-quorum.sh describe --status` komutunun zaman aşımı olmadan yanıt vermesi (kontrolör yolunu sınar; sağlıklı durumda yanıtladı, **arızadaki davranışı doğrulanamadı**). Yeni izleme altyapısı gerekmiyor; isterseniz healthcheck komutuna (b) eklenebilir (compose değişikliği CodeIdentity'yi değiştirir). |
| 3 | Orta | **`run-scenario.sh`** izole test ortamında tam senaryo olarak koşulamıyor (§4). | Matris üretimde koşacağı için ilk matris koşusunun logunda iki karar noktası kontrol edilmeli. İzole tam koşum isteniyorsa betiğe test-kipi parametreleri eklenmeli (betik CodeIdentity dışı). |
| 4 | Bilgi | Pilot manifestleri yeni kod kimliğiyle uyumsuz. | Matris, `dd1adc99…` kimliğiyle **yeni CAL kalibrasyonu** üretmeli; pilot λ değerleri yeniden kullanılamaz. |
| 5 | Düşük | P32 artık ~17 dk sürüyor. | İsteğe bağlı kalmalı; matristen önce bir kez koşulması yeterli. |
| 6 | Düşük | Kaynağı belirsiz 2 koşu ve 74/46 yetim test DB'sinde duruyor (~28 bin satır). | Kullanıcı kararı; yeni test koşumları bunları artırmıyor. |
| 7 | Düşük | Faz 3.2'den devam eden: S-1 gateway `/subscribers` zaman aşımı; S-3 UFW nedeniyle Prometheus toplayamıyor; S-4 admin DB rolüyle çalışan servisler; S-5 açık portlar ve parolasız Redis. | Önceki raporlardaki önerilere göre. |
| 8 | Düşük | Zaman aşımıyla öldürülen test süreçleri `t.Cleanup` çalıştırmaz (bu fazda iki kez yaşandı, elle temizlendi). | Uzun testlerde `-timeout` yeterli verilmeli (P32: 60m). |

## 10. 20 tekrarlı deney matrisine geçiş — teknik karar

**Teknik olarak yürütülebilir** (READY WITH LIMITATIONS). Aşağıdaki ön koşulların **matrisi başlatmadan önce** karşılanması gerekiyor:

1. **Depolama kararı** (§9/1): Kafka retention ayarı ve her koşudan sonra özet ve manifest dışa aktarılıp run_id kapsamlı ham veri temizliği. Bu yapılmadan 3,0 GB boş alan 80 koşuya yetmez.
2. **Yeni kalibrasyon:** her koşunun CAL kalibrasyonu mevcut kod kimliğiyle (`dd1adc99…`) üretilmeli. Kod kimliği matris boyunca sabit tutulmalı; matris sırasında `internal/`, `cmd/`, `pkg/`, `configs/`, `Makefile` ve migration değişikliği yapılmamalı.
3. **Başlangıç kontrolü:** her oturum başında `timedatectl` + Kafka heartbeat logu + `kafka-metadata-quorum describe --status` (§9/2).
4. **İlk koşu denetimi:** ilk matris koşusunda `run-scenario.sh` çıkış kodu ve `verify_integrity` 6/6 doğrulanmalı (§9/3).

Matris **başlatılmadı**.
