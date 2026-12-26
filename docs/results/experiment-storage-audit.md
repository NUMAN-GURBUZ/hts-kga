# Faz 3.1 — Deney Verisi ve Depolama Denetimi

**Tarih:** 2026-12-12 · **Kapsam:** salt-okuma denetim. Hiçbir veri silinmedi, hiçbir tablo,
topic, offset, volume veya dosya değiştirilmedi; kod değişikliği, `git add` veya commit yapılmadı.
Ölçümler canlı sistemden alındı (PostgreSQL katalogları, `pg_column_size`, konteyner içi `du`,
dosya sistemi). Sıkıştırma denemeleri yalnız scratchpad'de yapıldı.

---

## Kısa yanıtlar

| # | Soru | Yanıt |
|---|---|---|
| 1 | 46 GB nereden geliyor? | 80 koşu × ~0,58 GB. Bunun **~0,29 GB**'ı PostgreSQL ham satırları, **~0,085 GB**'ı Kafka, **~0,13 GB**'ı çıktı dosyaları (bunun **0,094 GB**'ı aynı verinin JSON kopyası), ~0,07 GB'ı WAL ve geçici büyüme. Önceki raporda "0,45 GB DB/koşu" olarak yazdığım değer bir `df` farkıydı; Kafka ve WAL'ı da içeriyordu. Ölçülen DB payı 0,29 GB. |
| 2 | Gerçekte hangi veriler gerekli? | Koşu başına **~20 KB** (özet, taban çizgileri, kalibrasyon manifesti, koşu manifesti) + isteğe bağlı **~3 MB** (abone başı sayımlar ve sıkıştırılmış olay metrikleri). Bilimsel sonuçların tamamı bunlardan yeniden incelenebiliyor. |
| 3 | Hangileri geçici? | `hts_records`, `ground_truth`, `estimates` satırları; Kafka mesajları; `-meta.json` içindeki `event_rows`; sıkıştırılmamış `-events.csv`. |
| 4 | Ham veriyi biriktirmeden çalıştırabilir miyiz? | **Evet.** Ham veri yalnız koşunun kendi hattında (simülasyon → kalibrasyon → VAL → bütünlük) gerekiyor. Dışa aktarma ve doğrulamadan sonra run_id ile sınırlı silinebilir. Tek önemli uyarı: yeniden simülasyon bit düzeyinde aynı veriyi üretmiyor (§5.3). |
| 5 | Önerilen minimum düzen | §6 |
| 6 | Toplam ve azami eşzamanlı disk | Kalıcı: **~2 MB (Git) + ~0,25 GB (Git dışı yerel arşiv)**, isteğe bağlı ham arşivle +1,8 GB. Eşzamanlı tepe, mevcut verinin üzerine: sıralı koşumda **~1 GB**, 4 senaryo paralel **~2,5 GB**. Koşul: Kafka retention'ı kısaltılmalı; kısaltılmazsa Kafka tek başına ~6,8 GB biriktirir (§2, §6). |
| 7 | Git'te ne tutulmalı? | §7 |

---

## 1. Mevcut depolama: ölçülen durum

### 1.1 Host

| Kalem | Boyut |
|---|---:|
| Boş disk | 3,4 GB (98 GB'lık diskin %97'si dolu) |
| `hts-kga_postgres_data` volume | 5,67 GB |
| ↳ veri (`base/`) | 4,3 GB |
| ↳ `pg_wal/` | 1,1 GB (`max_wal_size = 1GB`; sabit tavan, koşu sayısıyla büyümüyor) |
| Kafka verisi (konteyner yazılabilir katmanında, §2) | 447 MB |
| `hts-kga_kafka_data` volume | **0 B** (kullanılmıyor, §2) |
| Redis (DB0 + DB1) | ~4 MB |
| `hts_kga_test` veritabanı | 141 MB |
| `docs/results/pilot-seed42-r2/` | 519 MB (`exp/` 518 MB; geri kalanı < 1 MB) |
| `docs/results/pilot-seed42/` (1. deneme) | 344 KB |
| `docs/results/experiment0/` | 540 KB (dokunulmadı) |
| Docker imajları (bilgi için) | 8,3 GB, 7,9 GB'ı geri kazanılabilir (proje verisi değil) |

### 1.2 PostgreSQL: tablo bazında (`hts_kga`, toplam 4.037 MB)

| Tablo | Toplam | Heap | İndeks | TOAST | Satır | Satır başı (disk) |
|---|---:|---:|---:|---:|---:|---:|
| `hts_records` (hypertable) | 1.904 MB | 898 MB | 1.006 MB | 0 | 4.019.237 | ~474 B |
| `ground_truth` (hypertable) | 1.067 MB | 421 MB | 646 MB | 0,3 MB | 4.032.734 | ~265 B |
| `estimates` (hypertable) | 997 MB | 712 MB | 95 MB | 190 MB | 356.880 | ~2,8 KB |
| `integrity_findings` | 15 MB | | | | | |
| `cells` | 10 MB | | | | | |
| `spatial_ref_sys` (PostGIS) | 7 MB | | | | | |
| Diğer (`run_config`, `metrics`, `integrity_metrics`, `audit_log`) | < 1 MB | | | | | |

Verinin **%98'i üç hypertable'da**. Pilotun beş koşusu (1. denemenin A'sı dahil) satırların
%37'sini (`hts_records`, `ground_truth`) ve %33'ünü (`estimates`) tutuyor, yani ~1,43 GB;
geri kalan ~2,5 GB eski 75 koşudan geliyor.

**Bölümleme:** üç hypertable da **yalnız `time` sütununa göre, 1 günlük chunk**'larla
bölümlenmiş (`timescaledb_information.dimensions`); sıkıştırma kapalı. Bütün koşular aynı
sanal zaman penceresini (2026-01-05 → 02-03) simüle ettiği için **her koşunun satırları aynı
~30 chunk'a karışık yazılıyor**. Sonuçları:

- Bir koşu `drop_chunks` ile silinemez; yalnız `DELETE … WHERE run_id = $1` mümkün.
- `DELETE` alanı işletim sistemine geri vermez. (Auto)VACUUM'dan sonra alan PostgreSQL içinde
  **yeniden kullanılabilir** hâle gelir ve aynı chunk'lara yazan bir sonraki koşu onu doldurur.
  Sıralı çalışmada bu, kararlı durumda **tek koşuluk** bir tepe demek. `VACUUM FULL` gerekmiyor.

### 1.3 Bir simülasyon koşusunun gerçek maliyeti (r2 A ve C ölçüldü)

| Kalem | Kentsel (A/B) | Kırsal (C/D) | Ölçüm |
|---|---:|---:|---|
| `hts_records`: 298.117 satır | 141 MB | 141 MB | ham satır 63 MB; sayfa yükü + 2 indeks |
| `ground_truth`: 299.296 satır | 79 MB | 79 MB | ham 29 MB |
| `estimates`: 5 × analiz edilen olay | 78 MB (28.075 satır) | 47 MB (16.700 satır) | B0 satırı ~4 KB (poligon), M ~1,2 KB |
| `cells`, `integrity_findings`, `run_config`, `metrics` | ~1,2 MB | ~1,2 MB | |
| **PostgreSQL toplam** | **~0,30 GB** | **~0,27 GB** | |
| Kafka (`hts.records` + `hts.groundtruth`) | ~85 MB | ~85 MB | ~190 B/kayıt, ~95 B/GT mesajı |
| Deney çıktıları (`exp/`) | 130 MB | 129 MB | §3 |
| Koşu logları (`sim/`) | 0,1 MB | 0,05 MB | |

**Aynı verinin sıkıştırılmış hâli** (A koşusu, `COPY … | zstd -19`):

| Tablo | Ham `COPY` | zstd |
|---|---:|---:|
| `hts_records` | 77 MB | 7,6 MB |
| `ground_truth` | 45 MB | 11,0 MB |
| `estimates` | 123 MB | 2,6 MB |
| **Toplam** | **245 MB** | **~21 MB** |

## 2. Kafka

- Topic'ler: `hts.records` 296 MB, `hts.groundtruth` 148 MB, `__consumer_offsets` 50 MB.
  Mesajlar sıkıştırılmamış JSON.
- **Veri volume'da değil:** `log.dirs = /tmp/kafka-logs`, konteynerin yazılabilir katmanında
  (`docker ps -s`: 476 MB). Compose'daki `kafka_data:/var/lib/kafka/data` volume'u boş (0 B).
  Kafka mesajları konteyner yeniden oluşturulduğunda kaybolur. Bu ayrı bir yapılandırma
  bulgusu; bu fazda değiştirilmedi.
- **Retention fiilen ~14 güne kadar:** `retention.ms = 7 gün`, ama Kafka yalnız *kapanmış*
  segmentleri siler. Varsayılan `segment.bytes = 1 GB` ve `log.roll.hours = 168` ile her
  partition'da şu an tek bir aktif segment var (80 MB) ve 7 gün dolmadan kapanmayacak. 20
  tekrarlı matris 1–2 hafta içinde koşulursa 80 × 85 MB ≈ **6,8 GB** birikir. Bu, tek başına
  bugünkü boş alanın iki katı.

## 3. Büyük deney dosyaları: 93 MB'lık JSON ne içeriyor?

`exp/A-meta.json` (93,8 MB, girintili; kompakt 81 MB) anahtar bazında:

| Anahtar | Boyut | İçerik |
|---|---:|---|
| `event_rows` | **80,8 MB (%99,7)** | 267.476 satır = 66.869 olay × 4 model: `event_id`, `subscriber_key` (64 hex), `model`, `covered_50/90/95`, `area_km2_90`, `error_m`, `cell_count` |
| `models` | 0,27 MB | model başına özet + `per_subscriber` (225 abone × 50/90/95 kapsama sayıları) + bootstrap + macro |
| `calibrations`, `baselines`, kimlik ve kilit alanları | < 0,02 MB | |

- `event_rows`, aynı koşunun `-events.csv` dosyasının **birebir aynı içeriği** (aynı alanlar,
  aynı satırlar). Meta dosyası gerçekte metadata değil; olay tablosunun ikinci, daha büyük kopyası.
- Kaynakta tek bir `Result` yapısı JSON'a seri hâle getiriliyor
  (`internal/validation/ablation/ablation.go:371`, `EventRows … json:"event_rows"`); olay CSV'si
  aynı bellek içi diziden yazılıyor (`report.go:181`). Başka bir üretim kodu meta'daki
  `event_rows`'u okumuyor (`grep`). Yalnız bir kabul testi (`tests/experiment/faz21_acceptance_test.go`)
  alana değiniyor.
- **Küçük bir manifest yeterli mi? Evet:** `event_rows` çıkarılınca meta 0,36 MB (girintili),
  0,25 MB (kompakt), 68 KB (gzip). İçindeki `per_subscriber` sayımları, Wilson ve abone-kümeli
  bootstrap'i **50/90/95'in üçü için** olay dosyası olmadan yeniden hesaplamaya yetiyor.
- `-events.csv` (36 MB): gzip 6,2 MB, **zstd/xz ~2,8 MB**. Olay başı alan ve hata dağılımlarını
  (medyan, p90, yeni nicelikler) yeniden üretmek için gereken tek kaynak bu.
- Kalibrasyon manifesti (12 KB) zaten tam λ arama izini (`trace`), bracket ve kesişim bilgisini
  içeriyor. λ geçmişi için log dosyası gerekmiyor.

## 4. 46 GB tahmininin ayrıştırması

Önceki tahmin: 80 koşu × (0,45 GB "DB" + 0,13 GB çıktı) = 46,4 GB. "0,45 GB", pilot
simülasyonları sırasındaki `df` düşüşüydü (5,7 → 3,9 GB / 4 koşu) ve DB + Kafka + WAL
büyümesini birlikte içeriyordu. Ölçümle ayrıştırma:

| Kalem | Koşu başı | 80 koşu | Bilimsel olarak gerekli mi |
|---|---:|---:|---|
| PostgreSQL `hts_records` | 0,141 GB | 11,3 GB | Hayır (koşu bitince) |
| PostgreSQL `ground_truth` | 0,079 GB | 6,3 GB | Hayır (koşu bitince) |
| PostgreSQL `estimates` | 0,047–0,078 GB | 5,0 GB | Hayır (pilot ablation kullanmıyor; yalnız üretim analizi ve `verify_integrity` 4. denetimi) |
| Kafka mesajları | 0,085 GB | 6,8 GB | Hayır (persister'lar yazdıktan sonra) |
| `-meta.json` içindeki `event_rows` | 0,094 GB | 7,5 GB | **Hayır, birebir kopya** |
| `-events.csv` (sıkıştırılmamış) | 0,036 GB | 2,9 GB | Sıkıştırılmış hâli (2,8 MB) yeterli |
| WAL ve geçici büyüme | ~0,07 GB | (tavanlı, birikmez) | Hayır |
| **Gerçek bilimsel sonuç** (özet + kalibrasyon + meta'nın küçük kısmı) | **< 0,4 MB** | **< 32 MB** | **Evet** |

Yani 46 GB'ın **%99'undan fazlası** ya geçici ham veri ya da aynı verinin kopyası.

## 5. Ham verinin yaşam döngüsü

### 5.1 Hangi aşama neyi okuyor

| Aşama | Okuduğu | Yazdığı |
|---|---|---|
| Simülatör | config, seed, `HMAC_SALT` | Kafka (kayıt + GT), `run_config`, `cells` (+Redis) |
| Persister'lar | Kafka | `hts_records`, `ground_truth` |
| Bütünlük akış/toplu fazı | Kafka kayıtları, `hts_records` | `integrity_findings`, `inspected_records` |
| Analiz motoru | Kafka kayıtları, `cells` | `estimates`, `analyzed_events` |
| `cmd/validation` | `estimates`, `ground_truth`, bulgular | `metrics`, `integrity_metrics` |
| `verify_integrity(run_id)` | `hts_records`, `ground_truth`, `estimates`, `run_config` | — (salt-okuma) |
| `pilot-calibrate` (CAL) | `hts_records` + `ground_truth` ('C'), `cells` | `-calibration.json` |
| `pilot-evaluate` (VAL) | `hts_records` + `ground_truth` ('V'), `cells`, manifest | `-summary/-baselines/-events.csv`, `-meta.json` |

Son tüketici `pilot-evaluate`. Ondan ve `verify_integrity`'den sonra hiçbir aşama ham satırlara
ihtiyaç duymuyor.

### 5.2 Önerilen koşu döngüsü (koşu başına; matris için)

1. `run-scenario.sh` (simülasyon → persister → bütünlük → analiz → validation → `verify_integrity`).
2. `pilot-calibrate` → `pilot-evaluate`.
3. **Dışa aktar:** özet, taban çizgileri, kalibrasyon; `event_rows`'suz meta (`.json.gz`);
   `events.csv.zst`; `verify_integrity` çıktısı; koşu manifesti (run_id, scenario, seed,
   config_hash, git_sha, code_identity, λ'lar, değerlendirilen olay ve abone sayıları, kabul
   bayrakları, bütünlük sonuçları).
4. **Doğrula:** her dışa aktarılan dosyanın SHA-256'sı manifeste yazılır. Sıkıştırılmış olay
   dosyası açılıp satır sayısının `evaluated_event_count × 4` olduğu, özetteki kapsamaların
   olay dosyasından yeniden hesaplanabildiği kontrol edilir.
5. **Yalnız 4 başarılıysa**, run_id ile sınırlı temizlik: `DELETE FROM hts_records|ground_truth|estimates WHERE run_id = $1`,
   ardından bu üç tabloda `VACUUM (ANALYZE)` (`FULL` değil; kilit almaz).
   - Korunur: `run_config` (köken), `cells` (53 KB), `integrity_findings`, `integrity_metrics`, `metrics`.
   - Koruma kuralları: run_id'nin dışa aktarılmış manifesti olmalı; eski 75 koşu, 1. deneme
     ve pilot r2 run_id'leri koruma listesinde olmalı; yalnız yönetici rolüyle çalışmalı.
6. Ham veri temizlendikten sonra `verify_integrity(run_id)` artık anlamlı sonuç vermez. Bu
   yüzden 3. adımdaki çıktısı kalıcı kanıttır; manifestte `raw_purged_at` alanı tutulur.

Bu düzen **deney tasarımını değiştirmiyor**: 4 senaryo, M0–M3, 20 tekrar, CAL/VAL, bootstrap,
λ kalibrasyonu ve metrikler aynı; yalnız ham verinin ne kadar süre tutulacağı değişiyor.

### 5.3 Neler yeniden üretilebilir, neler korunmalı

| Veri | Yeniden üretilebilir mi | Gerekçe | Öneri |
|---|---|---|---|
| GT konumları, C/V ayrımı, temiz olayların hücre/TA içeriği | **Evet, bit düzeyinde** (aynı seed ve kod) | Faz 3'te iki A koşusu karşılaştırıldı: md5 eşit | Saklamaya gerek yok |
| Enjekte olay içeriği, olay kimlikleri | **Hayır** | run_id'ye tuzlu (ADR-35) | Sonuçlara etkisi küçük; λ'yı etkileyebiliyor |
| `event_type` | **Hayır** | seed'e bağlı deterministik değil (açık sorun) | Analiz okumuyor |
| Kalibrasyonun 5.000/2.000 olaylık CAL alt-örneklemi | **Hayır** | olay kimliğinden (run_id-tuzlu) seçiliyor; aynı seed'de kentsel M2 λ 0,9818 ↔ 0,9688 | λ sonucu manifestte saklanıyor; yeterli |
| Özet metrikler, CI'ler, λ, bütünlük sonucu | — | — | **Kalıcı sakla** (küçük) |
| Olay başı metrikler | — | — | **Sıkıştırılmış sakla** (2,8 MB/koşu) |
| Ham satırlar | — | — | **İsteğe bağlı** soğuk arşiv (21 MB/koşu, zstd) |

Yeniden simülasyon, aynı **bilimsel** girdiyi (konumlar, temiz kayıtlar) üretir ama aynı run_id,
aynı enjekte olaylar ve aynı CAL alt-örneklemini üretmez. Bu yüzden "ham veriyi sil, gerekirse
yeniden üret" bit düzeyinde tekrarlanabilirlik vermez; aynı sonuçları **istatistiksel** olarak
verir. Bit düzeyinde yeniden inceleme gerekiyorsa tek seçenek 21 MB'lık ham arşiv.

## 6. 20 tekrarlı matris için önerilen minimum saklama düzeni

### Katman 1: Git'e giren (koşu başına ~20 KB)

```
docs/results/matrix/<seed>/<L>/
  run-manifest.json        # provenance + kabul bayrakları + verify_integrity + SHA-256 listesi
  <L>-summary.csv          # ~2 KB
  <L>-baselines.csv        # ~0,5 KB
  <L>-calibration.json     # ~12 KB (λ izi dahil)
docs/results/matrix/matrix-summary.csv   # 80 koşu × 4 model, tek tablo
```

### Katman 2: Git dışı yerel sonuç arşivi (koşu başına ~3 MB)

```
<arşiv>/<seed>/<L>/
  <L>-meta.json.gz         # event_rows'suz meta, ~68 KB: per_subscriber sayımları → bootstrap/Wilson tüm seviyeler
  <L>-events.csv.zst       # ~2,8 MB: olay başı alan/hata → dağılımlar, yeni nicelikler
```

### Katman 3: İsteğe bağlı ham arşiv (koşu başına ~21 MB)

Yalnız bit düzeyinde yeniden analiz şartsa: run_id ile sınırlı `COPY … | zstd` dökümleri.
Ground Truth içerdiği için analiz servislerinin erişemeyeceği bir yerde tutulmalı.

### Toplamlar (80 koşu)

| Düzen | Kalıcı | Azami eşzamanlı (mevcut verinin üzerine) |
|---|---:|---:|
| Bugünkü yöntem (temizlik yok) | ~46 GB | ~46 GB |
| **Önerilen: Katman 1 + 2, sıralı koşum** | **~2 MB Git + ~0,25 GB yerel** | **~1 GB**: 1 koşu DB (0,3) + VACUUM öncesi pay (0,3) + işlenmemiş çıktı (0,13) + Kafka penceresi\* (≤ ~0,2) |
| Önerilen, 4 senaryo paralel | aynı | **~2,5 GB**: 4 koşu DB (1,2) + VACUUM payı (0,3) + 4 çıktı (0,5) + Kafka penceresi\* (≤ ~0,35) |
| + Katman 3 (ham arşiv) | +1,8 GB | aynı |

\* **Kafka koşulu:** Kafka mesajlarına yalnız koşunun ilk birkaç dakikasında (persister,
bütünlük akışı, analiz motoru) ihtiyaç var. Tepe değerler, topic retention'ı buna göre
kısaltılırsa geçerli: örneğin `segment.ms = 15 dakika`, `retention.ms = 1 saat`. Bu durumda
Kafka penceresi yaklaşık son 1–4 koşu × 85 MB. 24 saatlik bir retention bile, ölçülen hızla
(sıralı koşumda günde ~18 koşu) ~1,5 GB tutardı. Bugünkü ayarla (7 gün + 1 GB segment) matris
süresince ~6,8 GB birikir ve bugünkü 3,4 GB'lık boş alana sığmaz. Bu bir
topic yapılandırma değişikliği; kod gerektirmez, ama eski mesajların da retention ile düşmesine
yol açar. Bu fazda **uygulanmadı**, kullanıcı kararı.

Mevcut veri (eski 75 koşu ~2,5 GB, pilot ~1,4 GB DB + 0,52 GB `exp/`) bu hesabın dışında ve
dokunulmadı. Pilot `exp/` dosyaları aynı yöntemle 518 MB'tan ~12 MB'a indirilebilir (isteğe bağlı).

### Uygulama için gereken (en küçük) değişiklikler: bu fazda yapılmadı

| # | Değişiklik | Tür | Not |
|---|---|---|---|
| 1 | Koşu sonrası "sıkıştır + manifest + SHA-256 + doğrula" betiği | Yeni betik | Mevcut çıktıları dönüştürür; deney kodu değişmez |
| 2 | run_id ile sınırlı ham veri temizleme betiği (koruma listeli, manifest şartlı) | Yeni betik | Yalnız `DELETE … WHERE run_id` + `VACUUM` |
| 3 | Kafka topic retention/segment ayarı | Ops yapılandırması | Kod değil |
| 4 | (İsteğe bağlı) meta'ya `event_rows` yazılmaması | 1 satırlık kod değişikliği | 1 numara aynı işi yaptığı için gerekmiyor; yapılırsa kabul testi güncellenmeli |

## 7. Git'te tutulacaklar

**Tutulmalı:** kaynak kod, migration'lar (011 dahil), testler (iki P-1 testi dahil), config'ler,
raporlar (`faz3-*.md`, bu rapor), pilot ve matris için Katman 1 dosyaları:
`*-summary.csv`, `*-baselines.csv`, `*-calibration.json`, run manifestleri, `pilot-summary.json`,
küçük kanıt dosyaları (`00-baseline/`, `99-end/`, `verify/*.txt`; hepsi < 1 MB).

**Tutulmamalı:** `*-meta.json` (event_rows'lu), `*-events.csv`, ham dökümler, sıkıştırılmış arşivler.

**Dikkat (bugünkü durum):**

- `.gitignore` şu an `*-meta.json` ve `*-events.csv`'yi **kapsamıyor**. Bir `git add -A`,
  pilotun 518 MB'ını (93 MB'lık dört dosya dahil) ekler. Önerilen ek kurallar (uygulanmadı):

  ```gitignore
  docs/results/**/*-meta.json
  docs/results/**/*-events.csv
  docs/results/**/*.zst
  docs/results/**/*.json.gz
  ```

- `.gitignore`'daki `*.log` kuralı yüzünden pilotun koşu, kalibrasyon ve değerlendirme logları
  (`sim/*.log`, `exp/*-calibrate.log`, `exp/*-evaluate.log`, `00-remediation/**/*.log`) git'e
  **girmez**. Raporlar bu loglara atıf yapıyor. Kanıt olarak tutulacaksa ya kalıcı bilgileri
  manifeste taşınmalı (λ izi zaten kalibrasyon JSON'unda) ya da istisna eklenmeli (`!docs/results/**/*.log`;
  hepsi küçük ve parolalar maskelenmiş). Kullanıcı kararı.

## 8. Bu denetimde yapılmayanlar

20 tekrarlı matris başlatılmadı. Pilot verisi, eski koşular, Kafka mesajları ve offset'leri,
Docker volume'ları, PostgreSQL tabloları ve `experiment0` değiştirilmedi. Kod, `.gitignore`
ve Kafka yapılandırması değiştirilmedi. `git add`, commit ve LFS kurulumu yapılmadı.
