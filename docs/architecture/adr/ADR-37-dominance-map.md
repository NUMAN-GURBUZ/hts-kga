# ADR-37 — Komşu Kısıtı Bölge Merkezinden Değil, Izgara Hücresi Başına Çözülür

**Durum:** Kabul edildi
**Tarih:** 2026-09-01
**Sprint:** 9 (Phase 2 · P0-2)
**İlgili kararlar:** ADR-03 (komşu kısıtı), ADR-18 (ağırlık maliyeti), ADR-36 (arama bölgesi), BÖLÜM J (K10)

---

## Bağlam

ADR-03 komşu kısıtını şöyle tanımlar:

```
Δ(p)     = P_s(p) − max_n P_n(p)
w_nbr(p) = Φ( Δ(p) / (σ_eff · √2) )
```

`Δ(p)` her ızgara hücresinde hesaplanıyordu — ama komşu **kümesi** bölge
başına **bir kez**, dilimin ağırlık merkezinde seçiliyordu
(`density.SelectNeighbours`, T-E03-07):

```go
neighbours := density.SelectNeighbours(inv, serving, sector.Centroid(), 8, utHeight)
```

Kentselde (r_max ≈ 6 km) bunun etkisi küçüktür. Kırsalda r_max ≈ 29 km ve
bölge onlarca kilometre yayılır: **yakın uçtaki baskın rakip ile uzak uçtaki
baskın rakip aynı hücre değildir.** Kümenin yanlış seçildiği yerlerde
`max_n P_n(p)` olduğundan küçük çıkar, `Δ(p)` olduğundan büyük görünür ve
kütle, başka bir hücrenin gerçekten sahip olduğu bölgeye sızar.

Aynı hata ön filtrede de vardı:

```go
if geo.Distance(regionCenter, c.Site) > c.RMaxM { continue }
```

Bölgenin **kenarına** ulaşan ama merkezine ulaşamayan bir hücre aday
listesinden tamamen düşüyordu.

ADR-36 arama bölgesini 65°'den 180°'ye genişlettiği için bu sapma
büyüyecekti. İki karar bu yüzden birlikte alınmıştır.

---

## Karar

**Izgara hücresi başına en güçlü K hücre önhesaplanır ve önbelleklenir.**

`internal/analysis/density/dominance.go`:

```go
dom.TopAt(a)                              // hücre a'daki en güçlü K hücre
dom.MarginDB(servingID, servingPower, a)  // Δ(p) — ilk non-serving giriş
```

Üç özellik aynı anda sağlanır:

| | |
|---|---|
| **doğruluk** | `Δ(p)`, bölgenin her noktasında **gerçek** en güçlü rakibe karşı hesaplanır. Eski "top-8" bir yaklaşıklıktı; aranan tek şey `max_n P_n(p)` ve o, listenin başındadır. Yani yeni yol daha hızlı *ve* daha doğrudur. |
| **hız** | Eski yol hücre başına 8 komşu × (LOS + NLOS) = 16 yayılım modeli çağrısı yapıyordu (ADR-18 ölçümünde maliyetin ~%75'i). Harita bunu bir map aramasına indirir. |
| **paylaşım** | Izgara koşuya demirlidir (T-E03-05/G6): aynı fiziksel nokta her olayda aynı hücredir. Bir kez hesaplanan giriş koşunun kalan tüm olaylarında yeniden kullanılır. |

Yarıçap ön filtresi **kaldırılmıştır**. Noktanın kendisine bakan bir filtre
doğru olurdu ama kazancı yoktur: kırsalda r_max (29 km) alan yarıçapından
(20 km) büyük, kentselde de (6,1 km vs 5 km) büyüktür — hiçbir hücreyi
elemez. Kaldırmak hem daha hızlı hem de brute-force karşılaştırmasını **tam
eşitlik** hâline getirir.

Eski yol **silinmemiştir**: `Options.Dominance == nil` iken
`SelectNeighbours` çalışır. Mevcut testler ve altın senaryolar davranış
değiştirmeden koşar, ve iki yolun farkı ölçülebilir kalır.

### Tekrarlanabilirlik (K10)

Harita bir **önbellektir, durum değil**: `TopAt(a)` yalnızca `a`'nın ve
envanterin fonksiyonudur. Hangi olayın hangi sırada hangi hücreyi ısıttığı
sonucu değiştirmez. `TestDominance_Deterministic` iki haritayı **ters sırada**
ısıtıp aynı sonucu verdiklerini doğrular. Eşitlik hücre kimliğiyle kırılır,
bu yüzden bit düzeyinde aynı güce sahip iki hücrede seçim de sabittir.

### Bellek sınırı

Bölge, r_max yarıçapında 180°'lik bir dilimdir. Koşu boyunca 327 hücrenin
bölgelerinin birleşimi kırsalda 150 m ızgarada ~1,2 milyon hücreye ulaşabilir;
giriş başına ~350 bayt ile ~400 MB demektir. Paylaşımlı bir geliştirme
makinesinde bu kabul edilemez.

`DefaultMaxCacheEntries = 250.000` (~90 MB) sınırı konmuştur. Sınıra
ulaşıldığında hesap **yapılmaya devam eder, yalnızca önbelleğe alınmaz**:
sonuç bit düzeyinde aynıdır (`TestDominance_BoundedCacheStaysCorrect`),
bozulan tek şey hızdır. `Uncached()` sayacı doymayı görünür kılar.

Tahliye (eviction) **yapılmaz**: hangi girişin atılacağı bir politika
kararıdır, yanlış seçim maliyeti artırır ve sınırlı fayda için karmaşıklık
getirir.

---

## Ölçüm

### Bileşen düzeyi (`internal/analysis/density`)

```
BenchmarkNeighbour_Legacy          1501 ns/op
BenchmarkNeighbour_DominanceWarm    292 ns/op     5,1× hızlı
BenchmarkDominance_ColdCompute    42158 ns/op     (hücre başına ısınma)
```

### Uçtan uca, **soğuk** (`BenchmarkEstimate`, 30 olay)

| | eski 65° | geniş 180° | geniş 180° + harita |
|---|---|---|---|
| kentsel/100m | 6,5 ms | 16,2 ms | **44,7 ms** |
| kırsal/250m | 38,8 ms | 91,1 ms | **272,2 ms** |

**Harita burada kaybeder ve bu gizlenmemelidir.** 30 olayda önbellek hiç
ısınmaz; ölçülen şey saf ısınma maliyetidir.

### Uçtan uca, **amortize** (`BenchmarkEstimateAmortized`, ısınma dâhil)

| Yapılandırma | Olay | Komşu seçimi | Baskınlık haritası | Kazanç |
|---|---|---|---|---|
| kentsel/100m/180° | 2616 | 54,05 s (20,7 ms/olay) | **18,90 s (7,2 ms/olay)** | **2,86×** |
| kentsel/100m+TA/180° | 2616 | 9,88 s (3,8 ms/olay) | 9,22 s (3,5 ms/olay) | 1,07× |
| kırsal/500m/180° | 1308 | 26,12 s (20,0 ms/olay) | **11,10 s (8,5 ms/olay)** | **2,35×** |

TA'lı senaryoda kazanç küçüktür (1,07×) çünkü `estimate.go`'daki
`taWeights[i] <= 0 → continue` dalı zaten hücrelerin çoğunda pahalı hesabı
atlıyor — w_nbr orada darboğaz değildi.

**Başabaş noktası** yaklaşık `42 µs / 1,2 µs ≈ 35` olaydır: aynı ızgara
hücresini 35'ten az kez ziyaret eden bir koşuda harita zarar eder.
Üretim koşuları (2.000–5.000 olay, 327 hücre) bu eşiğin çok üstündedir;
ama bunu bilerek koşmak, varsaymaktan farklıdır.

### Doğruluk üzerindeki ölçülen etki

Harita yalnızca hızlandırmaz; **sonucu değiştirir ve düzeltir**.
`tests/consistency` aynı şebekede aynı ölçümü iki yolla koştu:

| Yapılandırma | λ kaldıracı — eski yol | λ kaldıracı — harita |
|---|---|---|
| arama 180° · TA yok | 0,0455 | **0,2636** |
| arama 180° · TA var | 0,0364 | **0,1909** |
| arama 65° · TA yok | 0,0409 | 0,1636 |
| arama 65° · TA var | 0,0364 | 0,1364 |

λ'nın kaldıracı **5–6 kat** artar. Nedeni doğrudan: eski yol merkezde seçilmiş
komşuların maksimumunu kullandığı için `Δ(p)` sistematik olarak **olduğundan
büyük** çıkıyor, `w_nbr = Φ(Δ/(σ_eff√2))` 1'e doyuyor ve σ_eff'e duyarsız hâle
geliyordu. Gerçek rakiple hesaplanan Δ daha küçüktür, Φ doygun bölgeden çıkar
ve λ gerçekten iş yapar.

Bunun bir sonucu daha var ve rahatsız edicidir: **eski yol kapsamayı olduğundan
yüksek gösteriyordu.** 65°'lik bölgede λ=0,5'te ölçülen kapsama eski yolla
0,5545, harita ile 0,4318'dir. Yani ADR-03'ün yaklaşıklığı, modeli olduğundan
iyi gösteren yönde yanlıydı.

---

## Sonuçlar

### İyi

* `w_nbr` bölgenin her noktasında doğru rakip kümesine karşı hesaplanır.
* ADR-36'nın getirdiği 2,77× bölge büyümesinin maliyeti fazlasıyla telafi
  edilir.
* Kalibrasyon döngüsü (12 iterasyon, aynı olaylar) ısınmayı **bir kez** öder:
  `calibration.Runner` haritayı koşu boyunca paylaşır.
* λ'nın kaldıracı 5–6 kat arttığı için bisection ADR-36 ile birlikte TA'sız
  yapılandırmada gerçekten yakınsayabilir hâle gelir (bkz. ADR-36 yan bulgu).

### Kabul edilen

* **Sonuçlar değişir ve bazıları kötüleşir.** Yeni yol gerçek en güçlü rakibi
  kullanır; eski yol modeli olduğundan iyi gösteriyordu (yukarıdaki tablo).
  Sprint 5–8 sayıları bu motorla yeniden üretilemez ve **yeniden ölçülmeleri
  gerekir**. Altın senaryo testleri eski yolu (`Dominance == nil`) kullanmaya
  devam ettiği için kırılmaz.
* Kısa koşularda (< ~35 olay/hücre) harita zarar eder.
* Doymuş haritada `Uncached() > 0` olur; rapor bunu göstermelidir.

---

## Reddedilen alternatifler

**1. Üç çapa noktası (yakın/orta/uzak) seçip birleşim almak.** Daha küçük bir
değişiklik ve ısınma maliyeti yok. Reddedildi: hâlâ bir yaklaşıklık ve
"üç nokta yeterli mi" sorusu ölçülemez bir serbest parametre doğuruyor.
Harita **tam** sonucu verir ve üstelik hızlıdır.

**2. Koşu başında tüm ızgarayı önhesaplamak.** Tembel doldurma yerine hevesli.
Reddedildi: ızgara sınırsızdır (eksenel koordinatlar), "tümü" tanımlı değil.
Tembel doldurma yalnızca gerçekten ziyaret edilen hücreleri hesaplar.

**3. `SelectNeighbours`'ı silmek.** Reddedildi: iki yolun farkı ölçülebilir
kalmalıdır ve mevcut testlerin davranış değiştirmemesi bu düzeltmenin
doğruluğunu kanıtlamayı kolaylaştırır.

**4. LRU tahliyeli sınırsız önbellek.** Reddedildi: tahliye politikası yeni
bir ayarlanabilir yüzeydir, kazancı belirsizdir ve doyma durumunda
"önbelleksiz sürdür" davranışı zaten doğru sonucu verir.
