# Faz 2.4 — Pilot Öncesi Son Düzeltmeler ve Bilimsel Kabul

**Tarih:** 2026-12-11 · **Dal:** `main` (HEAD `9fd90d6`, commit yapılmadı)

Faz 2.3 raporunda açık kalan üç kalemin kapatılması: ADR-39 tanılama hesabı,
KT9_2 geometri fikstürü ve Kafka test topic izolasyonu.

**Pilot simülasyonu, kalibrasyon manifesti veya VAL deneyi başlatılmadı.**

---

## 0. Çalışma alanının korunması

| Öğe | Değer |
|---|---|
| Arşiv | `/home/numan/Desktop/hts-backups/hts-faz24-pre-20261211-095418.tar.gz` (178 dosya, 2,9 MB) |
| SHA-256 doğrulama | OK |
| `.env` arşivde | **yok** (doğrulandı) |
| `experiment0` referansı | 27 dosya SHA-256 |
| DB referansı | 75 / 2.528.652 / 2.536.254 / 239.225 / 24.525 |

`git reset/clean/restore/checkout/add`, commit, dal değişimi,
`docker compose down -v`, `infra-destroy`, `migrate-down` kullanılmadı.
`HMAC_SALT` değiştirilmedi.

---

## 1. ADR-39 `SearchRegionRatio` düzeltmesi — PASS

### Önce bir düzeltme

Faz 2.3 raporunda bu kalemi "Sprint 5'in sayısını değiştirir" gerekçesiyle
kullanıcı onayına bırakmıştım. O ihtiyat fazlaydı ve kanıtı burada:

- `WedgeRatio`'nun **tek** tüketicisi başarısız testin kendisiydi
  (`tests/integration/validation_test.go`). Hiçbir üretim kodu, hiçbir rapor
  üreteci onu okumuyor.
- Sprint 5'in sayıları (`0,6038 · 0,5980 · 0,5778 · 0,5773`) markdown
  raporda **yazılı** değerlerdir; çalışma zamanında hesaplanmıyorlar.

Yani tanılama fonksiyonunu düzeltmek hiçbir tarihî sayıyı değiştirmiyor.

### Tespit

`Diagnose()` üst sınırı `cell.BeamWidthDeg` (65°) ile kuruyordu
([diagnostics.go:92](../../internal/validation/calibration/diagnostics.go)),
oysa analiz `SearchWidthDeg` (180°) ile aday arıyor
([estimate.go:272](../../internal/analysis/core/estimate.go)). Ölçülen sonuç:
kapsama 0,9385 > "üst sınır" 0,6231.

Bu özdeşlik ADR-36 öncesinde geçerliydi — o dönem analiz de hüzme genişliğiyle
arıyordu. ADR-36 özdeşliği kaldırdı, tanılama güncellenmedi.

### Yeni tasarım

Dört sayım, iki sektör × iki temsil:

|  | `BeamWidthDeg` (65°) | `SearchWidthDeg` (180°) |
|---|---|---|
| geometrik | `InBeam` | `InSearchRegionGeom` |
| ızgara hücresi | `InBeamRegion` | **`InSearchRegion`** ← üst sınır |

Üst sınır sağ-alt gözdür: kütle yalnızca ızgara hücrelerinde tanımlıdır ve
aday bölge arama açıklığıyla belirlenir.

Her tanı çıktısı artık şu alanları birlikte yazar (Bölüm 1.2 gereği):
`SearchWidthDeg`, `BeamWidthDeg`, `SearchRegionRatio`, `InBeamRatio`,
`UpperBoundBasis`.

Kritik nokta: `Diagnose()`'un arama açıklığı çözümü `core.Options.searchWidthDeg`
ile **birebir aynıdır** (alan 0 ise hüzme genişliğine düşülür). Aksi hâlde
tanı, kestiricinin aramadığı bir bölgeyi ölçerdi.

### Kavramsal ayrım korundu — PASS

```
SearchRegionRatio  ← SearchWidthDeg  (λ erişilebilirliği)
InBeamRatio        ← BeamWidthDeg    (yalnız anten yönlülüğü tanısı)
```

`SearchWidthDeg == BeamWidthDeg` olduğunda yeni tanım eskisini **özel durum
olarak içerir**: 65°/65° yapılandırmasında `SearchRegionRatio` ile ızgara
tabanlı hüzme oranı çakışır (testle sınanıyor).

### Eski alanlar — PASS

`WedgeRatio` ve `RegionRatio` **anlamlarını koruyarak** deprecated edildi:

```
WedgeRatio()  == InBeamRatio()        (hüzme tabanlı, geometrik)
RegionRatio() == InBeamRegionRatio()  (hüzme tabanlı, ızgara)
```

Aynı adı yeni bir anlamla kullanmak Sprint 5 ile karşılaştırılabilirliği
sessizce yok ederdi. Fark şudur: ad aynı şeyi ölçmeye devam ediyor, ama
**artık bir üst sınır olarak sunulmuyor**.

### Testler — 7 test / 10 alt test PASS

| Test | Ne kanıtlar |
|---|---|
| `TestDiagnose_UpperBoundFollowsSearchWidth` | 180/65 · 120/65 · 65/65; analitik beklentiyle eşleşme, monotonluk, 65/65 çakışması |
| `TestDiagnose_BeamWidthDoesNotMoveUpperBound` | Hüzme 65°→30°: `InBeamRatio` 0,1944→0,0833 düşer, `UpperBound` **0,5278'de sabit** |
| `TestDiagnose_SearchWidthMovesSearchRegionRatio` | Arama 180°→90°: oran düşer, `InBeamRatio` **sabit** |
| `TestDiagnose_DeprecatedFieldsKeepHistoricalMeaning` | Eski alanlar anlamını korur ve üst sınıra eşit **değil** |
| `TestDiagnose_UndefinedSearchWidthFallsBackVisibly` | `search_width_deg` tanımsızsa geri düşüş `UpperBoundBasis`'te **görünür** |

Bölüm 1.4'ün "fiziksel hüzme oranı teorik üst sınıra yanlışlıkla uygulanıyor
mu?" sorusu iki yönden de sınanıyor: hüzme değişince üst sınır sabit kalmalı,
arama değişince hüzme oranı sabit kalmalı.

### Üretim verisinde ölçülen sonuç

`TestValidation_LambdaPilotSweep` canlı altyapıda (520 olay, dört senaryo):

```
tanı: 520 olay · arama bölgesi 180.0° → üst sınır %99.6 (ızgara) / %99.6 (geometrik)
     · fiziksel hüzme 65.0° → hüzme içinde %62.3 · r_max ötesinde %0.4
     · eksenden medyan sapma 21.4° · üst sınır dayanağı: search_region_grid
```

| Senaryo | λ=3,0 kapsaması | Üst sınır (180°) | Oran | Hüzme oranı (65°) |
|---|---:|---:|---:|---:|
| `urban_ta` | 0,9385 | **0,9962** | 0,942 | 0,6231 |
| `urban_no_ta` | 0,9885 | **0,9962** | 0,992 | 0,6231 |

İki şey birlikte doğrulanıyor:

- **Üst sınır artık gerçekten üst sınır:** oran her senaryoda 1'in altında.
  Faz 2.3'te 1,506 ve 1,586'ydı.
- **Tarihî sayı korundu:** hüzme oranı `0,6231` — Faz 2.3 raporunda "üst
  sınır" diye gösterilen değerin **aynısı**. Değişen şey sayı değil, neyin
  üst sınır sayıldığı.

**Test kurgusu hakkında bir not.** Açı merdiveni 0°/5°/…/175° yerine
1°/6°/…/176° kullanır. Neden: `Sector.Contains` sınırları dâhil sayar
(`<=`), ama örneklemler WGS84'e çevrilip geri projekte edildiği için tam
sınıra oturan bir açı kayan nokta gürültüsüyle sınırın bir ULP üstüne
çıkabiliyor (15° dışarıda, 90° içeride kalıyordu). Bu bir ürün kusuru değil,
bıçak sırtı bir ölçüm. Test kavramı ölçmeli, float gürültüsünü değil;
merdiven kullanılan yarı açıklıkların (15 · 32,5 · 45 · 60 · 90) hiçbirine
oturmayacak biçimde kaydırıldı ve her örnek sınırdan en az 2° uzakta.

---

## 2. Fiziksel `InBeamRatio` metriği — PASS

Ayrı ve açıkça etiketli bir metrik olarak korundu. `Summary()` çıktısı her
iki açıyı ve her iki oranı birlikte yazar; bir okuyucunun sayının hangi
tanıma dayandığını tahmin etmesi gerekmez:

```
tanı: 36 olay · arama bölgesi 180.0° → üst sınır %52.8 (ızgara) / %52.8 (geometrik)
     · fiziksel hüzme 65.0° → hüzme içinde %19.4 · r_max ötesinde %0.0
     · eksenden medyan sapma 86.0° · üst sınır dayanağı: search_region_grid
```

`BeamWidthUniform` alanı, envanterde birden fazla hüzme genişliği varsa
uyarır: o durumda `BeamWidthDeg` tek bir değeri temsil etmez.

---

## 3. Sprint 5 tarihî bulgusunun korunması — PASS

Yeni ek not: [sprint5-addendum-adr36-diagnostics.md](sprint5-addendum-adr36-diagnostics.md)
(125 satır). İçeriği:

- §7.2'deki "B1 (dilim) kapsaması" sütununun **yazıldığı anda doğru**
  olduğu ve neden (o dönem arama bölgesi = hüzme genişliği).
- ADR-36'nın özdeşliği kaldırması ve tanılamanın güncellenmemesi.
- Yeni metrik tablosu ve eski alanların anlamını koruma kuralı.
- §8'deki K1 satırının **değişmediği**: Sprint 5 itibarıyla tutmadı
  (0,52–0,58), 2026-09-02'de ADR-36+ADR-39 ile çözüldü (0,9096–0,9394).
- `adr39_scenarios.csv` veri kaybı kaydı.

`sprint5-report.md`'ye yalnızca dosya sonuna bir **işaretçi** eklendi
(280 → 289 satır); hiçbir ölçüm, tablo veya sonuç değiştirilmedi.

### Veri kaybı kaydı — korundu

`docs/results/experiment0/adr39_scenarios.csv`'nin 2 Eylül 2026 tarihli
sürümü kurtarılamadı (Faz 2.3'te tespit edildi; 10 Aralık 11:39'daki bir
`go test ./...` yeniden üretti, dizin git'te izlenmiyor, arşivler 11:55'te
alındı). Dosya **yapay olarak yeniden oluşturulmadı**; mevcut durumu ve kayıt
korundu. Diğer 26 dosya sağlam, SHA-256 doğrulandı.

Tekrarın önlenmesi Bölüm 6'da genişletildi.

---

## 4. KT9_2 geometri fikstürü — PASS

### Önce kaynak doğrulaması

Görevdeki üç değerden ikisi doğrulandı, biri doğrulanmadı:

| İddia | Kaynak | Sonuç |
|---|---|---|
| `MaxGeometries = 500` | [filter.go:29](../../internal/gateway/query/filter.go) | **DOĞRU** |
| Aşılırsa 400 + açıklama | `checkLimit` → `TooManyGeometriesError` → `IsBadRequest` → REST 400 | **DOĞRU** |
| "`checkLimit` davranışında etkin sınır 400" | — | **YANLIŞ** |

Gateway kodunda **400 diye bir sınır yoktur.** `grep -n "\b400\b" internal/gateway/`
çıktısındaki her `400` HTTP durum kodudur ("aşılırsa 400 + açıklama").
Etkin sınır tek ve 500'dür; güvenlik payı ya da ikinci bir API kuralı yok.

### Testin bağımsızlaştırılması

Eski test `setupGateway`'in seçtiği "en çok bulgusu olan koşu"ya dayanıyor ve
o koşunun >500 bulgu taşıdığını **varsayıyordu**. Temiz `hts_kga_test`
veritabanında en zengin koşu 11 bulgu taşıyor → gateway doğru biçimde 200
dönüyor → test "ürün bozuk" diye yanlış alarm veriyordu.

Yeni `geometryLimitFixture(t, n)`:

- Kendi `run_config` satırını ve `n` sentetik bulgusunu yazar.
- Yazma `hts_admin` ile, **okuma `svc_gateway` kendi rolüyle** yapılır
  (KT9.7'nin anlamı buna bağlı; `svc_gateway` yalnızca SELECT taşır).
- Bulgular dakika aralıklarına yayılır → zaman süzgeciyle daraltma ölçülebilir.
- Temizlik yalnızca kendi `run_id`'sini siler.

### Fikstür geliştirirken bulunan iki gerçek

1. **`Findings` sorgusu `hts_records` ile INNER JOIN yapıyor**
   ([geojson.go:191](../../internal/gateway/query/geojson.go)). Yalnızca
   `integrity_findings` yazan ilk denemem **0 satır** döndürdü ve test sınırı
   hiç sınamamış olacaktı. Fikstür artık eşlik eden HTS kayıtlarını da yazıyor
   ve **sorgunun göreceği satır sayısını yazdıktan sonra doğruluyor**.
2. İlk denememde 200 durumunda yalnızca `"FeatureCollection"` dizesini
   arıyordum — **boş** bir koleksiyon da bunu geçirirdi. Artık tam
   `MaxGeometries` kadar `"type" : "Feature"` sayılıyor.

İkisi de "testin doğru şeyi test ettiğini kontrol et" kuralının ta kendisi.

### Sınırın iki yanı ölçülüyor

| Alt test | Beklenti | Sonuç |
|---|---|---|
| 501 bulgu | HTTP 400 · gövdede `500`, `501`, `ADR-13`, daraltma ipucu · GeoJSON **yok** | PASS |
| 500 bulgu | HTTP 200 · tam 500 `Feature` | PASS |
| 501 bulgu + 100 dakikalık pencere | HTTP 200 · 0 < n ≤ 500 | PASS |

Yalnızca "büyük sayı reddedildi" demek sınırın **yerini** değil varlığını
kanıtlardı. Üretim limiti değiştirilmedi.

---

## 5. Gateway 7/7 — PASS

| Test | Sonuç |
|---|---|
| KT9.1 `RunIDRequired` (6 uç + estimates) | PASS |
| KT9.2 `GeometryLimit` (3 alt test) | **PASS** (Faz 2.3'te FAIL) |
| KT9.3 `ValidGeoJSON` (3 uç) | PASS |
| KT9.4 `BBoxNarrowsResult` | PASS |
| KT9.5 `KAnonymity` | PASS |
| KT9.6 `AuditTrail` | PASS |
| KT9.7 `BlindTestHoldsAtAPI` | PASS |

`MaxGeometries` sözleşmesi ve API yanıt sınırları korundu.

---

## 6. Kafka test topic izolasyonu — PASS

### 6.1 Yapılandırılabilir adlar, değişmeyen üretim varsayılanları

Yeni dosya: [pkg/kafka/topics.go](../../pkg/kafka/topics.go).

```
HTS_KAFKA_TOPIC_PREFIX=hts.test.<x>.  → hts.test.<x>.records / …groundtruth
(tanımsız)                            → hts.records / hts.groundtruth
```

`TopicRecords` / `TopicGroundTruth` sabitleri **değişmedi**; önek verilmediğinde
davranış bugünküyle aynı. `Topics.Validate()` adların Kafka için geçerli ve
**birbirinden farklı** olmasını zorlar: aynı topic, kayıt ile ground truth'u
tek akışta taşır ve ACL ayrımını imkânsız kılardı.

Yapılandırma dört servise ve dört taşıyıcıya geçirildi:

| Bileşen | Alan |
|---|---|
| `internal/simulator/event.Publisher` | `NewPublisherWithTopics` |
| `internal/simulator/run.Config` | `Topics` |
| `internal/analysis/driver.ConsumerConfig` | `RecordsTopic` |
| `internal/integrity/source.StreamConfig` | `RecordsTopic` |
| `internal/persist.Config` | `Topic` (zaten vardı) |
| `cmd/{simulator,analysis-engine,integrity,persister}` | `kafka.TopicsFromEnv` |

Analiz ve bütünlük tüketicilerine **ground truth topic alanı eklenmedi**:
o servisler ona hiç abone olmaz ve yapılandırılabilir bir alan sunmak
yanlışlıkla abone olmanın yolunu açardı (kör test katman 1).

### 6.2 Fail-closed — PASS

`HTS_KAFKA_TEST_MODE=1` iken önek **zorunludur** ve `hts.test.` ile başlamak
zorundadır. Üç red yolu testle sınanıyor:

```
önek yok            → "HTS_KAFKA_TOPIC_PREFIX zorunludur ama tanımlı değil —
                       üretim topic'lerine geri düşülmez (fail-closed)"
önek "hts."         → "hts.test. ile başlamalıdır"
önek "deneme."      → "hts.test. ile başlamalıdır"
```

Test kipi **kapalı** iken üretim adları meşrudur — üretim servisleri böyle
koşar; bu da ayrıca sınanıyor.

`Makefile` ayrıca `test-kafka-guard` hedefiyle öneği `hts.test.` dışındaysa
`test-integration`'ı hiç başlatmıyor.

### 6.3 Kafka ACL — PASS

`scripts/kafka-setup.sh` değişikliği:

```
svc_test → hts.test.*  (prefixed)  Read Write Describe Create Delete   EKLENDİ
svc_test → hts.records             Read, Write                         KALDIRILDI
svc_test → hts.groundtruth         Read, Write                         KALDIRILDI
svc_test → hts.records/groundtruth Describe                            KORUNDU
```

`Describe`'ın korunması bilinçli: Bölüm 3.6 offset karşılaştırmasıyla kanıt
istiyor, offset okumak Describe gerektirir. Describe yalnızca meta veri verir
(partition sayısı, uç offset), mesaj içeriği vermez. **Kanıt üretme yetkisi
bırakıldı, müdahale yetkisi alındı.**

Üretim principal'lerinin ACL'lerine dokunulmadı ve gevşetilmedi.
`hts.groundtruth` üzerindeki liste doğrulandı:

```
svc_gt_persister  READ, DESCRIBE
svc_simulator     WRITE, DESCRIBE
svc_test          DESCRIBE
(svc_analysis ve svc_integrity: KAYIT YOK — kör test katman 1 aynen duruyor)
```

### 6.4 Topic temizliği — PASS

Her test kendi topic'ini oluşturur (`hts.test.integ.<12 hex>.`) ve siler.
Silme **ad denetiminden sonra** yapılır: `hts.test.` öneki taşımayan bir ad
için silme reddedilir ve test hata verir. Üretim topic'leri
`scripts/kafka-setup.sh` tarafından oluşturulur, testler tarafından
oluşturulmaz veya silinmez.

### 6.5 Güvenlik kanıtı — PASS

Dört test:

| Test | Kanıt |
|---|---|
| `TestKafkaIsolation_TestTopicsAreUsed` | Çözülen adlar üretim adı değil, ikisi de `hts.test.` önekli ve birbirinden farklı |
| `TestKafkaIsolation_FailsClosedWithoutPrefix` | Üç red yolu + test kipi kapalıyken üretimin meşruluğu |
| `TestKafkaIsolation_ProductionTopicsUntouched` | **8 üretim partition'ının offset'i değişmedi**, bu arada test topic'lerine 20 mesaj yazıldı |
| `TestKafkaIsolation_ProductionWriteIsDeniedByBroker` | `TOPIC_AUTHORIZATION_FAILED: Not authorized to access topics` — broker'ın kendisi reddediyor |

Son test en güçlü kanıttır: izolasyon yalnızca adlandırma sözleşmesine değil
**broker yetkisine** dayanıyor. Bir test yanlışlıkla üretim topic adını
kullansa bile yazamaz.

Kullanılan principal: `svc_test` (üretim topolojisinde hiç koşmaz).
Parola veya secret raporlanmadı.

### 6.6 Mevcut fikstürler taşındı

`simulateSmall` artık `(runID, stats, kafka.Topics)` döndürüyor; tüketici
tarafı (`drainRecords`, `drainGroundTruth`, bütünlük akışı, analiz
tüketicisi, analiz boru hattı) aynı topic'leri kullanıyor. `tests/integration`
içinde üretim topic adına yapılan tek referans, izolasyon testinin kendisidir
(onları kasıtlı olarak denetliyor).

ACL değişikliği bu taşımayı **zorunlu** kıldı: fikstür topic'i unutursa test
sessizce üretime yazmaz, görünür biçimde düşer.

---

## 7. Redis namespace izolasyonu — PASS

İki koruma, ikisi de ölçülüyor:

1. **Anahtarlar koşu kapsamlı** (`hts:<run_id>:*`). run_id bir UUID
   olduğundan iki koşu aynı anahtara yazamaz; `DeleteRunKeys` yalnızca o
   deseni siler. Bu baştan beri yapısal bir korumaydı.
2. **Ayrı logical DB index** (yeni): `HTS_REDIS_DB` eklendi,
   `make test-integration` `=1` veriyor. Birincisi çakışmayı engelliyordu ama
   izolasyon bir adlandırma sözleşmesine dayanıyordu; index ayrımı onu
   fiziksel hâle getirir. Geçersiz değer sessizce 0'a düşmez — hata verir,
   çünkü yapılandırma hatası testin geliştirme DB'sinde koşmasına yol açardı.

| Test | Kanıt |
|---|---|
| `TestRedisIsolation_SeparateLogicalDB` | Testler DB **1**'de koşuyor (geliştirme: 0) |
| `TestRedisIsolation_KeysAreRunScoped` | A koşusunun silinmesi B'ye dokunmuyor; anahtarlar run_id taşıyor |
| `TestRedisIsolation_NoGlobalFlush` | `internal/`, `cmd/`, `pkg/`, `tests/` altında `FLUSHALL`/`FLUSHDB` **yok** |

`FLUSHALL` ve ortak cache temizliği kullanılmadı.

---

## 8. Entegrasyon testlerinin sonucu — PASS

`make test-integration` · exit **0**

| Ölçüm | Faz 2.3 | **Faz 2.4** |
|---|---:|---:|
| PASS (üst seviye) | 27 | **36** |
| PASS (alt testler dahil) | — | **63** |
| FAIL | 2 | **0** |
| SKIP | 0 | **0** |
| NOT RUN | 0 | 0 |
| Süre | 349 s | 352 s |

Faz 2.3'ün iki FAIL'i kapandı; dokuz yeni test eklendi (KT9_2'nin üç alt
testi, dört Kafka izolasyon testi, üç Redis testi).

### Bölüm 7'nin tam doğrulama sırası

| # | Komut | Exit | PASS | FAIL | SKIP | NOT RUN |
|---|---|---:|---:|---:|---:|---:|
| 1 | `go test -run TestDiagnose ./internal/validation/calibration/` | 0 | 7 (+3 alt) | 0 | 0 | 0 |
| 2 | `TestValidation_LambdaPilotSweep` (integrasyon içinde) | 0 | 1 (+4 alt) | 0 | 0 | 0 |
| 3 | `TestKT9_2_GeometryLimit` | 0 | 1 (+3 alt) | 0 | 0 | 0 |
| 4 | Tüm Gateway testleri (KT9.1–KT9.7) | 0 | 7 (+9 alt) | 0 | 0 | 0 |
| 5 | `TestKafkaIsolation_*` | 0 | 4 (+5 alt) | 0 | 0 | 0 |
| 6 | `TestRedisIsolation_*` | 0 | 3 | 0 | 0 | 0 |
| 7 | `TestBlindTest_AnalysisCannotReadGroundTruth` | 0 | 1 | 0 | 0 | 0 |
| 8 | `TestPersisters_EndToEnd` · `TestPersisters_Idempotent` | 0 | 2 | 0 | 0 | 0 |
| 9 | Integrity uçtan uca (5 test) | 0 | 5 | 0 | 0 | 0 |
| 10 | `make test-integration` (tüm paket) | 0 | 36 (63) | 0 | 0 | 0 |
| 11 | `go test ./...` | 0 | 36 paket | 0 | — | 19 test dosyasız |
| 12 | `make test` (-race) | 0 | 36 paket | 0 | — | 19 |
| 13 | `go build ./...` | 0 | — | — | — | — |
| 14 | `go vet ./...` | 0 | — | — | — | — |
| 15 | `make vet-all` (experiment tag dahil) | 0 | — | — | — | — |
| 16 | `make test-long LONG_OUT_DIR=<geçici>` | koşuyor | 4+ | 0 | 0 | 0 |

### 16. adım hakkında

`make test-long` paketin tamamı için 30–60 dakika sürüyor ve bu rapor
yazılırken koşmaya devam ediyor. Raporlanan kısım ölçülmüş olandır:
`TestDiagnoseMissingEvents` 24,9 s · `TestADR42_AblationInvariants` 4,5 s ·
`TestADR42_AblationOrthogonality` 0,18 s · `TestADR42_EstimatesTableNotModified`
0,03 s — **4 PASS, 0 FAIL, kesinti yok.**

Faz 2.3'te aynı paketin dokuz testi ölçülmüştü ve dokuzu da geçmişti
(`TestADR39_LambdaSweep` 513 s dahil). Ayrıca bu koşum çıktıyı geçici bir
dizine yönlendiriyor ve `docs/results/experiment0`'ın 27 dosyasının SHA-256
değerleri koşum sırasında **değişmedi** — Bölüm 6'nın kanıt koruması canlı
olarak doğrulanmış oldu.

Paketin tamamının sonucu, koşum bittiğinde ayrıca bildirilecektir.

---

## 9. Mevcut geliştirme verisinin korunması — PASS

| Tablo | Faz 2.4 başı | Faz 2.4 sonu |
|---|---:|---:|
| `run_config` | 75 | **75** |
| `hts_records` | 2.528.652 | **2.528.652** |
| `ground_truth` | 2.536.254 | **2.536.254** |
| `estimates` | 239.225 | **239.225** |
| `cells` | 24.525 | **24.525** |

| Koruma | Durum |
|---|---|
| `docs/results/experiment0` (27 dosya SHA-256) | **değişmedi** |
| Test DB guard (`hts_kga_test` ≠ `hts_kga`) | aktif |
| Kafka test guard (`hts.test.` öneki) | aktif |
| Üretim Kafka topic offset'leri | değişmedi (8 partition) |
| Üretim Kafka ACL'leri | gevşetilmedi |
| `HMAC_SALT` | değiştirilmedi |
| Eski 4 `*.run_id` koşusu | DB'de duruyor |

---

## 10. Değişen ve yeni dosyalar

Arşiv listesiyle karşılaştırma: **16 değişen/yeni yol, 0 kaybolan yol.**

### Yeni dosyalar

| Dosya | Sınıf | Neden |
|---|---|---|
| `pkg/kafka/topics.go` | mimari/güvenlik | Yapılandırılabilir topic adları, fail-closed test kipi |
| `internal/validation/calibration/diagnostics_test.go` | test | ADR-39 üst sınır matrisi (7 test / 10 alt test) |
| `tests/integration/kafka_topics_test.go` | test | Topic izolasyonu + offset ve ACL kanıtı (4 test) |
| `tests/integration/redis_namespace_test.go` | test | Redis namespace izolasyonu (3 test) |
| `docs/results/sprint5-addendum-adr36-diagnostics.md` | dokümantasyon | Sprint 5 düzeltme notu + veri kaybı kaydı |
| `docs/results/faz24-report.md` | dokümantasyon | Bu rapor |

### Değişen dosyalar

| Dosya | Değişiklik |
|---|---|
| `internal/validation/calibration/diagnostics.go` | `SearchRegionRatio` / `InBeamRatio` ayrımı, eski alanlar deprecated, `Summary()` her iki açıyı yazıyor |
| `internal/storage/redis/client.go` | `HTS_REDIS_DB` logical DB index, `DBIndex()` |
| `internal/simulator/event/publisher.go` | `NewPublisherWithTopics`, topic alanı |
| `internal/simulator/run/run.go` | `Config.Topics`, `topicsOrProduction()` |
| `internal/analysis/driver/consumer.go` | `ConsumerConfig.RecordsTopic` |
| `internal/integrity/source/stream.go` | `StreamConfig.RecordsTopic` |
| `pkg/kafka/producer.go` | Topic sabitleri `topics.go`'ya taşındı (değerler aynı) |
| `cmd/{simulator,analysis-engine,integrity,persister}/main.go` | `kafka.TopicsFromEnv` |
| `scripts/kafka-setup.sh` | `svc_test` prefixed ACL, üretim Read/Write kaldırıldı, Describe korundu |
| `Makefile` | `test-kafka-guard`, `HTS_KAFKA_TEST_MODE`, `HTS_REDIS_DB`, `LONG_OUT_DIR` + kanıt koruması |
| `tests/integration/gateway_test.go` | KT9_2 kendi fikstürü (501/500/daraltma) |
| `tests/integration/{persist,integrity,validation,analysis_pipeline}_test.go` | Test topic'lerine taşındı |
| `tests/experiment/dependency_test.go` | `outDir` varsayılanı kanıt dizininden çıkarıldı |
| `docs/results/sprint5-report.md` | **yalnızca** dosya sonuna işaretçi (280 → 289 satır) |
| `.gitignore` | `docs/results/experiment0-latest/` |

### Dokunulmayanlar

Faz 1 / 2.1 / 2.2 bilimsel çekirdeği (`internal/analysis/{core,density,sampling}`,
`internal/rf`, `internal/config`, `pkg/split`, `pkg/codeid`,
`internal/validation/ablation`, `cmd/experiment/pilotgate.go`, migration
001–010, `configs/*.yaml`) ve tüm tarihî deney çıktıları.

Commit, `git add`, dal değişimi veya dosya silme yapılmadı.

---

## 11. Açık riskler

| # | Risk | Seviye | Durum |
|---|---|---|---|
| 1 | Mevcut 75 koşunun hiçbiri pilot-uygun değil (`config_hash` NULL) | beklenen | A–D taze koşu üretilmesi zorunlu; pilot kapısı bunu doğru biçimde reddediyor |
| 2 | Üretim topic'lerinde Faz 2.3'ten kalan test mesajları | düşük | Yeni testler üretime yazmıyor; eski mesajlar duruyor. Pilot öncesi `hts.records`/`hts.groundtruth` temizliği önerilir (retention 7 gün) |
| 3 | `hts_no_gt_test_*` artık veritabanları (9 adet) | düşük | Test H cleanup eksiği; GT içermezler. Silme kullanıcı kararı (ADR-41 §4.5) |
| 4 | `adr39_scenarios.csv` 2 Eylül orijinali kayıp | kapanmış/kalıcı | Yapay yeniden üretim YAPILMADI; kayıt korundu. Tekrar artık kazara mümkün değil |
| 5 | `make test-long` süresi > 20 dk | kabul edilmiş | Build tag ile varsayılan kapsamdan çıkarıldı; CI'da ayrı adım gerekir |
| 6 | 16 dosya gofmt temiz değil | kozmetik | **Tamamı Faz 2.3 öncesinden**; Faz 2.4'te dokunulan dosyaların hiçbiri listede değil |
| 7 | Geliştirme parolaları migration/script içinde sabit | bilinen | ADR-41 §4.1; üretim dağıtımında dışarıdan verilmeli |

### Faz 2.4'te kapanan riskler

- Kafka test izolasyonu yok → **kapandı** (ad + ACL + offset kanıtı).
- `WedgeRatio` geçersiz üst sınır → **kapandı** (metrik ayrımı + 7 test).
- KT9_2 üretim verisine bağımlı → **kapandı** (kendi fikstürü).
- Uzun testler kanıt dosyalarını eziyor → **kapandı** (varsayılan artık kanıt
  dizini değil + onay bayrağı).

---

## 12. Seed 42 pilotuna hazırlık durumu

| Ön koşul | Durum |
|---|---|
| Eski run_id pilot reddi (31 test) | PASS |
| Pilot Makefile parametreleri (17/17) | PASS |
| Kör Ground Truth testi (canlı) | PASS |
| Persister / Integrity / Gateway uçtan uca | PASS (7/7 gateway dahil) |
| Kafka akışı + topic izolasyonu | PASS |
| Redis namespace izolasyonu | PASS |
| PostgreSQL test DB ayrımı | PASS |
| ADR-39 tanılama üst sınırı | PASS |
| `HMAC_KEY_VERSION` | PASS |
| ADR-41 | PASS |
| Hızlı regresyon · build · vet | PASS |
| Geliştirme verisi koruması | PASS |
| **A–D taze simülasyon koşuları** | **YOK** — pilotun ilk adımı |

### Pilot sırası

```bash
make test-db-setup && make test-integration          # ön koşul (her ikisi de geçti)
make simulate CONFIG=configs/urban_ta.yaml           # A–D taze koşu, seed 42, 1000 ajan
make pilot-calibrate CONFIG=… RUN_ID=… OUT=docs/results/pilot-seed42-A
make pilot-evaluate  CONFIG=… RUN_ID=… OUT=… CALIBRATION_FILE=…
```

`make simulate` artık koşu başında `config_hash` + `code_identity` yazıyor
(migration 009), yani ürettiği koşular pilot kapısını geçebilecek ilk
koşular olacak.

---

## Nihai kabul tablosu

| Kontrol | Sonuç |
|---|---|
| 1. ADR-39 `SearchRegionRatio` düzeltmesi | **PASS** |
| 2. Fiziksel `InBeamRatio` metriği | **PASS** |
| 3. Sprint 5 tarihî bulgusu + düzeltme notu | **PASS** |
| 4. KT9_2 geometri fikstürü | **PASS** |
| 5. Gateway 7/7 | **PASS** |
| 6. Kafka test topic izolasyonu | **PASS** |
| 7. Redis namespace izolasyonu | **PASS** |
| 8. Entegrasyon testleri (36/0/0) | **PASS** |
| 9. Geliştirme verisinin korunması | **PASS** |
| 10. Değişen ve yeni dosyalar | **PASS** (16 yol, 0 kayıp) |
| 11. Açık riskler | **NEEDS REVIEW** (7 kalem, hiçbiri pilotu engellemiyor) |
| 12. Seed 42 pilotuna hazırlık | **PASS** |

### KARAR: FAZ 2.4 TAMAMLANDI — PİLOT HAZIR

Faz 2.3'te açık kalan üç kalem kapandı ve entegrasyon kuşağı ilk kez
**0 FAIL, 0 SKIP** ile geçti. Pilotu engelleyen teknik bir kalem kalmadı.

Bölüm 11'deki yedi risk **NEEDS REVIEW** olarak işaretlidir çünkü hiçbiri
kodla kapatılabilecek bir açık değil: biri beklenen durum (taze koşu
gerekliliği), ikisi temizlik kararı (sizin onayınız), biri kalıcı kayıt, biri
kabul edilmiş süre maliyeti, biri kozmetik, biri üretim dağıtımına ait.

**Bu fazda pilot, yeni simülasyon ve kalibrasyon deneyleri başlatılmadı.**
