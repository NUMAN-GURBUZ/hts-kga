# ADR-36 — Arama Bölgesi Genişliği, Fiziksel Hüzme Genişliğinden Ayrılır (K1 Kökeni)

**Durum:** Kabul edildi
**Tarih:** 2026-09-01
**Sprint:** 9 (Phase 2 · P0-1)
**İlgili kararlar:** ADR-02 (kalibrasyon), ADR-03 (komşu kısıtı), ADR-18 (radyal ağırlık), ADR-25 (λ kaldıracı), ADR-37 (baskınlık haritası), BÖLÜM J (K1)

---

## Bağlam

Sprint 5 dört senaryoda da K1'i (kapsama@90 ∈ [%85, %95]) kaçırdı: ölçülen
değerler 0,5247–0,5841. Rapor nedeni doğru teşhis etti — "arama bölgesi
tavanı" — ama **nicel değildi**. Bu ADR o tavanın kapalı formunu verir ve
kararı ona dayandırır.

### Tavanın türetilmesi

`radio.Selector.Select` ortamı **site düzeyinde bir kez** çözer
(`internal/simulator/radio/best_server.go:194`, T-E02-11 kararı). Sonuç: aynı
direğin üç sektörü şunları **paylaşır**:

| Paylaşılan | Farklı |
|---|---|
| ENU konumu, h_BS, tilt, EIRP | azimut (0/120/240) |
| LOS durumu, gölgeleme S | frekans (sektör başına ayrı çekilir) |
| d_2D, elevation | — |

Dolayısıyla site içi best-server kararı şuna indirgenir:

```
argmax_j RX_j = argmin_j [ A_H(φ − az_j) + 20·log₁₀(f_j) ]
```

Frekanslar eşitse karar tamamen azimuta düşer ve her sektör tam **120°**'lik
bir dilime hizmet eder. Frekanslar farklıysa dilim kayar: kentsel bandlar
arasındaki en büyük fark `20·log₁₀(2600/1800) = 3,19 dB` ve sınır

```
12(φ/65)² − 12((120−φ)/65)² = 3,19  ⟹  φ ≈ 64,7°
```

denkleminden çözülür. Yani dilim genişlikleri ~[110,6°, 129,4°] aralığında
oynar ama **toplamları her site için tam 360°'dir**.

Analiz bölgesi ise `serving.BeamWidthDeg` = 65° idi. Hücre *j*'nin olaylarının
kendi diliminde kalan oranı `min(65, W_j)/W_j` ve olay sayısı `W_j` ile
orantılı olduğundan, olay-ağırlıklı ortalama:

```
tavan = Σ_j min(65, W_j) / Σ_j W_j = 3 · 65 / 360 = 0,5417
```

**Ölçüm.** `tests/consistency` içindeki `TestSearchWidthCeiling`, tek bandlı
bir şebekede (dilimler tam 120°) 500 best-server tutarlı nokta üzerinde:

| arama genişliği | bölge içi oran | model ihlali |
|---|---|---|
| 65° | **0,5540** | 200 / 500 |
| 90° | 0,7600 | 94 |
| 120° | 0,9580 | 0 |
| 180° | **0,9980** | 0 |
| 360° | 1,0000 | 0 |

Türetilen tavan 0,5417; ölçülen 0,5540. Sprint 5'in dört senaryosunda B1
kapsaması 0,5773–0,6038 idi — aradaki fark siteler arası rekabetten gelir ve
**işareti öngörülebilir**: uzak-eksen noktaları tercihen komşu siteye
kaptırılır, hayatta kalan hizmet kümesi eksene yoğunlaşır, oran yükselir.

### Sorunun gerçek adı

`density.Normalize` kütleyi **yalnızca bölge üzerinde** 1'e ölçekler. Bölge
dışında `P(p) = 0`'dır. Yani 65°'lik dilim bir hesap ayrıntısı değil, **beyan
edilmemiş bir sert öncüldür**: model, olayların ~%40'ında yanlış olan bir
olaya ("kullanıcı 3 dB hüzmesinin içinde") koşullanır.

Modelin dilim *içindeki* kalibrasyonu kusursuzdu (M@90 / B1 = 0,900 ve 0,908).
Hata kalibrasyonda değil, koşullandırmadaydı. λ bunu düzeltemez: 65°'lik bölgede
`tests/consistency` λ ∈ [0,5 , 3,0] boyunca kapsamanın 0,432 → 0,596'ya
çıktığını ölçer — yani λ tavanın **altında** çalışır, tavanı yükseltmez.

---

## Karar

**Arama bölgesinin açıklığı, sektörün fiziksel hüzme genişliğinden ayrı bir
parametredir.**

```
BeamWidthDeg    fiziksel 3 dB hüzmesi — anten desenini (w_ang), P_s(p) içindeki
                A_beam terimini ve B1 taban çizgisini tanımlar. Radyo gerçeğidir.
SearchWidthDeg  hangi ızgara hücrelerinin aday sayılacağı. Bir hesap
                parametresidir; radyo gerçeği değildir.
```

* Config alanı: `analysis.search_width_deg`, varsayılan **180°**.
* Kod alanı: `core.Options.SearchWidthDeg`; 0 ise geriye dönük uyumluluk için
  serving hücrenin hüzme genişliğine düşülür.
* `core.Shapes`'in B1 taban çizgisi **değişmez**: `serving.BeamWidthDeg`
  kullanmaya devam eder.

180° seçilmiştir çünkü 120°'lik site içi dilimi ve frekans asimetrisinin en
kötü hâlini (129,4° tam genişlik) tamamen kapsar. Sert kesim yerine kütlenin
şeklini `w_nbr` verir — başka bir hücrenin baskın olduğu bölge zaten
bastırılır.

### Yapısal güvence

`tests/consistency` üç katmanlı bir sözleşme kurar:

```
radio.Selector.Select(p) = c   ⟹   grid.At(p) ∈ Region(c)
```

`TestRegionContainsBestServer` bunu üç profilde ölçer ve **model tarafı ihlal
sayısının sıfır** olmasını şart koşar. `TestPBT_RegionContainsBestServer` aynı
sözleşmeyi rastgele genişlik, çözünürlük ve sınır noktalarında sınar.
`TestBeamWidthStaysPhysical`, B1 alanının arama genişliğiyle değişmediğini
doğrular.

Bu testler K1 hatasının **yeniden oluşmasını yapısal olarak imkânsız kılar**:
bölge tanımı üretici modelden koparsa test kırmızıya döner.

---

## Sonuçlar

### İyi

* K1'in tavanı %54,2'den ~%99,8'e çıkar. Hata artık bölge tanımından
  gelmiyor.
* İki kavram ayrıştığı için hüzme genişliğini değiştirmek (ör. 33 sektörlü bir
  şebeke) arama bölgesini kazara bozmaz.
* Süpürme (`cmd/sweep`) genişliği bir deney değişkeni olarak kullanabilir.

### Bedeli — ve bunun gizlenmemesi

**Bölge 2,77× büyür ve M@90 alanı da büyür.** K3, "M@90'ın B1'e göre daralması"
olarak tanımlıdır; M büyür, B1 sabit kalır, dolayısıyla **K3 düşer**.
`sweep` paketinin `TestRun_CoverageAndAreaGrowWithWidth` testi bu takası
sentetik veride ölçer ve şart koşar.

Bu, kararın bir yan etkisi değil, **kararın kendisidir**: 65°'lik dilim küçük
alanları, bölgeyi %40 yanlış yaparak satın alıyordu. K1 ile K3 aynı
parametrenin iki ucudur.

Bu yüzden karar tek bir değeri sabitlemekle bitmez. `cmd/sweep`,
{65, 90, 120, 180, 360} × {A, B, C, D} için (kapsama, alan) çiftlerini üretir.
**Raporlanacak sonuç bir nokta değil, bir eğridir.** Bir kriteri kurtarmak için
diğerini feda edip tek bir sayı raporlamak metrik kovalamaktır; takas eğrisi
karakterize edilmiş bir tasarım uzayıdır.

### Maliyet

Hücre sayısı 180/65 = 2,77× artar. TA'lı senaryolarda bu neredeyse bedavadır:
`estimate.go`'daki `taWeights[i] <= 0 → continue` dalı, halka dışındaki
hücrelerde pahalı hesabı zaten atlar. TA'sız senaryolar tam bedeli öder ve
ADR-37'nin baskınlık haritası bunu telafi etmek için alınmıştır.

### Ölçülmemiş olan

**Dört senaryonun gerçek K1/K2/K3 sayıları bu ADR ile birlikte yeniden
ölçülmemiştir.** Yukarıdaki tüm rakamlar `tests/consistency` ve `sweep`
paketlerindeki sentetik şebekelerden gelir. Gerçek ölçüm `make sweep-all`
ile üretilir ve Sprint 9 kapanış raporuna aittir.

### Yan bulgu: kalibrasyon döngüsü ilk kez işlevsel

`tests/consistency`, ADR-36 ve ADR-37 birlikte uygulandığında hedefin (%90)
λ aralığı içinde **kuşatılıp kuşatılmadığını** ölçer:

| arama | TA | coverage(λ=0,5) | coverage(λ=3,0) | %90 kuşatıldı mı |
|---|---|---|---|---|
| 65° | yok | 0,435 | 0,560 | ✗ (hedef aralığın üstünde) |
| 65° | var | 0,465 | 0,550 | ✗ |
| **180°** | **yok** | **0,725** | **0,955** | **✓** |
| 180° | var | 0,685 | 0,870 | ✗ (hedef hâlâ üstünde) |

Yani düzeltmeden sonra bisection, TA'sız yapılandırmada gerçekten yakınsayabilir
hâle gelir — Sprint 5'te dört senaryoda da λ* = 2,9997 ile üst sınıra dayanmasının
nedeni buydu.

TA'lı yapılandırmada hedef hâlâ aralığın üstündedir ve bu **beklenen**
sınırdır: λ yalnızca σ_eff'i ölçekler, TA penceresi geometrik bir örtüşme
oranıdır ve λ'yı görmez (ADR-25). Bu bir hata değil, modelin bilinen sınırıdır.

`calibration.lambda_min/max` **değiştirilmemiştir.** Bir kriteri geçirmek için
arama aralığını genişletmek metrik kovalamaktır; eşikler ve aralıklar ölçümden
önce beyan edilmiştir (BÖLÜM J).

---

## Reddedilen alternatifler

**1. Bölgeyi 360° yapmak.** Tavanı 1,0'a çıkarır ve kavramsal olarak en
temizidir (hiçbir öncül yok). Reddedildi: hücre sayısı 5,5× artar, TA'sız
kırsal senaryoda olay başına ~430 ms demektir ve kazancı 180°'ye göre yalnızca
0,002'dir (0,9980 → 1,0000). Ölçülen fark maliyeti karşılamıyor.

**2. Bölgeyi 120°'de bırakmak.** Site içi dilimin tam karşılığıdır ve zarif
görünür. Reddedildi: ölçümde 0,9580 verdi — frekans asimetrisi dilimleri
129,4°'ye kadar genişletebildiği için 120° yeterli değil. Zarafet için %4
kapsama kaybı kabul edilemez.

**3. Sert kesim yerine hücre başına ağırlık eşiği (`w > ε` olanları al).**
Kavramsal olarak en doğrusu: bölge, modelin kendisi tarafından tanımlanır.
Reddedildi çünkü ε yeni bir serbest parametredir ve bölge büyüklüğü λ'ya bağlı
hâle gelir — kalibrasyon döngüsü her iterasyonda farklı bir bölge üzerinde
çalışırdı. Sabit geometrik bölge, ölçülebilirlik açısından üstündür.

**4. Hüzme genişliğini config'de 180 yapmak.** En küçük değişiklik gibi
görünür. **Reddedildi ve bu reddin kendisi kararın özüdür:** hüzme genişliği
anten desenine (`rf.AntennaAttenuationDB`), `P_s(p)`'ye ve B1 taban çizgisine
girer. 180 yazmak radyo fiziğini bozar, B1 alanını 21,4 km²'den 59 km²'ye
çıkarır ve K3'ü **yapay olarak** iyileştirir. İki kavramı ayırmanın nedeni
tam olarak budur.
