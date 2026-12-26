# ADR-42 — M0–M3 Konum Tahmin Yöntem Varyantları ve Kontrollü Bileşen Çıkarma (Ablation) Deneyi

**Durum:** **Kabul edildi — uygulandı ve doğrulandı.**
**Tarih:** 2026-11-01
**İlgili kararlar:** ADR-01 (Kayıt bütünlüğü), ADR-02 (λ kalibrasyonu), ADR-03 (Komşu kısıtı), ADR-18 (Radyal ağırlık), ADR-20 (Analiz ↛ Simülatör izolasyonu), ADR-36 (Arama bölgesi genişliği), ADR-37 (Baskınlık haritası), ADR-39 (Açısal çifte sayımın giderilmesi), ADR-41 (Fail-Closed PostgreSQL Rol Denetimi)

---

## 1. Bağlam ve Problem Tanımı

HTS-KGA projesinin temel amacı, hücresel şebeke metadata verilerinden (HTS kayıtları) adli ve bilimsel açıdan güvenilir, kalibre edilmiş konum tahminleri üretmektir.

Tahmin motoru, konum çıkarımında temelde üç farklı kanıt katmanını birleştirir:
1. **Sektör Geometrisi:** Baz istasyonu konumu, azimut açısı, anten yönü ve kapsama menzili ($R_{\text{max}}$).
2. **Timing Advance (TA):** Kullanıcı ile baz istasyonu arasındaki gidiş-dönüş yayılım süresine dayalı dairesel halka kısıtı ($r \in [r_{\text{in}}, r_{\text{out}}]$).
3. **Radyo Yayılım Modeli (RF):** 3GPP TR 38.901 yol kaybı, gölgeleme marjı ve komşu hücrelerle yarışan "best-server" baskınlık kısıtı.

Bu üç bileşenin konum doğruluğuna (position error), güven bölgesi alanına (credible area) ve ampirik kapsama oranına (empirical coverage rate) olan bireysel ve birleşik katkılarını bilimsel olarak ayrıştırmak gerekmektedir. Hangi bileşenin ne kadar katkı sağladığını şeffaf biçimde ortaya koymak için kontrollü bir **ablation experiment (bileşen çıkarma deneyi)** tasarlanmıştır.

---

## 2. Karar ve Model Tanımları

Analiz çekirdeğinde (`internal/analysis/core.EstimateVariant`), kanıt bileşenlerinin varlığını kontrol eden $I_{\text{TA}} \in \{0, 1\}$ ve $I_{\text{RF}} \in \{0, 1\}$ gösterge değişkenleriyle 4 model varyantı tanımlanmıştır:

| Model | Sektör Geometrisi | Timing Advance ($I_{\text{TA}}$) | Radyo Yayılımı ($I_{\text{RF}}$) | Tanım ve Anlamı |
| :--- | :---: | :---: | :---: | :--- |
| **M0** | ✅ | ❌ ($0$) | ❌ ($0$) | Yalnızca sektör dilimi geometrisi (naif taban çizgisi) |
| **M1** | ✅ | ✅ ($1$) | ❌ ($0$) | Sektör geometrisi + Timing Advance |
| **M2** | ✅ | ❌ ($0$) | ✅ ($1$) | Sektör geometrisi + Radyo yayılım modeli (Link budget + Best server) |
| **M3** | ✅ | ✅ ($1$) | ✅ ($1$) | Tam model (Sektör + TA + Radyo modeli) — mevcut üretim motoru |

### Matematiksel Formülasyon

Her aday ızgara hücresi $p \in \text{Region}(\text{sector})$ için normalize edilmemiş kütle skoru:

$$\text{score}_M(p) = w_{\text{geo}}(p) \times \left[w_{\text{TA}}(p)\right]^{I_{\text{TA}}} \times \left[w_{\text{radio}}(p)\right]^{I_{\text{RF}}}$$

Burada:
- **$w_{\text{geo}}(p) = 1.0$:** Aday arama bölgesi $\text{Region}(\text{sector})$ içerisindeki her hücre için tekbiçimli geometrik önseldir.
- **$w_{\text{TA}}(p) \in [0, 1]$:** Hücre poligonunun TA dairesel bandı $[r_{\text{in}}, r_{\text{out}}]$ ile kesişim oranını temsil eden geometrik örtüşme ağırlığıdır. $I_{\text{TA}} = 0$ iken $[w_{\text{TA}}(p)]^0 = 1.0$ alınır (kanıt yokluğu çarpmaya etki etmez).
- **$w_{\text{radio}}(p) = \Phi\left(\frac{P_s(p) - \text{RxSens}}{\sigma_{\text{eff}}}\right) \times \Phi\left(\frac{\Delta(p)}{\sigma_{\text{eff}} \cdot \sqrt{2}}\right)$:** Link budget kapsama olasılığı ile en güçlü komşuya karşı serving hücrenin baskınlık olasılığının çarpımıdır. $I_{\text{RF}} = 0$ iken $[w_{\text{radio}}(p)]^0 = 1.0$ alınır.

### Normalizasyon Koşulu

Her model ve her olay için olasılık dağılımı aynı aday arama bölgesi üzerinde normalize edilir:

$$P_M(p) = \frac{\text{score}_M(p)}{\sum_{q \in \text{Region}} \text{score}_M(q)}, \quad \sum_{p \in \text{Region}} P_M(p) = 1.0 \pm 10^{-9}$$

---

## 3. Kod Karşılıkları ve Mimari Eşleme

| Matematiksel Terim | Kaynak Koddaki Karşılığı | Dosya ve Fonksiyon |
| :--- | :--- | :--- |
| $\text{Region}(\text{sector})$ | `grid.Region(sector)` | `internal/analysis/density/grid.go` |
| $w_{\text{geo}}(p)$ | `weights[i] = 1.0` | `internal/analysis/core/estimate.go:EstimateVariant` |
| $w_{\text{TA}}(p)$ | `window.Weights(polygons, site)` | `internal/analysis/geometry/ta_ring.go` |
| $P_s(p)$ | `density.ReceivedPowerDBm(serving, p, ...)` | `internal/analysis/density/power.go` |
| Kapsama marjı | `density.RadialFrom(power, 1.0, cfg)` | `internal/analysis/density/radial.go` |
| $\Delta(p)$ (Baskınlık) | `dominance.MarginDB(servingID, power, cell)` | `internal/analysis/density/dominance.go` |
| $w_{\text{nbr}}(p)$ | `density.NeighbourFrom(marginDB, cfg)` | `internal/analysis/density/dominance.go` |
| $P_M(p)$ | `density.Normalize(region, weights)` | `internal/analysis/density/normalize.go` |

---

## 4. Deney Tasarımı ve Kontrollü Karşılaştırma Kuralları

Dört model varyantı **tamamen özdeş deney koşullarında** karşılaştırılır:
1. **Aynı Olay Kohortu:** Tüm modeller aynı 'V' (doğrulama) bölümündeki aynı olay kümesini işler.
2. **Aynı Aday Izgarası:** Arama bölgesi (`SearchWidthDeg = 180°`, `GridResolutionM = 50 m`) tüm modeller için hücre sayısı ve koordinatlar bakımından birebir aynıdır.
3. **Determinizm (K10):** Sabit tohum (`seed = 42`) ve sıralı yürütme sayesinde modellerin çıktıları tekrarlanabilir ve bit düzeyinde deterministiktir.
4. **Ortogonal Ayrım:**
   - M0: Ne TA ne de RF parametre değişimlerinden etkilenmez (sabit tekbiçimli dağılım).
   - M1: TA değişiminden etkilenir, RF parametrelerinden etkilenmez.
   - M2: RF parametrelerinden etkilenir, TA değişiminden etkilenmez.
   - M3: Hem TA hem RF değişiminden etkilenir.

---

## 5. Ground Truth İzolasyonu ve Veritabanı Bütünlüğü

1. **Kör Test Ayrımı (K6, ADR-20):** `internal/analysis/core.EstimateVariant` fonksiyonu `ground_truth` verisini veya `geo.WGS84` gerçek konum koordinatlarını asla kabul etmez. Çekirdek motor yalnızca `core.Record` (CellID, TAValue, Technology) ve şebeke envanterini görür.
2. **Bağımsız Doğrulama:** Ground truth verisi yalnızca `internal/validation/ablation` katmanı tarafından değerlendirme anında okunur.
3. **Üretim Tablosu Koruması:** Ablation deneyinin çıktıları üretim `estimates` tablosuna **yazılmaz**. `estimates = 5 * analyzed_events` bütünlük değişmezi korunur. Sonuçlar bağımsız CSV ve JSON dosyalarına aktarılır.

---

## 6. Ön Ölçüm (Senaryo A, Urban TA, N=100) — nihai sonuç değildir

> **Ön ölçüm.** Aşağıdaki tablo tek bir koşudan 100 olaylık bir denemedir
> (98'i değerlendirildi) ve uygulamanın çalıştığını göstermek için yapıldı.
> Nihai değerler 10 koşuluk settedir:
> [`FINAL_RESULTS.md`](../../results/small-final/FINAL_RESULTS.md).
> Oradaki M3 (kentsel): kapsama 0,903, medyan alan 0,080 km², medyan hata 153 m.
> Aşağıdaki "kanıtlamıştır" ve "EN DÜŞÜK" gibi ifadeler yalnız bu denemeyi anlatır.

| Model | Cov@50 | Cov@90 | Cov@95 | Medyan Alan@90 | Ortalama Alan@90 | Medyan Konum Hatası | Olay Başı Süre |
| :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| **M0** | 32.65% | 100.00% | 100.00% | 53.0419 km² | 53.1655 km² | 2280.7 m | 7.16 ms |
| **M1** | 57.14% | 89.80% | 94.90% | 0.1147 km² | 0.1400 km² | 188.7 m | 19.43 ms |
| **M2** | 96.94% | 100.00% | 100.00% | 35.8210 km² | 36.5798 km² | 2767.2 m | 181.59 ms |
| **M3** | 64.29% | 93.88% | 95.92% | 0.1126 km² | 0.1309 km² | 163.0 m | 19.67 ms |

### Bilimsel Çıkarımlar:
- **Timing Advance'in Etkisi (M0 → M1):** TA kanıtı güven bölgesi alanını **53.04 km²'den 0.1147 km²'ye (462 kat daralma)** ve konum hatasını **2280 m'den 188 m'ye (12 kat iyileşme)** düşürerek konumlandırmada en baskın tekil kanıt olduğunu kanıtlamıştır.
- **Radyo Modelinin Etkisi (M0 → M2):** TA olmayan durumda radyo yayılım ve best-server kısıtı arama alanını 53.04 km²'den 35.82 km²'ye (%32 daralma) indirgemektedir.
- **Tümleşik Model (M3):** Hem TA hem radyo modelini birleştiren M3 varyantı, **163.0 m ile tüm modeller arasındaki EN DÜŞÜK konum hatasına** ve [85%, 95%] nominal aralığıyla tam uyumlu (%93.88) kalibrasyona ulaşmıştır.

