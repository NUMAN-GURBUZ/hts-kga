# ADR-38 — Yayılım Modeli Geçerlilik Denetimi Koşu Başında Çalışır ve Kaydedilir

**Durum:** Kabul edildi
**Tarih:** 2026-09-01
**Sprint:** 9 (Phase 2 · Phase C)
**İlgili kararlar:** ADR-06 (TR 38.901 tek model), ADR-17 (morfoloji profilleri), ADR-23 (koşu sayaçları), T-E02-05 (link budget)

---

## Bağlam

`rf.CheckValidity` Sprint 2'den beri var ve TR 38.901'in dört geçerlilik
koşulunu da (d_2D, f_c, h_BS, h_UT) biliyor. Ama **hiçbir yerden
çağrılmıyordu** — yorumu bunu açıkça söylüyor: *"Sıcak yolda çağrılmaz —
günlükleme maliyeti tick başına kabul edilemez."*

Yerine `internal/simulator/inventory/rmax.go` içinde `warnModelValidity`
vardı. İki zayıflığı bulundu.

**Birincisi, referansı yanlıştı.** Ölçütü `profile.DMaxKM * 1000` idi — yani
bir **senaryo config alanı**, standardın kendi sınırı değil. `d_max_km: 50`
yazan biri uyarıyı sessizce kapatabilirdi; model hâlâ geçersiz aralıkta
çalışırken.

**İkincisi, tek boyutluydu.** Yalnızca mesafeye bakıyordu. Frekans, anten
yüksekliği ve alıcı yüksekliği hiç denetlenmiyordu.

### Ölçülen durum

`internal/simulator/inventory/validity_test.go`, Sprint 5'in gerçek r_max
değerleriyle:

| Profil | Model | Gözlenen d_2D | Standart sınır |
|---|---|---|---|
| kentsel | UMa | **6.125,5 m** | 5.000 m |
| kırsal | RMa | **29.097,5 m** | 10.000 m |

**Dört senaryonun dördü de** modelin dışdeğerleme (extrapolation) yaptığı
aralıkta koşuyor. Kırsal durum planın risk tablosunda öngörülmüştü ve
`rma.go`'da yorumla belgeliydi; **kentsel durum belgeli değildi** — çünkü eski
uyarı `d_max_km = 5` ile `r_max = 6125` karşılaştırmasını yapıp uyarıyordu ama
uyarı bir loga gidiyor, hiçbir yere yazılmıyordu.

---

## Karar

**Denetim koşu başında bir kez, envanterin tamamı üzerinde çalışır; ölçüt
`rf.PathLossModel.Range()`'dir; sonuç `run_config.model_validity`'ye
yazılır.**

* `inventory.CheckInventory(cells, utHeightM) (ValidityReport, error)`
  her hücrenin en zorlu bağını (`d_2D = r_max`) dört koşula karşı denetler.
* En zorlu bağ olarak kendi `r_max`'ı seçilir: best-server bu yarıçapın
  ötesinde hücreyi zaten eler (`radio.Selector`) ve analiz arama bölgesini aynı
  yarıçapla kurar (`geometry.Sector`). Modelin gerçekten değerlendirildiği en
  uzak mesafe budur.
* Alt sınır (10 m) denetlenmez: `rf.clampDistance` mesafeyi oraya kırpar,
  model alt sınırın altında hiç çalıştırılmaz.
* Rapor hücre başına satır tutmaz; (model, parametre, yön) üçlüsünde
  toplulaştırır ve **en uç** gözlemi saklar. 327 hücrenin 327'si aynı nedenden
  ihlal eder; tek tek listelemek raporu okunamaz kılardı.
* `verify_integrity`'ye 6. denetim eklenir (`model_validity_recorded`):
  `NULL → WARN`, `issues=[] → OK`, dolu → `INFO`.

### Koşu durdurulmaz

Üç seçenek vardı:

| Seçenek | Sonuç |
|---|---|
| Hata verip dur | Dört senaryodan **ikisi imkânsız** hâle gelir |
| Sessiz geç | K2/K3'ün kırsal sayılarının garantisiz olduğu **gizlenir** |
| **Ölç, logla, sakla, raporda taşı** | Seçilen |

Sütun `NULL` olabilir ve bu **bilinçlidir**: eski koşularda denetim hiç
koşmadı, onların "temiz" sayılması yanlış olurdu. `NULL = bilinmiyor`,
`issues=[] = denetlendi ve temiz`. `verify_integrity` bu ayrımı WARN/OK ile
korur.

### Modelin çıktısı değişmez

Hiçbir yol kaybı hesabı değiştirilmemiş, hiçbir parametre kırpılmamıştır.
Uyarı almamak için modeli değiştirmek, ölçümü kanıt olmaktan çıkarırdı.

---

## Ayrışmanın önlenmesi

`CheckInventory` iki kaynak kullanıyor gibi görünür: `rf.CheckValidity` (kapı)
ve `model.Range()` (ayrıntı). İkisi de aynı `Range()` verisini okur, ama biri
elle güncellenip diğeri unutulursa sessizce ayrışabilirler.

`TestValidity_AgreesWithCheckValidity` bunu engeller: yedi farklı hücre
yapılandırmasında "kapı açık" ile "rapor temiz" birbirine denk olmalıdır.

---

## Sonuçlar

### İyi

* Dört geçerlilik koşulu da denetlenir, yalnızca mesafe değil.
* Ölçüt standarttır; config denetimi gevşetemez.
* Sonuç veriye yazılır: bir metrik okunurken modelin o koşuda dışdeğerleme
  yapıp yapmadığı sorgulanabilir.
* Denetim deterministiktir (`TestValidityReport_Deterministic`): ihlal sırası
  harita yinelemesine bağlı değildir.

### Kabul edilen

* **Kırsal ve kentsel senaryolar dışdeğerleme ile koşmaya devam eder.**
  Bu ADR sorunu çözmez, **görünür kılar**. Gerçek çözüm ya r_max'ı standardın
  sınırına çekmek (kapsamayı ve dolayısıyla senaryo tanımını değiştirir) ya da
  daha geniş aralıklı bir model kullanmaktır (ADR-06'nın "tek model" kararını
  bozar). İkisi de Sprint 9'un kapsamı dışındadır.
* Bir migration daha (008) ve `verify_integrity`'nin gövdesinin yeniden
  yazılması. Fonksiyon `CREATE OR REPLACE` tam gövde istediği için 005 ve
  006'daki beş denetim aynen kopyalanmıştır; denetim **adları değişmemiştir**
  (`inspected_vs_published_records`), aksi hâlde onları tüketen testler ve
  raporlar sessizce bozulurdu.

---

## Reddedilen alternatifler

**1. `warnModelValidity`'yi düzeltip bırakmak.** Ölçütü `Range()`'e çevirmek
tek satırlık bir değişiklikti. Reddedildi: hâlâ tek boyutlu kalırdı ve sonuç
yalnızca loga giderdi. Bir metriği okuyan kişi logu görmez.

**2. Denetimi analiz motoruna da koymak.** Analiz de aynı modelleri aynı
mesafelerde kullanıyor. Reddedildi: envanter aynı envanterdir ve denetim
simülatörde bir kez koştuğunda sonuç `run_config`'e yazılır — analiz motoru
onu okuyabilir. İki yerde koşturmak aynı uyarıyı iki kez üretirdi.

**3. Geçerlilik dışı hücreleri elemek.** "Sorunlu" hücreler envanterden
çıkarılabilirdi. Reddedildi: kırsalda **tüm** hücreler ihlal ediyor; eleme
şebekeyi yok ederdi. Ayrıca sonucu düzeltmek için veriyi elemek, ölçümü
manipüle etmenin tanımıdır.

**4. `d_max_km` config alanını silmek.** Artık geçerlilik denetiminde
kullanılmıyor. Reddedildi (şimdilik): alan `network.d_max_km` olarak profil
tanımının parçası ve başka yerlerde okunuyor olabilir; kaldırılması ayrı bir
temizlik işidir.

---

## Faz 2.1 / Faz 2.2 Güncellemesi (2026-11-28) — 3GPP TR 38.901 V19.5.0 Release 19 ve Fail-Closed Ana Deney Kapısı

1. **Güncel Standart Referansı:** Proje genelinde kanal modeli ve geçerlilik sınırları için **3GPP TR 38.901 V19.5.0 Release 19 (ETSI TR 138 901 V19.5.0, Eylül 2026 PDF, Tablo 7.4.1-1)** esas alınmıştır (`rf.StandardReference = "3GPP-TR-38.901-V19.5.0-Release-19"`).
2. **LOS ve NLOS Sınırlarının Ayrıştırılması:** Tablo 7.4.1-1 uyarınca yatay geçerlilik üst sınırları `ValidityRange` içinde ayrı modellenmiştir:
   - **UMa LOS:** $d_{\text{2D}} \le 5\text{ km}$, **UMa NLOS:** $d_{\text{2D}} \le 5\text{ km}$
   - **RMa LOS:** $d_{\text{2D}} \le 10\text{ km}$, **RMa NLOS:** $d_{\text{2D}} \le 5\text{ km}$
   - **Karma (LOS+NLOS) Ortak Destek:** Kentsel ve kırsal ana deneylerde (`configs/urban_*.yaml`, `configs/rural_*.yaml`) hem LOS hem NLOS bileşenleri birlikte değerlendirildiğinden aday destek yarıçapı `max_support_km: 5` ($\min(10, 5) = 5\text{ km}$) ile sınırlandırılmıştır.
3. **Strict Model-Validity (`strict_model_validity: true`):** Ana 2×2 deney matrisinde (Senaryo A–D) sınır aşımı yalnızca uyarı üretmez; envanter kurulumunda (`inventory.Build`), yoğunluk hesabında (`ReceivedPowerDBmChecked`, `NewStrictDominance`) ve kalibrasyon manifest doğrulamasında (`ValidateManifestForContext`) **fail-closed** hata döndürür. Eski dışdeğerleme kurulumları silinmeyip `configs/sensitivity_rural_*_out_of_domain.yaml` altında ayrı duyarlılık senaryosu olarak korunmuştur.
