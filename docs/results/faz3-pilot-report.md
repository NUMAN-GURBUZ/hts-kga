# Faz 3 — Seed 42 Bilimsel Pilot Deneyi

**Tarih:** 2026-12-12 · **Dal:** `main` · **HEAD:** `9fd90d67c023de58f4beb3cc002fac3934c7165d` (commit yapılmadı)

Bu rapor iki denemeyi birlikte kaydeder:

| Deneme | Kanıt dizini | A run_id | Karar |
|---|---|---|---|
| **1. deneme** (tarihî; aşağıda Bölüm H'de değiştirilmeden korunuyor) | `docs/results/pilot-seed42/` | `626a4191-ef11-4e9b-8adb-a3374e7180ed` | **RET**: A'da durdu (P-1) |
| **2. deneme (r2)**: P-1 düzeltmesinden sonra | `docs/results/pilot-seed42-r2/` | `66382706-812d-4059-b70c-2b40bc4ba536` | **KABUL** |

P-1'in kök nedeni, migration 011, canlı rol testleri, uçtan uca test, 26 uyarının analizi ve
r2'nin tüm ayrıntılı tabloları:
**[faz3-pilot-remediation-report.md](faz3-pilot-remediation-report.md)**. Bu dosya özeti ve
bilimsel yorumu verir.

---

## G1. Yönetici özeti (güncel)

Seed-42 pilotu, P-1'in tek sütunluk bir GRANT ile (migration 011) düzeltilmesinden sonra
**A–D için uçtan uca tamamlandı ve kabul edildi.**

- Dört senaryo betikte exit 0; `analyzed_events` analiz motorunca yazıldı;
  `verify_integrity` 4 × 6/6 OK.
- Sekiz λ kalibrasyonunun tamamı `target_met_within_tolerance`; DiscreteStraddle yok.
- VAL: 225 abone (≥ 100), senaryo başına 66.869 olay; dört model birebir aynı olay kümesinde.
- B/D'de M1 = M0 ve M3 = M2 hücre olasılık vektörü düzeyinde **bit düzeyinde** sağlandı
  (2 × 66.869 olay). M0 tie-inclusive 4 × 66.869 olayda sağlandı.
- **Kalibre edilmiş her modelin VAL M@90 bootstrap CI'si 0,90'ı içeriyor.**

**Nihai soruya kısa yanıt:** TA bilgisi varken M3, %90 güven bölgesini kentsel ortamda
**medyan 0,082 km²**'ye (medyan hata **163 m**), kırsalda **0,565 km²**'ye (**629 m**)
daraltıyor ve %90 hedefini koruyor (VAL 90,26 % ve 89,04 %). TA yokken en iyi model M2 aynı
kapsama için 5,5 km² (kentsel) ve 11,6 km² (kırsal) alana ihtiyaç duyuyor. Yani TA, @90
alanını kentselde ~67×, kırsalda ~21× küçültüyor. Radyo modeli TA'nın üzerine ek kazanç
sağlıyor (M3 vs M1): kentselde alan −17 %, hata −18 %; kırsalda alan −24 %, hata −23 %.

## G2. Çalıştırma ortamı ve CodeIdentity (r2)

```
git_head             9fd90d67c023de58f4beb3cc002fac3934c7165d   worktree_dirty = true
tracked_diff_sha256  b23351af2dcf4f95153e58e937877c018a42a157ccc3cc117f34723914ee911b
source_tree_sha256   acc576449c8a3df9319963cf18f3f8ec216e44ca351077231377958d123f86c3
go_version           go1.26.5
```

1. denemede `source_tree_sha256 = ef1462f0…` idi. Fark yalnız yeni migration 011 ve iki yeni
test dosyasından geliyor. r2 başında ve sonunda CodeIdentity, config, betik ve migration
hash'leri aynı; dört koşu ve dört deney meta dosyası `acc57644…` kimliğini taşıyor.

## G3. Çalıştırma sırası (r2)

1. P-1 düzeltmesi ve doğrulaması: 011 → test DB → 6 canlı rol testi → uçtan uca test →
   tam regresyon seti (hepsi PASS) → 011 üretim DB'ye.
2. `bash scripts/run-scenario.sh configs/<s>.yaml docs/results/pilot-seed42-r2/sim`:
   önce A tek başına, ardından B→C→D dur-kuralıyla.
3. `make pilot-calibrate CONFIG=… RUN_ID=… OUT=docs/results/pilot-seed42-r2/exp/<L>` (A, B, C, D).
4. `make pilot-evaluate … CALIBRATION_FILE=docs/results/pilot-seed42-r2/exp/<L>-calibration.json`.
5. Hücre düzeyi değişmez doğrulaması, özet/CI üretimi, son anlık görüntü.

## G4. Run ID'leri ve provenance (r2)

| Senaryo | run_id | config_hash | analyzed_events | verify_integrity |
|---|---|---|---:|---|
| A urban + LTE TA | `66382706-812d-4059-b70c-2b40bc4ba536` | `ecfe7ab5…` | 5.615 | 6/6 OK |
| B urban, TA yok | `4945107d-b7b1-47b9-bd6d-1b57d89dee9c` | `c18a4981…` | 5.618 | 6/6 OK |
| C rural + LTE TA | `d9baed7e-9cab-4fb1-9047-eba0bdfa0838` | `43af3375…` | 3.340 | 6/6 OK |
| D rural, TA yok | `df390f89-62a7-4a2b-a98b-d8d028b9fc58` | `369a7529…` | 3.357 | 6/6 OK |

## G5. Lambda kalibrasyonu (yalnız CAL)

| | A | B | C | D |
|---|---|---|---|---|
| λ\*(M2) · CAL kapsama | 0,9818 · 0,9003 | 0,9688 · 0,9017 | 1,2292 · 0,9007 | 1,2292 · 0,9007 |
| λ\*(M3) · CAL kapsama | 1,0534 · 0,9001 | 0,9688 · 0,9017 | 1,0273 · 0,9002 | 1,2292 · 0,9007 |
| TargetMet / Converged / Bracketed | ✔ / ✔ / ✔ | ✔ / ✔ / ✔ | ✔ / ✔ / ✔ | ✔ / ✔ / ✔ |
| DiscreteStraddle | ✘ | ✘ | ✘ | ✘ |
| Uyarı | M3: monotonicity_warning (küresel; yerel monoton) | — | — | — |

## G6. M0–M3 VAL karşılaştırması: M@90, event-micro, abone-kümeli bootstrap %95 CI

| | M0 | M1 | M2 | M3 |
|---|---|---|---|---|
| **A** urban + TA | 99,58 [99,53; 99,64] | 90,32 [89,49; 91,12] | 89,82 [88,03; 91,52] | **90,26 [89,03; 91,41]** |
| **B** urban, TA yok | 99,58 | = M0 | **89,53 [87,69; 91,28]** | = M2 |
| **C** rural + TA | 99,48 [99,19; 99,64] | 88,86 [87,24; 90,31] | 90,82 [88,46; 92,88] | **89,04 [87,16; 90,88]** |
| **D** rural, TA yok | 99,48 | = M0 | **90,82 [88,46; 92,88]** | = M2 |

| Medyan @90 alanı (km²) · medyan hata (m) | M0 | M1 | M2 | M3 |
|---|---|---|---|---|
| A | 39,25 · 1.823 | 0,100 · 199 | 5,733 · 1.201 | **0,082 · 163** |
| B | 39,25 · 1.823 | = M0 | **5,491 · 1.174** | = M2 |
| C | 39,44 · 1.376 | 0,741 · 813 | 11,633 · 1.041 | **0,565 · 629** |
| D | 39,44 · 1.376 | = M0 | **11,633 · 1.041** | = M2 |

M@50/M@95, Wilson aralıkları, ortalama ve p90/p95 hatalar, temiz-alt-küme tanısı:
[iyileştirme raporu §10–§11](faz3-pilot-remediation-report.md#10-m0m3-val-karşılaştırması).
Taban çizgileri M0–M3'ten ayrı: B0 (360°) %99,6 · 78,9 km²; B1 (65°) %58,5–58,9 · 14,2 km².

## G7. Bilimsel bulgular

1. **TA'lı modeller seviyeler arasında iyi kalibre.** M1 ve M3'te M@50 ≈ 0,51, M@90 ≈ 0,89–0,90,
   M@95 ≈ 0,95 (A ve C). Yalnız @90'da kalibre edilen M3, 50 ve 95 seviyelerinde de nominal
   değere çok yakın. Bu, posterior şeklinin doğru olduğuna işaret ediyor.
2. **TA'sız radyo modeli (M2) seviyeler arasında kalibre değil.** @50'de fazla kapsıyor
   (kentsel 74–75 %, kırsal 64 %), @95'te eksik kapsıyor (kentsel 92 %, kırsal 94 %). λ yalnız
   @90'ı hizalıyor; posterior ortası fazla geniş, kuyruğu fazla dar. M2'nin HPD bölgeleri
   @90 dışında nominal güven düzeyi olarak yorumlanmamalı.
3. **TA en büyük kazanç kaynağı.** Aynı @90 kapsamasında alan kentselde 5,7 → 0,08 km²,
   kırsalda 11,6 → 0,57 km².
4. **Radyo modeli TA'nın üzerine ek kazanç sağlıyor** (M3 vs M1): alan −17 % / −24 %, hata
   −18 % / −23 % (kentsel/kırsal), kapsama korunarak.
5. **Kırsal M3 VAL kapsaması CAL'ın ~1 puan altında** (CAL 0,9002 → VAL 0,8904). CI 0,90'ı
   içeriyor, ama nokta tahmini hedefin altında. Kentselde fark yok (0,9001 → 0,9026). 20
   tekrarda bu farkın sistematik olup olmadığı ölçülmeli.
6. **M0 (sektör geometrisi) tam desteği kapsıyor:** ~39,3 km², kapsama %99,5–99,6. Kalan
   ~%0,5'in tamamına yakını enjekte kayıtlardan geliyor (temiz olaylarda A/B %99,98, C/D %99,87).
7. **Ortalama/centroid hatası alan ölçüsünün yerini tutmuyor.** B0'ın (78,9 km² disk) kentsel
   centroid hatası 384 m ve M2'ninkinden (1.201 m) küçük, çünkü kentsel kullanıcılar sahaya
   yakın. Hata metriği bölge büyüklüğüyle birlikte okunmalı.
8. **Event-micro ≈ subscriber-macro** (fark < 0,1 puan; skew uyarısı 16/16 yok). Bootstrap CI,
   Wilson'dan ~10–20 kat geniş; abone içi korelasyon güçlü ve i.i.d. aralıklar bu tasarımda
   yanıltıcı.

## G8. Pilot kararı

### KARAR: KABUL

Bölüm 10'daki on iki kabul kriterinin tamamı sağlandı; hiçbiri gevşetilmedi. Ayrıntılı
kriter tablosu: [iyileştirme raporu §15](faz3-pilot-remediation-report.md#15-pilotun-bilimsel-kabulret-kararı).

## G9. 20 tekrarlı deney matrisi için öneri

Pilot, matrise **geçmek için yeterli**. Matris başlatılmadı. Başlatmadan önce:

1. **Commit** (011, iki test dosyası, raporlar): sonuçlar bir commit'e bağlanmalı. Büyük
   çıktılar (meta JSON ~93 MB) için LFS veya arşiv kararı gerekiyor.
2. **Disk:** koşu başına ~0,45 GB DB + ~0,13 GB çıktı → 80 koşu ≈ 46 GB; şu an 3,4 GB boş.
   Senaryo/tohum başına `pg_dump` + arşiv + düşürme stratejisi veya alan açma gerekiyor.
3. **Süre:** kentsel kalibrasyon ~55 dk, kentsel VAL ~79 dk, kırsal toplam ~17 dk (tek çekirdek).
   Seri koşumda 80 koşu ≈ 100+ saat. Senaryolar paralel koşturulmalı, ama DB yüklemeleri
   sırayla yapılmalı (120 s başlangıç sınırı paralel yükte aşıldı, bkz. açık sorun 5).
4. **Önceden belirlenmesi gerekenler:** λ'nın tohumlar arası dağılımı (kentsel M2'de aynı
   tohumda bile 0,98 ↔ 0,97 görüldü), kırsal M3'ün CAL–VAL farkı ve M2'nin seviye-dışı
   kalibrasyonu matris analiz planında birincil sorular olarak yazılmalı.
5. Açık sorunlar 1 (`event_type` determinizmi) ve 6 (analiz motorunun sayaç hatasında exit 0
   vermesi) matris öncesi ayrı bir küçük düzeltme fazında ele alınabilir. İkisi de pilot
   sonuçlarını etkilemiyor.

---

# Bölüm H — 1. deneme (tarihî kayıt, değiştirilmedi)

**Kanıt dizini:** `docs/results/pilot-seed42/` (`00-baseline/`, `sim/`, `99-end/`)

## 1. Yönetici özeti

**PİLOT DURDURULDU. A senaryosu başarısız oldu; B, C ve D başlatılmadı. Kalibrasyon ve VAL
değerlendirmesi yapılmadı.** Bu nedenle bilimsel başarı metriği (M@50/90/95, HPD alanı,
konum hatası, CI) **üretilmedi**.

A senaryosunun simülasyonu, Kafka izolasyonu, kalıcılaştırma, bütünlük akışı ve analiz
hesaplaması kusursuz çalıştı. Ancak `scripts/run-scenario.sh` 4. adımda **exit 1** ile durdu:

| # | Bulgu | Etki |
|---|---|---|
| **P-1** | Analiz motoru (commit edilmemiş ADR-41 değişikliğiyle) en-az-yetkili `svc_analysis` rolüyle bağlanıyor. `004_roles.sql` bu role `run_config` üzerinde **yalnız `SELECT`** veriyor. Kapanıştaki `UPDATE run_config SET analyzed_events = …` reddediliyor: `ERROR: permission denied for table run_config (SQLSTATE 42501)`. | `analyzed_events` NULL kalıyor → `cmd/validation` koşuyu "doğrulamaya hazır değil" diye reddediyor → betik `set -euo pipefail` ile duruyor; `verify_integrity` denetim 4 SKIP. **Kusur deterministik; B/C/D'de de aynen oluşur.** |

Düzeltme bir kod veya migration değişikliği gerektiriyor (bkz. §16). Faz 3 kuralları
("kod/config/script değiştirme", "düzeltme zorunluysa devam etme", "bir senaryo başarısızsa
diğerlerini başlatma") gereği pilot burada güvenli biçimde durduruldu. A koşusu ve tüm
çıktılar korundu.

Faz 2.5 bu kusuru göremedi: canlı köken testi yalnız `run_config` satırı yazıyordu, analiz
motorunu üretim rolüyle uçtan uca hiç koşturmadı.

---

## 2. Çalıştırma ortamı ve CodeIdentity

```
pwd            /home/numan/Desktop/HTS
branch         main
HEAD           9fd90d67c023de58f4beb3cc002fac3934c7165d
git status     132 giriş (pilot başında; commit / git add yapılmadı)
code_identity  (pkg/codeid.Capture ile ölçüldü — 00-baseline/code_identity.json)
  git_head             9fd90d67c023de58f4beb3cc002fac3934c7165d
  worktree_dirty       true            (Faz 2.5'te kabul edilmiş risk)
  tracked_diff_sha256  b23351af2dcf4f95153e58e937877c018a42a157ccc3cc117f34723914ee911b
  source_tree_sha256   ef1462f0551b1d0b4d17fca2c05e771eebcabd699f969efddea935eaabfe28d6
  go_version           go1.26.5
HMAC_SALT özeti fa0cacfe1122ac62 (Faz 2.3 öncesiyle aynı) · HMAC_KEY_VERSION=v1
```

**Pilot sonunda CodeIdentity, Makefile, `scripts/*.sh`, `configs/*.yaml`, compose dosyası ve
migration hash'leri başlangıçla bit düzeyinde aynı** (`cmp` ile: `00-baseline/` ↔ `99-end/`).
Pilot sırasında hiçbir kod, config veya betik değiştirilmedi.

Disk: başlangıç 6,5 GB boş → son 5,8 GB boş (A koşusu ≈ 0,7 GB). 1,5 GB eşiğinin üstünde.

---

## 3. Gerçekte çalıştırılan sıra

| # | Komut | Sonuç |
|---|---|---|
| 1 | Başlangıç anlık görüntüsü (salt-okuma) → `00-baseline/` | 75 run · 2.528.652 rec · 2.536.254 GT · 239.225 est · 24.525 cell; Kafka offset'leri Faz 2.5 ile birebir |
| 2 | `docker compose up -d --dry-run` | Yalnız `hts-postgres` yeniden oluşturulacak; adlandırılmış `hts-kga_postgres_data` volume'u korunuyor |
| 3 | `make infra-up` | 5/5 sağlıklı · `/dev/shm` 64 MB → **1,0 GB** · sayaçlar değişmedi |
| 4 | `migrate-up`, `seed-kafka` | **Koşturulmadı — gerek yok:** 009 kolonları ve 010 fonksiyonu mevcut; ACL'ler yerinde (`svc_analysis`/`svc_integrity`'nin `hts.groundtruth` yetkisi yok) |
| 5 | `make test-db-setup && make test-integration` | **36 PASS · 0 FAIL · 0 SKIP**, exit 0 (523,7 s) |
| 6 | `bash scripts/run-scenario.sh configs/urban_ta.yaml docs/results/pilot-seed42/sim` | **exit 1** (P-1) |
| 7 | `SELECT * FROM verify_integrity('<A>')` (betiğin ulaşamadığı adım, elle; fonksiyon salt-okuma) | 5 OK · 1 SKIP |
| 8 | Son anlık görüntü → `99-end/` | §7 |

**11. bölümden bilinçli sapma:** betiğe ikinci argüman olarak çıktı dizini verildi. 11.
bölümdeki döngü bunu vermiyor ve `docs/results/urban_ta.run_id` / `.log` eski dosyalarının
üzerine yazardı. Eski 21 sonuç dosyasının hash'leri değişmedi.

---

## 4. A–D simülasyon sonuçları

| Senaryo | Durum | Olay | `hts_records` | `ground_truth` | Enjeksiyon | Kapsama dışı | Süre |
|---|---|---:|---:|---:|---:|---:|---|
| **A** urban_ta | Simülasyon ✔ · betik ✘ (P-1) | 299.296 | 298.117 | 299.296 | 5.854 | 0 | sim 104 s, toplam 5,5 dk |
| B urban_no_ta | **Başlatılmadı** | — | — | — | — | — | — |
| C rural_ta | **Başlatılmadı** | — | — | — | — | — | — |
| D rural_no_ta | **Başlatılmadı** | — | — | — | — | — | — |

Config doğrulaması (dört senaryo için, salt-okuma): seed 42, 1000 ajan, `split_ratio` 0,80,
`search_width_deg` 180, `include_angular` yok → false, `strict_model_validity` true,
UMa 5/5 km, RMa 10/5 km, `max_support_km` 5, hedef 0,90 ± 0,005, λ ∈ [0,5; 3,0]; A/C LTE TA,
B/D TA kapalı. Kabul edilmiş tasarımla birebir uyumlu.

---

## 5. Run ID bilgileri

| Senaryo | run_id | Dosya |
|---|---|---|
| A | `626a4191-ef11-4e9b-8adb-a3374e7180ed` | `pilot-seed42/sim/urban_ta.run_id.manual` (betik 5. adıma ulaşamadığı için `.run_id` dosyasını yazmadı; elle ve ayrı adla kaydedildi) |
| B, C, D | — | — |

---

## 6. Provenance doğrulaması (A)

`run_config` satırından okundu:

| Alan | Değer | Sonuç |
|---|---|---|
| scenario / morphology / seed | A / urban / 42 | ✔ |
| `git_sha` | `9fd90d67c023de58…` | ✔ `unknown` değil (C-1 düzeltmesi canlı çalışıyor) |
| `config_hash` | `ecfe7ab59403bf22…` | ✔ Faz 2.5 canlı testindeki A hash'iyle aynı |
| `code_identity.source_tree_sha256` | `ef1462f0…` | ✔ başlangıç ölçümüyle aynı |
| `code_identity.tracked_diff_sha256` | `b23351af…` | ✔ başlangıç ölçümüyle aynı |
| `model_validity.standard` | `3GPP-TR-38.901-V19.5.0-Release-19` | ✔ |
| `published_events` | 298.117 | ✔ |
| `inspected_records` | 298.117 | ✔ |
| `analyzed_events` | **NULL** | ✘ P-1 |

Pilot kapısı (`pilotgate.go`) `analyzed_events`'i denetlemiyor; yani provenance açısından A
koşusu kalibrasyon kapısından geçebilecek durumda. Kalibrasyona geçilmedi (§16).

---

## 7. Veri bütünlüğü ve Kafka persister doğrulaması (A)

**Persister izolasyonu (B-1) canlı ve kusursuz:**

| Tüketici | Yazılan | Yabancı koşu (atılan) | Çözümlenemeyen |
|---|---:|---:|---:|
| records | **298.117** (= yayınlanan) | **58.886** | 0 |
| groundtruth | **299.296** (= simüle edilen GT) | **55.726** | 0 |
| bütünlük akışı | 298.117 incelendi | 58.886 | 0 |

Atılan sayılar, başlangıçta topic'lerde tutulan eski mesaj sayılarıyla **tam eşit**
(records 61.946 − 3.060 earliest = 58.886; GT 58.799 − 3.073 = 55.726). Yani eski
mesajların **tamamı** okundu ve **hiçbiri** yazılmadı.

**Başlangıç ↔ son farkları yalnız A'dan geliyor:**

| Sayaç | Başlangıç | Son | Δ | A'nın kendi satırları |
|---|---:|---:|---:|---:|
| `run_config` | 75 | 76 | +1 | 1 |
| `hts_records` | 2.528.652 | 2.826.769 | +298.117 | 298.117 |
| `ground_truth` | 2.536.254 | 2.835.550 | +299.296 | 299.296 |
| `estimates` | 239.225 | 267.230 | +28.005 | 28.005 |
| `cells` | 24.525 | 24.852 | +327 | 327 |
| yetim `hts_records` | 17.072 | 17.072 | 0 | — |
| Kafka `hts.records` latest Σ | 61.946 | 360.063 | +298.117 | — |
| Kafka `hts.groundtruth` latest Σ | 58.799 | 358.095 | +299.296 | — |

Eski 75 koşu, `experiment0` (27 dosya), eski `*.run_id`/`*.log`/`ablation-A-*` (21 dosya),
`HMAC_SALT` değişmedi. Eski mesaj, offset ve consumer group silinmedi; yalnız A'nın üç
`run-*-626a4191…` grubu ve `hts-analysis-engine` grubu eklendi.

**`verify_integrity('626a4191-…')`** (`pilot-seed42/sim/urban_ta.verify_integrity.txt`):

```
hts_records_without_ground_truth | OK   |      0
ground_truth_without_hts_records | OK   |      0
published_vs_stored_records      | OK   | 298117
estimates_per_analyzed_event     | SKIP |  28005   ← analyzed_events NULL (P-1)
inspected_vs_published_records   | OK   | 298117
model_validity_recorded          | OK   |      0
```

Analiz motorunun kendi kapanış logu: `işlenen_olay=5601, tahmin_satırı=28005` →
28.005 = 5 × 5.601. Sayaç yazılabilseydi denetim 4 OK çıkardı. Analizin kendisi tamamlandı;
başarısız olan yalnız sayacın yazılması.

---

## 8–15. CAL/VAL, kalibrasyon, VAL karşılaştırması, M@50/90/95, HPD/konum hatası, CI, TA değişmezleri, M0 tie-inclusive

**Üretilmedi.** Protokol kalibrasyonu dört senaryonun simülasyonu tamamlandıktan sonra
başlatıyor; A başarısız olduğu ve B–D başlatılmadığı için `make pilot-calibrate` ve
`make pilot-evaluate` hiçbir senaryo için koşturulmadı. Bu bölümlerde raporlanacak ölçüm yok;
tahmini veya başka bir koşudan alınmış değer **konmadı**.

---

## 16. Başarısız veya tamamlanmamış kontroller

| Kontrol | Sonuç | Neden |
|---|---|---|
| A — `run-scenario.sh` uçtan uca | **FAIL** (exit 1) | P-1 |
| A — `analyzed_events` yazımı | **FAIL** | `svc_analysis` rolünün `run_config` UPDATE yetkisi yok |
| A — `cmd/validation` (F.1–F.5) | **Koşmadı** | P-1'in sonucu olarak reddedildi |
| A — `verify_integrity` denetim 4 | **SKIP** | P-1 |
| B, C, D simülasyonları | **Başlatılmadı** | Kural: başarısızlıktan sonra diğerleri otomatik başlatılmaz |
| Kalibrasyon (CAL), VAL değerlendirmesi | **Başlatılmadı** | Önkoşul (dört senaryo) sağlanmadı |

### P-1 kök nedeni (kaynak koddan)

- `cmd/analysis-engine/main.go:168-172` — `postgres.AnalysisDSNFromEnv()` +
  `NewPoolWithRole(..., postgres.RoleAnalysis)`; HEAD'deki sürüm yönetici DSN'si
  kullanıyordu (`git diff HEAD -- cmd/analysis-engine/main.go`). Değişiklik commit edilmemiş
  çalışma ağacında.
- `internal/storage/postgres/runs.go:56-62` — `SetAnalyzedEvents`:
  `UPDATE run_config SET analyzed_events = $2 WHERE run_id = $1`.
- `internal/storage/migrations/004_roles.sql:41` —
  `GRANT SELECT ON cells, hts_records, run_config TO svc_analysis;` (UPDATE yok).
- `cmd/analysis-engine/main.go:246` hatayı yalnız loglayıp sürüyor; ardından
  `cmd/validation` hazır-olma kapısı `analiz_tamamlandı` koşulunda reddediyor.

### Düzeltme seçenekleri (uygulanmadı — kullanıcı kararı)

1. **Sütun düzeyinde yetki** (önerilen; en dar kapsam, GT izolasyonuna dokunmaz): yeni
   migration ile `GRANT UPDATE (analyzed_events) ON run_config TO svc_analysis;`.
   `svc_analysis` yine `ground_truth`'u göremez ve `run_config`'in başka kolonunu
   değiştiremez. Bütünlük servisi için birebir aynı desen zaten var ve A koşusunda çalıştı:
   `006_integrity_detection.sql:187` → `GRANT UPDATE (inspected_records) ON run_config TO svc_integrity;`
   Analiz rolü için eşi hiç eklenmemiş.
2. Sayacı yönetici havuzuyla ayrı bir bağlantıdan yazmak (kod değişikliği; en-az-yetki
   ilkesini zayıflatır).

Her iki seçenek de **kod veya şema değişikliğidir** ve sonrasında yeniden doğrulama gerekir:
`make migrate-up` (yalnız yeni dosya), `make test-db-setup && make test-integration`, ve
analiz motorunu `svc_analysis` rolüyle koşturup `analyzed_events` yazdığını kanıtlayan bir
canlı test (Faz 2.5'in kapsamadığı boşluk). Bir migration eklemek `source_tree_sha256`'yı
değiştirebileceği için pilot **A dahil yeniden koşulmalıdır**; mevcut A koşusu
(`626a4191…`) farklı bir CodeIdentity altında üretilmiş sayılır ve pilota alınmamalıdır
(silinmesine gerek yok).

### İkincil gözlemler (pilotu durdurmadı, kayda değer)

- **Analizde 26 "hücre envanterde yok" uyarısı** (`kütle üretilemedi, atlanıyor`): bazı
  olaylar, analiz motorunun yüklediği envanterde bulunmayan hücreye atıf yapıyor. Üretim
  analizi (`estimates`) için kayıp birkaç olay; ablation kendi envanterini `params.Load` ile
  yüklüyor ve aynı durumla karşılaşabilir. Pilot yeniden koşulduğunda M0–M3 olay kümesi
  eşitliği bu açıdan da kontrol edilmeli.
- Üretim analiz motoru (`estimates`) çok-olaylı birleştirmede `alpha=0.265` logluyor.
  Faz 2.5, pilot ablation yolunun `FuseOptions.Alpha` kullanmadığını (α ≡ 1) doğrulamıştı;
  bu gözlem yalnız üretim analizine ait, ablation'a değil.
- OpenTelemetry collector (4317) çalışmıyor; trace export uyarıları zararsız.
- Disk tüketimi tahminin ~2,5 katı: A ≈ 0,7 GB (Faz 2.5 tahmini 0,25–0,30 GB/senaryo).
  Dört senaryoluk pilot ≈ 2,8 GB → mevcut 6,5 GB ile sığar (~3,7 GB kalır), ama **20 tekrarlı
  matris ≈ 56 GB** ölçeğindedir ve mevcut diskte kesinlikle sığmaz.

---

## 17. Bilimsel bulgular

Bilimsel başarı ölçümü yapılmadı. Yalnız şu sistem davranışları **ölçümle** doğrulandı:

- Seed-42 A koşusu deterministik ölçekte üretildi: 1000 abone, 298.117 kayıt, 5.854 enjeksiyon,
  kapsama dışı olay 0.
- C-1 (git_sha) ve B-1 (persister run_id süzgeci) düzeltmeleri canlı üretim yolunda çalışıyor.
- Ground Truth izolasyonu: GT yalnız `svc_gt_persister` tarafından yazıldı; analiz motoru
  `svc_analysis` rolüyle bağlanıyor ve bu rol `ground_truth`'u göremiyor (P-1'in nedeni de
  bu sıkı rol ayrımının kendisi).

---

## 18. Pilot kararı

### KARAR: RET — PİLOT TAMAMLANMADI (P-1 nedeniyle durduruldu)

| Kontrol | Beklenti | Sonuç |
|---|---|---|
| Dört senaryo | A–D tamamlanmış | ✘ A başarısız, B–D başlatılmadı |
| Her senaryoda 4 model | M0–M3 | ✘ değerlendirilmedi |
| Run provenance | Eksiksiz | ✔ A için (`analyzed_events` hariç) |
| Kafka persister | Yalnız ilgili run_id | ✔ A için kanıtlandı |
| CAL/VAL | Abone bazında ayrık | — ölçülmedi |
| Kalibrasyon | Kabul kurallarına uygun | — koşmadı |
| VAL bağımsızlığı | Kalibrasyondan bağımsız | — koşmadı |
| M0 tie-inclusive | Sağlanmış | — ölçülmedi |
| B/D TA invariant | M1=M0, M3=M2 | — ölçülmedi |
| Ground Truth | İzolasyon korunmuş | ✔ |
| Veri bütünlüğü | Koşu bazında doğrulanmış | ◐ 5/6 OK, 1 SKIP (P-1) |
| Çıktılar | Eksiksiz, incelenebilir | ✔ mevcut olanlar korundu |

## 19. 20 tekrarlı deney matrisi için öneri

**Geçilmemeli.** Önce:

1. P-1'i düzeltmek (önerilen: `GRANT UPDATE (analyzed_events) ON run_config TO svc_analysis`
   migration'ı) ve analiz motorunu üretim rolüyle uçtan uca sınayan bir canlı test eklemek.
2. Pilot öncesi commit (Faz 2.5 Adım 0) — düzeltme CodeIdentity'yi değiştireceği için iyi bir an.
3. Seed-42 pilotunu A–D için yeniden koşmak.
4. Matris için disk bütçesini ölçülen 0,7 GB/senaryo üzerinden yeniden hesaplamak
   (80 koşu ≈ 56 GB) ve senaryo başına `pg_dump` + arşivleme stratejisi belirlemek.
