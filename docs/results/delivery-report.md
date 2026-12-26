# HTS-KGA — Teslim Raporu

**Tarih:** 2026-09-02 · **Dal:** `main`

> **Tarihsel belge.** Bu rapor 2 Eylül 2026 durumunu anlatır. Buradaki
> kapsama ve alan değerleri, tek λ = 1,046875 ve "4/4" sonucu güncel sonuç
> değildir. Sonraki kod düzeltmeleri özellikle C ve D değerlerini değiştirdi
> (D medyan alanı 297 km² yerine pilotta 11,6 km²; K3 %45,3 yerine %18,4 ile
> eşiğin altında). Güncel sonuçlar:
> [`small-final/FINAL_RESULTS.md`](small-final/FINAL_RESULTS.md).

Bu belge Eylül sürümünün kapanış özetidir. Ayrıntılar ADR'lerde ve
`docs/results/experiment0/` altındaki kanıt dosyalarındadır.

---

## 1. Üretim yapılandırması

| Parametre | Değer | Kaynak |
|---|---|---|
| `IncludeAngular` | **false** | ADR-39 (dört senaryolu karşılaştırma) |
| λ* | **1,046875** | `lambda_star.json` — üretimin bisection'ı, 15 tohum × 200 olay, 5 iterasyonda yakınsadı |
| α(2) | **0,265** | `alpha_production_window.csv` — W = 1 sa, 15 kalibrasyon / 30 doğrulama tohumu |
| d_max | **2** | α yalnızca d = 2 için yakınsadı |
| W (gözlem penceresi) | **1 saat** | `window_effect.csv` — gerçek konum yayılımı 13,6 m |
| d > d_max politikası | **DMaxError** | kalibre olmayan bölgede sessiz sonuç üretilmez |
| Arama genişliği | 180° | ADR-36 |

Bu değerlerin **hiçbiri seçilmemiştir**; hepsi ölçülmüştür ve
`go test -run 'TestPhase3A2|TestADR39' ./tests/experiment/` ile yeniden üretilir.

---

## 2. Kabul kriterleri — dört senaryo (Eylül 2026 ölçümü)

λ = 1,046875 · `IncludeAngular = false` · 180° · 5 tohum · yalnızca 'V' bölümü

| Senaryo | K1 kapsama@90 | K2 vs B0 | K3 vs B1 | C90 medyan km² |
|---|---:|---:|---:|---:|
| A kentsel TA'lı | **0,9096** ✓ | 0,9993 ✓ | 0,9961 ✓ | 0,08266 |
| B kentsel TA'sız | **0,9116** ✓ | 0,9229 ✓ | 0,5729 ✓ | 9,13492 |
| C kırsal TA'lı | **0,9315** ✓ | 0,9998 ✓ | 0,9990 ✓ | 0,56807 |
| D kırsal TA'sız | **0,9394** ✓ | 0,9014 ✓ | 0,4534 ✓ | 297,15383 |

Eşikler: K1 ∈ [0,85 · 0,95] · K2 ≥ 0,75 · K3 TA'lı ≥ 0,50, TA'sız ≥ 0,20.
**K1/K2/K3: 4/4 · 4/4 · 4/4.**

K1 projenin baştan beri tutturamadığı kriterdi (Sprint 5'te 0,52–0,58).
İki kararla kapandı: **ADR-36** arama bölgesini fiziksel hüzme genişliğinden
ayırdı, **ADR-39** açısal ağırlığın çifte sayımını kaldırdı.

---

## 3. Çok-olaylı birleştirme kazancı

30 doğrulama tohumu · W = 1 sa · `production_fusion.csv`

| N | d | grup | C90 medyan km² | kapsama@90 | Wilson CI | medyan hata |
|---|---|---:|---:|---:|---|---:|
| 1 | 1 | 360 | 0,08011 | 0,8611 | [0,8216 · 0,8930] | 150 m |
| 2 | 1 | 172 | 0,06712 | 0,8983 | [0,8618 · 0,9259] | 137 m |
| 2 | 2 | 111 | **0,02815** | **0,9009** | [0,8545 · 0,9336] | **78 m** |

**d = 2'de alan %65 küçülüyor** (0,08011 → 0,02815 km²), **hata 150 m → 78 m**
iniyor ve kapsama nominal %90'da kalıyor.

Düzeltmesiz (α = 1) aynı gruplarda kapsama 0,7481'e düşüyor — α uydurulmuş bir
yumuşatma katsayısı değil, ölçülmüş bir bağımlılık düzeltmesidir.

Maliyet N'den bağımsızdır, yalnızca d ile ölçeklenir (`BenchmarkFuse`):
d=1/N=1 2,46 ms · d=2/N=2 5,08 ms · d=2/N=32 5,07 ms. 16 kat daha fazla
kayıt, aynı süre — dedup'ın ölçülmüş kanıtı.

---

## 4. Konum hatası — `w_ang` kararında ayırt edici DEĞİLDİ

λ = 1,0, medyan (`adr39_error_entropy.csv`):

| Senaryo | w_ang açık | w_ang kapalı |
|---|---:|---:|
| A | 150 m | 161 m |
| B | 1 580 m | 1 615 m |
| C | 533 m | 564 m |
| D | 14 830 m | 14 040 m |

Fark %7'nin altında ve yönü tutarsız. ADR-39 kararı **hataya değil K1'e**
dayandırıldı.

---

## 5. Post-hoc kapı toleransı — gizlenmiyor

`gateDeltaTolerance = 0,02` sabiti, α kalibrasyonuna geçiş kapısında
kullanıldı ve **sonuçlar görüldükten sonra** tanımlandı. Kodda böyle
etiketlidir (`tests/experiment/alpha_test.go`).

* N=1 kapısı katı ölçütü (hedef ∈ Wilson CI) geçmiyordu: 0,8891, sapma −0,0109
* Kalan bu sapmanın bir kısmı α(2) tarafından emilmiş olabilir
* **ADR-39 kararını etkilemez**: o karar kapıyı hiç kullanmaz, K1/K2/K3
  doğrudan 'V' kümesinde ve λ kalibrasyonunun görmediği tohumlarda (901–905)
  ölçülmüştür

---

## 6. Test durumu

| Kapsam | Sonuç |
|---|---|
| `go build ./...` · `go vet ./...` · `gofmt -l .` | temiz |
| `go test ./...` | 32 paket, 0 FAIL |
| `go test -race ./...` | 32 paket, **0 veri yarışı** |
| Kabul ölçütleri AC1–AC14 (ADR-40) | **14/14** |
| Birleştirme testleri (`core` + `driver`) | birim · özellik (5 PBT) · golden (3 vektör) · gözlemlenebilirlik |
| Uçtan uca | `TestE2E_FusionPipeline` · `TestE2E_SingleEventUnchanged` · `TestE2E_TwoEventsActuallyFuse` |
| Üretim ⟷ deney eşdeğerliği | 20/20 grup, tolerans 1e−12 |

### Golden vektörler yeniden donduruldu — beklenen değişiklik

`IncludeAngular` varsayılanı `true` → `false` olunca kütle formu
`w_ang · w_rad · w_nbr` → `w_rad · w_nbr` oldu ve golden kütle haritaları
değişti. **Regresyon değildir.**

| | eski (açık) | yeni (kapalı) |
|---|---:|---:|
| d=1 entropi · C90 | 6,06490 · 24,1957 km² | 6,28136 · 30,6678 km² |
| d=2 entropi · C90 | 3,58376 · 1,79498 km² | 3,60615 · 1,84938 km² |
| d=2 α entropi · C90 | 5,60557 · 14,1945 km² | 5,62163 · 14,5752 km² |

Yön tutarlıdır: `w_ang` kütleyi hüzme eksenine sıkıştırıyordu; kalkınca
posterior yayvanlaşıyor (entropi ↑) ve konturlar büyüyor (alan ↑). Hücre
sayıları değişmedi (1095/366/366) — arama bölgesi ve TA halkaları `w_ang`'dan
bağımsızdır.

---

## 7. Bilinen sınırlar

1. **d ≥ 3 için α yok.** W = 1 sa'te doğrulama kümesinde hiç d = 3 grubu
   çıkmadı. `d_max = 2` bir seçim değil, ölçümün sınırıdır. `DMaxError`
   politikası bu bölgede sessiz sonuç üretilmesini engeller.
2. **Birleşik posterior `estimates` tablosuna YAZILMIYOR.** İki sert kısıt:
   `estimates.method` CHECK ('B0','B1','M'), ve `verify_integrity` (ADR-23)
   `estimates = 5 × analyzed_events` değişmezini denetler. Birleşik satır
   eklemek bütünlük denetimini kırardı. Birleştirme ardışık düzende
   **üretilir ve loglanır** (PII'sız), kalıcılaştırılmaz.
3. **α tek senaryoda ölçüldü** (`urban_ta`). Diğer senaryolarda aynı kalacağına
   dair kanıt yoktur.
4. **Dejenerasyon %9,6** (W=1 sa, N=2). Nedeni gerçek geometridir: bir sitenin
   üç sektörünün 180° dilimleri hiç kesişmez.
5. **Wilson CI iyimserdir**: grup içindeki gerçek konumlar bağımsız sayılır;
   aynı abonenin 1 saat içindeki konumları değildir (medyan yayılım 13 m).
6. **K9 (ölçeklenebilirlik) ve K10 (tekrarlanabilirlik)** bu teslimde
   değişmedi; durumları `final-project-review.md`'dedir.

---

## 8. Kanıt dosyaları

```
docs/results/experiment0/lambda_star.json               λ* = 1,046875
docs/results/experiment0/alpha_production_window.csv    α(2) = 0,265, W = 1 sa
docs/results/experiment0/window_effect.csv              pencere seçimi
docs/results/experiment0/production_fusion.csv          üretim Fuse · W × N taraması
docs/results/experiment0/adr39_scenarios.csv            dört senaryo × iki yapılandırma
docs/results/experiment0/adr39_error_entropy.csv        konum hatası ve entropi
docs/results/experiment0/adr39_cross_config.csv         λ*/α(2)'nin taşınması
```

`IncludeAngular = true` sonuçları **silinmedi**: ADR-39 kararının
karşılaştırmalı deney kanıtıdır.

---

## 9. İlgili kararlar

ADR-36 (arama bölgesi genişliği) · ADR-37 (baskınlık haritası) ·
ADR-38 (model geçerlilik denetimi) · **ADR-39** (`w_ang` çifte sayımı — karar) ·
**ADR-40** (çok-olaylı posterior birleştirme). ADR-18'in `w_ang` kararı
ADR-39 ile geçersiz kılınmıştır (bölüm üstü çizili olarak korunmuştur).
