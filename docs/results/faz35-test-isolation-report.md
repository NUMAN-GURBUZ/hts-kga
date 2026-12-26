# Faz 3.5 — TestH İzolasyonu ve Test Veritabanı Yaşam Döngüsü

**Tarih:** 2026-12-16
**Kanıt dizini:** `docs/results/faz35-test-isolation/`. Loglar maskelendi; gizli değer eşleşmesi 0.

## Karar: **READY WITH LIMITATIONS**

**Tamamlananlar:**
- **TestH izole:** artık yalnız izole test veritabanı (`TEST_POSTGRES_DB`) üzerinden çalışıyor ve üretim DB'sine geri düşmüyor.
- **TestH temizliği:** oluşturduğu geçici veritabanını silip silindiğini doğruluyor. Temizlik başarısız olursa kalan kaynağın adıyla FAIL veriyor. Test kendisi başarısız olduğunda da temizlik çalışıyor; bu durum ayrı bir testle sınandı.
- **Koşu sızıntısı:** her `make test-integration` koşusunun test DB'sinde 5 koşu, Redis'te 1 koşu bırakması durduruldu. İki tam koşuda sızıntı 0.

**Sınırlamalar:**
- **Silme onayı bekleyen eski kaynaklar** (§5): 19 veritabanı, 72 test koşusu, Redis'te 7 koşunun anahtarları. Hiçbiri silinmedi.
- **P32 kararsız:** bu fazda bir kez FAIL verdi (§7). Neden küçük smoke örnekleminin kalibrasyon toleransına yetmemesi; temizlik değişiklikleriyle ilgisi yok.
- **Tek PostgreSQL sunucusu:** projede tek PostgreSQL örneği var. İzolasyon veritabanı düzeyinde (§2).
- **Diğer rol testleri:** A, B, C, F, G, I, J, K hâlâ `POSTGRES_DB` (üretim `hts_kga`) üzerinden salt-okunur bağlanıyor (§10).

---

## 1. TestH'nin eski çalışma biçimi ve sorunun kökü

**Eski akış** (`tests/isolation/k6_runtime_role_test.go`):
1. `requireLivePostgres` → `.env`'deki `POSTGRES_DB` = **`hts_kga` (üretim)** üzerinden admin bağlantısı.
2. `CREATE DATABASE hts_no_gt_test_<UnixNano % 100000>`.
3. `GRANT CONNECT … TO svc_analysis`.
4. `svc_analysis` ile bu veritabanına bağlanıp rol kapısının fail-closed hatası beklenir.
5. Temizlik: `t.Cleanup(… DROP DATABASE IF EXISTS … WITH (FORCE))`, hata `_, _ =` ile yutulur.

**Kök neden:** `adminPool` için `defer adminPool.Close()` vardı. Go'da `defer` test fonksiyonu dönerken çalışır, `t.Cleanup` ise **ondan sonra**. Yani DROP kapalı havuza gidiyor, hata yutuluyor ve test PASS görünüyordu. Bu, aynı `defer` + `t.Cleanup` sırası `hts_kga_test` üzerinde (veritabanı oluşturmadan) taklit edilerek doğrulandı:

```
order_test.go:20: t.Cleanup içindeki Exec hatası: closed pool
--- PASS: TestOrder (0.00s)
```

**Neden ayrı veritabanı gerekiyor:** rol kapısı (`internal/storage/postgres/assert_role.go:109`), bağlanılan veritabanında `to_regclass('public.ground_truth')` kontrolü yapıyor. "GT tablosu yok" durumu, ürün kodu değiştirilmeden yalnız GT tablosu olmayan ayrı bir veritabanında sınanabilir.

**TestB, TestG ve TestH'nin gerçek çalışma koşulları (eski):**

| Test | Bağlantı | Yazma |
|---|---|---|
| TestB | admin, `POSTGRES_DB` (`.env` ile `hts_kga`); `NewPoolWithRole` bağlantıyı reddetmeli | yok |
| TestG | superuser, `POSTGRES_DB`; reddetmeli | yok |
| TestH | admin, `POSTGRES_DB` üzerinden **sunucuda `CREATE DATABASE`** | **var (temizlenemiyordu)** |

## 2. Yeni test izolasyonu

**TestH (yeniden yazıldı):**

| Kural | Uygulama |
|---|---|
| Yalnız açıkça tanımlı izole test DB'si | `requireIsolatedTestDB`: kaynak yalnız `TEST_POSTGRES_DB`. Makefile bu değişkeni bütün tariflere dışa aktarıyor (`hts_kga_test`); Makefile değiştirilmedi. **`POSTGRES_DB`'ye ya da bir varsayılana geri düşüş yok.** |
| Yanlış yapılandırma sessiz kalmaz | Ad `hts_kga` ise veya `test` içermiyorsa: her durumda **FAIL** |
| Ortam yoksa başarılı sayılmaz | `TEST_POSTGRES_DB` tanımsız → SKIP (gerekçeli); `HTS_REQUIRE_LIVE_DB=1` ile → **FAIL** |
| Sunucu tarafı doğrulama | Bağlantıdan sonra `current_database()` = `TEST_POSTGRES_DB` ve ≠ `hts_kga`; değilse FAIL |
| Benzersiz kaynak adı | `hts_test_nogt_<12 hex, crypto/rand>`. Eski `hts_no_gt_test_` önekinden bilinçli olarak farklı. |
| Güvenilir temizlik | `dropScratchDB` kaynak oluşturulduğu anda kaydediliyor. **Kendi bağlantısını** açıyor (test havuzuna ve bağlamına bağlı değil), `DROP DATABASE … WITH (FORCE)` çalıştırıyor, sonra `pg_database`'de kalmadığını doğruluyor. Kalırsa test **`TestH temizliği başarısız: <ad> KALDI`** hatasıyla FAIL oluyor. Önek taşımayan bir ada DROP reddediliyor. |
| Öldürülen koşum artıkları | `warnStaleScratchDBs`, önceki koşumlardan kalan `hts_test_nogt_*` veritabanlarını **silmeden** günlüğe yazıyor. |

**Yeni test `TestH_CleanupAfterForcedFailure`:** test ikilisi alt süreç olarak `HTS_TESTH_FORCE_FAIL=1` ile yeniden çalıştırılıyor. TestH kaynağı oluşturup bilerek düşüyor. Test, alt sürecin başarısız olmasını ve bildirdiği `scratch_db`'nin `pg_database`'de **kalmamasını** bekliyor.

**Koşu yaşam döngüsü (`tests/integration`):**
- **`simulateSmall`** (`persist_test.go`) — koşu oluşturan ortak yardımcı. Temizliği koşuyu **oluşturmadan önce**, `runID` üretildiği anda kaydediyor:
  - `purgeRunEverywhere` (yalnız bu `run_id`, `hts_kga`'yı reddediyor);
  - yeni `assertRunPurged`: `run_id` sütunu taşıyan her tabloda satır kalmadığını doğruluyor, kalırsa tablo adlarıyla FAIL.
  - Bu, yardımcı yarıda düşse de ya da çağıran kendi temizliğini unutsa da çalışıyor.
- **`setupIntegrityRun`** (`integrity_test.go`): Redis hücre anahtarlarının `run_id` kapsamlı silinmesi (`DeleteRunKeys`, FLUSH değil).
- **`TestP1_ProductionPipeline_…` ve `TestP32_…`:** `assertRunPurged` ve Redis `DeleteRunKeys` eklendi. Simülatör ikilisi Redis db1'e yazıyor ve temizlik yalnız PostgreSQL'i kapsıyordu.

Genel `DELETE`, FLUSHDB/FLUSHALL, offset sıfırlama veya üretim topic'i silme yok. Bütün silmeler tek bir `run_id`, ya da önekle doğrulanmış tek bir geçici veritabanı adıyla sınırlı.

**Sınır:** projede tek bir PostgreSQL örneği (`hts-postgres`) var ve izole test ortamı aynı örnekteki ayrı `hts_kga_test` veritabanı (Faz 2.3 tasarımı). `CREATE DATABASE` sunucu düzeyinde bir işlem olduğu için geçici veritabanı fiziksel olarak aynı örnekte oluşuyor. Ancak bağlantı yalnız test DB'si üzerinden kuruluyor, üretim DB'sine hiç dokunulmuyor ve kaynak doğrulanarak siliniyor. Örnek düzeyinde ayrım ikinci bir PostgreSQL konteyneri gerektirir (§10).

## 3. Üretim DB'sine bağlantı kurulmadığının kanıtı

`testh-*.log`, `go test -run '^TestH_' ./tests/isolation/`:

| Senaryo | PASS | FAIL | SKIP | Gözlem |
|---|---|---|---|---|
| 1. `TEST_POSTGRES_DB=hts_kga_test` | 2 | 0 | 0 | `scratch_db=hts_test_nogt_9bc1a84c9ac2 (izole test sunucusu, bağlantı DB'si hts_kga_test)` → `temizlik: … silindi` |
| 2. Aynısı + **`POSTGRES_DB=yok_boyle_db`** | 2 | 0 | 0 | Üretim ayarı bozukken de geçiyor: TestH `POSTGRES_DB`'yi **hiç kullanmıyor** |
| 3. `TEST_POSTGRES_DB=hts_kga` | 0 | **2** | 0 | `TEST_POSTGRES_DB="hts_kga" izole test DB'si değil` |
| 4. `TEST_POSTGRES_DB` tanımsız | 0 | 0 | 2 | Gerekçeli atlama |
| 5. Tanımsız + `HTS_REQUIRE_LIVE_DB=1` | 0 | **2** | 0 | `izole test DB'si olmadan çalışılmaz (üretime geri düşüş yok)` |

Ayrıca sunucu tarafında `current_database()` her koşuda `hts_kga_test` olarak doğrulandı (log satırı), ve kodda TestH'nin bağlantı yolunda `POSTGRES_DB` okunmuyor.

## 4. Test kaynaklarının temizlenme sonuçları

**TestH:**
- **Senaryolar:** 1, 2, `make test` ve `make test-adr41-integration` boyunca toplam **9 geçici veritabanı** oluşturuldu (senaryo 1: 2, senaryo 2: 2, düzeltme sonrası tekrar: 1, `make test`: 2, adr41: 2); hepsi silindi.
  - `pg_database` sayımı: önce **19 eski / 0 yeni önekli**, sonra **19 / 0**.
- **Başarısızlık sonrası temizlik:**
  ```
  başarısız TestH (alt süreç çıkışı: exit status 1) sonrası hts_test_nogt_a212b43c1653 silinmiş: pg_database'de 0 satır
  --- PASS: TestH_CleanupAfterForcedFailure
  ```

**Entegrasyon testleri** (`testdb-before.txt` ↔ `testdb-after.txt`, `round2-state.txt`):

| Ölçü | Tur 1 öncesi | Tur 1 sonrası (`make test` + adr41 + `make test-integration`) | Tur 2 + P32 sonrası |
|---|---|---|---|
| `run_config` (hts_kga_test) | 72 | **72** | **72** |
| `hts_records` / `ground_truth` | 88.330 / 85.237 | **aynı** | **aynı** |
| `estimates` / `cells` / `integrity_findings` / `integrity_metrics` | 745 / 23.544 / 416 / 70 | **aynı** | — |
| Yetim koşu (`hts_records` / GT, `run_config` yok) | 74 / 46 | **74 / 46** | — |
| Redis db1 koşu sayısı | 6 | 7 (**P1 sızıntısı bulundu**) | **7 → 7** (düzeltmeden sonra) |
| Test topic kalıntısı | 0 | 0 | 0 |

- **Tur 1 Redis sızıntısı:** tur 1'de Redis'e +1 koşu eklendi. Kaynağı P1 E2E testi (`d7dcc9b3…`, run_id log'dan eşleştirildi). Düzeltildikten sonra tur 2'de artış 0.
- **Başarısız P32 sonrasında da** sayımlar değişmedi: test başarısız olsa bile temizlik çalıştı.
- **Öldürülen süreç sınırı:** test süreci zaman aşımıyla öldürülürse (`panic: test timed out`) Go `t.Cleanup` fonksiyonlarını çalıştırmaz. TestH, böyle bir durumda kalan kaynağı bir sonraki koşumda adıyla bildiriyor; entegrasyon testleri için böyle bir uyarı yok.

**Test verisi boyutu:**
- `hts_kga_test`: 171,1 MB → 189,4 MB. Satır sayısı değişmedi; artış, silinen satırların henüz VACUUM ile geri kazanılmamış alanı.
- Bir integrity koşusu: ~856 kayıt + 327 hücre + Redis'te 328 anahtar.
- 19 eski veritabanı: 19 × 10 MB ≈ 190 MB.
- Redis db1: 2.296 anahtar.

## 5. Silme onayı bekleyen kaynaklar (hiçbiri silinmedi)

### 5.1 19 eski `hts_no_gt_test_*` veritabanı

Envanter: `legacy-db-inventory.txt`, `legacy-db-content.txt`.

| Ad | Oluşturulma (UTC, `PG_VERSION` mtime) | Muhtemel kaynak |
|---|---|---|
| hts_no_gt_test_34993 | 2026-10-31 21:09:03 | Sprint dönemi ADR-41 testleri |
| hts_no_gt_test_74421 | 2026-10-31 21:09:26 | 〃 |
| hts_no_gt_test_24835 | 2026-10-31 21:22:06 | 〃 |
| hts_no_gt_test_33806 | 2026-10-31 21:38:18 | 〃 |
| hts_no_gt_test_55092 | 2026-10-31 21:57:23 | 〃 |
| hts_no_gt_test_34462 | 2026-12-10 08:34:48 | Faz 2.x test koşumları |
| hts_no_gt_test_24234 | 2026-12-10 08:45:41 | 〃 |
| hts_no_gt_test_24391 | 2026-12-10 09:01:39 | 〃 |
| hts_no_gt_test_40218 | 2026-12-11 05:59:20 | 〃 |
| hts_no_gt_test_94993 | 2026-12-11 06:05:19 | 〃 |
| hts_no_gt_test_81466 | 2026-12-11 06:07:05 | 〃 |
| hts_no_gt_test_5926 | 2026-12-11 07:51:54 | 〃 |
| hts_no_gt_test_4502 | 2026-12-11 07:53:07 | 〃 |
| hts_no_gt_test_95315 | 2026-12-11 08:20:29 | 〃 |
| hts_no_gt_test_99335 | 2026-12-11 08:27:41 | 〃 |
| hts_no_gt_test_51273 | 2026-12-12 14:06:44 | Faz 3 P-1 regresyon koşumları |
| hts_no_gt_test_72062 | 2026-12-12 14:07:02 | 〃 |
| hts_no_gt_test_42193 | 2026-12-12 19:10:22 | Faz 3.2 regresyonu |
| hts_no_gt_test_9156 | 2026-12-12 19:13:36 | Faz 3.2 regresyonu (`go test ./...`) |

**19'unda ortak olan güvenli silme kanıtları:**
- **Sahip ve yetki:** sahip `hts_admin`, boyut 10 MB. Erişim listesi `svc_analysis=c/hts_admin`, yani TestH'nin `GRANT CONNECT` adımının izi.
- **Ad deseni:** `hts_no_gt_test_<n>` deseni repoda yalnız eski TestH kodunda geçiyor; başka bir oluşturan yok.
- **İçerik:** tablo listesi `template1` ile **aynı** (hash `8db82215ea7103ee`, 19/19). `ground_truth` ve `hts_records` tabloları yok. Eklentiler şablonla aynı (`plpgsql, timescaledb, timescaledb_toolkit`). Satır olarak yalnız TimescaleDB iç metadata'sı var (en fazla 3 satır).
- **Açık bağlantılar:** yalnız TimescaleDB arka plan zamanlayıcıları; istemci bağlantısı yok.

**Yan etki:**
- `timescaledb.max_background_workers = 16`. Sunucuda 15 zamanlayıcı ve 1 başlatıcı çalışıyor: havuz **dolu**.
- 19 eski veritabanının 12'si birer işçi tutuyor, 7'si işçi bile alamamış.
- Postgres logunda **8.519** kez `out of background workers` uyarısı var.
- Üretim DB'sinde şu an yalnız telemetri ve hata logu saklama işleri olduğu için işlevsel etki sınırlı. Ancak ileride eklenecek TimescaleDB politikaları işçi bulamaz.

**Öneri:** 19'u da silinebilir (kaynak kesin, içerik boş şablon). Önerilen komut, tek tek ve adla: `DROP DATABASE hts_no_gt_test_<n> WITH (FORCE);` **Onay bekleniyor.**

### 5.2 Test DB'sindeki 72 koşu ve 74 yetim koşu

| Grup | Adet | Kaynak kanıtı | Öneri |
|---|---|---|---|
| Integrity testlerinden sızan koşular | **70** | Profil integrity yardımcısıyla birebir: smoke, 40 ajan × 2 gün → 856 olay, 327 hücre; 55'inde `integrity_findings` var. Her `make test-integration` +5 ekliyordu; integrity testi sayısı da 5. Zaman damgaları test koşumlarıyla örtüşüyor. | `run_id` bazında silinebilir (onayla) |
| Öldürülen testlerden kalanlar | **2** | biri 804 olaylı, biri bitmemiş (`finished_at` NULL, 2026-12-12 14:xx, P-1 dönemi). Hangi testten kaldığı **kesin değil**. | Koru (kaynak belirsiz) |
| `run_config`'i olmayan yetim koşular | **74** (`hts_records`; 27.606 satır), **46** (GT; 24.368 satır) | Mevcut testler yetim **üretmiyor**: iki tam koşuda yetim sayısı 74 → 74. `run_config`'e yalnız `cells` ve `metrics` yabancı anahtarla bağlı; yalnız `DeleteRun` çağıran eski test sürümleri kayıtları geride bırakıyordu. Hangi testten kaldıkları **kesin değil**. | Koru (kaynak belirsiz) |

### 5.3 Redis db1 (test mantıksal DB'si), 7 koşu × 328 anahtar

| run_id | Kaynak |
|---|---|
| `a36cc6f2-6110-406f-bd9d-139c1bf02587` | Faz 3.4 `make test-integration` P1 E2E testi (log'dan eşleştirildi) |
| `d7dcc9b3-ccb1-40c9-a60e-73e2c40e4fb7` | Faz 3.5 tur 1 P1 E2E testi (log'dan eşleştirildi) |
| `067469d9…`, `1e8faf18…`, `20747954…`, `cc0ae094…`, `fbcdf320…` | Faz 3.4 integrity testleri (`run_config` kayıtları §5.2'deki 70 içinde) |

**Öneri:** `DeleteRunKeys(run_id)` ile tek tek silinebilir (onayla). Genel FLUSH kullanılmamalı.

## 6. Test DB'sinde 72 koşuya ulaşılmasının nedeni

- **70 koşu:** `setupIntegrityRun` (`tests/integration/integrity_test.go`) `simulateSmall` ile koşu oluşturup **hiç temizlik kaydetmiyordu**. Bu yardımcıyı kullanan 5 integrity testi, her `make test-integration` koşusunda 5 koşu bırakıyordu: `run_config`, hücreler, kayıtlar, GT, bulgular ve Redis anahtarları. Diğer çağıranlar (persist ve validation) kendi temizliğini kaydediyordu.
- **2 koşu:** zaman aşımıyla kesilen testlerden kalmış.
- **Ayrıca:** P1 E2E testi her koşuda Redis'e 328 anahtar bırakıyordu (PostgreSQL temizliği Redis'i kapsamıyordu).

## 7. PASS/FAIL/SKIP sonuçları

| Komut | Çıkış | Süre | PASS | FAIL | SKIP |
|---|---|---|---|---|---|
| `go vet ./...` | 0 | — | — | — | — |
| `make vet-all` | 0 | — | — | — | — |
| `env -i … go test -count=1 -v ./...` (`.env` yok) | 0 | 55 s | 1097 | 0 | 54 |
| `make test GOFLAGS='-v -timeout=30m'` (**TestH dahil**, izole) | 0 | 277 s | 1101 | 0 | 50 |
| `make test-adr41-integration` (`HTS_REQUIRE_LIVE_DB=1`) | 0 | — | 12 | 0 | 0 |
| `make test-integration` (tur 1) | 0 | 404 s | 70 | 0 | 1 |
| `make test-integration` (tur 2, P1 Redis düzeltmesinden sonra) | 0 | 387 s | 70 | 0 | 1 |
| `HTS_RUN_P32_E2E=1 make test-integration GOFLAGS='-run=TestP32_ …'` | **2** | 89 s | 0 | **1** | 0 |

**TestB, TestG, TestH:**

| Komut | TestB | TestG | TestH | TestH_CleanupAfterForcedFailure |
|---|---|---|---|---|
| `make test` | PASS | PASS | PASS | PASS |
| `make test-adr41-integration` | PASS | PASS | PASS | PASS |
| `go test ./...` (`.env` yok) | SKIP (parola yok) | SKIP | SKIP (`TEST_POSTGRES_DB` yok) | SKIP |

- **Düz `go test` SKIP sayısı:** 54. Eski 53'e yeni `TestH_CleanupAfterForcedFailure` eklendi.
- **`make test-integration` tek SKIP:** isteğe bağlı P32.
- **TestH senaryo loglarındaki FAIL'ler** (§3, senaryo 3 ve 5): korumanın sınandığı, bilerek kurulan durumlar.

**P32 başarısızlığı (gizlenmedi):**
- Mesaj: `kalibrasyon deney kabul kontrolünden geçemedi (M3): acceptable_for_experiment=false, reason="search_or_bracket_failed", target_met=false, discrete_straddle=true, λ=0.8515625, kapsama=0.9095, bracket_jump=0.0101`.
- Smoke senaryosunda CAL alt-örneklemi yalnız 200 olay. Kapsama 0,0101'lik (≈2/200) basamaklarla değiştiği için ±0,005 toleransa her koşuda ulaşılamıyor. Alt-örneklem run_id'ye bağlı olduğundan sonuç koşudan koşuya değişiyor; Faz 3.2'de λ 0,86 ve 0,98 çıkmış, bu koşuda M3 bulunamamıştı.
- Sistem doğru davrandı: kabul edilemez kalibrasyonu fail-closed reddetti. Sorun testin tasarımı.
- Bu fazdaki değişiklik P32'ye yalnız temizlik satırları ekledi; başarısızlık kalibrasyon adımında.
- Test başarısız olsa da temizliği çalıştı (sayımlar değişmedi).

## 8. CodeIdentity

Değişen dosyaların hepsi `tests/` altında ve CodeIdentity allowlist'inde **yok**. Ölçüm, öncesi ve sonrası:

```
"tracked_diff_sha256": "5e2646e0a78292b437641ba768088d069cd1179537cfd8ad8bc340c2b2b561d2"
"source_tree_sha256":  "dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597"
```

Faz 3.3 parola düzeltmesinden sonraki değerle aynı. Uyumluluk kuralı değiştirilmedi.

**Değiştirilen dosyalar:**
- `tests/isolation/k6_runtime_role_test.go` (TestH, yeni temizlik testi, yardımcılar)
- `tests/integration/persist_test.go` (`simulateSmall` temizliği, `assertRunPurged`)
- `tests/integration/integrity_test.go` (Redis temizliği)
- `tests/integration/p1_pipeline_e2e_test.go` (Redis temizliği ve doğrulama; dosya sonundaki fazla boş satır `gofmt` ile kaldırıldı)
- `tests/integration/p32_experiment_e2e_test.go` (Redis temizliği ve doğrulama)

Ürün kodu, Makefile, yapılandırma ve migration değişmedi. `git add` veya commit yapılmadı.

## 9. Korunan pilot ve üretim verileri

`protection-checks.txt`:

| Kontrol | Sonuç |
|---|---|
| `pilot-seed42-r2/99-end/outputs.sha256` | **66 / 66 OK** |
| Pilot kalibrasyon manifestleri A–D | `code_identity.source_tree_sha256 = acc576449c8a…` (değişmedi) |
| `experiment0` | AYNI |
| `run_config` kimlikleri (80 koşu, `hts_kga`) | AYNI |
| Üretim DB sayımları | AYNI |
| Üretim Kafka offset'leri | AYNI |

**Bilgi (bu fazla ilgili değil):** Redis db0'da (üretim) şu an koşu anahtarı yok; Faz 3.2'de 5 pilot koşusunun anahtarları vardı. Redis kasıtlı olarak kalıcılık kapalı çalışıyor (`docker-compose.yml`: `--save ""`, `--appendonly no`), bu yüzden bu sabahki makine yeniden başlatması bütün anahtarları sildi. Hücre envanteri PostgreSQL'de duruyor ve deney kodu Redis'te bulamazsa PostgreSQL'e düşüyor (`fallbackCellSource`), dolayısıyla bilimsel veri kaybı yok.

## 10. Açık kalan sorunlar

| # | Sorun | Önerilen iş |
|---|---|---|
| 1 | §5'teki silme onayı bekleyen kaynaklar: 19 veritabanı (TimescaleDB işçi havuzunu dolduruyor), 70 sızan koşu, 7 Redis koşusu. | Kullanıcı onayıyla adla veya `run_id` ile tek tek silme. Kaynağı belirsiz 2 koşu ve 74 yetim korunuyor. |
| 2 | P32 kararsız (smoke CAL örneklemi 200 olay, tolerans ±0,005). | P32'yi yeterli CAL örneklemli bir fikstürle çalıştırmak (ör. `calibration_events` artırılmış bir test yapılandırması). Kabul kriteri ve tolerans değiştirilmemeli. |
| 3 | TestA, B, C, F, G, I, J, K hâlâ `requireLivePostgres` ile `POSTGRES_DB` (`.env`: `hts_kga`) üzerinden **salt-okunur** bağlanıyor. Yazma yok, ama üretim DB'si rol testlerine hedef oluyor. | ADR-41'in amacı gerçek yetki modelini sınamak; test DB'sinde de aynı migration'lar geçerli. Bu testlerin `TEST_POSTGRES_DB`'ye taşınması karar gerektiriyor. |
| 4 | Tek PostgreSQL örneği: test geçici veritabanları fiziksel olarak üretimle aynı sunucuda oluşuyor. | Tam ayrım için ayrı bir test PostgreSQL konteyneri (disk %98 dolu olduğu için şimdilik önerilmiyor). |
| 5 | Zaman aşımıyla öldürülen test süreçleri `t.Cleanup` çalıştırmaz; entegrasyon testleri bu durumda koşu bırakabilir. | Entegrasyon testlerine de TestH'deki gibi "önceki artığı bildir" denetimi eklenebilir. |
| 6 | Testlerden kalan ~270 boş Kafka tüketici grubu. | Kapsam dışı; bilgi olarak. |
