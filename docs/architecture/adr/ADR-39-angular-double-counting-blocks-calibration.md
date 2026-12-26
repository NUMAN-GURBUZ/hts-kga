# ADR-39 — `w_ang` Çifte Sayımı Kalibrasyonu Engelliyor (ADR-18 Kararının Yeniden Ölçümü)

**Durum:** **Kabul edildi — `IncludeAngular = false` üretim modelidir.** (2026-09-02)
**Tarih:** 2026-09-02
**Sprint:** 10 (Faz 3A-2)
**İlgili kararlar:** ADR-02 (λ kalibrasyonu), ADR-18 (üç çarpanlı kütle, `IncludeAngular`), ADR-25 (λ kaldıraç sınırı), ADR-36 (arama bölgesi), ADR-37 (baskınlık haritası), BÖLÜM J (K1)

---

## Context

Faz 3A (Experiment 0), çok-olaylı birleştirmenin naif çarpımla yapılamayacağını
gösterdi ve bir sonraki adım olarak temperlenmiş çarpımın `α` katsayısının
kalibre edilmesini önerdi. Ama aynı deney, kritik bir ön koşulun karşılanmadığını
da ortaya çıkardı:

> λ = 1,0 sabitken N=1 taban çizgisi, nominal %90 için yalnızca **0,728**
> gerçek kapsama verdi.

α, çok-olay bağımlılığını düzeltmek içindir. Tek-olay modeli kalibre değilken
α'yı kalibre etmek, iki farklı hatayı tek bir katsayıya yükler ve α'nın
bilimsel anlamını yok eder. Bu yüzden Faz 3A-2 önce λ*'ı aramak zorundaydı.

---

## Problem

**λ*, üretim yapılandırmasıyla bulunamıyor.**

Senaryo A (kentsel + TA), ADR-36 arama bölgesi (180°), ADR-37 baskınlık
haritası, 50 m ızgara, 15 tohum × 200 olay = 3.000 gözlem, 'C' bölümü:

| λ | σ_eff (dB) | kapsama@50 | kapsama@90 | kapsama@95 | C90 medyan km² |
|---:|---:|---:|---:|---:|---:|
| 0,50 | 3,5 | 0,3164 | 0,6987 | 0,7823 | 0,04547 |
| 1,00 | 7,0 | 0,3495 | 0,7615 | 0,8569 | 0,05629 |
| 1,50 | 10,5 | 0,3753 | 0,7900 | 0,8860 | 0,05846 |
| 2,00 | 14,0 | 0,3876 | 0,8030 | 0,9023 | 0,06062 |
| 2,50 | 17,5 | 0,3957 | 0,8110 | 0,9130 | 0,06062 |
| 3,00 | 21,0 | 0,4020 | **0,8127** | 0,9167 | 0,06062 |

Hedef %90, config'in beyan ettiği [0,5 , 3,0] aralığında **kuşatılmıyor**.
Kapsama 0,81'de doyuyor ve C90 alanı λ ≥ 2,0'dan itibaren **hiç büyümüyor**.

λ, bisection'ın çözemeyeceği bir duvara çarpıyor.

---

## Experiment

Üç hipotez ayrıştırıldı (`tests/experiment/diagnose_test.go`, 6 tohum × 200 olay):

| # | Hipotez | Test |
|---|---|---|
| H1 | Arama bölgesi tavanı — gerçek konum bölgenin dışında | Gerçek konumun bölgede olma oranı |
| H2 | `w_ang` doygunluğu — desen λ'yı görmez | `IncludeAngular` açık/kapalı karşılaştırması |
| H3 | Ayrıklaştırma — 50 m ızgara, kontur seçimi | Koşullu kapsama |

## Evidence

| λ | `w_ang` | bölge içi | kapsama@90 | **koşullu@90** | kapsama@95 | C90 km² |
|---:|---|---:|---:|---:|---:|---:|
| 1,00 | açık | 0,9967 | 0,7517 | 0,7542 | 0,8386 | 0,05629 |
| 2,00 | açık | 0,9967 | 0,7960 | 0,7987 | 0,8988 | 0,06062 |
| 3,00 | açık | 0,9967 | 0,8077 | 0,8104 | 0,9147 | 0,06279 |
| 1,00 | **KAPALI** | 0,9967 | **0,8846** | 0,8876 | 0,9331 | 0,08011 |
| 2,00 | **KAPALI** | 0,9967 | **0,9331** | 0,9362 | 0,9640 | 0,10176 |
| 3,00 | **KAPALI** | 0,9967 | 0,9281 | 0,9312 | 0,9716 | 0,10609 |

**H1 elendi.** Gerçek konumun bölgede olma oranı 0,9967 — ADR-36'nın
düzeltmesi çalışıyor ve bölge tavan koymuyor.

**H3 elendi.** Koşullu kapsama ile ham kapsama neredeyse aynı (0,9967
oranından ötürü); ayrıklaştırma açığı açıklamıyor.

**H2 doğrulandı.** `w_ang` kapatıldığında kapsama@90, λ = 3,0'da 0,8077'den
0,9281'e çıkıyor — **12 puan**. Ve hedef %90 artık kuşatılıyor
(λ = 1,0'da 0,8846; λ = 2,0'da 0,9331).

### Mekanizma

`w_ang(p) = 10^(−A_beam(φ,θ)/10)` ifadesi **λ'yı içermez**. λ yalnızca
`σ_eff = λ·σ_nominal` üzerinden `w_rad` ve `w_nbr`'a girer. Dolayısıyla:

```
λ → ∞   ⟹   Φ(·/σ_eff) → 0,5   ⟹   w_rad, w_nbr → sabit
        ⟹   kütle(p) → w_ang(p) / Σ w_ang        (normalize anten deseni)
```

**Sınır posterior, normalize edilmiş anten desenidir.** Desen kütleyi hüzme
eksenine toplar; gerçek konum ise sitenin 120°'lik hizmet dilimine yayılmıştır
(ADR-36'daki türetme). λ ne kadar büyütülürse büyütülsün bu biçim hatası
kapanmaz — C90 alanının λ ≥ 2,0'da donmasının nedeni tam olarak budur.

### ADR-18'in ölçümü neden bugün geçerli değil

ADR-18, `w_ang`'ın çifte sayım olduğunu **kabul etti** ("olasılıksal okumada
`w_nbr · w_rad` zaten karşılar; `w_ang`'ın ayrı bir olasılıksal karşılığı
yoktur") ve kararı ölçüme bağladı: 120 olay × 2 varyant, medyan **alan** farkı
%1,72 → eşiğin altında → plan korunur. Bayrak "ölçüm ileride yinelenebilir
olmalıdır" diye bırakıldı.

O ölçümün dört koşulu bugün geçerli değil:

| ADR-18 ölçümü | Bugün |
|---|---|
| 100 m ızgara | 50 m (ADR-26) |
| **65°** arama bölgesi | **180°** (ADR-36) |
| Bölge merkezinde seçilen komşular | Baskınlık haritası (ADR-37) |
| Ölçüt: medyan **alan** | Ölçüt: **kapsama** (K1'in kendisi) |

Özellikle sonuncusu belirleyici: `w_ang` alanı %1,72 değiştiriyordu ama
kapsamayı **12 puan** değiştiriyor. Alan farkı, kalibrasyon açığını görünmez
kılmıştı.

### `w_ang` kapalıyken tam kalibrasyon zinciri

`IncludeAngular = false` ile üretimdeki bisection kurallarıyla (aralık
[0,5 , 3,0], tolerans 0,005, en çok 12 iterasyon):

```
iterasyon 1 · λ = 1,750000 · kapsama 0,9344 · fark +0,0344
iterasyon 2 · λ = 1,125000 · kapsama 0,9070 · fark +0,0070
iterasyon 3 · λ = 0,812500 · kapsama 0,8679 · fark −0,0321
iterasyon 4 · λ = 0,968750 · kapsama 0,8920 · fark −0,0080
iterasyon 5 · λ = 1,046875 · kapsama 0,9000 · fark  0,0000   ✓ YAKINSADI
```

**λ\* = 1,046875** (σ_eff = 7,33 dB).

Ayrı 30 tohumun 'V' bölümünde (6.000 olay) kalibrasyon eğrisi:

| nominal | gerçek | Wilson %95 CI | sapma | medyan alan km² |
|---:|---:|---|---:|---:|
| 0,05 | 0,0774 | [0,0709 , 0,0844] | +0,027 | 0,00433 |
| 0,10 | 0,1265 | [0,1183 , 0,1351] | +0,027 | 0,00650 |
| 0,20 | 0,2181 | [0,2078 , 0,2287] | +0,018 | 0,01083 |
| 0,30 | 0,3154 | [0,3037 , 0,3273] | +0,015 | 0,01732 |
| 0,40 | 0,4183 | [0,4058 , 0,4308] | +0,018 | 0,02598 |
| 0,50 | 0,5201 | [0,5074 , 0,5328] | +0,020 | 0,03248 |
| 0,60 | 0,6092 | [0,5968 , 0,6215] | +0,009 | 0,04114 |
| 0,70 | 0,7045 | [0,6928 , 0,7160] | +0,005 | 0,04980 |
| 0,80 | 0,7933 | [0,7828 , 0,8034] | −0,007 | 0,06279 |
| **0,90** | **0,8891** | [0,8809 , 0,8968] | **−0,011** | 0,08011 |
| 0,95 | 0,9363 | [0,9299 , 0,9423] | −0,014 | 0,09526 |

Eğri köşegene çok yakın: en büyük sapma **0,027**. Model düşük güvende hafif
tutucu, yüksek güvende hafif aşırı güvenli.

---

## Decision

**Bu ADR bir model değişikliği ÖNERİR, uygulamaz.**

1. **`w_ang`'ın kütle çarpımından çıkarılması önerilir**
   (`core.Options.IncludeAngular` varsayılanı `true` → `false`).
   Gerekçe iki katlıdır ve ikisi de ADR-18'in kendi ölçütleriyle uyumludur:
   * *Kuramsal:* ADR-18 zaten `w_ang`'ın olasılıksal karşılığı olmadığını
     yazıyor. Anten deseni `P_s` içinde (w_rad) ve `Δ(p)` içinde (w_nbr) zaten
     iki kez sayılıyor; üçüncü kez çarpılması bir modelleme hatasıdır.
   * *Deneysel:* ADR-36 ve ADR-37 sonrası ölçüm, hatanın bedelini **12 puan
     kapsama** olarak gösteriyor ve λ*'ı ulaşılamaz kılıyor.

2. **Karar kullanıcıya aittir.** Bu, üretim olasılık modelinin değişmesidir;
   K2/K3 alan daralma oranlarını doğrudan etkiler (C90 medyan alanı 0,063 →
   0,102 km², yani **%68 büyüme**) ve dört senaryonun yeniden ölçülmesini
   gerektirir. Faz 3A-2'nin kapsamı ölçmekti, karar vermek değil.

3. **α kalibrasyonu ERTELENDİ.** Prompt §8 ve bu ADR'nin mantığı gereği: λ*
   üretim yapılandırmasında var olmadığı sürece α, tek-olay hatasını da emer
   ve anlamını yitirir.

---

## Mathematical Model

Önerilen tek-olay kütlesi (değişiklik: üçüncü çarpan düşer):

```
ham(p) = w_rad(p) · w_nbr(p)
       = Φ( (P_s(p) − RxSens) / σ_eff ) · w_TA(p) · Φ( Δ(p) / (σ_eff·√2) )

σ_eff  = λ · σ_nominal
```

Anten deseni **kaybolmaz**: `P_s(p) = EIRP − PL(d) − A_beam(φ,θ)` içinde ve
`Δ(p) = P_s(p) − max_n P_n(p)` içinde fiziksel olarak zaten mevcuttur.
Çıkarılan şey, aynı desenin üçüncü kez **olasılık olmayan** bir çarpan olarak
uygulanmasıdır.

## Parameters

| Parametre | Değer | Kaynak |
|---|---|---|
| `IncludeAngular` | **false** (önerilen; üretim hâlâ `true`) | Bu ADR |
| λ\* | **1,046875** (σ_eff = 7,33 dB) | Bisection, 15 tohum 'C', 3.000 olay |
| λ aralığı | [0,5 , 3,0] · tolerans 0,005 · 12 iterasyon | `configs/urban_ta.yaml` — **değiştirilmedi** |
| α | **belirlenmedi** | Kapı kapalı |
| d_max | **belirlenmedi** | α'ya bağlı |
| W | **belirlenmedi** | α'ya bağlı |

λ\* yalnızca **senaryo A** (kentsel + TA) için ölçülmüştür. B/C/D ölçülmedi.

## Validation

Kalibrasyon ve doğrulama iki katmanda ayrıldı:

* **olay düzeyi** — `pkg/split`'in `partition_key`'i: arama 'C', doğrulama 'V'
  (üretimin kendi mekanizması, ADR-14)
* **tohum düzeyi** — λ\* 15 tohumda arandı, 30 AYRI tohumda ölçüldü

Açığın ayrıştırması:

| küme | olay | kapsama@90 | Wilson CI | fark |
|---|---:|---:|---|---:|
| kalibrasyon tohumu · 'C' (uydurulan) | 3.000 | 0,9000 | [0,8887 , 0,9102] | +0,0000 |
| kalibrasyon tohumu · 'V' (bölüm genellemesi) | 3.000 | **0,8979** | [0,8866 , 0,9083] | −0,0021 |
| doğrulama tohumu · 'V' (bölüm + tohum) | 6.000 | 0,8891 | [0,8809 , 0,8968] | −0,0109 |

Bölüm genellemesi ihmal edilebilir (−0,0021) ve o ölçümün güven aralığı
hedefi **içeriyor**. Kalan −0,0088 şebeke gerçekleşmeleri arasındaki
farktan gelir: tohum başına kapsama@90'ın standart sapması **0,0209**
(aralık [0,8492 , 0,9397], 30 tohum).

Buradan kalibrasyon örneklem büyüklüğü türetilir:

| hedef sapma \|actual − nominal\| | gereken tohum K |
|---|---:|
| ≤ 0,020 | 5 |
| ≤ 0,010 | 17 |
| ≤ 0,005 | 68 |

15 tohumla beklenen genelleme hatası σ/√15 = 0,0054; gözlenen −0,0109.
λ\*'ın kendi kestirim hatası da hesaba katıldığında toplam standart hata
√(0,0209²/30 + 0,0209²/15) = 0,0066 ve z = 1,65 — **%95 düzeyinde anlamlı
değil**.

> **Düzeltme:** `variance_test.go` içindeki otomatik z hesabı yalnızca
> kalibrasyon tarafının hatasını (σ/√15) kullanıyor ve z = 2,02 veriyor.
> O hesap eksiktir: doğrulama ortalamasının kendi hatası dâhil edilmemiştir.
> Doğru değer z = 1,65'tir ve yorum "sistematik kaynak aranmalı" değil,
> "örnekleme varyansıyla tutarlı"dır.

## Limitations

1. **Üretim varsayılanı değişmedi.** λ\* = 1,046875 yalnızca
   `IncludeAngular = false` ile geçerlidir. Üretim ayarıyla λ\* **yoktur**.
2. **Tek senaryo.** Yalnızca A ölçüldü. Kırsalda (RMa, farklı desen/eğim)
   `w_ang`'ın etkisi farklı olabilir — ölçülmedi.
3. **Ölçek küçültülmüş.** 40 ajan × 10 gün; fizik ve λ = 10 olay/ajan/gün
   değişmedi ama site yerleşimi tam koşudan farklı.
4. **K2/K3 etkisi ölçülmedi.** C90 alanı %68 büyüyor; daralma oranlarının
   yeni değerleri hesaplanmadı.
5. **Alan ENU düzleminde** hücre sayısından hesaplandı, PostGIS küresel
   alanından değil.
6. **Kapı ölçütü kötü tanımlanmıştı.** "Hedef, ölçümün Wilson aralığında
   olmalı" ölçütü örneklem büyüdükçe **sertleşir** ve sonunda hiçbir modelin
   geçemeyeceği bir teste dönüşür. Doğru kurgu, ölçümden önce bir δ toleransı
   beyan etmektir (ör. \|actual − nominal\| ≤ 0,02). Bu ders kayda geçirilmiştir;
   sonucu kurtarmak için ölçüt sonradan değiştirilmemiştir.

## Rejected Alternatives

**1. λ aralığını [0,5 , 3,0]'un üstüne genişletmek.** Hedefi kuşatmak için
akla ilk gelen. Reddedildi: tarama, kapsamanın λ = 2,0'dan itibaren
**doyduğunu** gösteriyor (0,8030 → 0,8110 → 0,8127) ve C90 alanı hiç
büyümüyor. λ = 10 de aynı duvara çarpar; aralığı genişletmek yalnızca hesabı
uzatır. Ayrıca eşikler ve aralıklar ölçümden önce beyan edilmiştir (BÖLÜM J).

**2. Hedef kapsamayı %90'dan düşürmek.** Kriteri sonuca uydurmaktır. Kesin
olarak reddedildi.

**3. `w_ang`'ı λ ile ölçeklemek** (ör. `10^(−A/(10λ))`). Doygunluğu teknik
olarak çözerdi. Reddedildi: `w_ang`'ın olasılıksal karşılığı yok; olmayan bir
terime kalibrasyon parametresi bağlamak, hatayı gizler ve λ'nın anlamını
(gölgeleme belirsizliği ölçeği) bozar.

**4. λ*'ı bulup α'ya geçmek, `w_ang`'ı sonra ele almak.** Reddedildi: λ\*
üretim yapılandırmasında **yok**. `w_ang = false` ile bulunan λ\* üzerine
kurulacak bir α, üretimde geçersiz olurdu.

**5. `w_ang` kapalıyken hemen üretime almak.** Reddedildi: K2/K3'ü doğrudan
etkiler (alan %68 büyür), dört senaryonun yeniden ölçülmesini gerektirir ve
Faz 3A-2'nin görevi ölçmekti. Karar kullanıcıya bırakılmıştır.

---

## Üretilen kanıt dosyaları

```
docs/results/experiment0/lambda_sweep.json        λ taraması (kapı ölçümü)
docs/results/experiment0/lambda_diagnosis.csv     H1/H2/H3 ayrıştırması
docs/results/experiment0/lambda_diagnosis.json
docs/results/experiment0/lambda_calibration.csv   bisection izi
docs/results/experiment0/lambda_star.json         λ* = 1,046875
docs/results/experiment0/calibration_curve.csv    11 seviye, Wilson CI
docs/results/experiment0/lambda_validation.json
docs/results/experiment0/gap_decomposition.csv    bölüm ↔ tohum ayrıştırması
docs/results/experiment0/seed_variance.csv        30 tohum, σ = 0,0209
docs/results/experiment0/seed_variance.json
```

Tekrar üretim: `go test -run TestPhase3A2 -v ./tests/experiment/`
(tohumlar kodda sabit; üretim kodu değiştirilmedi).

---

## Sonraki gelişme — ADR-40 bu karara BAĞLIDIR (2026-09-02, Faz 3B)

Faz 3B, `w_ang = false` altında bulunan λ\* = 1,046875 üzerine α'yı kalibre
etti ve çok-olaylı birleştirme motorunu (`core.Fuse`, ADR-40) yazdı. Sonuç:

| | doğrulama kapsama@90 | Wilson CI | 0,90 içinde |
|---|---|---|---|
| d = 2, α = 0,265 | 0,8889 | [0,8458, 0,9211] | **EVET** |
| d = 2, düzeltmesiz | 0,7481 | [0,6931, 0,7962] | hayır |

Yani birleştirme, `w_ang = false` yapılandırmasında **çalışıyor**: nominal %90
konturun alanı d = 1'e göre %65 küçülüyor ve kapsama nominal seviyede kalıyor.

Bu, ADR-39'un maliyetini artırır: bu kararın beklemede kalması artık yalnızca
tek-olay kalibrasyonunu değil, **çok-olaylı birleştirmenin üretime
alınabilmesini de** engelliyor. Üretim varsayılanı (`IncludeAngular = true`)
değişmeden birleştirme açılırsa, kalibre edilmemiş bir λ/α çiftiyle çalışır.

Karar hâlâ kullanıcıya aittir; bu bölüm yalnızca **bekleme maliyetini**
kayda geçirir.

Ek kanıt dosyaları:

```
docs/results/experiment0/alpha_production_window.csv   W = 1 sa'te α kalibrasyonu + doğrulaması
docs/results/experiment0/alpha_production_window.json
docs/results/experiment0/production_fusion.csv         üretim core.Fuse · W × N taraması
docs/results/experiment0/production_fusion.json
```

---

## KARAR (2026-09-02) — `IncludeAngular = false`

Karar, dört senaryoda iki yapılandırmanın **doğrudan karşılaştırmasıyla**
verildi (`tests/experiment/adr39_test.go`). Deney tasarımı:

* dünya **bir kez** kurulur, aynı olay kümesi iki kez analiz edilir — tek
  değişken `core.Options.IncludeAngular`
* K1/K2/K3 üretim ölçüm yoluyla (`internal/validation/sweep`, `comparison`
  ile aynı daralma formülü) hesaplanır; `TestADR39_ReductionMatchesProduction`
  yerel hesabın üretimle birebir aynı olduğunu sabitler
* tohumlar 901–905, λ kalibrasyonunun tohumlarından (201–215 / 301–330) ayrı
* arama genişliği 180° (ADR-36), yalnızca 'V' bölümü (K4)

### Ölçüm — λ = 1,0 (iki yapılandırmanın da altında kalibre EDİLMEMİŞ nokta)

| w_ang | Senaryo | K1 kapsama@90 | K2 vs B0 | K3 vs B1 | C90 medyan km² |
|---|---|---:|---:|---:|---:|
| açık | A kentsel TA'lı | **0,7711 ✗** | 0,9995 ✓ | 0,9973 ✓ | 0,05872 |
| kapalı | A kentsel TA'lı | **0,9096 ✓** | 0,9993 ✓ | 0,9961 ✓ | 0,08263 |
| açık | B kentsel TA'sız | 0,8750 ✓ | 0,9484 ✓ | 0,7143 ✓ | 6,10990 |
| kapalı | B kentsel TA'sız | 0,9097 ✓ | 0,9344 ✓ | 0,6367 ✓ | 7,76889 |
| açık | C kırsal TA'lı | **0,8082 ✗** | 0,9999 ✓ | 0,9992 ✓ | 0,41187 |
| kapalı | C kırsal TA'lı | **0,9091 ✓** | 0,9998 ✓ | 0,9990 ✓ | 0,56807 |
| açık | D kırsal TA'sız | 0,8976 ✓ | 0,9310 ✓ | 0,6174 ✓ | 208,30944 |
| kapalı | D kırsal TA'sız | 0,9394 ✓ | 0,9082 ✓ | 0,4910 ✓ | 276,71184 |

### Ölçüm — λ = 1,046875 (λ*)

| w_ang | Senaryo | K1 | K2 | K3 | C90 km² |
|---|---|---:|---:|---:|---:|
| açık | A | **0,7831 ✗** | 0,9995 ✓ | 0,9973 ✓ | 0,05872 |
| kapalı | A | **0,9096 ✓** | 0,9993 ✓ | 0,9961 ✓ | 0,08266 |
| açık | B | 0,8750 ✓ | 0,9414 ✓ | 0,6756 ✓ | 6,93816 |
| kapalı | B | 0,9116 ✓ | 0,9229 ✓ | 0,5729 ✓ | 9,13492 |
| açık | C | **0,8288 ✗** | 0,9999 ✓ | 0,9992 ✓ | 0,41187 |
| kapalı | C | **0,9315 ✓** | 0,9998 ✓ | 0,9990 ✓ | 0,56807 |
| açık | D | 0,9394 ✓ | 0,9251 ✓ | 0,5847 ✓ | 226,14337 |
| kapalı | D | 0,9394 ✓ | 0,9014 ✓ | 0,4534 ✓ | 297,15383 |

### Kriter özeti

| Kriter | Eşik | açık | kapalı |
|---|---|---|---|
| **K1** kapsama@90 ∈ [0,85 · 0,95] | 4/4 | **2/4** | **4/4** ✓ |
| **K2** ≥ %75 | 4/4 | 4/4 ✓ | 4/4 ✓ |
| **K3** TA ≥%50 · TA'sız ≥%20 | 4/4 | 4/4 ✓ | 4/4 ✓ |

K2 ve K3 **ayırt edici değildir**: ikisi de her iki yapılandırmada geçiyor,
en dar marj (D senaryosunda K3 = 0,4534, eşik 0,20) hâlâ 2,3 kat.
**K1 tek ayırt edicidir** ve projenin baştan beri tutturamadığı kriterdir.

### Çapraz yapılandırma geçerliliği (kalibrasyon DEĞİLDİR)

λ* ve α(2), `w_ang = false` altında bulundu; `true`'ya **taşındığında**:

| w_ang | d | α | kapsama@90 | Wilson CI | 0,90 |
|---|---|---|---:|---|---|
| kapalı | 1 | ≡1 | 0,9316 (354/380) | [0,9016 · 0,9529] | dışarıda (yüksek) |
| **açık** | 1 | ≡1 | **0,8395** (319/380) | [0,7992 · 0,8730] | **dışarıda (düşük)** |
| kapalı | 2 | 0,265 | 0,8889 (240/270) | [0,8458 · 0,9211] | içeride |
| açık | 2 | 0,265 | 0,8889 (240/270) | [0,8458 · 0,9211] | içeride |

**λ\* açığa taşınamıyor**: tek-olay kapsaması 0,8395'e düşüyor.

d = 2'de iki yapılandırma aynı sayıyı veriyor (240/270, aynı 39 dejenere grup)
ama kütleler farklı (medyan C90 0,03031 vs 0,02382) — yani inşa gereği değil.
Hipotez: α = 0,265 temperlemesi güçlü olduğu için d = 2 kapsaması ağırlıklı
olarak kesişim desteğine üyelikle belirleniyor ve destek geometriktir
(TA halkaları ∩ sektörler), `w_ang`'dan bağımsızdır. **Doğrulanmadı; fazla
yorumlanmamalı.**

### Ayırt edici OLMAYAN metrikler

Konum hatası (λ = 1,0, medyan): A 150 → 161 m · B 1580 → 1615 m ·
C 533 → 564 m · D 14830 → 14040 m. Fark %7'nin altında ve yönü tutarsız.
Karar hataya dayandırılamaz.

Kalibrasyon kalitesi (`|gerçek − nominal|`, üç seviyenin ortalaması):
TA'lı senaryolarda kapalı belirgin iyi (A 0,0288 vs 0,1074 · C 0,0172 vs
0,1322), **TA'sız senaryolarda açık iyi** (B 0,0501 vs 0,1010 · D 0,0531 vs
0,1101). Nedeni %50 seviyesidir: kapalıda B/D'de %50 konturu gerçekte
%75–77 kapsıyor. K1 ise %90 seviyesinde tanımlıdır ve orada kapalı 4
senaryonun 3'ünde daha iyi.

### Gerekçe

1. **K1** — kapalı 4/4, açık 2/4. Tek ayırt edici kriter.
2. **Açıkta K1 hiçbir λ'da erişilemez.** `w_ang = 10^(−A_beam/10)` λ'yı
   içermez; ölçülen kapsama λ = 3,0'da 0,8127'de doyuyor. Bu bir kalibrasyon
   eksikliği değil, **model biçim hatasıdır**.
3. **Fiziksel tutarlılık** — ADR-18 zaten `w_ang`'ın ayrı bir olasılıksal
   karşılığı olmadığını kabul etmişti.
4. **K2/K3 feda edilmiyor** — dört senaryoda geçmeye devam ediyor.
5. **Kalibrasyon geçerliliği** — λ* yalnızca kapalı altında var; açık kalırsa
   çok-olaylı birleştirme kalibre edilmemiş parametrelerle çalışır.

### Kabul edilen bedel

* C90 alanı ×1,27–1,41 büyüyor
* TA'sız senaryolarda %50 konturu fazla muhafazakâr (gerçek %75 vs nominal %50)
* dört senaryonun yayımlanmış ölçümleri yeniden koşuldu (bkz. final rapor)
* golden testler yeniden donduruldu (varsayılan değişikliği kütle haritalarını
  değiştirir)

Karar **alan küçüklüğüne göre verilmedi**: alan açık yapılandırmada daha
küçük, ama %90 diyen bir konturun gerçekte %77 kapsaması, biraz daha büyük
ama %91 kapsayan bir konturdan kötüdür.

### Post-hoc kapı toleransı — kararı etkilemiyor

`gateDeltaTolerance = 0,02` sonuçlar görüldükten SONRA tanımlandı ve kodda
böyle etiketli. Bu karar kapıyı **hiç kullanmıyor**: K1/K2/K3 doğrudan 'V'
kümesinde, üstelik λ kalibrasyonunun görmediği tohumlarda ölçüldü. Tolerans
α(2)'nin kalibrasyonunu etkiler (kalan tek-olay sapması −0,0109), ADR-39'u
etkilemez.

### Kanıt dosyaları

```
docs/results/experiment0/adr39_scenarios.csv       dört senaryo × iki yapılandırma × iki λ
docs/results/experiment0/adr39_error_entropy.csv   konum hatası ve entropi
docs/results/experiment0/adr39_cross_config.csv    λ*/α(2)'nin taşınması
```

Tekrar üretim: `go test -run TestADR39 -v ./tests/experiment/`
