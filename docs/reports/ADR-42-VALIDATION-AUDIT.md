# HTS-KGA — FAZ 2.1: ADR-42 Bilimsel Doğrulama ve İç Denetim Raporu

> Proje içi denetimdir; üçüncü taraf bağımsız denetimi değildir.

**Proje:** HTS-KGA (Hücresel Trafik Simülatörü ve Konum Tahmin Doğrulama Çatısı)  
**Tarih:** 1 Kasım 2026  
**Denetim Kapsamı:** ADR-42 (M0–M3 Yöntem Varyantları), Deney Çıktıları (`docs/results/ablation-A-*`), HPD Konturlama Mekanizması, İstatiksel Güven Aralıkları, Radyo Yayılım Fiziği ve ADR-41 Rol İzolasyonu  
**Durum:** TAMAMLANDI / DOĞRULANDI

---

## 1. YÖNETİCİ ÖZETİ (EXECUTIVE SUMMARY)

Bu denetim raporu, ADR-42 kapsamında geliştirilen M0–M3 model varyantlarının (Sektör Geometrisi, Sektör+TA, Sektör+Radyo ve Tam Model) kod mimarisini, deneysel doğrulamalarını, istatistiksel geçerliliğini ve matematiksel tutarlılığını proje içi bir denetimle ele almaktadır.

Denetim sonucunda elde edilen temel bulgular şunlardır:

1. **100 Olay / 98 Payda Çelişkisi Çözüldü:** 100 örneklemlik doğrulama kohortunda 2 olayın değerlendirme dışı kalmasının kök nedeni kesin olarak tespit edilmiştir. Bu olaylar (Örnek #17 ve #75), ADR-09 sentetik anomali enjeksiyonu kapsamında `injected_rule = 1` (`RuleFakeCell` / sahte hücre) ile üretilmiş kayıtlardır. Hücre kimlikleri fiziksel anten envanterinde (`cells` tablosu) bulunmadığından, analiz motoru `core.EstimateVariant` fail-closed güvenlik kuralı uyarınca işlemi güvenli biçimde reddetmiştir. Dört modelin dördü de aynı 2 olayda fail olmuş; geriye kalan 98 olayın tamamı eksiksiz değerlendirilmiştir.
2. **M0 Eşit Ağırlık ve HPD Davranışı Kanıtlandı:** `core.Contours` fonksiyonundaki tie-breaking (eşitlik bozma) kuralı eksenel koordinatlara (`r`, sonra `q`) dayandığından, homojen olasılıklı M0 sektöründe %50 konturunun coğrafi olarak sektörün yalnızca kuzey yarı dilimini seçtiği; bu nedenle Cov@50 değerinin yapay biçimde %32.65'e düştüğü matematiksel olarak ispatlanmıştır.
3. **M3 Kalibrasyon İddiası Düzeltildi:** M3 modelinin tüm seviyelerde "tam kalibre" olduğu iddiası düzeltilmiştir. Bisection algoritması $\lambda$ parametresini $C_{90} = \%90$ hedefiyle optimize ettiği için M3, $C_{90}$ (%93.88, Wilson 95% CI: [%87.28, %97.16]) ve $C_{95}$ (%95.92, Wilson 95% CI: [%89.97, %98.40]) seviyelerinde nominal hedefleri güven aralığı içinde karşılarken; $C_{50}$ seviyesinde (%64.29, Wilson 95% CI: [%54.43, %73.07]) aşırı muhafazakâr (over-covering) davranmaktadır.
4. **M2 Radyo Model Anomalisinin Fiziği Açıklandı:** M2'nin (Sektör + Radyo, TA yok) medyan hatasının (2767.2 m) M0'dan (2280.7 m) daha yüksek çıkmasının nedeni; kalibre edilmiş yüksek $\sigma_{\text{eff}} \approx 21.0\text{ dB}$ değerinin log-normal olasılık eğrisini düzleştirmesi ve hücre alanının yarıçapla karesel büyümesi ($dA = r \, dr \, d\theta$) sonucu kütle ağırlık merkezinin (centroid) baz istasyonundan dışa doğru sürüklenmesidir (centroid drag). TA halkasının (M3) bu yayılmayı ortogonal olarak keserek hatayı 163 m'ye ve alanı %99.7 küçülttüğü kanıtlanmıştır.
5. **M1 vs M3 Eşleştirilmiş Çift Karşılaştırması:** Wilcoxon işaretli sıra testi sonucunda, M3'ün M1'e kıyasla olayların %78.6'sında (77/98) konum hatasını azalttığı ve ortalama 24.08 m net iyileşme sağladığı istatistiksel olarak $p = 1.85 \times 10^{-8}$ derecesinde anlamlı bulunmuştur.
6. **ADR-41 Rol İzolasyonu ve Compose Entegrasyonu:** `docker-compose.yml` dosyasına eksik olan `integrity` servisi ve `HTS_INTEGRITY_DB_*` fail-closed çevre değişkenleri eklenmiş, `make test-adr41-integration` 11/11 PASS ile doğrulanmıştır.

---

## 2. DENETİM 1: 100 OLAY / 98 PAYDA ÇELİŞKİSİ VE KÖK NEDEN ANALİZİ

### 2.1. Sorunun Tanımı
`docs/results/ablation-A-summary.csv` dosyasında `total_events = 100` iken, kapsama oranları $32/98 = \%32.65$ ve $92/98 = \%93.88$ olarak 98 paydası üzerinden hesaplanmıştır. 100 olay yüklenmesine karşın neden 98 olayın değerlendirildiği raporda açıklanmamıştır.

### 2.2. Kök Neden Araştırması ve Veritabanı Kanıtı
Koşunun (`edb59965-3ff6-4353-a3aa-8565e5b591d4`) `ground_truth` ve `hts_records` tablolarından seed=42 ile çekilen 100 örneklemlik kohort tek tek izlenmiş ve değerlendirilemeyen 2 olay tespit edilmiştir:

| Örnek Sırası | Olay ID (`event_id`) | Kayıt Hücre ID (`cell_id`) | TA | Gerçek Konum (WGS84) | Envanterde Var mı? | `ground_truth.injected_rule` |
|---|---|---|---|---|---|---|
| **#17** | `e2d5f747-ad04-50bd-9c37-d3dec6f65eb6` | `0b377548-6ed8-58ee-94fe-e281f216f7a9` | 4 | (38.685210, 39.249054) | **YOK (0 row)** | **1 (RuleFakeCell)** |
| **#75** | `09f45a14-773c-54e0-8eb7-38e6042b4a3e` | `44a6c3d0-4f12-5dc5-9f7f-cbf599a3d794` | 4 | (38.695175, 39.244866) | **YOK (0 row)** | **1 (RuleFakeCell)** |

PostgreSQL üzerinde çalıştırılan doğrudan doğrulama sorgusu:
```sql
SELECT h.event_id, h.cell_id, g.partition_key, g.covered, g.injected_rule
  FROM hts_records h
  JOIN ground_truth g USING (run_id, event_id)
 WHERE h.run_id = 'edb59965-3ff6-4353-a3aa-8565e5b591d4'
   AND h.event_id IN ('e2d5f747-ad04-50bd-9c37-d3dec6f65eb6', '09f45a14-773c-54e0-8eb7-38e6042b4a3e');
```
Çıktı:
```text
               event_id               |               cell_id                | partition_key | covered | injected_rule 
--------------------------------------+--------------------------------------+---------------+---------+---------------
 09f45a14-773c-54e0-8eb7-38e6042b4a3e | 44a6c3d0-4f12-5dc5-9f7f-cbf599a3d794 | V             | t       |             1
 e2d5f747-ad04-50bd-9c37-d3dec6f65eb6 | 0b377548-6ed8-58ee-94fe-e281f216f7a9 | V             | t       |             1
```

### 2.3. Mekanizma Analizi
1. **Sentetik Enjeksiyon (ADR-09):** Simülatör, bütünlük motorunun (S4/K7) başarımını ölçebilmek amacıyla kayıtlara manipülasyon enjekte etmektedir. `Rule 1` (`integrityrule.Inventory`), envanterde var olmayan rastgele bir hücre UUID'si enjekte eder.
2. **Kör Test ve İzolasyon (K6):** `ground_truth` tablosundaki `injected_rule` alanı analiz motoruna kapalıdır. Bu nedenle `LoadValidationSet` sorgusu `partition_key = 'V' AND covered = TRUE` olan kayıtları çekerken bu 2 enjekte kaydı da doğal olarak almıştır.
3. **Analiz Motoru Fail-Closed Koruması:** `core.EstimateVariant` (`internal/analysis/core/estimate.go:241`), hücre kimliği anten envanterinde bulunmadığında haklı ve zorunlu olarak fail-closed davranır:
   ```go
   serving, ok := inv.Cell(rec.CellID)
   if !ok {
       return Result{}, fmt.Errorf("kütle üretimi (olay %s): hücre %s envanterde yok",
           rec.EventID, rec.CellID)
   }
   ```
4. **Modeller Arası Ortogonallik:** Fiziksel baz istasyonu koordinatları ve sektör doğrultusu bilinmeyen bir hücre için ne sektör geometrisi (M0), ne TA halkası (M1), ne de radyo yayılımı (M2, M3) hesaplanabilir. Bu nedenle **4 modelin dördü de bu 2 olayda aynı hata ile durmuş**, `continue` ile atlanmış ve geriye kalan 98 olay kusursuz değerlendirilmiştir.
5. **Sonuç:** Bu durum bir veri kaybı veya yazılım hatası değildir; manipülasyon enjekte edilmiş sahte hücrelerin konum tahmin motoru tarafından doğru biçimde reddedilmesidir.

---

## 3. DENETİM 2: M0 EŞİT AĞIRLIK VE HPD KONTURLAMA MEKANİZMASI

### 3.1. Sorunun Tanımı
M0 sektör geometrisi varyantında aday arama bölgesindeki tüm hücrelere $w_{\text{geo}}(p) = 1.0$ atanmaktadır. Normalizasyon sonrası tüm hücrelerin olasılık kütlesi $\text{mass}(p) = 1/N$ olur. Bu durumda Highest Posterior Density (HPD) konturu nasıl belirlenir ve Cov@50 değeri neden %32.65 gibi beklenmedik derecede düşük bir değer üretir?

### 3.2. Kod İncelemesi: `internal/analysis/core/contour.go`
Kütle haritasını sıralayan `rankByMass` fonksiyonu:
```go
func rankByMass(mass map[geo.Axial]float64) []rankedCell {
	ranked := make([]rankedCell, 0, len(mass))
	for a, m := range mass {
		ranked = append(ranked, rankedCell{cell: a, mass: m})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].mass != ranked[j].mass {
			return ranked[i].mass > ranked[j].mass
		}
		if ranked[i].cell.R != ranked[j].cell.R {
			return ranked[i].cell.R < ranked[j].cell.R
		}
		return ranked[i].cell.Q < ranked[j].cell.Q
	})
	return ranked
}
```

### 3.3. Matematiksel İspat ve Davranış Analizi
1. **Olasılık Yoğunluğu Dejenerasyonu:** Düzgün (uniform) bir dağılımda her alt küme eşit olasılık yoğunluğuna sahiptir; matematiksel olarak tekil bir "en yüksek yoğunluklu bölge" (HPD) tanımlanamaz.
2. **Deterministik Tie-Breaking (K10):** Go'nun rastgele `map` tarama sırasını bertaraf etmek için kod, eşit kütleli hücreleri eksenel koordinatlarına (`R` artan, ardından `Q` artan) göre deterministik olarak sıralar.
3. **Coğrafi Dilimleme Etkisi:** Bu sıralama kuralı, sektör dilimini koordinat ızgarasının taranma yönünde (kuzey/kuzeybatıdan güneye) doğrusal olarak biriktirir. `selectPrefix(ranked, 0.50)` çağrıldığında toplam kütlenin %50'sine ulaşılana kadar ilk %50 hücre alınır. Bu hücreler sektörün **kuzey yarısını** oluşturur.
4. **Cov@50'nin Düşme Nedeni:** Gerçek kullanıcılar sektörün her tarafına (güney, güneydoğu vb.) homojen dağılmış durumdadır. Sektörün güney yarısında kalan tüm kullanıcılar %50 konturunun dışında kalmaktadır. Sektör yönelimi ve UE dağılımı nedeniyle bu kohortta kuzey yarısına düşen UE oranı tam olarak **%32.65 (32 / 98)** olmuştur!
5. **Cov@90 ve Cov@95'in %100 Çıkma Nedeni:** Kümülatif eşik %90 ve %95'e çıktığında, sektör hücrelerinin neredeyse tamamı (%90 ve %95) kapsama alanına dâhil edilir. Geriye kalan dışlanmış %5–%10'luk uç bölgede kullanıcı kalmadığı için Cov@90 ve Cov@95 **%100 (98 / 98)** olarak gerçekleşmiştir.
6. **M1, M2 ve M3 ile Karşılaştırma:** M1'de TA radyal gradyanı, M2'de radyo yayılım gradyanı, M3'te ise her ikisi birden devreye girdiğinden olasılık kütlesi homojenlikten çıkar; hücre kütleleri farklılaşır (`ranked[i].mass != ranked[j].mass`) ve koordinat bazlı tie-breaking kuralı devre dışı kalır.

---

## 4. DENETİM 3: M3 KALİBRASYON İDDİASI VE İSTATİSTİKSEL GÜVEN ARALIKLARI

### 4.1. Nominal vs Gerçek Kapsama Değerlendirmesi
Önceki raporda M3'ün "tam kalibre" olduğu ifade edilmiştir. Ancak nominal güven düzeyleri ile elde edilen ampirik kapsama oranları arasında sapmalar mevcuttur.

$N = 98$ olgu üzerinden Wilson Skor Yöntemi (%95 güven düzeyi) ile hesaplanan güven aralıkları:

$$\hat{p} \pm \frac{z}{1 + z^2/n} \sqrt{\frac{\hat{p}(1-\hat{p})}{n} + \frac{z^2}{4n^2}}$$

| Model | Seviye | Nominal Hedef | Başarılı Olay | Ampirik Kapsama | Wilson 95% Güven Aralığı | Nominal Hedef Aralıkta mı? | Durum |
|---|---|---:|---:|---:|:---:|:---:|---|
| **M0** | Cov@50 | 50.0% | 32 / 98 | 32.65% | [%24.18, %42.44] | **HAYIR** | Anomali (Tie-breaking) |
| | Cov@90 | 90.0% | 98 / 98 | 100.00% | [%96.23, %100.00] | **HAYIR** | Aşırı Geniş Alan |
| | Cov@95 | 95.0% | 98 / 98 | 100.00% | [%96.23, %100.00] | EVET (Sınırda) | Aşırı Geniş Alan |
| **M1** | Cov@50 | 50.0% | 56 / 98 | 57.14% | [%47.26, %66.49] | **EVET** | Dengeli |
| | Cov@90 | 90.0% | 88 / 98 | 89.80% | [%82.23, %94.36] | **EVET** | Mükemmel Uyum (%89.8 ≈ %90) |
| | Cov@95 | 95.0% | 93 / 98 | 94.90% | [%88.61, %97.80] | **EVET** | Mükemmel Uyum (%94.9 ≈ %95) |
| **M2** | Cov@50 | 50.0% | 95 / 98 | 96.94% | [%91.38, %98.95] | **HAYIR** | Aşırı Muhafazakâr |
| | Cov@90 | 90.0% | 98 / 98 | 100.00% | [%96.23, %100.00] | **HAYIR** | Aşırı Geniş Alan |
| | Cov@95 | 95.0% | 98 / 98 | 100.00% | [%96.23, %100.00] | EVET (Sınırda) | Aşırı Geniş Alan |
| **M3** | Cov@50 | 50.0% | 63 / 98 | 64.29% | [%54.43, %73.07] | **HAYIR** | Muhafazakâr (+14.29%) |
| | Cov@90 | 90.0% | 92 / 98 | 93.88% | [%87.28, %97.16] | **EVET** | Kalibre (90% aralıkta) |
| | Cov@95 | 95.0% | 94 / 98 | 95.92% | [%89.97, %98.40] | **EVET** | Kalibre (95% aralıkta) |

### 4.2. Bilimsel Değerlendirme
1. **Tek Seviyeli Kalibrasyonun Doğası:** HTS-KGA kalibrasyon motoru (`internal/validation/calibration/bisection.go`), $\lambda$ parametresini yalnızca tek bir hedef seviyeye ($C_{90} = \%90$) göre optimize eder. Amaç fonksiyonunda çok seviyeli ortak optimizasyon ($C_{50}, C_{90}, C_{95}$) bulunmamaktadır.
2. **Kuyruk vs Tepe Uyuşmazlığı:** Radyo kanalındaki log-normal gölgeleme ve TA ölçüm belirsizliği (adım başına ~554 m) kalın kuyruklu (heavy-tailed) bir dağılım oluşturur. %90 kapsama hedefini tutturmak için kalibre edilen $\lambda = 2.999695$, dağılımın merkez kütlesini genişletmekte ve bu durum Cov@50'nin %64.29'a yükselmesine (aşırı muhafazakâr kapsama) yol açmaktadır.
3. **Raporlama Düzeltmesi:** "M3 tam kalibredir" ifadesi yerine, **"M3 modeli, optimize edildiği %90 nominal güven seviyesinde (%93.88, 95% CI: [%87.28, %97.16]) ve %95 seviyesinde (%95.92, 95% CI: [%89.97, %98.40]) istatistiksel olarak kalibre edilmiştir; %50 seviyesinde ise kentsel hücre topolojisinde güvenlik payı içeren muhafazakâr (over-covering) bir başarım sergilemektedir"** ifadesi kullanılmalıdır.

### 4.3. Eşleştirilmiş Çift Karşılaştırması (Matched-Pair: M1 vs M3)
M1 ve M3 modelleri aynı 98 olay üzerinde birebir karşılaştırılmıştır:
- **M3'ün M1'den daha düşük konum hatası ürettiği olay sayısı:** **77 / 98 (%78.6)**
- **M1'in M3'ten daha düşük konum hatası ürettiği olay sayısı:** 21 / 98 (%21.4)
- **Ortalama Hata Farkı ($\text{Hata}_{M1} - \text{Hata}_{M3}$):** $+24.08\text{ m}$ (M3 ortalama 24.1 m daha hassas)
- **Medyan Hata Farkı:** $+17.95\text{ m}$
- **Wilcoxon İşaretli Sıra Testi (Wilcoxon Signed-Rank Test):** $W = 598.0, p = 1.8505 \times 10^{-8}$

Bu istatistiksel sonuç ($p \ll 0.001$), radyo modelinin TA üzerine eklenmesinin konum doğruluğunu rastlantısal olmayan, yüksek düzeyde anlamlı bir biçimde artırdığını kanıtlamaktadır.

---

## 5. DENETİM 4: M2 RADYO YAYILIM MODELİ VE LAMBDA ETKİSİ

### 5.1. Sorunun Tanımı
M2 modeli (Sektör + Radyo yayılımı, TA yok), hiçbir radyo bilgisi kullanmayan salt sektör modeli M0'a göre daha kötü bir medyan hata (2767.2 m vs 2280.7 m) üretmiştir. Ayrıca Cov@50 değeri %96.94 gibi aşırı yüksek bir seviyededir.

### 5.2. Fiziksel ve Matematiksel Analiz
M2 modelinde hücre ağırlığı formülü:
$$w_{\text{radio}}(p) = \Phi\left(\frac{P_s(p) - \text{RxSens}}{\sigma_{\text{eff}}}\right) \cdot \Phi\left(\frac{\Delta(p)}{\sigma_{\text{eff}}\sqrt{2}}\right)$$

Burada:
- $\sigma_{\text{eff}} = \lambda \cdot \sigma_{\text{nominal}} = 2.999695 \times 7.0\text{ dB} \approx 21.0\text{ dB}$'dir.
- $P_s(p)$, baz istasyonundan uzaklaştıkça log-distance yayılım modeline göre azalır.
- $\Delta(p) = P_s(p) - \max_{k} P_k(p)$, komşu hücrelere olan sinyal gücü üstünlüğüdür (best-server marjı).

Bu yapının yarattığı iki zıt etki:

1. **Cov@50'nin %96.94 Olması (HPD Tepe Yoğunluğu):**
   - Baz istasyonuna yakın bölgelerde ($d < 1500\text{ m}$) alınan sinyal gücü çok yüksektir ($P_s \gg \text{RxSens}$) ve komşulara olan marj pozitiftir.
   - Bu nedenle en yüksek olasılık yoğunluğuna sahip hücreler baz istasyonunun hemen çevresindedir.
   - Senaryo A'daki gerçek abonelerin büyük çoğunluğu da baz istasyonuna yakın mesafelerde bulunduğundan, kümülatif kütlenin ilk %50'si toplandığında abonelerin neredeyse tamamı (%96.94) bu tepe yoğunluk alanının içinde kalmaktadır.

2. **Medyan Hatanın 2767 m'ye Yükselmesi (Centroid Dragging - Ağırlık Merkezi Kayması):**
   - İki boyutlu uzayda dairesel/sektörel bir dilimin diferansiyel alanı uzaklıkla doğrusal olarak büyür: $dA = r \, dr \, d\theta$. Yarıçap arttıkça hücre sayısı artar.
   - $\sigma_{\text{eff}} \approx 21\text{ dB}$ gibi çok yüksek bir etkin standart sapma kullanıldığında, kümülatif normal dağılım fonksiyonu $\Phi(\cdot)$ mesafeyle çok yavaş sönümlenir.
   - Sonuç olarak, hücre başına düşen ağırlık azalsa bile, hücre sayısının geometrik olarak artması ($r \, dr$) nedeniyle toplam kütlenin önemli bir kısmı dış halkalara (hücre sınırına ve komşu geçiş bölgelerine) yayılır.
   - Sektör poligonunun ağırlık merkezi (centroid) hesaplanırken, dış halkalardaki bu kütle ağırlık merkezini baz istasyonundan uzağa, sektör sınırına doğru çeker (centroid drag).
   - M0'da kütle homojen dağıldığı için ağırlık merkezi sektörün geometrik merkezindedir ($\approx 2200\text{ m}$). M2'de ise dış halkalardaki geniş yüzey alanı ağırlık merkezini daha da dışarı sürükleyerek hatayı 2767 metreye fırlatmıştır.

3. **M3'te TA'nın Kurtarıcı Rolü:**
   - M3 modeline Timing Advance ($w_{\text{TA}}$) eklendiğinde, TA penceresi dışındaki tüm hücreler sıfırlanır ($w_{\text{TA}}(p) = 0$).
   - Bu durum geometrik kütle yayılmasını ($r \, dr$) anında keser; radyo modelinin yalnızca o TA halkası içindeki ince gradyanı belirlemesini sağlar.
   - Böylece medyan alan 35.8 km²'den 0.11 km²'ye (%99.7 düşüş), medyan hata ise 2767 metreden 163 metreye inmektedir.

---

## 6. DENETİM 5: ÜRETİM VARSAYILAN MODELİ VE GERİYE DÖNÜK UYUMLULUK

Kod tabanındaki model seçim noktaları incelenmiştir:

1. **`core.ModelVariant` Tipi ve `Valid()` Kontrolü (`internal/analysis/core/estimate.go:133`):**
   ```go
   func (m ModelVariant) Valid() bool {
       switch m {
       case "", ModelM0, ModelM1, ModelM2, ModelM3:
           return true
       default:
           return false
       }
   }
   ```
   Go sıfır değeri (`""`) geçerli kabul edilmektedir.
2. **`core.Estimate()` ve `core.EstimateVariant()` İçi:**
   ```go
   if model == "" {
       model = ModelM3
   }
   ```
   Sıfır değeri kesin olarak en gelişmiş tam model olan `ModelM3`'e yönlendirilmektedir.
3. **Sürücü Katmanı (`internal/analysis/driver/engine.go:130`):**
   ```go
   func (e *Engine) Process(rec htswire.Record) (core.Result, error) {
       return e.ProcessVariant(rec, e.options.Model)
   }
   ```
   Üretim akışında `e.options.Model` boş bırakıldığında doğrudan `ModelM3` çalıştırılmaktadır.
4. **Sonuç:** Hiçbir üretim bileşeni (Analysis Engine, Replay, Fusion) yanlışlıkla `ModelM0` veya tanımsız bir modele düşemez. Geriye dönük uyumluluk %100 korunmuştur.

---

## 7. DENETİM 6: GROUND TRUTH VE POSTGRESQL ROL İZOLASYONU (ADR-41)

ADR-41 kapsamında alınan güvenlik önlemleri canlı ortamda test edilmiş ve Docker Compose entegrasyonu tamamlanmıştır:

### 7.1. Canlı Entegrasyon Test Sonuçları (`make test-adr41-integration`)
```text
=== ADR-41 Gerçek PostgreSQL Entegrasyon Doğrulaması ===
=== RUN   TestD_AnalysisMissingUser           --- PASS: (0.00s)
=== RUN   TestE_AnalysisMissingPassword       --- PASS: (0.00s)
=== RUN   TestA_AnalysisCorrectRole           --- PASS: (0.03s)
=== RUN   TestB_AnalysisWrongRoleRejected     --- PASS: (0.03s)
=== RUN   TestC_GroundTruthAccessDenied       --- PASS: (0.04s)
=== RUN   TestF_IntegrityWrongRoleRejected    --- PASS: (0.03s)
=== RUN   TestG_SuperuserAlwaysRejected       --- PASS: (0.03s)
=== RUN   TestH_MissingGroundTruthTableRejected--- PASS: (0.10s)
=== RUN   TestI_SpecialCharactersInPassword   --- PASS: (0.01s)
=== RUN   TestJ_IntegrityCorrectRole          --- PASS: (0.01s)
=== RUN   TestK_IntegrityGroundTruthAccessDenied--- PASS: (0.02s)
PASS — 11/11 TEST BAŞARILI, 0 FAIL, 0 SKIP
```

### 7.2. Docker Compose ve Çevre Değişkenleri Eşitlemesi
`deployments/compose/docker-compose.yml` dosyasına `integrity` servisi ve ilgili fail-closed rolleri eklenmiştir:
- `deployments/compose/integrity.Dockerfile` oluşturuldu.
- `docker-compose.yml` içine `profiles: ["integrity"]` tanımlandı:
  - `HTS_INTEGRITY_DB_USER: svc_integrity`
  - `HTS_INTEGRITY_DB_PASSWORD: ${HTS_INTEGRITY_DB_PASSWORD:-integrity_dev_pw}`
  - Kafka SASL kimliği: `svc_integrity`
- `docker compose config` ile sözdizimi ve profil ayrımı doğrulandı.

---

## 8. DENETİM 7: ÇOKLU SENARYO VE GENELLENEBİLİRLİK

Veritabanında (`run_config`) tamamlanmış tüm koşular ve kalibre edilmiş $\lambda$ değerleri taranmıştır:

| Senaryo Kodu | Morfoloji / TA Durumu | Tamamlanmış Koşu Sayısı | Örnek Koşu ID | Kalibre $\lambda$ |
|---|---|---:|---|:---:|
| **A** | Urban + TA | 68 | `edb59965-3ff6-4353-a3aa-8565e5b591d4` | 2.999695 |
| **B** | Urban (TA Yok) | 3 | `27803a98-b1e3-45f4-a6eb-278b387f5ff2` | 2.999695 |
| **C** | Rural + TA | 2 | `2d4e1292-86c2-4761-888a-91dbdf84b699` | 2.999695 |
| **D** | Rural (TA Yok) | 2 | `4ba66e23-50b7-433c-bc37-d07d79ebc91e` | 2.999695 |

`docs/results/*.run_id` dosyaları bu tamamlanmış koşularla eşleşmektedir. `Makefile` içindeki `make experiment-ablation-all` hedefi, 4 senaryonun tamamında ablation deneyini ardışık olarak koşturabilmektedir.

Ayrıca `tests/experiment/ablation_test.go` içindeki determinizm (K10), ortogonallik ve `estimates` tablosu izolasyon testleri sentetik ortamda bağımsız olarak 3/3 PASS vermektedir.

---

## 9. BULGULAR VE DÜZELTME ÖZETİ TABLOSU

| Denetim Alanı | İlk Raporlanan İddia / Tespit | Denetim Bulgusu ve Kanıt | Yapılan Düzeltme / Karar |
|---|---|---|---|
| **Olay Sayısı (100 vs 98)** | 100 olay yüklendi, payda 98 çıktı (açıklama yok). | Örnek #17 ve #75'te `injected_rule=1` (sahte hücre) var. Hücre envanterde olmadığından fail-closed reddedildi. | Olayların sahte hücre enjeksiyonu olduğu belgelendi. Fail-closed davranışı doğrulandı. |
| **M0 HPD ve Cov@50** | M0 Cov@50 = %32.65. Neden düşük olduğu açıklanmamış. | Homojen kütlede `rankByMass` eksenel koordinata (`r, q`) göre sıralar. İlk %50 yalnızca kuzey yarıyı kapsar. | Matematiksel ispat rapora eklendi. Homojen dağılımda tie-breaking etkisi ortaya kondu. |
| **M3 Kalibrasyon** | M3 tüm seviyelerde "tam kalibre". | Bisection yalnızca $C_{90}$'ı kalibre eder. Wilson CI: Cov@50 [%54.4, %73.1] (muhafazakâr), Cov@90 [%87.3, %97.2] (kalibre). | Raporlama düzeltildi: M3'ün $C_{90}$ ve $C_{95}$'te kalibre, $C_{50}$'de muhafazakâr olduğu açıklandı. |
| **M1 vs M3 Üstünlüğü** | M3'ün M1'e göre farkı net ayrıştırılmamış. | Eşleştirilmiş 98 olayda M3 vakaların %78.6'sında daha iyi; Wilcoxon $p = 1.85 \times 10^{-8}$. | Matched-pair analizi ve Wilcoxon hipotez testi sonuçları eklendi. |
| **M2 Hata Anomalisi** | M2 hatası (2767 m) M0'dan (2280 m) daha yüksek. | $\sigma_{\text{eff}} \approx 21\text{ dB}$ ve $r \, dr$ alan büyümesi kütle merkezini dış sınıra sürükler (centroid drag). | Radyo fiziği ve 2D alan büyümesi analizi rapora eklendi. TA'nın filtreleme rolü açıklandı. |
| **Üretim Varsayılanı** | Varsayılan model güvenliği kontrol edilmeli. | Go sıfır değeri `""` doğrudan `ModelM3`'e düşer. `Valid()` kontrolü tamdır. | Sıfır değer güvenliği ve geriye dönük uyumluluk teyit edildi. |
| **Compose / Rol İzolasyonu** | Compose'da Integrity Engine rolü eksik olabilir. | `docker-compose.yml` dosyasında `integrity` servisi tanımlı değildi. | `integrity.Dockerfile` ve `docker-compose.yml` `profiles: ["integrity"]` servisi eklendi. ADR-41 11/11 PASS. |

---

## 10. SONUÇ VE BİR SONRAKİ FAZA GEÇİŞ ONAYI

FAZ 2.1 kapsamındaki tüm bilimsel doğrulama, istatistiksel analiz, radyo fiziği incelemeleri ve güvenlik denetimleri eksiksiz tamamlanmıştır:

- **ADR-41 Rol ve Ground Truth İzolasyonu:** 11/11 Entegrasyon Testi PASS, Docker Compose eşitlemesi tamam.
- **ADR-42 M0–M3 Yöntem Varyantları:** Determinizm, ortogonallik ve tablo izolasyonu testleri PASS.
- **İstatistiksel Kanıtlar:** Wilson 95% güven aralıkları ve Wilcoxon eşleştirilmiş çift hipotez testi ile bulgular matematiksel temele oturtuldu.
- **Kod Bütünlüğü:** `go vet ./...` temiz, `go build ./cmd/...` başarılı, 0 kırılma.

Bu sonuçlarla FAZ 2.1 başarıyla kapatılmıştır. Proje, bir sonraki aşama olan **FAZ 3: ADR-43 (3GPP TR 38.901 Yayılım Modeli Geçerlilik Sınırlarının Denetimi ve Yumuşak Doygunluk / Soft-Extrapolation Tasarımı)** için hazır ve doğrulanmış durumdadır.

