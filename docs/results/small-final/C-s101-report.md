# Küçük final deney seti: C–101 raporu

**Tarih:** 2026-12-25 · **Durum:** `VERIFIED` (tek denemede tamamlandı) · **Kalan 9 koşu başlatılmadı.**

Bu rapor yalnız C–101'i kapsar. Pilot değerleri karşılaştırma için verilmiştir; sonuçlar birleştirilmemiştir.

## 1. Koşu kimliği

| Alan | Değer |
|---|---|
| run_id (kalibrasyon ve değerlendirme aynı koşu) | `12224dd1-3501-44a6-ae0e-0a0c6949eafa` |
| Senaryo | C: kırsal, RMa, LTE TA (78,12 m) |
| Seed / abone / süre | 101 / 650 / 7 gün |
| Config | `/home/numan/hts-small/configs/rural_ta-s101.yaml` (kopya: `runs/C-s101/config.yaml`) |
| Config SHA-256 | `e4c4b963ba20815cecf35faacdebb9c7ddcb445fb41cd8f6fb56dfbc3b809d28` |
| `config_hash` | `43af337566c3ed960ce68acaf1e79dd336f1e53646601cd7965a0eb3a0d66e3a` |
| Runner | `/home/numan/hts-small/run-one.sh` (kopya: `runs/C-s101/tools/`) |
| Runner SHA-256 | `78324e88a8f2e83380afdb09622915567f26f14bfa11936dd5e5e34e2ae68238` |
| CodeIdentity (`source_tree_sha256`) | `dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597`; koşu öncesi, `run_config`, manifest, meta ve koşu sonrası aynı |
| Git HEAD / Go | `9fd90d67c023de58f4beb3cc002fac3934c7165d` (çalışma ağacı kirli) / go1.26.5 |
| Süre | 22:25:47–22:29:31 (3 dk 44 sn) |

**Config farkı:** 46 alandan yalnız üçü taban `configs/rural_ta.yaml` dosyasından farklı: `simulation.agents` 1000→650, `simulation.duration_days` 30→7, `run.seed` 42→101 (`runs/C-s101/config-diff.txt`).

## 2. Kalibrasyon (yalnız CAL)

Hedef 0,90 ± 0,005. Örneklem 2.000 olay, 510 abone.

| Model | λ\* | CAL kapsama | Hedef tuttu | Kabul | Monotonluk uyarısı |
|---|---:|---:|---|---|---|
| M2 | 1,2096 | 0,9006 | evet | evet | yok |
| M3 | 1,0664 | 0,9001 | evet | evet | **var** |

## 3. VAL sonuçları (M0–M3, aynı 9.143 olay, 131 abone)

| Model | Kapsama @50 | @90 | @90, %95 GA (abone bootstrap) | @95 | Medyan alan @90 (km²) | Medyan hata (m) | p90 hata (m) |
|---|---:|---:|---|---:|---:|---:|---:|
| M0 | 0,9913 | 0,9913 | 0,9847–0,9958 | 0,9913 | 39,458 | 1.330 | 1.914 |
| M1 | 0,5060 | 0,8820 | 0,8609–0,9024 | 0,9377 | 0,741 | 804 | 1.581 |
| M2 | 0,6107 | 0,9063 | 0,8762–0,9342 | 0,9429 | 11,458 | 1.018 | 2.312 |
| M3 | 0,5281 | 0,8954 | 0,8728–0,9174 | 0,9476 | **0,565** | **631** | **1.312** |

- M3'ün @90 alanı M2'ninkinin yaklaşık 1/20'si; M1'e göre alan %24, medyan hata %22 daha küçük.
- M1, M2 ve M3'ün @90 güven aralıkları 0,90'ı içeriyor.
- M0 tekbiçimlidir; konturu her düzeyde tam desteği kapsadığı için kapsaması 0,90 hedefiyle karşılaştırılmaz.
- Bunlar tek seed'in sonuçlarıdır; seed'ler arası değişkenlik henüz ölçülmedi.

### Pilot C–42 ile karşılaştırma (1000 abone, 30 gün)

| | Pilot C–42 | C–101 |
|---|---:|---:|
| λ M2 / M3 | 1,2292 / 1,0273 | 1,2096 / 1,0664 |
| M3 kapsama @90 (GA) | 0,8904 (0,8716–0,9088) | 0,8954 (0,8728–0,9174) |
| M3 medyan alan @90 (km²) | 0,565 | 0,565 |
| M3 medyan hata (m) | 629 | 631 |

Küçük ölçek pilotla uyumlu sonuç verdi; M3 güven aralığı yaklaşık %20 daha geniş.

## 4. Doğrulamalar

| Kontrol | Sonuç |
|---|---|
| `verify_integrity` | 6/6 OK (45.340 kayıt, 45.549 ground truth, 14.975 tahmin) |
| CAL / VAL abone | 519 / **131** (sınır en az 100) |
| CAL ∩ VAL | abone 0, takma ad 0 |
| CAL / VAL kayıt | 36.163 / 9.177 |
| Meta ve kalibrasyon denetimleri | 21/21 OK |
| M0 değişmezi | 9.143/9.143 |
| Kafka izolasyonu | Kayıtlar `hts.matrix20.*` topic'lerine gitti; `hts.records` ve `hts.groundtruth` offset'leri değişmedi |
| Diğer koşuların PostgreSQL satır sayıları | değişmedi |
| Pilot, `experiment0`, A–42 dosyaları | SHA-256 aynı |

## 5. Uyarılar ve sınırlılıklar

1. **Bütünlük kuralı 2 ölçülemedi ("yetersiz"): 17 bulgu var, ölçüm için en az 30 gerekiyor.** 1, 3 ve 5 geçti; 4 kapsam dışı (ADR-30). Pilotta kural 2 ölçülüp geçmişti. Bu, konum modellerinin sonuçlarını etkilemez; ancak kural 2'nin başarımı bu koşudan raporlanamaz.
2. **M3 monotonluk uyarısı.** Kapsama, λ büyüdükçe bazı noktalarda hafifçe düşüyor (yüksek λ'da 0,931→0,925). Hedef çevresinde de 0,001'lik bir dalgalanma var. Tek hedef geçişi bulundu ve kalibrasyon mevcut kuralla kabul edildi. Pilotta da aynı uyarı vardı.
3. **34 VAL olayı değerlendirilmedi (%0,37).** Dört modelde de aynı olaylar atlandı. Envanterde olmayan hücreyi gösteren VAL kayıtlarının sayısı da 34 ve hepsi bilinçli eklenen kural 1 kayıtları. Analiz motorunun 10 "envanterde yok" uyarısı da aynı türden.
4. **`config_hash` abone, gün ve seed değerlerini içermez.** Bu yüzden pilot C ile aynıdır. Koşuları ayırmak için run_id, seed ve config SHA-256 kullanılmalıdır.
5. **"Kalibrasyon çalıştırılmadı" uyarısı** simülasyon betiğindeki ön ölçüme aittir. §3'teki sonuçlar ayrı kalibrasyon adımının λ değerlerini kullanır.

## 6. Veri ve disk

- PostgreSQL ve Kafka'da hiçbir şey silinmedi. Ancak `hts.matrix20.*` topic'lerinin önceden ayarlı 1 saatlik saklama süresi var; Kafka bu kayıtları kendiliğinden siler. Aynı kayıtlar PostgreSQL'de kalır.
- Boş disk 5.600 → 5.112 MB. PostgreSQL +63 MB, sonuç dosyaları +18 MB; kalanın çoğu yeniden dolan Go derleme önbelleği.

## 7. Dosyalar

- `runs/C-s101/SHA256SUMS`: 35 dosyanın SHA-256 manifesti, doğrulandı.
- `SHA256SUMS.report`: bu raporun ve durum kaydının özetleri.
- `runs/C-s101/exp/`: kalibrasyon manifesti, özet, taban çizgileri, olay düzeyi sonuçlar, meta.
