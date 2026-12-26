# Sprint 5 — Ek Düzeltme Notu: Tanılama Üst Sınırının Tanımı

**Tarih:** 2026-12-11 (Faz 2.4) · **İlgili:** [sprint5-report.md](sprint5-report.md) §7.2, §8
· **Kararlar:** ADR-36, ADR-39

> Bu bir **ek nottur**. Sprint 5 raporunun ölçümleri, tabloları ve sonuçları
> değiştirilmedi. `docs/results/experiment0/` içindeki tarihî çıktılara
> dokunulmadı (27 dosyanın SHA-256 değerleri doğrulandı).

---

## 1. Neyin düzeltildiği

Sprint 5 §7.2'deki **"B1 (dilim) kapsaması"** sütunu (A 0,6038 · B 0,5980 ·
C 0,5778 · D 0,5773) ve "gerçek konumun %40–42'si serving hücrenin ±32,5°'lik
diliminin dışındadır" tespiti, **yazıldığı anda doğruydu**.

O dönemde analiz motoru aday arama bölgesini fiziksel 3 dB hüzme genişliğiyle
sınırlıyordu (T-E03-03). Yani şu iki şey **aynı** sayıydı:

- fiziksel anten hüzme genişliği = 65°
- analizin aday arama açıklığı = 65°

Bu özdeşlik altında "gerçek konum dilim içinde mi?" sorusu, kapsamanın gerçek
teorik tavanını veriyordu. Sprint 5'in teşhisi bu yüzden geçerliydi ve ADR-36
ile ADR-39'un gerekçesini oluşturdu.

## 2. ADR-36 özdeşliği kaldırdı, tanılama güncellenmedi

ADR-36 iki kavramı ayırdı:

| Kavram | Değer | Ne belirler |
|---|---|---|
| `BeamWidthDeg` | 65° | Anten deseni: `w_ang` ve B1 taban çizgisi |
| `SearchWidthDeg` | 180° | Hangi ızgara hücrelerinin **aday** olacağı |

`Diagnose()` fonksiyonu güncellenmedi ve üst sınırı 65° ile ölçmeye devam
etti. Sonuç, Faz 2.3 entegrasyon koşumunda görüldü:

```
kapsama 0,9385  >  "üst sınır" 0,6231
```

Yani sayı artık bir üst sınır değildi — ölçülen kapsama onu meşru biçimde
aşıyordu. Bu, tam olarak ADR-36'nın karıştırılmaması gerektiğini söylediği iki
açının karıştırılmasıydı.

## 3. Yeni tanım

Üst sınır artık **arama bölgesinden** ve ızgara ayrıklaştırmasından
hesaplanıyor: kütle yalnızca ızgara hücrelerinde tanımlı olduğundan,
kapsamanın gerçek tavanı "gerçek konumun ızgara hücresi aday bölgede mi?"
sorusunun yanıtıdır.

| Metrik | Dayanak | Kullanımı |
|---|---|---|
| `SearchRegionRatio` / `UpperBound()` | `SearchWidthDeg` + ızgara | λ kalibrasyonunun teorik erişilebilirliği |
| `SearchRegionGeomRatio` | `SearchWidthDeg`, geometrik | Ayrıklaştırma kaybının ölçümü |
| `InBeamRatio` | `BeamWidthDeg`, geometrik | **Yalnızca** fiziksel anten yönlülüğü tanısı |
| `InBeamRegionRatio` | `BeamWidthDeg` + ızgara | Hüzme tanısının ızgara karşılığı |

Her tanı çıktısı artık `SearchWidthDeg`, `BeamWidthDeg`, `SearchRegionRatio`,
`InBeamRatio` ve `UpperBoundBasis` alanlarını birlikte yazar: bir okuyucunun
sayının hangi tanıma dayandığını tahmin etmesi gerekmez.

## 4. Sprint 5 sayıları nasıl korundu

Eski alanlar **anlamlarını koruyarak** kullanım dışı bırakıldı (deprecated):

```
WedgeRatio()   == InBeamRatio()        (hüzme tabanlı, geometrik)
RegionRatio()  == InBeamRegionRatio()  (hüzme tabanlı, ızgara)
```

Aynı adı yeni bir anlamla kullanmak, Sprint 5'in tablolarıyla
karşılaştırılabilirliği sessizce yok ederdi. Bu yüzden `WedgeRatio` hâlâ
Sprint 5'in ölçtüğü şeyi ölçüyor — **ama artık bir üst sınır olarak
sunulmuyor.** Bir birim testi (`TestDiagnose_DeprecatedFieldsKeepHistoricalMeaning`)
bu özdeşliği kalıcı olarak sınıyor.

`SearchWidthDeg == BeamWidthDeg` olduğunda (yani Sprint 5'in yapılandırması)
yeni `SearchRegionRatio`, eski ızgara tabanlı hüzme oranıyla **çakışır**: yeni
tanım eskisini özel durum olarak içeriyor. Bu da ayrı bir testle sınanıyor
(65°/65° alt durumu).

## 5. Sprint 5 sonucunun durumu

§8'deki K1 satırı **değişmedi**:

- Sprint 5 itibarıyla K1 tutmadı (0,52–0,58) ve nedeni ölçüldü.
- 2026-09-02'de ADR-36 + ADR-39 ile çözüldü (0,9096–0,9394).

Bu not o sonucu değiştirmiyor. Değişen tek şey, **tanılama fonksiyonunun**
ADR-36 sonrası doğru açıyı kullanmasıdır. Sprint 5'in teşhisi — "açığın
tamamı arama bölgesinin kendisinden geliyor" — yeni metrikle de aynı sonucu
verir; nitekim bölgenin genişletilmesi K1'i çözdü.

## 6. Veri kaybı kaydı: `adr39_scenarios.csv`

Faz 2.3 devir denetiminde tespit edildi ve burada kalıcı olarak kaydedilir:

`docs/results/experiment0/adr39_scenarios.csv` dosyasının **2 Eylül 2026
tarihli orijinal sürümü kaybedilmiştir.** `tests/experiment` paketi
çıktılarını `os.Create` ile aynı dizine yazıyordu; 10 Aralık 2026 11:39'da
koşturulan bir `go test ./...` komutu dosyayı yeniden üretti. Dizin git
tarafından izlenmediği ve yedek arşivler 11:55'te alındığı için orijinal geri
getirilemedi.

- Dosyanın **mevcut durumu korunuyor**; yapay olarak yeniden oluşturulmadı.
- Dizindeki diğer 26 dosya etkilenmedi (koşum onlara ulaşmadan zaman aşımına
  uğradı); SHA-256 değerleri doğrulanmıştır.
- Tekrarın önlenmesi: `tests/experiment` artık `//go:build experiment` tag'i
  taşıyor (varsayılan `go test ./...` kapsamı dışında) ve çıktı hedefi
  `HTS_EXPERIMENT_OUT_DIR` ile yönlendirilebiliyor.

## 7. Kanıt

| Test | Ne kanıtlar |
|---|---|
| `TestDiagnose_UpperBoundFollowsSearchWidth` | 180/65 · 120/65 · 65/65 — üst sınır arama açıklığıyla değişir, monoton |
| `TestDiagnose_BeamWidthDoesNotMoveUpperBound` | Hüzme 65°→30°: `InBeamRatio` düşer, `UpperBound` **sabit** |
| `TestDiagnose_SearchWidthMovesSearchRegionRatio` | Arama 180°→90°: oran düşer, `InBeamRatio` **sabit** |
| `TestDiagnose_DeprecatedFieldsKeepHistoricalMeaning` | Eski alanlar anlamını korur ve üst sınır olarak sunulmaz |
| `TestDiagnose_UndefinedSearchWidthFallsBackVisibly` | `search_width_deg` tanımsızsa geri düşüş raporda **görünür** |
| `TestValidation_LambdaPilotSweep` | Üretim yapılandırmasında kapsama ≤ üst sınır |
