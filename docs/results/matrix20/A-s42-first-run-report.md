# matrix20 — İlk resmi koşu raporu (Senaryo A, seed 42)

**Tarih:** 2026-12-16 · **Durum:** `FAILED` (yürütücünün kendi denetimi; aşağıda kök neden) · **Matris durduruldu; kalan 79 koşu başlatılmadı.**

| Alan | Değer |
|---|---|
| run_id (= CalibrationRunID = ExperimentRunID) | `a89ba749-1cda-4f71-8c56-a41f593e9594` |
| Senaryo / morfoloji / radyo | A / urban / UMa, LTE TA (78,12 m) |
| Seed (DB `run_config.seed`, meta, manifest) | **42 / 42 / 42** |
| Geçici config | `/home/numan/hts-matrix20/configs/urban_ta-s42.yaml` (repo dışı) — kopyası `runs/A-s42/config.yaml` |
| Config SHA-256 | `configs/urban_ta.yaml` ile bayt bayt aynı (seed 42 = taban değer) |
| config_hash | `ecfe7ab59403bf224d9a476141a2de156664fcb612ee2848978c8692369075d9` (pilot A ile aynı) |
| CodeIdentity (source_tree) | `dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597` — koşu öncesi, `run_config`, manifest, meta ve koşu sonrası **aynı** |
| Kafka topic'leri | `hts.matrix20.records` / `hts.matrix20.groundtruth` |

## 1. Yaşam döngüsü

| Adım | Sonuç | Zaman |
|---|---|---|
| Ön kontroller (NTP senkron, heartbeat hatası 0, metadata quorum, topic'ler, disk 2.976 MB, CodeIdentity) | ✔ | 20:02 |
| 1. `run-scenario.sh` (exit 0) | ✔ | 20:02 → 20:07 (5 dk) |
| 2. `pilot-calibrate` (exit 0) | ✔ | 20:07 → 20:39 (32 dk) |
| 3. `pilot-evaluate` (exit 0, kilitli manifest; dosya SHA-256 öncesi = sonrası) | ✔ | 20:39 → 21:22 (43 dk) |
| 4–5. `verify_integrity` 6/6 OK | ✔ | 21:22 |
| CAL/VAL ayrımı | ✔ | |
| Meta sözleşmesi (13 denetim) | **12 OK, 1 FAIL** → yürütücü durdu | 21:22 |
| Değişmez doğrulayıcı (hücre vektörü, M0 tie-inclusive) | **çalışmadı** | |
| 6. Dışa aktarma + SHA256SUMS + gzip | **çalışmadı** | |
| 7–8. run_id temizliği + VACUUM | **çalışmadı** (ham veri yerinde) | |

### FAIL'in kök nedeni — yürütücü hatası, bilimsel ihlal değil

Denetim, meta dosyasındaki `calibration_manifest_sha256` alanını manifest **dosyasının baytlarının** SHA-256'sıyla karşılaştırıyordu. Sistem bu alanı farklı tanımlıyor: alan manifestin **içerik özetini** taşıyor. Bu özet `Manifest.ComputeSHA256`, `manifest_sha256` alanı boş bırakılarak `json.Marshal` ile hesaplanıyor (`internal/validation/calibration/manifest.go:82`). Manifest yüklenirken yeniden hesaplanıp doğrulanıyor (`manifest.go:589`).

| | Değer |
|---|---|
| meta `calibration_manifest_sha256` | `d7ea999426a3…` |
| manifest içi `manifest_sha256` | `d7ea999426a3…` — **eşleşiyor** |
| manifest dosya baytları | `0a4677c8fcfb…` (değerlendirme öncesi = sonrası) |
| Pilot A'da aynı ilişki | meta `b025fb69…` ≠ dosya `7b835bce…` |

Doğru denetim şu iki koşulun birlikte sağlanması: meta özeti = manifest içi özet, ve dosya baytları kalibrasyondan sonra değişmemiş. Bu koşu **ikisini de sağlıyor**. Kural gereği koşu yine de `FAILED` olarak bırakıldı; durum elle değiştirilmedi.

## 2. Kalibrasyon (yalnız kendi CAL kümesi)

ε_λ = 0,01 · hedef 0,90 ± 0,005 · `smallest_lambda_at_least_target` · CAL örneklemi 5.000 olay / 774 abone · `HTS_ALLOW_CROSS_RUN_CALIBRATION` kullanılmadı.

| Model | λ\* | CAL kapsama @λ\* | alt komşu | Bisection / toplam değerlendirme | TargetMet | Converged | Bracketed | Straddle | LocalMonotone | MonotonicityWarning | Kabul |
|---|---:|---:|---:|---|---|---|---|---|---|---|---|
| M2 | **0,929688** | 0,90022 | 0,89882 | 6 / 13 | ✔ | ✔ | ✔ | ✘ | ✔ | ✘ | `target_met_within_tolerance` |
| M3 | **1,027344** | 0,90102 | 0,89922 | 4 / 18 | ✔ | ✔ | ✔ | ✘ | ✔ | **✔ (uyarı)** | `target_met_within_tolerance` |

M3'teki monotonluk uyarısı pilot A'da da vardı. Kabul kuralı gevşetilmedi.

## 3. VAL sonuçları (M0–M3 eşleştirilmiş, aynı olay kümesi)

VAL: 225 abone, 67.131 olay, **66.869 değerlendirildi** (her modelde aynı; `equal_evaluated_event_sets=true`). Bootstrap B=2000, geçerli 2000/2000.

| Model | λ | M@50 | M@90 | M@95 | M@90 olay %95 GA | M@90 abone-küme bootstrap %95 GA | Medyan alan @90 (km²) | Medyan hata (m) | p90 hata (m) |
|---|---:|---:|---:|---:|---|---|---:|---:|---:|
| M0 | — | 0,9958 | 0,9958 | 0,9958 | 0,9953–0,9964 | 0,9953–0,9963 | 39,25 | 1.822,8 | 2.012,5 |
| M1 | — | 0,5104 | 0,9032 | 0,9494 | 0,8949–0,9112 | 0,8949–0,9112 | 0,0996 | 199,3 | 516,1 |
| M2 | 0,9297 | 0,7231 | 0,8851 | 0,9152 | 0,8665–0,9036 | 0,8660–0,9040 | 4,759 | 1.111,8 | 2.840,3 |
| M3 | 1,0273 | 0,5023 | 0,8986 | 0,9457 | 0,8860–0,9103 | 0,8854–0,9103 | 0,0823 | 162,9 | 474,3 |

## 4. Kontroller

| Kontrol | Sonuç |
|---|---|
| `verify_integrity` | 6/6 OK. Değerler: `hts_records_without_ground_truth` 0, `ground_truth_without_hts_records` 0, `published_vs_stored_records` 298.117, `estimates_per_analyzed_event` 28.115, `inspected_vs_published_records` 298.117, `model_validity_recorded` 0 |
| CAL/VAL | CAL 775 / VAL 225 ajan; ajan kesişimi **0**, takma ad kesişimi **0**; 230.986 / 67.131 kayıt |
| Meta | Doğru: run_id, kalibrasyon run_id'si (aynı koşu), seed, `cross_seed_evaluation=false`, `equal_evaluated_event_sets=true`, `include_angular=false`, `strict_model_validity=true`, VAL abone yeterli, λ kaynağı = kalibrasyon dosyası, CodeIdentity, M0–M3 mevcut |
| B/D değişmezi | A senaryosunda uygulanmaz; hücre düzeyi doğrulayıcı (M0 tie-inclusive dahil) **henüz çalışmadı** |
| Kafka | 298.117 kayıt deney topic'ine gitti; bütünlük akışında yabancı koşu 0; üretim offset'leri **değişmedi** |
| 1 saatlik saklama süresi | Tüketim 20:04–20:07 arasında bitti. 21:25'te log başlangıç offset'leri uç offset'e eşit, yani mesajlar silindi ve topic diskte **128 KB**. Doğrulama etkilenmedi; sonraki adımlar Kafka okumuyor |
| Korunan veriler | Pilot ve `experiment0` için 180 dosyanın SHA-256 karşılaştırması: aynı. Eski 80 run_id: aynı. `configs/*.yaml`: aynı. SCRAM kimlikleri, üretim izinleri ve üretim topic ayarları: aynı |
| Yeni tüketici grupları | Yalnız bu koşunun 3 grubu (`run-records-…`, `run-gt-…`, `run-integrity-…`). `run-scenario.sh`'nin her koşuda açtığı gruplar bunlar; mevcut gruplar değişmedi |
| Sır taraması | `docs/results/matrix20` içinde 0 eşleşme |

## 5. Depolama (ölçülen)

| | Koşu öncesi | Şimdi (temizlik yapılmadı) | Fark |
|---|---:|---:|---:|
| Boş disk | 2.976 MB | 2.217 MB | **−759 MB** |
| `hts_kga` | 4.037 MB | 4.306 MB | +269 MB |
| Koşu çıktı dizini | 0 | 130 MB | +130 MB (meta 98 MB + events 38 MB, sıkıştırılmamış) |
| Kafka deney topic'leri | 0 | 128 KB | saklama süresiyle silindi |

Tahmini sıkıştırılmış çıktı (pilot ölçümü): ~17 MB. Bu koşunun gerçek değeri gzip adımı çalışmadığı için **ölçülmedi**.

Açıklanamayan ~360 MB: 759 − 269 − 130. Olası kaynaklar `go run` derleme önbelleği ile PostgreSQL WAL ve dosya sistemi tepesi; ayrıştırılmadı. Matris öncesi ölçülmeli. Koşu başı net tüketim, pilot tahmini 0,5 GB'ın üzerinde.

Koşunun ham satırları yerinde: hts_records 298.117, ground_truth 299.296, estimates 28.115.

## 6. Bilimsel bulgu: aynı seed, farklı sonuç

Bu koşu, pilot A ile aynı config, aynı `config_hash` ve aynı seed kullanıyor. Yine de sonuçlar farklı:

| | Pilot A (r2) | matrix20 A-s42 |
|---|---:|---:|
| λ M2 / M3 | 0,9818 / 1,0534 | 0,9297 / 1,0273 |
| VAL M@90 M2 / M3 | 0,8982 / 0,9026 | 0,8851 / 0,8986 |
| Analiz edilen olay | 5.615 | 5.623 |

Neden: olay kimliği run_id ile tuzlanıyor (ADR-35 deseni). Bu yüzden 5.000 olayluk CAL alt örneklemi ve enjekte olaylar koşudan koşuya değişiyor. M0 ve M1 birebir aynı; fark yalnız λ'ya bağlı modellerde.

Sonuç: matristeki "seed'ler arası değişkenlik", seed etkisine ek olarak koşu düzeyindeki örneklem rastlantısını da içerecek. Nihai raporda bu ayrımın açıkça yazılması gerekir.

## 7. Devam için öneri (kullanıcı onayı gerekir)

1. Yürütücüdeki tek denetimi düzelt: meta özeti = manifest içi `manifest_sha256`, dosya baytları değişmemiş. Kod veya CodeIdentity değişikliği gerekmez; betik repo dışında.
2. **Aynı run_id ile**, yeniden simülasyon yapmadan kalan adımları çalıştır: değişmez doğrulayıcı → dışa aktarma ve SHA256SUMS → gzip → run_id temizliği → VACUUM → son sayımlar. Bunlar tamamlanırsa durum `VERIFIED_AND_CLEANED` olur, `FAILED` kaydı da durum logunda kalır.
3. Açıklanamayan ~360 MB'ın kaynağını ölç. 80 koşuluk depolama tahmini buna bağlı.
4. Bunlar tamamlanmadan kalan 79 koşuya geçilmemeli.

## Kanıt dosyaları

- `docs/results/matrix20/00-setup/`: Kafka değişiklik öncesi ve sonrası durumu, izin probları, korunan verilerin SHA-256'ları.
- `docs/results/matrix20/runs/A-s42/`: `preflight.txt`, `config.yaml`, `sim/`, `exp/`, `verify/`, `storage.txt`, `STATE`.
- `docs/results/matrix20/state-log.tsv`: durum geçişleri.
- Yürütücü: `/home/numan/hts-matrix20/run-one.sh` (repo dışı).
