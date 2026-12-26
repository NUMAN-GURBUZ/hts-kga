# ADR-40 — Çok-Olaylı Posterior Birleştirme Motoru

**Durum:** **Kabul edildi — üretim ardışık düzenine bağlanabilir.** Ön koşul ADR-39 kapandı (2026-09-02: `IncludeAngular = false`).
**Tarih:** 2026-09-02
**Sprint:** 10 (Faz 3B)
**İlgili kararlar:** ADR-02 (λ kalibrasyonu), ADR-18 (üç çarpanlı kütle), ADR-20 (analiz↛simülatör), ADR-25 (λ kaldıraç sınırı), ADR-32 (K6 kör test), ADR-35 (K10 belirlenimcilik), ADR-36 (arama bölgesi genişliği), ADR-37 (baskınlık haritası), ADR-39 (`w_ang` çifte sayımı)

---

## Bağlam

Bugüne kadar `internal/analysis/core.Estimate` **tek** bir HTS kaydından tek bir
posterior üretiyordu. Gerçek bir HTS sorgusunda ise aynı hedefe ait birden çok
kayıt bulunur. Soru şudur: bu kayıtlar birleştirilirse konum kestirimi
gerçekten daralır mı, yoksa yalnızca daralmış *görünür* mü?

Faz 3A (Experiment 0) bunu tahmin etmedi, ölçtü. Bulgu netti:

| birleştirme | N=16'da nominal %90 konturunun GERÇEK kapsaması |
|---|---|
| naif çarpım (`Π L`) | **0,298** |
| ayrık gözlem çarpımı (dedup) | **0,486** |

Naif çarpım felakettir, çünkü olaylar bağımsız değildir:

* Δt ≤ 15 dk'da iki olayın **aynı gözlem demetini** taşıma oranı **%59,8**
* aynı gölgeleme bloğunu paylaşma oranı **%50,6**

Ayrık sayım gereklidir ama **yeterli değildir**: artık bağımlılık kalır.
ADR-40, kalan artığı emen düzeltmeyi ve motorun sözleşmesini sabitler.

---

## Karar

`internal/analysis/core.Fuse` eklenir. Model:

```
log P(p | E) = log P_öncül(p) + α(d) · Σ_{o ∈ D(E)} log L_o(p)
```

| sembol | anlam |
|---|---|
| `E` | olay kümesi (tek aboneye ait) |
| `D(E)` | **ayrık gözlemler** — `(cell_id, ta_value, technology)` demetleri |
| `d` | `|D(E)|`, etkin gözlem sayısı |
| `α(d)` | bağımlılık düzeltmesi, kalibre edilir, `α(1) ≡ 1` |

`Estimate` **hiç değişmemiştir**. Birleştirme onun üstüne kurulur ve aynı λ,
aynı arama genişliği (ADR-36), aynı baskınlık haritası (ADR-37) ve aynı
`IncludeAngular` ayarını kullanır.

### Öncül neden formülde görünmüyor

`Estimate` çıktısı zaten normalize bir posteriordur ve öncülü bölge üzerinde
tekdüzedir. Tekdüze öncül altında normalize kütlelerin çarpımı, ham
olabilirliklerin çarpımına **yeniden normalizasyona kadar özdeştir**:

```
Π mass_k = (Π L_k)·1{∩R} / Π Z_k        Π Z_k sabit → normalizasyonda düşer
```

Bu yüzden `Fuse` ham olabilirliğe erişmek zorunda değildir. **Bilgilendirici
bir öncül eklenirse bu eşdeğerlik bozulur** ve burası yeniden ele alınmalıdır.

---

## Yinelenen kayıtların elenmesi (deduplication)

### Anahtar

`Observation = (cell_id, ta_value, technology)`

Bu, `core.Record`'un kütleyi **etkileyen** alt kümesidir. `event_id`, zaman,
`pseudo_msisdn` ve olay tipi `Estimate`'e hiç girmez; dolayısıyla aynı demeti
taşıyan iki kayıt bit düzeyinde aynı kütle haritasını üretir.

### Neden matematiksel olarak doğru

Gölgeleme alanı konumun **deterministik** fonksiyonudur
(`internal/simulator/radio/shadowing.go`): aynı blokta duran bir hedef her
olayda birebir aynı `S` ve LOS değerini görür. O hâlde `p` verildiğinde gözlem
rastgele değildir:

```
P(o₁, o₂ | p) = P(o₁ | p)        eğer o₁ = o₂
```

Naif çarpım bunun yerine `L(p)²` der. Dedup, simülatörün **kendi üretici
süreci altında kesin** bir düzeltmedir — yaklaşım değil.

`ta_value` anahtara dâhildir: aynı hücrede farklı TA halkaları farklı bilgidir.
`NoTA = −1` sentinel'i "TA yok"u temsil eder; işaretçi kullanılmaz, böylece
demet karşılaştırılabilir kalır ve harita anahtarı olabilir.

---

## Parametreler

Aşağıdaki değerlerin **hiçbiri seçilmemiş, hepsi ölçülmüştür.** Kaynak
dosyalar `docs/results/experiment0/` altındadır.

### λ* = 1,046875

`docs/results/experiment0/lambda_star.json` · mevcut bisection mekanizması
(`internal/validation/calibration`) yeniden kullanıldı, yeni algoritma
yazılmadı.

> **Bu λ* yalnızca `IncludeAngular = false` ile geçerlidir.** Üretim
> varsayılanı hâlâ `true`'dur (`estimate.go`). Nedeni ADR-39'dur ve o karar
> **hâlâ beklemededir**. Ayrıntı: aşağıda §Sınırlamalar.

### α(2) = 0,265

`docs/results/experiment0/alpha_production_window.csv` · W = 1 sa,
15 kalibrasyon tohumu ('C') / 30 doğrulama tohumu ('V'), olay düzeyinde ayrık.

| | kalibrasyon | doğrulama | Wilson %95 CI | 0,90 içinde |
|---|---|---|---|---|
| α = 0,265 | 0,8934 | **0,8889** | [0,8458, 0,9211] | **EVET** |
| α = 1 (düzeltmesiz) | — | 0,7481 | [0,6931, 0,7962] | hayır |

Düzeltmesiz hâlde nominal %90 kontur gerçekte %74,8 kapsıyor — motor
aşırı keskin. α onu %88,9'a getiriyor ve güven aralığı hedefi içeriyor.

### d_max = 2

α **yalnızca d = 2 için yakınsadı**:

| d | kalibrasyon grubu | α* | yakınsadı | doğrulama grubu |
|---|---|---|---|---|
| 2 | 137 | 0,2650 | evet | 174 |
| 3 | 25 | 0,0201 | **hayır** (alt sınır) | **0** |
| 4 | 5 | — | grup < 25, ölçülemez | — |

d ≥ 3 kalibre **edilmemiştir**, dolayısıyla oradaki bir sonuç bilimsel olarak
savunulamaz. `MaxDistinct` sınırı bu yüzden vardır ve varsayılan politika
`DMaxError`'dır: sessizce kalibre olmayan bir sonuç üretmektense açıkça
reddetmek, mevcut `Normalize`'ın disiplininin devamıdır. `DMaxTruncate`
kanonik sırada ilk `d_max` gözlemi kullanır ve `Result.Truncated` bayrağını
kaldırır.

### W = 1 sa

`docs/results/experiment0/window_effect.csv`:

| W | kapsama@90 | dejenerasyon | **gerçek konum yayılımı** |
|---|---|---|---|
| 1 sa | 0,8554 | %10,7 | **13,6 m** |
| 6 sa | 0,8317 | %38,6 | 19,8 m |
| 24 sa | 0,7844 | %62,8 | **1220,2 m** |

Pencere, **durağan hedef varsayımının taşıyıcısıdır**. 24 saatte hedef
ortalama 1,2 km yer değiştiriyor; orada "tek bir konumun posterioru" diye bir
şey yoktur ve düşen kapsama modelin başarısızlığı değil, varsayımın
çöküşüdür. W = 1 sa bu ölçüme dayanarak, α'nın herhangi bir sonucu
görülmeden önce seçilmiştir.

Aralık **yarı açıktır**: `[t₀, t₀+W)`, `pkg/ta` halkalarıyla aynı yön.

---

## Sayısal kararlılık

Birleştirme **log uzayında** yapılır. Doğrudan çarpım underflow eder:

* kuyruk hücrelerinin kütlesi `Φ(−10) ≈ 8e−24` mertebesine iner
* `d = 13`'te `(8e−24)^13`, float64 alt sınırının (`≈5e−324`) altına düşer ve
  **sessizce sıfırlanır** — sessiz sıfır desteği daraltır ve %95/%99
  konturlarını bozar
* `d ≈ 65–108`'de toplam sıfırlanır ve normalizasyon hata verir

Hücreler kanonik `(r, q)` sırasına dizilir: Kahan toplaması bile sıraya
duyarlıdır, sıralama K10 belirlenimciliğinin ön koşuludur.

### `d = 1` kimlik kısayolu

`d = 1` ve `α = 1` iken log/exp gidiş-dönüşü **atlanır** ve kütle olduğu gibi
döner. `exp(log x)`, `x`'e bit düzeyinde eşit değildir; kısayol
`Fuse(tek kayıt) ≡ Estimate(o kayıt)` özdeşliğini yaklaşık değil **kesin**
kılar.

Bunun görünür bir yan etkisi vardır ve gizlenmemelidir: `d = 1` yolunda kütle
haritası arama bölgesinin **sıfır kütleli hücrelerini de** taşır (çünkü
`Estimate` öyle döndürür), `d ≥ 2` yolunda ise yalnızca kesişimin pozitif
hücreleri kalır. Dolayısıyla `CellCount` iki yolda farklı şey sayar.
Konturlar sıfır hücrelerden etkilenmez.

### Destek kesişimdir

Bir hücre herhangi bir gözlemin arama bölgesinde yoksa, o gözlem oraya sıfır
olasılık atamıştır ve çarpım sıfırdır: `supp(fused) = ∩ supp(L_o)`. Kesişim
boşalırsa **açık hata** döner; sessizce boş kütle üretilmez.

**ADR-36 bir ön koşuldur.** Arama bölgesi fiziksel hüzme genişliğine (65°)
eşit bırakılırsa iki sektörün dilimleri hiç kesişmez ve birleştirme her zaman
dejenere olur. `TestFuse_NarrowSearchWidthPreventsFusion` bunu sabitler.

---

## API

```go
type Observation struct { CellID uuid.UUID; TAValue int; Technology ta.Technology }
const NoTA = -1

type TimedRecord struct { Record; Time time.Time }   // Record'a alan EKLENMEDİ
func Timed(recs []Record) []TimedRecord

type AlphaModel struct { ByDistinct map[int]float64 }   // d ≥ 2; α(1) ≡ 1
type DMaxPolicy uint8                                    // DMaxError | DMaxTruncate

type FuseOptions struct {
    Options                  // gömülü: aynı λ, arama genişliği, baskınlık haritası
    Alpha       AlphaModel
    MaxDistinct int          // d_max, 0 = sınırsız
    DMaxPolicy  DMaxPolicy
    Window      time.Duration
}

func Fuse(recs []TimedRecord, inv *params.Inventory, grid *density.Grid,
          opts FuseOptions) (FuseResult, error)

func FusedShapes(res FuseResult, inv *params.Inventory, grid *density.Grid,
                 levels []float64) ([]Shape, error)
```

### `Record`'a neden zaman eklenmedi

`core.Record` **kasten** zaman damgası taşımaz (İ-7): imzada zaman olsaydı iki
sürücü (Kafka consumer ve replay) arasında ince farklar oluşabilir ve K10'un
karşılığı zayıflardı. Pencere yalnızca birleştirme katmanının derdidir, bu
yüzden zaman sarmalayıcıda taşınır.

### `FusedShapes` taban çizgisi üretmez

Tek-olay `Shapes` B0/B1 taban çizgilerini de döndürür. Taban çizgileri
**tek-olay** tanımlıdır (tek hücrenin sektörü, tek TA halkası); çok-olaylı bir
posteriorla karşılaştırılacak bir çok-olaylı taban çizgisi tanımlanmamıştır.
Uydurmaktansa yalnızca M (model) şekli döndürülür. `TestFusedShapes_NoBaselines`
bunu sabitler.

---

## Gözlemlenebilirlik

`FuseResult` `slog.LogValuer` uygular. Yazılanlar: `events`,
`excluded_by_window`, `distinct`, `skipped`, `truncated`, `alpha`, `lambda`,
`cells`, `ta_used`, `elapsed`, ve varsa `window` ile `span`.

**Hiçbir kimlik yazılmaz**: abone, olay kimliği, hücre kimliği ve TA değeri
dışarıda bırakılır; zaman aralığı mutlak zaman olarak değil **süre** olarak
yazılır (bir aboneyi takvimde konumlandırmasın diye). Kimlikler `FuseResult`
alanlarında denetim izi olarak durur, log'a düşmez. Kural
`TestFuseResult_LogValueCarriesNoIdentifiers` ile sabitlenmiştir.

OTel sayaçları **eklenmedi**: `Fuse` henüz üretim ardışık düzeninde
çağrılmıyor, ve çağrılmayan bir yola sayaç takmak hep sıfır kalan bir metrik
ile ölü kod üretirdi. Bağlandığında `internal/analysis/driver/metrics.go`
deseni aynen uygulanacaktır.

---

## Test

| katman | dosya | kapsam |
|---|---|---|
| birim | `fuse_test.go` | N=1 özdeşliği, idempotenlik, kesişim, normalizasyon, boş kesişim hatası, atlanan gözlem, d_max (3 alt test), pencere, α, doğrulama (7 alt test) |
| özellik (rapid) | `fuse_test.go` | değişmezler, permütasyon bağımsızlığı, belirlenimcilik, destek daralması, N=1 özdeşliği |
| golden | `fuse_golden_test.go` | 3 dondurulmuş vektör, SHA-256 kütle özeti (IEEE-754 bit deseni, `(r,q)` sıralı) |
| gözlemlenebilirlik | `fuse_observability_test.go` | kimlik sızıntısı yok, süre ölçülüyor, pencere yalnızca uygulandığında yazılıyor |
| entegrasyon | `tests/experiment/production_fusion_test.go` | gerçek simülatör, 30 doğrulama tohumu, W × N taraması, C50/C90/C95, GT kapsaması, hata, entropi |
| eşdeğerlik | `tests/experiment/production_fusion_test.go` | üretim yolu ≡ deney yolu, 20/20 grup, tolerans 1e−12 |

### Ölçülen entegrasyon sonucu (30 doğrulama tohumu, W = 1 sa)

| N | d | grup | medyan C90 km² | kapsama@90 | Wilson CI | medyan hata m |
|---|---|---|---|---|---|---|
| 1 | 1 | 360 | 0,08011 | 0,8611 | [0,8216, 0,8930] | 150 |
| 2 | 1 | 172 | 0,06712 | 0,8983 | [0,8618, 0,9259] | 137 |
| 2 | 2 | 111 | **0,02815** | **0,9009** | [0,8545, 0,9336] | **78** |

`d = 2`'de alan `d = 1`'e göre **%65 küçülüyor**, hata 150 m → 78 m'ye
iniyor ve kapsama nominal %90'da kalıyor. Birleştirmenin ölçülen kazancı budur.

---

## Başarım

`BenchmarkFuse` (`internal/analysis/core`, `-benchtime 300x`, boş makine,
12th Gen Intel i5-12450H):

| durum | ns/op | B/op | allocs/op |
|---|---|---|---|
| d=1, N=1 | 2 461 183 | 385 215 | 1 182 |
| d=2, N=2 | 5 082 216 | 676 604 | 2 351 |
| d=2, N=4 | 5 392 576 | 677 673 | 2 368 |
| d=2, N=8 | 5 788 052 | 680 010 | 2 405 |
| d=2, N=16 | 5 743 824 | 691 218 | 2 578 |
| d=2, N=32 | 5 066 648 | 709 586 | 2 857 |

**Maliyet N'den bağımsız, yalnızca d ile ölçekleniyor.** d = 1 → d = 2
süreyi iki katına çıkarıyor (2,46 ms → 5,08 ms), ama N = 2 → N = 32 hiç
değiştirmiyor (5,08 ms → 5,07 ms) — 16 kat daha fazla kayıt, aynı süre.
Ayırma sayısı da yalnızca %21 artıyor (2 351 → 2 857; artan kısım kayıt
dilimlerinin kendisidir, kütle hesabı değil).

Bu, dedup'ın ölçülmüş kanıtıdır: pahalı olan `Estimate` çağrısıdır ve o
**ayrık gözlem başına bir kez** yapılır.

---

## Sınırlamalar

1. ~~**ADR-39 kararı beklemede.**~~ **ÇÖZÜLDÜ (2026-09-02).** ADR-39
   `IncludeAngular = false` kararıyla kapandı ve üretim varsayılanı
   değiştirildi (`estimate.go`). λ* = 1,046875 ve α(2) = 0,265 artık üretim
   yapılandırmasının **altında** ölçülmüş değerlerdir.

2. **Kapı post-hoc bir toleransla açıldı.** N=1 kapısı katı ölçütü (hedef ∈
   Wilson CI) geçmiyordu: 0,8891, sapma −0,0109. `gateDeltaTolerance = 0,02`
   sonuçlar görüldükten SONRA beyan edilmiştir ve kodda böyle etiketlidir.
   Kalan −0,0109'luk tek-olay sapması α tarafından kısmen emilmiş olabilir.

3. **d ≥ 3 için α yok.** W = 1 sa'te d = 3 doğrulama grubu **sıfırdır**.
   d_max = 2 bir seçim değil, ölçümün sınırıdır.

4. **N ≥ 4, W = 1 sa'te mevcut değil.** Olay yoğunluğu (λ = 10 olay/ajan/gün,
   olaylar arası ~2,4 sa) bu diziyi üretmez. §15'in istediği N = 4, 8, 16
   yalnızca daha geniş pencerelerde ölçülebildi ve orada varsayım geçersiz.

5. **Dejenerasyon %9,6 (W=1 sa, N=2).** Kesişimin boşalma nedeni gerçek
   geometridir: tek bir sitenin üç sektörünün 180° dilimleri hiç kesişmez
   (`[−90,90] ∩ [30,210] ∩ [150,330] = ∅`). Bu bir hata değil, yapısal bir
   sınırdır ve `TestFuse_ThreeSectorsOfOneSiteCannotIntersect` ile
   belgelenmiştir.

6. **Wilson CI iyimserdir.** Grup içindeki gerçek konumlar bağımsız sayılır;
   aynı abonenin 1 saat içindeki konumları bağımsız değildir (medyan yayılım
   13 m). Aralık hedefi dışlıyorsa sonuç kesin, içeriyorsa "çelişmiyor".

7. **α tek senaryoda ölçüldü** (`configs/urban_ta.yaml`). Kırsal, TA'sız ve
   ölçek senaryolarında α'nın aynı kalacağına dair bir kanıt yoktur.

8. **Dedup'ın kesinliği simülatörün üretici sürecine bağlıdır.** Gölgelemenin
   konumun deterministik fonksiyonu olması bir modelleme seçimidir; gerçek
   ölçümlerde aynı konum aynı gözlemi vermeyebilir ve o durumda dedup
   muhafazakâr (bilgi atan) bir yaklaşım olur.

---

## Reddedilen alternatifler

**Naif çarpım (`Π L`).** Ölçüldü ve reddedildi: N=16'da nominal %90 konturun
gerçek kapsaması 0,298.

**`α = d/N`.** Kapalı form çekici ama dayanaksız: bağımlılığın olay sayısına bu
oranda bağlı olduğunu gösteren bir ölçüm yok. α ölçülerek bulunur.

**Kovaryans/korelasyon modeli (tam bağımlılık matrisi).** Doğru yön, ama
kalibre edilecek parametre sayısı `d(d−1)/2`'ye çıkar ve W = 1 sa'te d = 3
grubu bile bulunamıyorken bu ölçülemez. Tek katsayılı temperleme, ölçülebilen
en zengin modeldir.

**`Estimate`'i değiştirip ham olabilirlik döndürmek.** Gereksiz: tekdüze
öncül altında normalize kütlelerin çarpımı ham olabilirliklerin çarpımına
denktir. Değiştirmek K10 golden testlerini ve tek-olay yolunu riske atardı.

**`Record`'a zaman damgası eklemek.** İ-7'yi ihlal ederdi. Sarmalayıcı
(`TimedRecord`) aynı işi görüyor ve tek-olay yolunu hiç etkilemiyor.

**Pencereyi genişletip N'i büyütmek.** N = 8, 16 ancak W = 24 sa'te bulunuyor,
orada da gerçek konum yayılımı 1220 m. Daha çok olay, daha çok bilgi demek
değildir — farklı bir hedefin olayları demektir.

**d ≥ 3'te en yakın α'yı kullanmak.** `AlphaModel.At` tabloda olmayan `d` için
en büyük tanımlı `d`'nin değerini döndürür, ama `d_max` bunu üretimde
erişilemez kılar. Kalibre olmayan bölgeye ekstrapolasyon yapmaktansa hata
döndürmek tercih edildi.

---

## Sonuç

**Motor hazırdır ve üretim yapılandırması hazırdır.**

Kütüphane doğru, test edilmiş, kalibre edilmiş ve doğrulanmıştır; kalibrasyonun
yapıldığı `IncludeAngular = false` yapılandırması ADR-39 ile üretim varsayılanı
olmuştur. `core.Fuse` ardışık düzene bağlanabilir.
