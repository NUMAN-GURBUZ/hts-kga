# HTS-KGA — Final Savunma Script'i

**Ekrandaki bütün sayılar tek bir koşudan gelir: nihai deney setinin A–101
koşusu** (`run_id = 805cfe98-0118-41d9-adcf-64df356dfa78`, kentsel, seed 101).
Sayılar 2026-12-26'da veritabanından salt okunur sorguyla alındı. Koşu yalnız
deneylerin yapıldığı makinenin veritabanında vardır; yeni bir klonda yalnız
`smoke` koşusu bulunur ve sayılar farklı çıkar.

**Ekrandaki değer ile rapor değeri neden biraz farklı?** Harita ve "Ölçümler"
paneli canlı ardışık düzenin çıktısıdır: sabit λ = 1,046875 ve 5.084 olaylık
örneklem. `FINAL_RESULTS.md` ise koşuya özel kalibre edilmiş λ (A–101'de 1,066)
ile 9.143 olayın tamamını kullanır.

| A–101 | Ekran (M@90) | Rapor (M3) |
|---|---:|---:|
| Kapsama @90 | 0,898 | 0,903 |
| Medyan alan | 0,0805 km² | 0,0801 km² |
| Medyan hata | 156 m | 154 m |

---

## 1. Sunuma Başlamadan Önce Hangi Komutları Çalıştırmalıyım?

Sırayla, sunumdan **~10 dakika önce**:

```bash
# 1. Eski süreç kalmış mı kontrol edin
pgrep -f "cmd/gateway"          # bir şey listelerse: kill <pid>

# 2. Altyapı + veri — Kafka konteyneri yeniden başladıysa SASL kimliklerini
#    kaybeder (bilinen bir durum); bu komut hem onu hem migration'ı hem de
#    örnek senaryoyu tek seferde tazeler
make demo

# 3. Gateway — AYRI bir terminalde, açık bırakın
make gateway

# 4. Kontrol
curl -s -o /dev/null -w "%{http_code}\n" localhost:8080/     # 302 dönmeli
```

**Neden `pgrep` ile başlıyoruz:** `:8086` portunu tutan eski bir süreç
varsa `make gateway` "address already in use" ile düşer.

**`make demo` yeni bir `smoke` koşusu ekler** ve bu koşu listenin en üstüne
gelir. Sunumda onu değil, `A · 805cfe98 · 45340 olay` satırını seçin.

**Tarayıcıda önceden açık bulundurun (üç sekme):**
`http://localhost:8080/` · `http://localhost:3000` (Grafana,
parola `.env` içindeki `GRAFANA_ADMIN_PASSWORD`; eski kurulumda ilk
belirlenen parola geçerlidir) · `http://localhost:9090/targets`

**Kâğıda/notlara önceden yazın** (canlı aramayın):
```
koşu    : A · 805cfe98 · 45340 olay
run_id  : 805cfe98-0118-41d9-adcf-64df356dfa78
abone   : 815b7d214846…  (listenin ilk satırı, 53 tahmin olayı)
```

---

## 2. `make demo` Tam Olarak Ne Yapıyor?

Tek komut, beş adım (yaklaşık **1-2 dakika**):

1. `.env` yoksa `.env.example`'dan oluşturur; tuzu, PostgreSQL ve Grafana
   parolalarını rastgele üretir.
2. Beş Docker servisini (PostgreSQL+PostGIS+TimescaleDB, Kafka, Redis,
   Prometheus, Grafana) başlatır ve **gerçekten sağlıklı olana kadar
   bekler** (`docker compose up --wait`).
3. Veritabanı migration'larını uygular (11 dosya, idempotent — ikinci kez
   çalıştırmak zararsız).
4. Kafka topic'lerini, SASL/SCRAM kimliklerini, ACL'leri kurar.
5. `configs/smoke.yaml` ile uçtan uca bir senaryo koşturur: simülasyon
   (100 ajan, 3 gün) → Kafka → kalıcılaştırma + bütünlük akış fazı →
   bütünlük toplu fazı → analiz motoru (B0/B1/M kestirimi) → doğrulama
   (F.1–F.5) → `verify_integrity` (6 denetim).

Sonunda `run_id`'yi ve bir sonraki adımı (`make gateway`) ekrana yazar.

---

## 3. Gateway Nasıl Başlatılır?

```bash
make gateway
```

**Ayrı bir terminalde**, ön planda çalışır (kapatmak için o terminalde
`Ctrl+C`). Üç uç açar:

| Uç | Port | Ne için |
|---|---|---|
| REST + statik web | `:8080` | Leaflet sayfası + API |
| gRPC | `:50051` | İç servisler (bu demoda gösterilmiyor) |
| Health/metrics | `:8086` / `:2116` | Prometheus scrape |

**Sık hata:** Zaten çalışan bir gateway varken ikinci kez başlatmaya
çalışmak `"address already in use"` verir — bu bir kod hatası değil,
Bölüm 1'deki `pgrep` kontrolüyle önlenir.

---

## 4. Tarayıcıda Hangi Adres Açılır?

**`http://localhost:8080/`** — otomatik olarak `/static/index.html`'e
yönlenir (HTTP 302, normal). Bu, projenin **tek** kullanıcı arayüzüdür.

---

## 5. Ekrandaki Her Alan Neyi Temsil Ediyor?

Ekran görüntünüzdeki sol panelden yukarıdan aşağıya:

| Alan | Ne temsil ediyor |
|---|---|
| **"Koşu" açılır menüsü** | Veritabanındaki koşuların listesi (`scenario · run_id kısaltması · olay sayısı`). Seçmeden hiçbir katman yüklenmez. |
| **"Baz istasyonları"** (mavi noktalar) | `cells` tablosu — bu koşunun 327 sektörünün gerçek konumu. Şebekenin kendisi. |
| **"Hücre yoğunluğu" (k=5 rozetli)** | Hücre başına kaç **farklı abone** görüldüğü — ama 5'ten az abonesi olan hücreler **gizleniyor** (k-anonimlik, ADR-15). Gizlilik ilkesinin haritada görünür kanıtı. |
| **"Bütünlük bulguları" + kural seçici** (kırmızı noktalar) | **Tahmin DEĞİL.** Bütünlük denetiminin şüpheli/manipüle edilmiş bulduğu kayıtlar, o kaydı üreten baz istasyonunun konumunda işaretleniyor. Kural seçiciyle (1/2/3/5) hangi tür manipülasyon filtrelenir. |
| **"Abone" listesi** | B0/B1/M katmanları için zorunlu tek-abone filtresi (ADR-13) — bir kişinin tüm geçmişini tek seferde göstermemek için bilinçli bir kısıt. |
| **B0 (turuncu daire)** | Naif tahmin — hücrenin **tüm** kapsama alanı. |
| **B1 (yeşil dilim)** | Sektör anteninin yönü de hesaba katılmış tahmin. |
| **M@90 (ince şerit — yakınlaşmadan görünmeyebilir)** | 3GPP yayılım + TA + komşu hücre kısıtlarıyla üretilen olasılıksal tahmin. **Bu abonede B0'ın yaklaşık 1/1.000'i** — haritada görmek için o bölgeye yakınlaşmanız gerekebilir. |
| **"Ölçümler" paneli** | Seçili koşunun K7 (bütünlük precision/recall, kural başına) ve K1-K3 (kalibrasyon/daralma) sayıları — canlı SQL sorgusunun ekrana yansıması. |
| **Alt durum çubuğu** | Son işlemin sonucu ("bulgular: … geometri" gibi) — sessiz hata yok, her katman yükleme sonucu burada görünür. |

**Kısaca:** mavi = altyapı, turuncu/yeşil/(görünmeyen ince şerit) = konum
**tahmini**, kırmızı = şüpheli **kayıt** (konum tahmini değil, adli bulgu).

---

## 6. Hocaya Hangi Sırayla Göstermeliyim?

1. Problem (ekran yok)
2. Mimari diyagram (README)
3. Docker durumu
4. Kör test (canlı terminal)
5. Kafka canlı akış (Grafana)
6. Veritabanı (psql)
7. Leaflet — B0 → B1 → M (bilimsel iddia)
8. Kalibrasyon: ne düzeldi, ne sınırlı kaldı
9. Bütünlük bulguları + `evidence` JSON
10. K7 tablosu
11. Grafana/Prometheus kapanışı
12. Sözlü kapanış (Bölüm 10)

---

## 7. Ekran Başına Anlatım Metni (≤1 dakika)

### Ekran 1 — Problem (ekran yok)
> "Bir operatör kaydı yalnızca 'bu abone şu baz istasyonuna bağlıydı'
> der. Buradan 'tam olarak nerede' sorusuna geçmek olasılıksal bir
> problem. Bugün bunu üç yöntemle çözüp her birini ölçtüğümüz bir
> sistemi göstereceğim."

### Ekran 2 — Mimari (README diyagramı)
> "Beş ana servis, aralarında Kafka. Kritik nokta: gerçek konumu taşıyan
> Kafka topic'ine analiz ve bütünlük servislerinin **erişimi yok** —
> birazdan canlı kanıtlayacağım."

### Ekran 3 — Docker
```bash
docker compose -f deployments/compose/docker-compose.yml ps
```
> "Beş altyapı servisi: PostgreSQL+PostGIS+TimescaleDB, Kafka, Redis,
> Prometheus, Grafana — hepsi sağlıklı."

### Ekran 4 — Kör test
```bash
make verify-isolation
```
> "`permission denied` ve `TOPIC_AUTHORIZATION_FAILED` satırlarına
> bakın. Bu bir iddia değil, dört bağımsız katmanda otomatik test
> edilen bir kısıt: veritabanı rolü, Kafka yetkisi, veri modeli ve kod
> seviyesinde bir bağımlılık testi."

### Ekran 5 — Kafka canlı akış
```bash
bash scripts/run-scenario.sh configs/smoke.yaml &
```
Hemen Grafana'ya geçin, "Kafka mesaj yayın hızı" ve "Analiz motoru işleme
hızı" panellerini gösterin.
> "Arka planda gerçek bir koşu başladı. Simülatör olayları Kafka'ya
> yazdıkça, analiz motoru aynı anda tüketiyor — bu panel canlı hareket
> ediyor."

### Ekran 6 — Veritabanı
```bash
psql -h localhost -U hts_admin -d hts_kga -c "\dt public.*"
```
> "Her koşu `run_id` ile izole — koşular birbirine
> karışmıyor, bu tekrarlanabilirlik ölçümünün ön koşulu."

### Ekran 7 — Leaflet: B0 → B1 → M (en önemli ekran, ~1,5 dk)
`A · 805cfe98` koşusunu seçin → listeden ilk aboneyi (`815b7d214846…`) seçin →
sırayla B0, B1, M@90'ı açın.
> "Bu abonenin 53 olayının medyanları: B0, hücrenin tüm kapsama alanı,
> 78,9 km². B1, sektör bilgisini eklersek 14,2 km². M@90, 3GPP yayılım
> modeli ve timing advance ile **0,076 km²**; B0'a göre **yaklaşık 1.000
> kat daralma**. Haritada gerçek konum yok, çünkü bu arayüz de onu
> göremiyor. Kapsamayı ayrı doğrulama servisi ölçüyor."

### Ekran 8 — Kalibrasyon ve sınırlar
"Ölçümler" panelinde `M@90 kapsama 0.8981` satırını gösterin (altında K2 ve K3 de yazar).
> "Modelin '%90 güvenle içindedir' iddiasını ayrıca ölçtük. Bu koşuda
> kapsama %89,8; kabul bandımız %85–95. İlk sürümde %52–58'di ve kriter
> tutmamıştı. Nedenini bulduk: 65 derecelik arama dilimi gerçek konumun
> neredeyse yarısını dışarıda bırakıyordu ve anten deseni iki kez
> sayılıyordu. İkisini de düzelttik."
>
> "Kalan sınırları da söyleyeyim. Kırsalda ortalama kapsama %88,8, yani
> %90 hedefinin biraz altında. Ayrıca simülatör ile tahmin motoru aynı
> radyo modelini kullanıyor, timing advance gürültüsüz ve hücre envanteri
> hatasız. Gerçek şebekede sonuçların daha zayıf olmasını bekleriz."

**Nihai tablo** (`FINAL_RESULTS.md`, beş seed ortalaması; bu tablo tek koşuya
değil on koşuya aittir, bunu söyleyin):

| | A: alan / hata / kapsama | C: alan / hata / kapsama |
|---|---|---|
| M1 (sektör + TA) | 0,096 km² / 194 m / 0,903 | 0,705 km² / 792 m / 0,897 |
| M3 (hepsi) | 0,080 km² / 153 m / 0,903 | 0,542 km² / 621 m / 0,888 |

### Ekran 9 — Bütünlük bulguları
Kural 3'ü seçin, kırmızı bir noktaya tıklayın.
> "Bu kaydın zaman damgası, aynı abonenin önceki kaydından mantıksız
> şekilde geriye gidiyor. Sistem bunu, kaydın manipüle edildiğini
> **bilmeden** buldu — az önce gösterdiğim kör test yüzünden."

### Ekran 10 — K7 tablosu
Sol paneldeki "Ölçümler" veya:
```bash
make verify-k7 RUN_ID=805cfe98-0118-41d9-adcf-64df356dfa78
```
| Kural | Bulgu | Doğru | Kesinlik | Duyarlılık |
|---|---:|---:|---:|---:|
| 1 envanter | 179 | 179 | %100 | %100 |
| 2 kinematik | 7 | 6 | ölçülemez (< 30 bulgu) | %3,3 |
| 3 zaman | 131 | 131 | %100 | %64,5 |
| 5 cihaz | 168 | 168 | %100 | %100 |

> "Üç kural %100 kesinlikte. Kural 2 yalnız 7 bulgu üretti; kendi
> kuralımız en az 30 istiyor, bu yüzden bu koşuda başarım bildirmiyoruz.
> Kural 4 kapsam dışı. Kural 3 de enjekte edilenlerin yaklaşık üçte
> ikisini yakalıyor."

### Ekran 11 — Grafana/Prometheus kapanışı
> "Beş servisin metrikleri OpenTelemetry ile toplanıyor — sistem
> üretim ortamında izlenebilir."

### Ekran 12 — Sözlü kapanış
Bölüm 10'daki özeti kullanın.

---

## 8. Hocanın Sorabileceği Sorular ve Cevaplar

**S: Neden Kafka kullandınız, doğrudan veritabanına yazsanız olmaz mıydı?**
C: Üç bağımsız tüketici (analiz, bütünlük akışı, kalıcılaştırma) aynı
veriyi birbirini bloklamadan paralel işliyor. Ayrıca Kafka ACL'i kör
testin ilk savunma hattı — mesajlaşma seviyesinde bile kim neyi
okuyabilir kısıtlanıyor.

**S: Kör test gerçekten garanti mi, yoksa siz mi "erişmiyoruz" diyorsunuz?**
C: Dört bağımsız, otomatik test edilen katman: Kafka ACL (broker
reddediyor), PostgreSQL rolü (yetki yok), veri modeli (etiket yalnızca
`ground_truth`'ta), ve kod seviyesinde bir içe alma grafiği testi (analiz
servisinin simülatör paketini derleme zamanında import edemeyeceği
kanıtlanıyor). Hepsi otomatik testlerle sınanıyor; canlı veritabanı ve
Kafka testleri için altyapının açık olması gerekiyor.

**S: Kapsama hedefini tutturdunuz mu?**
C: On nihai koşunun hepsi önceden belirlediğimiz %85–95 bandında. Ama %90
hedefinin kendisi kentselde tutuyor (ortalama %90,3), kırsalda biraz altında
(%88,8; beş seed'in dördünde). İlk sürümde %52–58'di; arama bölgesini 180
dereceye açıp (ADR-36) açısal çifte sayımı kaldırarak (ADR-39) düzelttik.

**S: Simülatör ile tahmin motoru aynı modeli kullanıyorsa sonuç zaten iyi çıkmaz mı?**
C: Evet, bu en önemli sınırlamamız. Simülatör rastgele gölgeleme ve görüş
hattı durumu ekliyor, ama yol kaybı ve anten formülleri ortak. Radyo
bilgisinin katkısı gerçek veride daha küçük olabilir. Bu yüzden sonucu
"simülasyon içinde model karşılaştırması" olarak sunuyoruz.

**S: Timing advance gerçekte bu kadar temiz mi?**
C: Hayır. Simülasyonda TA gürültüsüz, gerçek konum hep halkanın içinde.
Gerçekte çok yollu yayılım ve zamanlama hatası var. Hücre konumu, azimut ve
gücün hatasız bilindiğini de varsayıyoruz. Üçü de sonuçları iyimser yapar.

**S: Radyo modeli gerçekten bir şey katıyor mu?**
C: TA'ya eklendiğinde alanı kentselde %17, kırsalda %23, medyan hatayı
%21–22 azaltıyor; on koşunun hepsinde aynı yönde. Kırsalda bunun bir kısmı
düşük kapsamadan geliyor olabilir: C–105'te M3, M1'den 3,4 puan az kapsıyor.
Tek başına radyo (M2) zayıf ve %50'lik bölgesi kentselde %75 kapsıyor.

**S: Neden yalnız beş seed ve yedi gün?**
C: Hesap süresi sınırlıydı. Bu ölçek küçük kapsama farklarını ayırt etmeye
yetmez, bu yüzden istatistiksel anlamlılık iddia etmiyoruz.

**S: K9 (ölçeklenebilirlik) neden tutmadı?**
C: 4 replikada ölçülen verim artışı 1,07× (hedef ≥3,5×). Kök nedeni ölçüm
sırasında makinenin (paylaşımlı geliştirici masaüstü) belleğinin dolu
olmasıydı — mimarinin kendisinin doğru çalıştığını ayrıca ölçtük:
partition'lar 4 replika arasında neredeyse eşit dağıldı.

**S: K10 (tekrarlanabilirlik) tam sağlanmıyor, ciddi bir sorun değil mi?**
C: Bu ölçüm sırasında gerçek bir mimari hata bulduk: bir veritabanı
kimliğinin, aynı zamanda fiziksel hesaplamalar için de kullanıldığını
tespit ettik. Düzeltmeden önce %43,7 fark vardı; kök nedeniyle düzelttik,
şimdi %0,09 (kalıntı kayan nokta gürültüsü, 0,01 m² mertebesinde).

**S: Neden Go dilini seçtiniz?**
C: Goroutine'lerle doğal eşzamanlı Kafka tüketimi, statik tip güvenliği,
Kafka/gRPC/PostGIS istemcileri için olgun kütüphane desteği.

**S: Gizlilik/KVKK için ne yaptınız?**
C: Abone kimlikleri HMAC-SHA256 ile pseudonimleştiriliyor (ham numara
hiçbir yerde saklanmıyor), toplu uçlarda k-anonimlik (k=5) uygulanıyor,
her API isteği denetim izine yazılıyor.

**S: Test kapsamınız nedir?**
C: 119 test dosyası; çekirdek algoritma paketlerinde %85-98 satır
kapsamı (Sprint 8 ölçümü); 22 dosyada property-based test — rastgele girdilerle
matematiksel değişmezler (kütle toplamı=1, geometri iç içeliği vb.)
sınanıyor.

**S: 42 mimari karardan en önemlisi hangisi?**
C: K10 ölçümü sırasında bulduğumuz mimari hatayı belgeleyen karar —
hem bulgu hem düzeltme süreci, projenin genel disiplininin küçük bir
örneği.

---

## 9. Sunum Sırasında Yapılmaması Gereken Hatalar

1. **Tam ölçekli senaryoyu (298.000 olay, ~15-30 dk) canlı çalıştırmaya
   kalkışmayın** — `smoke.yaml` zaten hazır, sonuçlar aynı disiplinle
   ölçülmüş.
2. **Gateway'i başlatmadan önce eski süreç kontrolünü atlamayın** —
   port çakışması olursa gateway başlamaz (Bölüm 1).
3. **Sınırlamaları (kırsal kapsama, ortak radyo modeli, gürültüsüz TA, K9,
   K10) gizlemeyin veya savunmacı bir dille
   sunmayın.** Kendinizden önce siz söyleyin, güvenle: "bu kriter
   tutmadı, nedenini bulduk" — bu bir zayıflık değil, olgunluk kanıtı.
4. **Abone kimliğini veya `run_id`'yi canlı SQL ile aramayın** — önceden
   not alın (Bölüm 1).
5. **Kafka'nın SASL kimliklerini kaybetmiş olabileceğini unutmayın** —
   konteyner yeniden başladıysa `make demo`/`make setup`'ı sunumdan
   hemen önce bir kez çalıştırın.
6. **Kod satırlarına dalıp süre kaybetmeyin** — yüksek seviyede kalın,
   "isterseniz koda bakabiliriz" deyin, sormadıkça açmayın.
7. **Ölçmediğiniz bir şey sorulursa açıkça söyleyin** — "bunu ölçmedik,
   gelecek çalışma konusu".
8. **Aynı anda çok fazla katman açıp haritayı karmaşıklaştırmayın** —
   B0 → B1 → M sırasını koruyun, tek tek açın.
9. **Tarayıcı sekmelerini/terminal düzenini son dakikada hazırlamayın** —
   Bölüm 1'i sunumdan 10 dakika önce bitirin.

---

## 10. Kapanışta Teknik ve Bilimsel Katkı Özeti

**Teknik katkı** (~30 saniye):
> "Beş ana servisli, olay güdümlü bir mimari kurduk. En önemlisi: kör
> test tasarımını dört bağımsız katmanda **otomatik testle** garanti
> altına aldık — bu yalnızca bir tasarım tercihi değil, testle
> doğrulanan bir kısıt. Kafka, PostGIS, TimescaleDB, OpenTelemetry,
> Prometheus, Grafana'yı uçtan uca entegre ettik. 42 mimari kararın
> her biri gerekçesiyle kayıtlı — bunlardan
> biri, geliştirme sırasında bulduğumuz gerçek bir hatayı belgeliyor."

**Bilimsel katkı** (~30 saniye):
> "Dört modeli aynı olaylar üzerinde karşılaştırdık. En güçlü bilgi
> timing advance. Bilinen hücre envanteri, gürültüsüz TA ve eşleşen
> yayılım modeli varsayımıyla, radyo bilgisini eklemek alanı %17–23,
> medyan hatayı yaklaşık %21–22 azalttı. Kentselde kapsama hedefe uygun,
> kırsalda biraz altında. Bu bir simülasyon sonucudur; bir sonraki adım
> gerçek veriyle ve gürültülü TA ile sınamaktır. Tutmayan ve
> ölçülemeyen kriterleri de raporda açıkça yazdık."

**Son cümle:**
> "Sorularınızı alabilirim."
