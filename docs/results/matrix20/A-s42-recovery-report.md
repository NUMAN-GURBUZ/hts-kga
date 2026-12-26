# matrix20 — A-s42 kurtarma raporu

**Tarih:** 2026-12-16 · **run_id:** `a89ba749-1cda-4f71-8c56-a41f593e9594` · **Son durum: `VERIFIED_AND_CLEANED`**

Koşu, simülasyon ve kalibrasyon tekrarlanmadan, aynı run_id'nin mevcut ham verileriyle tamamlandı. Yeni run_id oluşmadı (`run_config`: 81 = eski 80 + bu koşu). **Kalan 79 koşu başlatılmadı.**

## 1. Betik düzeltmesi

Değişiklikler yalnızca repo dışındaki betiklerde yapıldı. Kaynak koda ve CodeIdentity'ye dokunulmadı.

| | Eski (v1) | Yeni |
|---|---|---|
| Denetim | meta `calibration_manifest_sha256` = manifest **dosya baytlarının** SHA-256'sı | meta `calibration_manifest_sha256` = manifest içi `manifest_sha256` (64 hex) |
| Ek denetim | — | Doğrulayıcı sistemin kendi `Manifest.ComputeSHA256()` fonksiyonuyla özeti yeniden hesaplar: `manifest_digest_match=true` zorunlu. Pilotta `pilot-evaluate`'in `ValidateManifestForContext` içinde kullandığı semantik budur (`manifest.go:589`) |
| Bayt değişmezliği | değerlendirme sonrası `.sha256` | korunuyor: `post-run.sh` başlangıcında da denetleniyor |

**Doğrulama sonuçları:**

| Manifest | `manifest_digest_match` |
|---|---|
| Bu koşunun manifesti | `true` (`d7ea9994…`) |
| Pilot A manifesti | `true` (`b025fb69…`) |
| λ'sı değiştirilmiş kopya (negatif test) | `false` |

**Yapısal değişiklik:** doğrulama, dışa aktarma, temizlik ve VACUUM adımları `post-run.sh` içine taşındı. `run-one.sh` bu dosyayı `--chained` ile çağırıyor; kurtarma `--recover-failed` ile yapıldı. Böylece ikisi aynı kodu çalıştırıyor. Kurtarma kipi yalnız `STATE=FAILED` olan bir koşuyu kabul ediyor. Redis temizliği, sistemin `DeleteRunKeys` deseni olan `hts:<run_id>:*` ile eklendi.

**Kopyalar:** v1, düzeltilmiş betikler ve doğrulayıcı, SHA-256'larıyla birlikte `00-setup/tools/` altında.

## 2. Durum geçmişi: FAILED kaydı korundu

`state-log.tsv` yalnızca ekleme yapılarak tutuluyor; hiçbir satır silinmedi ya da değiştirilmedi:

```
20:02:35 PENDING · 20:02:40 RUNNING run-scenario · 20:07:40 COMPLETED · 20:07:40 RUNNING pilot-calibrate
20:39:53 RUNNING pilot-evaluate · 21:22:27 FAILED meta sözleşmesi ihlali
21:34:49 RECOVERY (aynı run_id; yeniden simülasyon/kalibrasyon yok)
22:11:41 VERIFIED · 22:11:49 CLEANED · 22:12:40 VERIFIED_AND_CLEANED
```

- `STATE.history`: `FAILED`.
- İlk denemenin doğrulama çıktıları `verify-attempt1-failed/` altında olduğu gibi duruyor.
- VERIFIED etiketi, bütün doğrulamalar geçtikten sonra yazıldı.

## 3. Doğrulama sonuçları

| Kontrol | Sonuç |
|---|---|
| `verify_integrity` (yeniden çalıştırıldı) | **6/6 OK**. Değerler: `hts_records_without_ground_truth` 0, `ground_truth_without_hts_records` 0, `published_vs_stored_records` 298.117, `estimates_per_analyzed_event` 28.115, `inspected_vs_published_records` 298.117, `model_validity_recorded` 0 |
| CAL/VAL | 775 / 225 ajan; ajan kesişimi **0**, takma ad kesişimi **0**; 230.986 / 67.131 kayıt |
| Meta sözleşmesi | **13/13 OK**: run_id, aynı koşu kalibrasyonu, seed 42, `cross_seed_evaluation=false`, `equal_evaluated_event_sets=true`, `include_angular=false`, strict 3GPP, VAL yeterli, manifest içerik özeti, λ kaynağı, CodeIdentity, M2/M3 λ, M0–M3 mevcut |
| Değişmez doğrulayıcı (66.869 olay, hücre olasılık vektörü) | Bu koşunun manifestinde manifest özeti eşleşti. M0 tie-inclusive **66.869/66.869**, 50/90/95 konturları tam destek ve kütle = 1. A'da TA etkin olduğu için M1≠M0 ve M3≠M2 bekleniyordu; ölçülen fark sırasıyla en fazla 0,346 ve 0,398. Değerlendirilen olay sayısı meta ile aynı (66.869) |
| M0–M3 eşit olay kümesi | ✔ (meta + doğrulayıcı) |

Bilimsel sonuçlar (λ, M@50/90/95, alanlar, hatalar) ilk koşu raporundakiyle aynı: [A-s42-first-run-report.md](A-s42-first-run-report.md) §2–3.

## 4. Dışa aktarılan dosyalar ve checksum

- `SHA256SUMS` (33 dosya, gz dahil): `sha256sum -c` **OK**.
- `SHA256SUMS.raw`: sıkıştırma öncesi; ham `events.csv` ve `meta.json` özetlerini içerir.

| Dosya | Ham | gzip -9 | Ham SHA-256 = açılmış gz SHA-256 | `gzip -t` |
|---|---:|---:|---|---|
| `A-meta.json.gz` | 98,3 MB | **10,54 MB** | `2460f8236c8e…` ✔ | ✔ |
| `A-events.csv.gz` | 37,7 MB | **6,47 MB** | `b345b2631fd2…` ✔ | ✔ |

Ham kopyalar ancak gz dosyaları doğrulandıktan sonra kaldırıldı. Koşu dizini 146 MB'tan **16,9 MB**'a indi. Diğer dosyalar korundu: `summary.csv`, `baselines.csv`, `calibration.json` (+ `.sha256`), logları, `verify/`, `run_config.json`, `config.yaml`, `preflight.txt`, `storage.txt`.

## 5. Temizlik: PostgreSQL ve Redis

| | Bu koşu (önce → sonra) | Tablo toplamı (önce → sonra) | Beklenen |
|---|---|---|---|
| `hts_records` | 298.117 → **0** | 4.317.354 → 4.019.237 | 4.019.237 ✔ |
| `ground_truth` | 299.296 → **0** | 4.332.030 → 4.032.734 | 4.032.734 ✔ |
| `estimates` | 28.115 → **0** | 384.995 → 356.880 | 356.880 ✔ |
| Redis db0 `hts:<run_id>:*` | 328 → **0** (328 silindi) | dbsize 328 → 0 | ✔ |

- Toplamlar koşu öncesi değerlere birebir döndü. Yani başka hiçbir koşunun satırı silinmedi.
- Silme tek transaction içinde, yalnızca `WHERE run_id = '<run_id>'` koşuluyla yapıldı.
- Redis'te yalnız bu koşunun anahtarları vardı. Redis kalıcılık kullanmıyor ve yeniden başlatmada boşalıyor.
- Korunan küçük meta veri tabloları: `run_config` (1), `cells` (327), `integrity_findings` (3.157), `integrity_metrics` (5), `metrics` (5). Onayın kapsamı yalnız 3 tablo ve Redis'ti.

## 6. VACUUM

`VACUUM (ANALYZE)` hts_records, ground_truth ve estimates üzerinde çalıştı; 48 s sürdü. `VACUUM FULL` kullanılmadı.

| | Önce | Sonra |
|---|---|---|
| Hypertable parçalarında ölü satır | en büyükleri ~10.200 / parça | **0** (toplam) |
| `pg_database_size` | 4.306 MB | **4.183 MB** (VACUUM parça sonlarındaki boş sayfaları diske iade etti) |

Kalan +146 MB, T0'daki 4.037 MB'a göre. Bu alan VACUUM sonrası boş ama yeniden kullanılabilir sayfalardan oluşuyor; simülasyon zamanı sabit olduğu için sonraki koşular aynı parçalara yazacak. Gerçek yeniden kullanım oranı ikinci koşuda ölçülmeli.

## 7. 759 MB düşüş ve "bilinmeyen 360 MB"

**Ölçüm yöntemi:**
- Temizlikten önce, T0 = 20:02:35 (koşu başlangıcı) referans alınarak, o andan sonra yazılan dosyalar dizin bazında toplandı (`find -newermt`).
- PostgreSQL için `pg_database_size` ve WAL dizini, Docker için `docker system df` kullanıldı.
- Ham veriler: `runs/A-s42/disk-breakdown-before-cleanup.txt`.

| Bileşen | Kanıt | Miktar |
|---|---|---:|
| PostgreSQL ilişki verisi | `pg_database_size` 4.037 → 4.306 | **+269 MB** |
| Koşu çıktıları (sıkıştırılmamış) | `du` | **+130 MB** |
| **Go derleme önbelleği** `~/.cache/go-build` | T0 sonrası yazılan dosyalar: `go run` ikilileri (simulator 31,5 MB, analysis-engine 31,5 MB, validation 26,7 MB, …) | **+230 MB** |
| Tarayıcı önbellekleri (Brave 379,2 MB, Chrome 11,9 MB) | T0 sonrası yazılan dosyalar; koşuyla **ilgisiz** kullanıcı etkinliği | ≤ 391 MB (brüt yazım) |
| PostgreSQL WAL | 46 segmentin 45'i 20:04–20:06'da yazıldı; şimdi 737 MB. Tavan `max_wal_size=1GB`; segmentler geri dönüştürülüyor | net artış ölçülemedi (T0 taban değeri yok) |
| Kafka | 463.332 → 464.512 KB; deney topic'leri retention ile 128 KB'a indi | +1 MB |
| journald, /tmp, ~/go/pkg | | ≈ 0 |

**Sonuç:** "Bilinmeyen 360 MB"ın **230 MB'ı kanıtlandı**: Go derleme önbelleği, yani `run-scenario.sh` ve `make pilot-*` içindeki `go run`. Bu tek seferlik bir maliyet. Kod değişmediği sürece sonraki koşular aynı önbellek girdilerini kullanır.

Kalan ~130 MB için iki olası kaynak var, ikisi de koşu başına birikmiyor:
- Aynı dönemde 379 MB yazan tarayıcı önbelleği.
- Tavanlı WAL.

Tarayıcı ve WAL'ın tam payı, önbellekler eski girdileri de sildiği için **kanıtlanamadı**. Kaynağı kanıtlanamayan hiçbir alan silinmedi; WAL, Docker, önbellek ve tarayıcı alanlarına dokunulmadı.

## 8. Gerçek disk tüketimi

| An | Boş disk |
|---|---:|
| Koşu öncesi (20:02) | 2.976 MB |
| Tepe (temizlik öncesi, 22:11) | 2.289 MB |
| Temizlik + VACUUM sonrası (22:12) | **2.542 MB** |
| **Net** | **−434 MB** |

Net −434 MB'ın bileşenleri:
- PostgreSQL boş ama yeniden kullanılabilir sayfalar: +146 MB.
- Go derleme önbelleği: +230 MB, tek seferlik.
- Sıkıştırılmış çıktı: +17 MB.
- Kafka: +1 MB.
- Kalan ~40 MB: WAL ve tarayıcı dalgalanması.

**Sonraki koşular için beklenti (henüz kanıtlanmadı):** kalıcı koşu başı maliyet ≈ 17 MB çıktı + PostgreSQL'in yeniden kullanamadığı pay. Tepe ihtiyacı ≈ 0,7 GB. Bu varsayım ikinci koşuda ölçülmeli; özellikle PostgreSQL'in serbest kalan alanı yeniden kullanıp kullanmadığı.

## 9. Korunanlar ve değişmezlik

| | Sonuç |
|---|---|
| CodeIdentity `source_tree_sha256` | `dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597`: koşu öncesi, koşu, manifest, meta ve kurtarma sonrasında **aynı** (`git_head 9fd90d67…`) |
| Pilotun 66 çıktısı | `99-end/outputs.sha256` ile **66/66 OK** |
| Pilot ve `experiment0` (180 dosya) | **AYNI** |
| Eski 80 run_id | **AYNI** |
| `configs/*.yaml` | **AYNI** |
| Üretim Kafka offset'leri ve SCRAM kimlikleri | **AYNI** |
| Tüketici grupları | Silinen grup yok. Yeni gruplar yalnızca bu koşunun 3 grubu |
| Kafka heartbeat hatası (son 3 saat) | 0 |
| Sır taraması (`docs/results/matrix20`, `/home/numan/hts-matrix20`) | 0 eşleşme |
| Git | `docs/results/matrix20/` izlenmeyen dizin; `git add` ve commit yapılmadı. Hazırlık alanı boş |

## 10. Karar

A-s42, ilk resmi koşu olarak **doğrulandı ve temizlendi**. Yaşam döngüsünün tamamı bu koşuda bir kez çalıştı; ancak `run-one.sh` → `post-run.sh --chained` zinciri henüz uçtan uca tek seferde koşmadı.

İkinci koşuda kanıtlanması gerekenler:
- PostgreSQL alanının yeniden kullanımı.
- Go derleme önbelleğinin artık büyümemesi.
- `--chained` yolunun kesintisiz çalışması.

**Kalan 79 koşu başlatılmadı.**
