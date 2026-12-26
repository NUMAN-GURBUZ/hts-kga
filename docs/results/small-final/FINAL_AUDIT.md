# HTS-KGA Nihai Denetim Raporu

> **Yapay zekâ destekli iç denetim.** Denetimi, projenin geliştirilmesinde de kullanılan yapay zekâ asistanı yaptı. Üçüncü taraf bağımsız denetimi değildir.

**Tarih:** 2026-12-26 · **Yöntem:** Salt okunur inceleme. Sonuçlar olay düzeyindeki dosyalardan ayrı bir betikle yeniden hesaplandı. Yol verilmeyen sonuç dosyaları `docs/results/small-final/` altındadır.

## 1. Genel değerlendirme

| Alan | Durum |
|---|---|
| Deneyler ve sayısal doğruluk | **Tamam.** 10/10 koşu doğrulandı, hesap hatası bulunmadı |
| Bilimsel iddia | **Sınırlı biçimde destekleniyor.** Simülasyon içinde model karşılaştırması olarak geçerli |
| Kodun paylaşılabilirliği | **Eksik.** Deney kodu commit edilmemiş |
| Ana belgeler | **Eksik.** Güncel değil ve birbiriyle çelişiyor |

## 2. Bilimsel sonuçların doğruluğu

| # | Soru | Bulgu | Kanıt |
|---|---|---|---|
| 1 | 10 koşu VERIFIED mi? | **Evet** | `runs/*/STATE`; on `SHA256SUMS` de doğrulandı |
| 2 | CodeIdentity aynı mı? | **Evet**, hepsinde `dd1adc99…` | Koşu başına 9 kayıt: `codeid-*.json`, `exp/*.json`, `verify/run_config.json` |
| 3 | Ortalama ve standart sapmalar doğru mu? | **Evet.** 40 satırda kapsama, medyan alan ve medyan hata olaylardan yeniden hesaplandı; fark yok | `runs/*/exp/*-events.csv` |
| 4 | Beş seed doğru temsil edilmiş mi? | **Evet.** 10 koşu × 4 model, 10 ayrı run_id | `combined/all-runs-summary.csv` |
| 5 | M0–M3 aynı olaylarda mı? | **Evet**, 10/10 | `*-events.csv` |
| 6 | Güven aralığı yöntemi? | Aboneler yeniden örneklenir: 2.000 bootstrap, %2,5–97,5 yüzdelikleri. Bağımsız bootstrap en fazla 0,002 farkla aynı sonucu verdi | `internal/validation/ablation/stats.go:217` |
| 7 | λ değişkenliği dâhil mi? | **Hayır.** Aralıklar biraz dar; raporda belirtilmiş | `FINAL_RESULTS.md:222` |
| 8 | M3'ün M1'e göre kazancı doğru mu? | **Evet.** Alan %16,7 (A) ve %23,2 (C); hata %21,2 ve %21,6 | `FINAL_RESULTS.md` §5 |
| 9 | %90 karşılaştırması doğru mu? | **Evet, ama eksik** (aşağıya bakın) | `FINAL_RESULTS.md` §3–4 |
| 10 | Pilot veya A–42 karışmış mı? | **Hayır.** Üç run_id de birleşik dosyada yok | `combined/` |

**C–103:** İlk deneme 120 saniyelik başlangıç sınırında kesildi (`state-log.tsv:20`, `cmd/experiment/main.go:117`), kalibrasyon hesabı başlamamıştı. Kurtarma aynı run_id ile yapıldı (`state-log.tsv:21-28`). İlk günlük `runs/C-s103/attempt1/` altında. Sonucu geçersiz kılacak bir şey yok.

### FINAL_RESULTS.md'de eksik olan iki bulgu

1. **C–105'te M3, M1'den daha az kapsıyor.** Fark −3,4 puan; aynı aboneler üzerinde eşleştirilmiş %95 aralık −6,8 ile −0,2. On koşudan yalnız bunda aralık sıfırı içermiyor, yani tek başına rastlantı da olabilir. Yine de yazılmalı.
2. **M2'nin olasılıkları kentselde iyi kalibre değil.** %50'lik bölge gerçekte yaklaşık **%75** kapsıyor. λ yalnız %90 düzeyini ayarlıyor, dağılımın biçimini düzeltmiyor. M3'te aynı değer %53 (A) ve %51 (C); yani belirgin biçimde daha iyi.

**Küçük not:** `SHA256SUMS.report` içindeki `state-log.tsv` özeti artık tutmuyor. Bu bekleniyordu, çünkü kayda sonradan satır eklendi. Geçerli liste `SHA256SUMS.final`. Ayrıca ayrı metin raporu yalnız C–101 için var; diğer koşuların kanıtı `runs/` ve `series*/` altında.

## 3. Model performans karşılaştırması

| Model | Kullandığı bilgi | A: alan / hata / kapsama | C: alan / hata / kapsama |
|---|---|---|---|
| M0 | Sektör | 39,3 km² / 1.831 m / 0,996 | 39,3 km² / 1.403 m / 0,994 |
| M1 | Sektör + TA | 0,096 / 194 / 0,903 | 0,705 / 792 / 0,897 |
| M2 | Sektör + radyo | 5,72 / 1.260 / 0,903 | 10,86 / 1.027 / 0,890 |
| M3 | Hepsi | **0,080 / 153 / 0,903** | **0,542 / 621 / 0,888** |

- **TA en güçlü bilgi.** Tek başına alanı kentselde yaklaşık 400 kat, kırsalda 56 kat daraltıyor.
- **Radyo modelinin ek katkısı daha küçük ama tutarlı.** Yön on koşunun hepsinde aynı. M3, olayların %97–99'unda M1'den küçük alan, %72–80'inde daha düşük hata veriyor.
- **Kentsel sonuç daha güçlü.** M3 ile M1'in ortalama kapsaması eşit (fark −0,03 puan). Alan kazancı kapsama kaybıyla açıklanamıyor.
- **Kırsal sonuç daha temkinli okunmalı.** M3'ün kapsaması M1'den ortalama 0,9 puan düşük (%95 aralık −3,2 ile +1,5). Kazancın bir kısmı kapsamadan geliyor olabilir; bu ayrıştırılmadı.
- **%90 hedefi:** Kırsalda M3 beş seed'in dördünde hedefin altında. C–102'de bu güven aralığının da dışında (0,833–0,893). Buna karşılık on M3 koşusunun hepsi projenin önceden belirlediği K1 bandında (%85–95).
- **A ve C doğrudan kıyaslanmamalı.** Yayılım modeli, alan yarıçapı (5 ve 20 km), ızgara (50 ve 150 m) ve kalibrasyon örneklemi (5.000 ve 2.000) birlikte değişiyor. Fark yalnız "kentsel/kırsal" etkisi değil.

**İstatistiksel anlamlılık iddia edilmemeli.** Senaryo başına beş seed var ve A ile C aynı VAL abonelerini kullanıyor.

**M3 monotonluk uyarısı bir hata işareti değil.** Kapsama λ ≈ 1,9–2,4'te en yükseğe çıkıp sonra en fazla 0,9 puan düşüyor. Olası açıklama: λ büyüdükçe radyo ağırlığı düzleşiyor ve M3, M1'e yaklaşıyor. Hedef her koşuda tek kez geçildiği için λ seçimi belirsiz değil.

## 4. Eksikler ve sınırlamalar

| Önem | Sınırlama | Etkisi |
|---|---|---|
| **Yüksek** | **Simülatör ve tahmin motoru aynı `internal/rf` paketini kullanıyor.** Simülatör rastgele gölgeleme ve LOS ekliyor, ama yol kaybı ve anten formülleri aynı | M2 ve M3 iyimser. Radyo katkısı gerçek veride daha küçük olabilir. **Raporda yok** |
| **Yüksek** | **TA gürültüsüz.** Üretici ve tahmin aynı `pkg/ta`'yı kullanıyor; gerçek konum yapısal olarak halkanın içinde (`internal/simulator/event/record.go:229-235`) | M1 ve M3 iyimser. Gerçekte çok yollu yayılım ve zamanlama hatası var. **Raporda yok** |
| **Yüksek** | Hücre envanteri hatasız varsayılıyor (konum, azimut, güç) | Aynı yönde iyimserlik. **Raporda yok** |
| Orta | Beş seed, 116–142 VAL abonesi, 7 gün | Kırsaldaki küçük kapsama açığı ne doğrulanabiliyor ne dışlanabiliyor |
| Orta | Olaylar çok tekrarlı: 7.851–9.930 olay, 674–917 farklı (hücre, TA) çifti | Olay sayısı bağımsız örnek sayısı gibi sunulmamalı. Abone bootstrap'ı bunu kısmen karşılıyor |
| Orta | Bütünlük kuralı 2 hiçbir koşuda ölçülemedi (6–29 bulgu, gereken 30) | Bu setten kural 2 başarımı raporlanamaz; konum sonuçlarını etkilemez |
| Düşük | TA'sız B ve D senaryoları yok | Dört senaryoluk genelleme bu sete dayandırılamaz |

**Savunulabilir iddia:** *"Bilinen hücre envanteri, gürültüsüz TA ve eşleşen yayılım modeli varsayımıyla, simülasyonda radyo bilgisi eklemek yalnız TA kullanımına göre alanı %17–23, medyan hatayı yaklaşık %21–22 azaltmıştır."*

## 5. Performans darboğazları

**Süre nereye gidiyor?** A–104 (yaklaşık 39 dk): kalibrasyon 27,7 · değerlendirme 4,5 · doğrulama 3,7 · simülasyon 2,1 · ANALYZE 0,6 dk.

| Soru | Cevap |
|---|---|
| Kentsel neden yavaş? | Olay başına yaklaşık 18.030 hücre var, kırsalda 1.982 (**9,1 kat**). Örneklem de 2,5 kat büyük. Beklenen oran yaklaşık 23, ölçülen yaklaşık **20 kat** (27,5 ve 1,4 dk) |
| 50 m ızgaranın maliyeti? | 150 m'ye göre 9 kat hücre. Kalibrasyonda λ başına olay maliyeti M2'de yaklaşık 12 ms, M3'te 9,5 ms |
| Gereksiz tekrar var mı? | **Evet, asıl darboğaz bu** (aşağıya bakın) |
| Ortak değerler önceden hesaplanabilir mi? | **Evet.** Bölge, TA ağırlıkları, alınan güç ve komşu marjı λ'ya bağlı değil; ama her λ'da yeniden hesaplanıyor (`internal/analysis/core/estimate.go:277, 306, 339, 420`) |
| M2 ve M3 paylaşabilir mi? | **Evet.** Bölge, güç ve marj aynı. Şimdi her model kendi baskınlık haritasını kuruyor (`cmd/experiment/main.go:214`) |
| Çok çekirdek kullanılabilir mi? | **Evet.** Olaylar bağımsız, baskınlık haritası kilitli. Döngüler şu an tek iş parçacıklı (`coverage.go:252`, `ablation.go:592`) |
| Veritabanı etkisi? | Doğru sorgu planıyla yükleme yaklaşık **0,1 sn**. Yanlış planla C–103'ü durdurdu; ANALYZE bunu çözdü |

**Asıl darboğaz: aynı hesabın tekrarı.** M0 ve M2'nin sonucu yalnız hücreye, M1 ve M3'ünki yalnız (hücre, TA) çiftine bağlı. Bunu mevcut sonuçlarda sınadım: 10 koşuda, aynı gruba düşen olayların alanı ve hücre sayısı **istisnasız aynı**.

| A–101 | Olay | Farklı hücre (M0, M2) | Farklı hücre + TA (M1, M3) |
|---|---:|---:|---:|
| Kalibrasyon (5.000'lik temsili örneklem) | 5.000 | 345 | 1.597 |
| Değerlendirme | 9.143 | 272 | 792 |

## 6. Önerilen güvenli optimizasyonlar

Kazançlar **tahmindir**; hız ölçümü yapılmadı.

**1) Bilimsel sonucu değiştirmemesi beklenenler**

| Öneri | Beklenen etki |
|---|---|
| Sonucu hücre veya (hücre, TA) bazında önbelleğe almak | Kentsel kalibrasyonda M2 hesabı yaklaşık 14 kat, M3 hesabı yaklaşık 3 kat azalır. Kalibrasyon kabaca 27 dk'dan 5–6 dk'ya inebilir |
| λ'dan bağımsız değerleri bir kez hesaplamak | Ek kazanç; oranı ölçülmeli |
| Baskınlık haritasını M2 ve M3 arasında paylaşmak | Küçük |
| Olayları paralel işleyip sonuçları sıra numarasıyla yazmak | 8 fiziksel çekirdekte birkaç kat; bellek sınırlayabilir |

Hiçbiri doğrulanmadan kabul edilmemeli: olay düzeyindeki çıktılar eskisiyle birebir karşılaştırılmalı. Her kod değişikliği CodeIdentity'yi de değiştirir.

**2) Sonucu değiştirebilir, yeniden doğrulama ister:** ızgarayı büyütmek, kalibrasyon örneklemini küçültmek, λ adımlarını azaltmak, arama açısını daraltmak, düşük olasılıklı hücreleri atmak, `float32` veya yaklaşık Φ kullanmak.

**3) Gerekmeyen veya riskli:** GPU, yeni altyapı, Kafka ya da veritabanı ayarı, dili değiştirmek, 120 saniyelik sınırı büyütmek (nedeni gizler).

**Öneri: şimdi hiçbirini uygulamayın.** Deneyler bitti; hızlandırma sonuca katkı sağlamaz, yalnız yeni bir doğrulama yükü getirir. "Gelecek çalışma" olarak yazılmalı.

## 7. Projenin tamamlanması için kalan işler

| Başlık | Durum |
|---|---|
| Bilimsel deneyler, veri bütünlüğü, model karşılaştırması | Tamam |
| Deney tekrarlanabilirliği | Yerelde kayıtlı; **dışarıdan mümkün değil** |
| Sonuç raporu | Küçük ek gerekiyor |
| Mimari dokümantasyon | 26 ADR dosyası var (01 ve 18–42); README 35 diyor |
| Bilinen sınırlamalar | Dağınık; en önemli üçü raporda yok |
| Teknik sunum | Rehber ve demo metni var, **sayıları eski** |

**Önem sırasıyla:**

1. **Kritik: deney kodunu ve sonuçları commit etmek.** `cmd/experiment`, `internal/validation/ablation`, `dominance.go`, `pkg/codeid` ve `small-final/` Git'te yok. Toplam 155 yol değişik veya izlenmiyor. Diskteki kopya bozulursa sonuçları üreten kod da kaybolur. Repo herkese açık olduğundan önce sır taraması yapılmalı.
2. **Kritik: K1 çelişkisini gidermek.** `README.md:347` "❌ %52–58" diyor, `final-project-review.md:57` "✅ 0,91–0,94". `demo-script.md:189` savunmada hâlâ "%53, bu kriter tutmadı" dedirtiyor.
3. **Yüksek: `FINAL_RESULTS.md`'ye ek yapmak.** Üç iyimserlik kaynağı ile §2'deki iki eksik bulgu yazılmalı.
4. **Yüksek: nihai sonuçları README'ye ve sunuma taşımak.** README ve sunum rehberi small-final'dan söz etmiyor. Rehberin sınırlamalar bölümü tek satır (`:594`).
5. **Orta: eski sonuçları tarihsel olarak işaretlemek.** Teslim raporundaki tek λ (1,046875) ve ADR-42 §6'daki 100 olaylık tablo nihai sonuç gibi okunabiliyor.
6. **Orta: `/home/numan/hts-small/` betiklerini repoya almak.** Seriyi çalıştıran ana betik ve rapor üreticileri repo dışında.
7. **Düşük: sunuma iki grafik eklemek.** Seed başına kapsama ile güven aralığı ve M0–M3 alan/hata karşılaştırması.

## 8. Nihai hazır olma kararı

| Soru | Karar |
|---|---|
| Yeni deney gerekli mi? | **Hayır**, iddia §4'teki cümleyle sınırlı kalırsa |
| Sonuçlar güvenilir mi? | **Evet**, simülasyon kapsamında |
| Gerçek dünyada başarı iddia edilebilir mi? | **Hayır** |
| Proje bugün teslim edilebilir mi? | **Hayır.** Önce 1–4. maddeler kapanmalı |

**KARAR: KOŞULLU HAZIR.** Bilimsel çalışma tamamlandı. Kalan kritik işler belgeleme ve sürüm kontrolüdür; yeni geliştirme gerektirmez.
