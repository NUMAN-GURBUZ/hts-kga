# Küçük final deney seti: sonuç raporu

**Tarih:** 2026-12-26 · **Durum:** 10/10 koşu `VERIFIED`

Bu rapor kentsel (A) ve kırsal (C) senaryolarda dört konum modelini (M0–M3) beşer seed ile karşılaştırır. Pilot ve A–42 sonuçları yalnız karşılaştırma için §7'de verilmiştir; hiçbir ortalamaya katılmamıştır.

## 1. Sonuç

1. **En küçük alanı ve en düşük medyan hatayı iki senaryoda da, 10 koşunun hepsinde M3 verdi.**
   - Kentsel (A): medyan alan 0,080 ± 0,002 km², medyan hata 153 ± 14 m.
   - Kırsal (C): medyan alan 0,542 ± 0,016 km², medyan hata 621 ± 9 m.
2. **Kentsel senaryoda M3'ün kapsaması hedefe uygun:** ortalama 0,903 (hedef 0,90).
3. **Kırsal senaryoda M3'ün kapsaması hedefin biraz altında:** ortalama 0,888; beş seed'in dördünde 0,90'ın altında. C–102'de M2 ve M3'ün güven aralıkları tümüyle 0,90'ın altında kaldı.
4. **Alan kazancının çoğu TA'dan geliyor.** TA kullanan M1, M2'den çok daha dar alan verir. M3'ün radyo ağırlığını eklemesi M1'e göre alanı kentselde ortalama %17, kırsalda %23; medyan hatayı iki senaryoda da yaklaşık %21–22 azaltır.

Sonuçlar simülasyon verisine dayanır; gerçek HTS kayıtlarındaki başarımı göstermez. Simülatör ile tahmin motoru aynı radyo modelini paylaşır, TA gürültüsüzdür ve hücre envanteri hatasızdır; bu üç varsayım sonuçları iyimser yapar (§8.1).

## 2. Deney düzeni

| Alan | Değer |
|---|---|
| Senaryolar | A: kentsel, UMa, LTE TA · C: kırsal, RMa, LTE TA (78,12 m) |
| Seed'ler | 101, 102, 103, 104, 105 |
| Ölçek | koşu başına 650 abone, 7 gün |
| CAL / VAL | abone düzeyinde yaklaşık 80/20, ortak abone yok |
| Kalibrasyon | M2 ve M3 için λ; yalnız CAL'da, hedef 0,90 ± 0,005 |
| Güven aralığı | %95, abone düzeyinde yeniden örnekleme (2.000 bootstrap), olay-mikro kapsama |

**Modeller:** M0 yalnız sektör geometrisi (tekbiçimli, taban) · M1 sektör + TA · M2 sektör + radyo yayılımı · M3 sektör + TA + radyo yayılımı.

Aynı seed'de A ve C'nin VAL aboneleri aynıdır. Bu nedenle on koşu, on bağımsız abone topluluğu sayılmamalıdır; senaryo başına bağımsız seed sayısı beştir.

### Koşular

| Koşu | run_id | CAL / VAL abone | Değerlendirilen / toplam VAL olayı | Atlanan | Runner | Kural 2 bulgusu | Başlangıç–bitiş |
|---|---|---:|---:|---:|---|---:|---|
| A–101 | `805cfe98-0118-41d9-adcf-64df356dfa78` | 519 / 131 | 9.143 / 9.177 | 34 | v2 | 7 | 23:01–23:45 |
| A–102 | `09e80c04-d02a-4c38-b5c4-2f40a2834ec4` | 525 / 125 | 8.541 / 8.575 | 34 | v2 | 6 | 23:45–00:24 |
| A–103 | `e579edb9-1681-4ba7-ab72-2fdcd47ab72d` | 508 / 142 | 9.930 / 9.968 | 38 | v2 | 6 | 00:24–01:05 |
| A–104 | `6be3e696-97fc-490a-812b-99b7ae0b45bb` | 534 / 116 | 7.851 / 7.883 | 32 | v2 | 16 | 01:05–01:43 |
| A–105 | `9f33f240-5bf6-4e18-af8d-1270f8f96420` | 533 / 117 | 8.210 / 8.243 | 33 | v2 | 7 | 01:43–02:20 |
| C–101 | `12224dd1-3501-44a6-ae0e-0a0c6949eafa` | 519 / 131 | 9.143 / 9.177 | 34 | v1 | 17 | 22:25–22:29 |
| C–102 | `6983251f-8f01-4ac8-8458-60b0c20dbda5` | 525 / 125 | 8.541 / 8.575 | 34 | v1 | 16 | 22:34–22:38 |
| C–103 | `5898ad70-903e-4102-ab95-f7d818d9d5ed` | 508 / 142 | 9.930 / 9.968 | 38 | v2 | 23 | 22:38–22:52 |
| C–104 | `556d27a9-5318-445d-b792-4116b9d462a0` | 534 / 116 | 7.851 / 7.883 | 32 | v2 | 29 | 22:52–22:56 |
| C–105 | `24b71d39-813c-4af1-a479-0da4e35d5399` | 533 / 117 | 8.210 / 8.243 | 33 | v2 | 20 | 22:56–23:01 |

## 3. Senaryo A: kentsel

Her koşuda dört model aynı olaylarla değerlendirildi. ▼/▲: güven aralığı tümüyle 0,90'ın altında/üstünde. M0'ın konturu her düzeyde tam desteği kapsadığından kapsaması hedefle karşılaştırılmaz ve işaretlenmez.

| Koşu | Model | λ | Kapsama @50 | Kapsama @90 | %95 GA (@90) | Kapsama @95 | Medyan alan @90 (km²) | Medyan hata (m) | p90 hata (m) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| A–101 | M0 | – | 0,996 | 0,996 | 0,995–0,997 | 0,996 | 39,255 | 1.819 | 2.001 |
|  | M1 | – | 0,502 | 0,907 | 0,896–0,919 | 0,946 | 0,095 | 199 | 561 |
|  | M2 | 0,975 | 0,760 | 0,895 | 0,869–0,920 | 0,927 | 5,863 | 1.174 | 2.806 |
|  | M3 | 1,066 | 0,551 | 0,903 | 0,884–0,921 | 0,949 | 0,080 | 154 | 462 |
| A–102 | M0 | – | 0,995 | 0,995 | 0,992–0,997 | 0,995 | 39,212 | 1.834 | 2.015 |
|  | M1 | – | 0,524 | 0,906 | 0,893–0,919 | 0,954 | 0,100 | 219 | 530 |
|  | M2 | 0,982 | 0,746 | 0,892 | 0,865–0,917 | 0,919 | 5,839 | 1.266 | 2.833 |
|  | M3 | 1,047 | 0,508 | 0,899 | 0,881–0,916 | 0,940 | 0,080 | 177 | 446 |
| A–103 | M0 | – | 0,996 | 0,996 | 0,994–0,998 | 0,996 | 39,296 | 1.833 | 2.014 |
|  | M1 | – | 0,515 | 0,895 | 0,882–0,907 | 0,946 | 0,097 | 189 | 532 |
|  | M2 | 1,047 | 0,754 | 0,899 | 0,877–0,921 | 0,925 | 5,785 | 1.256 | 2.860 |
|  | M3 | 1,040 | 0,524 | 0,892 | 0,874–0,909 | 0,936 | 0,080 | 143 | 508 |
| A–104 | M0 | – | 0,996 | 0,996 | 0,995–0,997 | 0,996 | 39,276 | 1.853 | 2.017 |
|  | M1 | – | 0,514 | 0,906 | 0,894–0,917 | 0,951 | 0,093 | 177 | 407 |
|  | M2 | 1,001 | 0,751 | 0,913 | 0,890–0,935 | 0,935 | 4,109 | 1.028 | 2.923 |
|  | M3 | 1,060 | 0,522 | 0,902 | 0,884–0,920 | 0,944 | 0,078 | 142 | 327 |
| A–105 | M0 | – | 0,995 | 0,995 | 0,992–0,997 | 0,995 | 39,268 | 1.814 | 2.010 |
|  | M1 | – | 0,524 | 0,902 | 0,889–0,916 | 0,951 | 0,095 | 186 | 448 |
|  | M2 | 1,034 | 0,748 | 0,917 | 0,893–0,939 | 0,930 | 7,015 | 1.574 | 2.890 |
|  | M3 | 1,197 | 0,538 | 0,918 | 0,901–0,934 ▲ | 0,958 | 0,082 | 149 | 394 |

**Beş seed'in ortalaması ± standart sapması**

| Model | Kapsama @90 | Medyan alan @90 (km²) | Medyan hata (m) | p90 hata (m) |
|---|---:|---:|---:|---:|
| M0 | 0,996 ± 0,001 | 39,261 ± 0,032 | 1.831 ± 15 | 2.011 ± 6 |
| M1 | 0,903 ± 0,005 | 0,096 ± 0,002 | 194 ± 16 | 496 ± 65 |
| M2 | 0,903 ± 0,011 | 5,722 ± 1,038 | 1.260 ± 200 | 2.862 ± 46 |
| M3 | 0,903 ± 0,010 | 0,080 ± 0,002 | 153 ± 14 | 427 ± 69 |

- M1, M2 ve M3'ün ortalama kapsaması 0,903; hedefe uygun.
- A–105'te M3'ün güven aralığı 0,90'ın üstünde (▲), yani konturlar gereğinden biraz geniş. Bu koşu en yüksek M3 λ değerini aldı.
- M2 tek başına kentselde zayıf: alanı M3'ünkinin yaklaşık 70 katı. %50'lik bölgesi de gerçekte yaklaşık %75 kapsıyor, yani olasılıkları iyi kalibre değil (§8.2).

## 4. Senaryo C: kırsal

| Koşu | Model | λ | Kapsama @50 | Kapsama @90 | %95 GA (@90) | Kapsama @95 | Medyan alan @90 (km²) | Medyan hata (m) | p90 hata (m) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| C–101 | M0 | – | 0,991 | 0,991 | 0,985–0,996 | 0,991 | 39,458 | 1.330 | 1.914 |
|  | M1 | – | 0,506 | 0,882 | 0,861–0,902 | 0,938 | 0,741 | 804 | 1.581 |
|  | M2 | 1,210 | 0,611 | 0,906 | 0,876–0,934 | 0,943 | 11,457 | 1.018 | 2.312 |
|  | M3 | 1,066 | 0,528 | 0,895 | 0,873–0,917 | 0,948 | 0,565 | 631 | 1.312 |
| C–102 | M0 | – | 0,992 | 0,992 | 0,982–0,997 | 0,992 | 39,322 | 1.390 | 1.982 |
|  | M1 | – | 0,531 | 0,885 | 0,862–0,906 | 0,956 | 0,702 | 821 | 1.643 |
|  | M2 | 1,164 | 0,576 | 0,851 | 0,812–0,889 ▼ | 0,894 | 10,970 | 1.057 | 2.396 |
|  | M3 | 0,904 | 0,467 | 0,864 | 0,833–0,893 ▼ | 0,927 | 0,526 | 610 | 1.472 |
| C–103 | M0 | – | 0,997 | 0,997 | 0,995–0,998 | 0,997 | 39,166 | 1.408 | 1.933 |
|  | M1 | – | 0,508 | 0,901 | 0,879–0,921 | 0,951 | 0,682 | 795 | 1.593 |
|  | M2 | 1,177 | 0,620 | 0,894 | 0,865–0,921 | 0,928 | 10,366 | 1.023 | 2.316 |
|  | M3 | 1,008 | 0,524 | 0,898 | 0,874–0,920 | 0,940 | 0,526 | 618 | 1.548 |
| C–104 | M0 | – | 0,995 | 0,995 | 0,992–0,997 | 0,995 | 39,400 | 1.474 | 1.915 |
|  | M1 | – | 0,573 | 0,902 | 0,881–0,921 | 0,950 | 0,682 | 762 | 1.514 |
|  | M2 | 1,210 | 0,582 | 0,915 | 0,885–0,943 | 0,949 | 10,288 | 994 | 2.118 |
|  | M3 | 1,184 | 0,538 | 0,904 | 0,880–0,925 | 0,954 | 0,546 | 629 | 1.402 |
| C–105 | M0 | – | 0,994 | 0,994 | 0,989–0,997 | 0,994 | 39,322 | 1.415 | 1.979 |
|  | M1 | – | 0,520 | 0,912 | 0,893–0,932 | 0,954 | 0,721 | 779 | 1.671 |
|  | M2 | 1,229 | 0,586 | 0,885 | 0,850–0,917 | 0,927 | 11,204 | 1.044 | 2.408 |
|  | M3 | 1,014 | 0,484 | 0,878 | 0,847–0,907 | 0,944 | 0,546 | 615 | 1.551 |

**Beş seed'in ortalaması ± standart sapması**

| Model | Kapsama @90 | Medyan alan @90 (km²) | Medyan hata (m) | p90 hata (m) |
|---|---:|---:|---:|---:|
| M0 | 0,994 ± 0,002 | 39,334 ± 0,110 | 1.403 ± 52 | 1.945 ± 34 |
| M1 | 0,897 ± 0,013 | 0,705 ± 0,025 | 792 ± 23 | 1.600 ± 61 |
| M2 | 0,890 ± 0,025 | 10,857 ± 0,514 | 1.027 ± 24 | 2.310 ± 116 |
| M3 | 0,888 ± 0,017 | 0,542 ± 0,016 | 621 ± 9 | 1.457 ± 102 |

- **C–102'de M2 (0,851) ve M3 (0,864) hedefin altında kaldı** ve güven aralıkları 0,90'ı içermiyor. Kalibrasyon CAL'da hedefi tutmuştu (0,9001); düşük kapsama VAL abonelerinde ortaya çıktı.
- M3'ün ortalama kapsaması (0,888) M1'inkinden (0,897) düşük. Alan kazancının bir kısmı bu düşük kapsamadan kaynaklanıyor olabilir. Fark en belirgin C–105'te: 3,4 puan (§8.2).
- Alan ve hata kentseldekinden belirgin biçimde büyük. Aboneler kırsalda baz istasyonuna daha uzak: istasyon merkezli B0 taban çizgisinin medyan hatası 1.415–1.570 m, kentselde 332–389 m.

### A ve C karşılaştırması

| M3 ortalaması | A: kentsel | C: kırsal | C / A |
|---|---:|---:|---:|
| Kapsama @90 | 0,903 | 0,888 | – |
| Medyan alan @90 (km²) | 0,080 | 0,542 | 6,8 |
| Medyan hata (m) | 153 | 621 | 4,1 |

## 5. Model karşılaştırması

Oranlar aynı koşu içinde hesaplandı; parantez içi beş seed'in en küçük ve en büyük değeridir. "Seed" sütunu M3'ün daha iyi olduğu seed sayısıdır.

| Senaryo | Karşılaştırma | Alan küçülmesi | Seed | Medyan hata azalması | Seed | p90 hata azalması | Seed |
|---|---|---:|---:|---:|---:|---:|---:|
| A | M3, M1'e göre | %16,7 (%13,6–%19,6) | 5/5 | %21,2 (%19,3–%24,3) | 5/5 | %13,9 (%4,5–%19,7) | 5/5 |
| A | M3, M2'ye göre | %98,6 (%98,1–%98,8) | 5/5 | %87,6 (%86,1–%90,6) | 5/5 | %85,0 (%82,2–%88,8) | 5/5 |
| C | M3, M1'e göre | %23,2 (%20,0–%25,0) | 5/5 | %21,6 (%17,4–%25,7) | 5/5 | %8,9 (%2,8–%17,0) | 5/5 |
| C | M3, M2'ye göre | %95,0 (%94,7–%95,2) | 5/5 | %39,5 (%36,7–%42,3) | 5/5 | %36,9 (%33,1–%43,2) | 5/5 |

Yön on koşunun tamamında aynı. Senaryo başına yalnız beş seed olduğu için p-değeri verilmedi.

## 6. Seed'ler arası değişkenlik

DK: değişim katsayısı (standart sapma / ortalama).

| Senaryo | Model | Kapsama min–maks | Ortalama kapsamanın %95 GA (t, n=5) | Alan min–maks (km²) | Alan DK | Hata min–maks (m) | Hata DK |
|---|---|---:|---:|---:|---:|---:|---:|
| A | M1 | 0,895–0,907 | 0,897–0,909 | 0,093–0,100 | %2,6 | 177–219 | %8,2 |
| A | M2 | 0,892–0,917 | 0,890–0,917 | 4,109–7,015 | %18,1 | 1.028–1.574 | %15,9 |
| A | M3 | 0,892–0,918 | 0,891–0,915 | 0,078–0,082 | %1,9 | 142–177 | %9,2 |
| C | M1 | 0,882–0,912 | 0,881–0,912 | 0,682–0,741 | %3,6 | 762–821 | %2,9 |
| C | M2 | 0,851–0,915 | 0,860–0,921 | 10,288–11,457 | %4,7 | 994–1.057 | %2,4 |
| C | M3 | 0,864–0,904 | 0,867–0,908 | 0,526–0,565 | %3,0 | 610–631 | %1,5 |

- M3'ün alanı ve medyan hatası seed'den seed'e az değişiyor: alan DK'sı %2–3; hata DK'sı kentselde %9, kırsalda %1,5.
- En oynak ölçüm M2'nin kentsel alanı (4,1–7,0 km²).
- Ortalama kapsamanın %95 güven aralığı bütün modellerde 0,90'ı içeriyor. Kırsalda aralık geniş olduğundan küçük bir sistematik düşük kapsama ne doğrulanabilir ne de dışlanabilir.

### Kalibrasyon

| Koşu | M2 λ | M2 CAL | M2 VAL | M3 λ | M3 CAL | M3 VAL | M3 monotonluk uyarısı |
|---|---:|---:|---:|---:|---:|---:|---:|
| A–101 | 0,9753 | 0,9019 | 0,8952 | 1,0664 | 0,9005 | 0,9033 | var |
| A–102 | 0,9818 | 0,9012 | 0,8921 | 1,0469 | 0,9016 | 0,8994 | var |
| A–103 | 1,0469 | 0,9006 | 0,8994 | 1,0404 | 0,9010 | 0,8924 | var |
| A–104 | 1,0013 | 0,9007 | 0,9126 | 1,0599 | 0,9001 | 0,9022 | var |
| A–105 | 1,0339 | 0,9021 | 0,9167 | 1,1966 | 0,9011 | 0,9184 | var |
| C–101 | 1,2096 | 0,9006 | 0,9063 | 1,0664 | 0,9001 | 0,8954 | var |
| C–102 | 1,1641 | 0,9001 | 0,8514 | 0,9036 | 0,9001 | 0,8638 | var |
| C–103 | 1,1771 | 0,9006 | 0,8942 | 1,0078 | 0,9001 | 0,8977 | var |
| C–104 | 1,2096 | 0,9006 | 0,9153 | 1,1836 | 0,9001 | 0,9043 | var |
| C–105 | 1,2292 | 0,9023 | 0,8848 | 1,0143 | 0,9008 | 0,8780 | var |

20 kalibrasyonun hepsi mevcut ölçütle kabul edildi. Kabul yalnız CAL kapsamasına bakar; VAL kapsaması ayrı değerlendirilir. CAL ile VAL arasındaki en büyük fark C–102'dedir.

## 7. Önceki sonuçlarla karşılaştırma

Pilot ve A–42, 1000 abone ve 30 günlük, seed 42'li tek koşulardır. Sağdaki sütunlar small-final'ın beş seed'lik ortalamasıdır. Veriler birleştirilmedi.

### 7.1 Pilot A

| Model | Pilot A: kapsama (%95 GA) | Small-final: kapsama ort. ± SS | Pilot A: alan | Small-final: alan | Pilot A: medyan hata | Small-final: medyan hata |
|---|---:|---:|---:|---:|---:|---:|
| M0 | 0,996 (0,995–0,996) | 0,996 ± 0,001 | 39,255 | 39,261 ± 0,032 | 1.823 | 1.831 ± 15 |
| M1 | 0,903 (0,895–0,911) | 0,903 ± 0,005 | 0,100 | 0,096 ± 0,002 | 199 | 194 ± 16 |
| M2 | 0,898 (0,880–0,915) | 0,903 ± 0,011 | 5,733 | 5,722 ± 1,038 | 1.201 | 1.260 ± 200 |
| M3 | 0,903 (0,890–0,914) | 0,903 ± 0,010 | 0,082 | 0,080 ± 0,002 | 163 | 153 ± 14 |

### 7.2 Pilot C

| Model | Pilot C: kapsama (%95 GA) | Small-final: kapsama ort. ± SS | Pilot C: alan | Small-final: alan | Pilot C: medyan hata | Small-final: medyan hata |
|---|---:|---:|---:|---:|---:|---:|
| M0 | 0,995 (0,992–0,996) | 0,994 ± 0,002 | 39,439 | 39,334 ± 0,110 | 1.376 | 1.403 ± 52 |
| M1 | 0,889 (0,872–0,903) | 0,897 ± 0,013 | 0,741 | 0,705 ± 0,025 | 813 | 792 ± 23 |
| M2 | 0,908 (0,885–0,929) | 0,890 ± 0,025 | 11,633 | 10,857 ± 0,514 | 1.041 | 1.027 ± 24 |
| M3 | 0,890 (0,872–0,909) | 0,888 ± 0,017 | 0,565 | 0,542 ± 0,016 | 629 | 621 ± 9 |

### 7.3 A–42

| Model | A–42: kapsama (%95 GA) | Small-final: kapsama ort. ± SS | A–42: alan | Small-final: alan | A–42: medyan hata | Small-final: medyan hata |
|---|---:|---:|---:|---:|---:|---:|
| M0 | 0,996 (0,995–0,996) | 0,996 ± 0,001 | 39,255 | 39,261 ± 0,032 | 1.823 | 1.831 ± 15 |
| M1 | 0,903 (0,895–0,911) | 0,903 ± 0,005 | 0,100 | 0,096 ± 0,002 | 199 | 194 ± 16 |
| M2 | 0,885 (0,867–0,904) | 0,903 ± 0,011 | 4,759 | 5,722 ± 1,038 | 1.112 | 1.260 ± 200 |
| M3 | 0,899 (0,886–0,910) | 0,903 ± 0,010 | 0,082 | 0,080 ± 0,002 | 163 | 153 ± 14 |

- Küçük ölçekli set iki referansla da uyumlu. M3'ün alanı ve hatası pilota yakın, kapsaması kentselde neredeyse aynı.
- Pilot C'de de M3 kapsaması 0,890'dı; kırsaldaki hafif düşüklük yeni sete özgü değil.
- **Pilot A ile A–42 bağımsız iki kanıt değildir:** aynı seed'i ve aynı VAL olay sayısını kullanır, M0 ve M1 sonuçları aynıdır. λ değerleri ise farklıdır (M2 0,982 ve 0,930; M3 1,053 ve 1,027). Kalibrasyon alt örneklemi run_id'ye bağlı olduğundan koşudan koşuya değişir. Bu, M2 kapsamasını 0,898'den 0,885'e indirecek kadar etkilidir.
- Pilot farklı bir kod sürümüyle çalıştı (`source_tree_sha256` `acc576449c8a…`). A–42 ile small-final aynı sürümdedir.

## 8. Sınırlılıklar

### 8.1 Sonuçları olduğundan iyi gösterebilecek varsayımlar

Üçü de aynı yönde etki eder. Büyüklükleri ölçülmedi.

1. **Simülatör ve tahmin motoru aynı radyo paketini (`internal/rf`) kullanıyor.** Simülatör rastgele gölgeleme ve görüş hattı (LOS) durumu ekler, ama yol kaybı ve anten formülleri iki tarafta aynıdır. M2 ve M3 bu yüzden iyimserdir; radyo bilgisinin katkısı gerçek veride daha küçük olabilir.
2. **TA gürültüsüz.** Üretim ve tahmin aynı `pkg/ta` paketini kullanır, bu nedenle gerçek konum her zaman TA halkasının içindedir. Gerçek şebekede çok yollu yayılım ve zamanlama hatası vardır. M1 ve M3 bu yüzden iyimserdir.
3. **Hücre envanteri hatasız varsayılıyor.** Tahmin motoru istasyon konumunu, azimutu ve gücü tam doğru bilir. Gerçek envanter hataları denenmedi.

### 8.2 Kapsama ve kalibrasyon

4. **Kırsalda M3 %90 hedefinin altında.** Ortalama kapsama 0,888; beş seed'in 4 tanesinde 0,90'ın altında. C–102'de güven aralığı da hedefin altında (0,833–0,893). On M3 koşusunun hepsi projenin K1 kabul bandındadır (0,85–0,95); bu, %90 hedefinin tam tutturulduğu anlamına gelmez.
5. **C–105'te M3, M1'den 3,4 puan daha az kapsıyor.** Aynı aboneler üzerinde eşleştirilmiş farkın %95 aralığı −6,8 ile −0,2 puan (`FINAL_AUDIT.md` §2). On koşudan yalnız bunda aralık sıfırı içermiyor. Tek başına rastlantı olabilir, ama kırsaldaki alan kazancının bir kısmının düşük kapsamadan gelebileceği uyarısını güçlendirir.
6. **M2'nin olasılıkları kentselde iyi kalibre değil.** %50'lik bölgesi gerçekte ortalama %75 kapsıyor (kırsalda %59). λ yalnız %90 düzeyini ayarlar, dağılımın biçimini düzeltmez. M3'te aynı değer %53 (A) ve %51 (C).
7. **Güven aralıkları λ belirsizliğini içermez.** VAL bootstrap'ı λ'yı sabit kabul eder; gerçek belirsizlik bir miktar daha büyüktür (§7.3).
8. **M3 monotonluk uyarısı 10 koşunun hepsinde var.** λ büyüdükçe kapsama bazı noktalarda hafifçe düşüyor. Hedef yine de mevcut kurala göre tutturuldu. Pilotta da aynı uyarı vardı.

### 8.3 Deney kapsamı

9. **Senaryo başına beş seed, koşu başına yedi gün ve 116–142 VAL abonesi var.** Bu ölçek küçük kapsama farklarını ayırt etmeye yetmez, bu yüzden istatistiksel anlamlılık iddia edilmez. Yedi gün, daha uzun dönemli hareket düzenlerini de temsil etmez.
10. **Olaylar bağımsız örnek değildir.** Aynı abone ve aynı (hücre, TA) çifti çok kez tekrar eder. Olay sayısı örneklem büyüklüğü gibi okunmamalıdır.
11. **B ve D senaryoları (TA'sız) bu sette yok.** Sonuçlar dört senaryoya genellenemez.
12. **Bütünlük kuralı 2 hiçbir koşuda ölçülemedi.** Bulgu sayısı 6–29, gereken en az 30. Bu setten kural 2 başarımı raporlanamaz. Kural 1, 3 ve 5 her koşuda geçti; kural 4 kapsam dışı (ADR-30).
13. **Her koşuda 32–38 VAL olayı atlandı (yaklaşık %0,4).** Hepsi bilerek eklenen sahte hücre kayıtlarıdır ve dört modelde de aynıdır.

### 8.4 Yürütme notları

14. **C–103 ilk denemede `FAILED` oldu, onayla kurtarıldı.** Yeni koşunun PostgreSQL istatistikleri olmadığından yavaş bir sorgu planı seçildi ve veri yükleme 120 saniyelik sınırı aştı. Hesap başlamamıştı. Runner'a `ANALYZE` adımı eklendi ve aynı run_id ile, yeniden simülasyon yapılmadan kalibrasyondan devam edildi. İlk denemenin kayıtları `runs/C-s103/attempt1/` altında.
15. **İki runner sürümü kullanıldı.** C–101 ve C–102 v1, diğerleri v2 ile çalıştı. Fark `ANALYZE`, ek denetimler ve kurtarma kipidir; model, parametre ve tolerans aynıdır.
16. **`config_hash` abone, gün ve seed'i içermez;** bu nedenle pilotla aynıdır. Koşuları ayırmak için run_id ve config SHA-256 kullanılmalıdır.
17. **Koşular, kod commit edilmeden önce yapıldı.** Koşu kayıtlarındaki Git HEAD bu yüzden kodu tanımlamaz; geçerli kimlik `source_tree_sha256` değeridir. Aynı kimliği veren kod sonradan `910c18f` commit'i olarak kaydedildi.

## 9. Doğrulama

| Kontrol | Sonuç |
|---|---|
| Koşu durumu | 10/10 `VERIFIED` |
| `verify_integrity` | her koşuda 6/6 |
| CAL ∩ VAL | her koşuda 0 abone, 0 takma ad |
| VAL abone sayısı | en az 116 (sınır 100) |
| Dört modelde aynı olay kümesi | 10/10 |
| CodeIdentity | her koşunun öncesinde ve sonrasında aynı |
| Üretim Kafka offset'leri ve diğer koşuların PostgreSQL satır sayıları | her koşunun öncesinde ve sonrasında aynı |
| Koşu dosyaları | on `SHA256SUMS` manifesti de seri sonunda yeniden doğrulandı |
| Pilot, `experiment0` ve A–42 dosyaları | SHA-256 değişmedi |

## 10. Kimlik ve SHA-256

- **CodeIdentity (`source_tree_sha256`), 10 koşuda aynı:** `dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597`
- **Git HEAD / Go:** `9fd90d67c023de58f4beb3cc002fac3934c7165d` (koşu anında, commit edilmemiş değişikliklerle; bkz. §8.4) / go1.26.5
- **`config_hash` A:** `ecfe7ab59403bf224d9a476141a2de156664fcb612ee2848978c8692369075d9`
- **`config_hash` C:** `43af337566c3ed960ce68acaf1e79dd336f1e53646601cd7965a0eb3a0d66e3a`
- **Runner v1 / v2:** `78324e88a8f2e83380afdb09622915567f26f14bfa11936dd5e5e34e2ae68238` / `f7f051e053c8836d80a5313d5e103fc93151129f4aa859ee3f51f518531ad136`

| Koşu | config.yaml SHA-256 | SHA256SUMS manifestinin SHA-256 değeri |
|---|---|---|
| A–101 | `beaca60247f93b1abb79fddd48c8ac62aa8f18660bc221bdf0c20cc7a651ab14` | `17d4ea98c0bfdcfe2e3528be890833067eff172864562b01b5f7b181261cb9b2` |
| A–102 | `6f1402f50f2b61b36c449609a9a62d7db918b267c5b79c491252f7acf06a638e` | `7a346faa58b05a64618d78ae49e9234089176eee264b7744000768691c9aa209` |
| A–103 | `ea37f6d50e2024997b72032c8e1f28d1b5f1b4ca4f45e9f6e251fc28ee1495e4` | `4d3bc2517d21f69ce5d7d20ec01c2b2812bd73b602d07fece9f34b78d67ef069` |
| A–104 | `700d2a6f896a1290ee6b96e6fd48feb2fe4041a64863e1b83f732ffb03d59121` | `9d0ecdd460156ab3db23ac5b8c9fe34c2eebe26c4deb28d5f3f103f72f4a51b5` |
| A–105 | `e8b592371df21c1cff00cc5aff703c53fa0f2c5e47f38144f3ab60564ed9c7ab` | `a7a949ed3e2c58df2af8a3514a5ed46b8c4f733dc0424cd7f32b891fcc1f7acd` |
| C–101 | `e4c4b963ba20815cecf35faacdebb9c7ddcb445fb41cd8f6fb56dfbc3b809d28` | `1ec8bae0e8aa59b199fc16e3e79a6f3b5aa90ab6c8474e5bda27abe34e4e0d68` |
| C–102 | `ea727c663330631f64f56c6e9b34b356885f743f5653f8c46ebb313c7ba5cb12` | `b4567fd5408a1de4e78461e2a47c6ed58bdc72f15fea8a167782f08d540e7152` |
| C–103 | `5176ac99968eaec646195b5df44cead280b3027885b7ced516d5c063b3478257` | `f92256dd2bfd1facc7e6c7db51d7a8511c60cc17a8cd1e9bbd440503a3269968` |
| C–104 | `49c7fe446fce0f7176ea8810bd7278ae4d04824bcccbcc9c2705bfeb00d9e583` | `c384def9c5c5eb48a6bf8402e5e5cb042eeb2096b7d747fa813f7d2440daa71d` |
| C–105 | `2f203447d1a9e0f2158348093b315878abf1fe8a69735131daf9629cd8bc9c9b` | `0eaa2cc577c1a3913624521b527e74a6d76fa418a2b8448538b64d5a3a49c637` |

## 11. Dosyalar

- `combined/all-runs-summary.csv`: 10 koşu × 4 modelin bütün ölçümleri
- `combined/calibration.csv`: 20 kalibrasyon
- `combined/seed-variability.csv`: seed istatistikleri
- `runs/<koşu>/`: config, kalibrasyon, olay düzeyi sonuçlar ve doğrulama kayıtları
- `state-log.tsv`: C–103'ün ilk hatası dâhil bütün durum geçmişi
- `FINAL_AUDIT.md`: yapay zekâ destekli iç denetim; üçüncü taraf bağımsız denetimi değildir. Bu raporun `0ad84876…` özetli önceki sürümünü inceledi; "raporda yok" dediği maddeler bu sürümde §3, §4 ve §8'e eklendi. Sayısal sonuçlar değişmedi.
- `runner/`: koşuları çalıştıran betikler ve config'ler
- `SHA256SUMS.final`: raporların, birleşik tabloların, durum kaydının, runner'ın ve koşu manifestlerinin özetleri. Denetim: `sha256sum -c SHA256SUMS.final`
- `SHA256SUMS.report`: yalnız C–101 raporunun yazıldığı andaki tarihsel özet. `state-log.tsv` satırı artık tutmaz, çünkü kayda sonradan satır eklendi.
- Yeniden üretim: `python3 runner/tools/combine.py` ve ardından `python3 runner/tools/make_report.py`
