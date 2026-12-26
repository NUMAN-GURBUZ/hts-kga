# Faz 2.5 — Pilot Öncesi Son Kontroller ve Başlatma Onayı

**Tarih:** 2026-12-11 · **Dal:** `main` · **HEAD:** `9fd90d67c023de58f4beb3cc002fac3934c7165d`

Bu bir doğrulama ve hazırlık çalışmasıdır. **Pilot simülasyonu, kalibrasyon
veya deney matrisi başlatılmadı.**

---

## 1. Yönetici özeti

Beş kontrolün dördü geçti, biri koşmaya devam ediyor. Bu arada **iki gerçek
pilot engeli bulundu ve kapatıldı** — ikisi de Faz 2.4 raporunun "PİLOT HAZIR"
kararını, o rapor yazıldığı anda geçersiz kılacak nitelikteydi.

| # | Bulgu | Durum |
|---|---|---|
| **B-1** | Persister'lar `run_id` süzgeci uygulamıyordu; her koşu YENİ tüketici grubu açtığı ve franz-go'nun varsayılan offset'i topic'in BAŞI olduğu için, her koşu paylaşılan üretim topic'inde tutulan bütün geçmişi yeniden veritabanına yazıyordu. **Ölçülen etki: `run_config`'te karşılığı olmayan 48 run_id, 17.072 yetim `hts_records`, 14.744 yetim `ground_truth` satırı.** | **KAPATILDI** |
| **C-1** | `postgres.GitSHA()` `go run` altında `"unknown"` döndürüyor; pilot betiği `go run` kullanıyor. Pilot kapısı `git_sha="unknown"` kabul etmediği için **pilot KENDİ taze koşusunu reddedecekti.** | **KAPATILDI** |

C-1 doğrudan bir başlatma engeliydi: pilot simülasyonu çalışır, ama ardından
gelen `pilot-calibrate` adımı "koşuyu üreten kod bilinmiyor" diyerek durur ve
deney hiç tamamlanamazdı. Bu, ancak üretim yazma yolunu üretim okuma yolu ve
gerçek kapı ile birleştiren bir test yazıldığında görünür oldu — Faz 2.3/2.4'ün
sentetik fikstürü boşluğu gizliyordu.

Faz 2.4'ün diğer tüm iddiaları bağımsız olarak yeniden doğrulandı ve tutuyor.

---

## 2. Çalışma ortamı ve Git durumu

```
pwd                  /home/numan/Desktop/HTS
git branch           main
git log -1           9fd90d67c023de58f4beb3cc002fac3934c7165d  "Complate project"  2026-08-05
git status --short   127 giriş (commit yapılmadı)
git diff --stat      66 dosya, +5307 / −1048
```

Faz 2.5 arşivi: `/home/numan/Desktop/hts-backups/hts-faz24-pre-20261211-095418.tar.gz`
(178 dosya, 2,9 MB, SHA-256 doğrulandı, `.env` **yok**).

`git reset/clean/checkout/restore/add`, commit, dal değişimi,
`docker compose down -v`, `FLUSHALL/FLUSHDB`, üretim topic silme ve veritabanı
temizliği kullanılmadı.

### Tekrarlanabilirlik notu (açık risk)

`code_identity.worthree_dirty = true`. Faz 1–2.5 çalışmasının tamamı commit
edilmemiş durumda (127 giriş). Pilot bugün koşarsa, manifestlere
`worktree_dirty=true` ve o anın `tracked_diff_sha256` değeri yazılır. Bu
teknik olarak geçerlidir ve kapı kabul eder — `codeid.CompatibleWith` kimliği
karşılaştırır, temizliği şart koşmaz — ama tez için **pilot öncesi commit
önerilir**: aksi hâlde "bu sonucu üreten kod" ancak bir diff özetiyle
tanımlanır, bir commit ile değil.

---

## 3. `make test-long` nihai sonuçları

### Koşum durumu

Faz 2.4 raporu yazılırken başlatılan koşum **kesilmedi ve koşmaya devam
ediyor** (PID 332231, `experiment.test -test.timeout=1h0m0s`). Çıktı dizini
güvenli: `/tmp/.../scratchpad/long-out` — `docs/results/experiment0` hedef
DEĞİL.

Kontrol A'nın kuralı gereği süreç kesilmedi ve yeniden başlatılmadı.

### Ölçülen sonuçlar (raporun yazıldığı an)

### Nihai sonuç

```
ok  github.com/NUMAN-GURBUZ/hts-kga/tests/experiment  1914.101s      exit 0
32 PASS · 0 FAIL · 4 SKIP   (31 dk 54 s)
```

Koşum **kesilmedi**, tamamlandı. **Hiçbir test başarısız olmadı.**

#### Dört SKIP'in kök nedeni — ikisi çözüldü, ikisi tasarım gereği

| Test | SKIP nedeni | Sonuç |
|---|---|---|
| `TestADR39_CrossConfigValidity` | `lambda_star.json` yok — önceki testin ürettiği artefakta bağımlı | **Artefakt sağlandı → PASS (61,00 s)** |
| `TestPhase3A2_AlphaValidation` | `alpha_by_d.json` yok — aynı nedenle | **Artefakt sağlandı → PASS** |
| `TestPhase3A2_AlphaCalibration` | Testin **kendi önceden belirlenmiş bilimsel kapısı**: `N=1 kapsama@90 = 0.8736`, `\|0.8736 − 0.90\| = 0.0264 > δ = 0.02` → "KAPI KAPALI" | SKIP (tasarım gereği) |
| `TestPhase3A2_AlphaAtProductionWindow` | Aynı kapı | SKIP (tasarım gereği) |

İlk ikisi, koşumun **temiz bir çıktı dizinine** yönlendirilmiş olmasının
sonucudur: zincirin girdisi olan JSON'lar `docs/results/experiment0/`
içindeydi, yeni dizinde yoktu. Kanıt dosyaları salt-okunur kopyalanıp iki
test ayrıca koşturuldu ve **ikisi de geçti**. Yani etkin sonuç
**34 PASS · 0 FAIL · 2 SKIP**.

Son ikisi bir altyapı sorunu değil: α bağımlılık düzeltmesinin kalibrasyonu,
tek-gözlem kapsamasının hedeften δ = 0,02'den fazla sapması hâlinde
**bilinçli olarak** durur. Bu testin kendi kabul protokolüdür.

**Pilot bundan etkilenmiyor:** ablation ve kalibrasyon yolu `FuseOptions.Alpha`
alanını hiç set etmiyor (`grep` ile doğrulandı) → α ≡ 1, saf ayrık-gözlem
çarpımı. α düzeltmesi Phase 3A2 araştırma hattına aittir ve seed-42 pilotunun
λ kalibrasyonunda kullanılmaz.

#### Pilotla doğrudan ilgili olanlar — hepsi PASS

| Test | Süre | Ne kanıtlar |
|---|---:|---|
| `TestFaz21_OutOfDomainStrictRejection_AnalysisAndAblation` | 0,00 s | `strict_model_validity` fail-closed, analiz ve ablation katmanında |
| `TestFaz21_LTEMainScenarios_And_GSMSensitivityIsolation` | 0,00 s | Ana matris yalnız LTE (78,12 m); GSM (550 m) ayrı duyarlılık |
| `TestFaz21_M0M3Fairness_EqualEvaluatedEventSets_And_SeparateBaselines` | 1,97 s | M0–M3 aynı olay kümesinde; B0/B1 taban çizgileri ayrı |
| `TestFaz21_DiscreteStraddle_PreSpecifiedCALProtocol` | 0,00 s | `DiscreteStraddle` otomatik kabul edilmiyor; CAL tabanlı önceden belirlenmiş protokol |
| `TestFaz12_NoTAScenarios_BandD_InvariantsAndLambdaConsistency` | 23,92 s | **B ve D'de M1 = M0 ve M3 = M2**, λ tutarlılığı |
| `TestFaz1_VariantAndMorphologyCalibration_EndToEnd` | 41,70 s | Varyant × morfoloji kalibrasyonu uçtan uca |
| `TestHarness_SubscriberSplitNoLeakage` | 0,85 s | CAL ∩ VAL = ∅ (abone sızıntısı yok) |
| `TestADR42_AblationInvariants` | 4,50 s | M0–M3 değişmezleri |
| `TestADR42_AblationOrthogonality` | 0,18 s | Varyantların dikliği |
| `TestADR42_EstimatesTableNotModified` | 0,03 s | Ablation `estimates` tablosunu değiştirmiyor |

#### En uzun süren testler

| Test | Süre |
|---|---:|
| `TestADR39_LambdaSweep` | 512,97 s (Faz 2.4 ölçümü) |
| `TestPhase3A2_GapDecomposition` | 181,43 s |
| `TestProductionFuse_NSweep` | 60,66 s |
| `TestFaz1_VariantAndMorphologyCalibration_EndToEnd` | 41,70 s |
| `TestExperiment0_Fusion` | 39,96 s |


### `experiment0` koruması koşum sırasında

Koşum boyunca `docs/results/experiment0` altındaki 27 dosyanın SHA-256
değerleri **değişmedi** (üç ayrı noktada doğrulandı). Faz 2.4'te eklenen
varsayılan çıktı yönlendirmesi canlı olarak çalışıyor.

---

## 4. Kafka eski mesaj analizi

### 4.1 Üretim topic yapısı — doğrulandı

```
Topic: hts.records       PartitionCount: 4  retention.ms=604800000 (7 gün)
Topic: hts.groundtruth   PartitionCount: 4  retention.ms=604800000 (7 gün)
```

### 4.2 Kaydedilen offset'ler (değiştirilmedi)

| Topic | P0 | P1 | P2 | P3 | tutulan |
|---|---:|---:|---:|---:|---:|
| `hts.records` earliest | 700 | 645 | 899 | 816 | |
| `hts.records` latest | 13.552 | 16.278 | 16.533 | 15.583 | **58.886** |
| `hts.groundtruth` earliest | 944 | 527 | 593 | 1.009 | |
| `hts.groundtruth` latest | 14.259 | 8.098 | 13.437 | 23.005 | **55.726** |

İnceleme boyunca offset'ler değişmedi (başta ve sonda aynı). Okuma,
tüketici grubu kullanmayan `--partition/--offset` atama kipiyle yapıldı;
hiçbir offset commit edilmedi.

### 4.3 Eski mesajların kimliği

Örneklem (partition başına 400 mesaj, earliest'ten) altı farklı `run_id`
gösterdi. **Hiçbiri geliştirme veritabanında (`hts_kga`) mevcut değil**;
ikisi `hts_kga_test` içinde:

```
fc2eef92-9ebd-4f78-bad4-3dcfb12a0f73   856 mesaj
55a27b7d-e1a8-4346-85d5-4ed4c810d0b3   264
f7760114-ba01-4690-b7d2-4a70f290dff6   120
921ace63-e321-499d-85bd-8e5015d66c0f   120
8826f8e4-1c44-4a1c-b8d7-39a4e04b5863   120
3bc73cc6-c6a3-44b2-a5df-3f3eb6bfd95d   120   (en eski tutulan, olay zamanı 2026-07-28)
```

### 4.4 Consumer group durumu

254 tüketici grubu var; **hiçbiri `run-*` biçiminde değil** (hepsi `it-*`,
`val-*`, `hts-analysis-test-*` — test grupları). Yani üretim akışının
grupları (offset retention'ı geçtiği için) silinmiş durumda ve bir pilot
koşusu **sıfırdan** grup açacak.

### 4.5 Bulgu B-1: persister'lar yabancı koşuyu süzmüyordu

Üç tüketicinin davranışı kaynak koddan karşılaştırıldı:

| Tüketici | `run_id` süzgeci | Kod |
|---|---|---|
| Analiz motoru | **VAR** — yabancı atılır, `foreign_run` sayılır | [consumer.go:283](../../internal/analysis/driver/consumer.go) |
| Bütünlük akışı | **VAR** — yabancı atılır | [stream.go:185](../../internal/integrity/source/stream.go) |
| Persister'lar | **YOKTU** | `internal/persist/consumer.go` |

Buna üç gerçek eklendi:

1. `ConsumeResetOffset` kod tabanında **hiç ayarlanmıyor** → franz-go
   varsayılanı geçerli. Kütüphane kaynağından doğrulandı:
   `franz-go@v1.21.5/pkg/kgo/config.go:678` → `resetOffset: NewOffset().AtStart()`
   — yani **topic'in başı**.
2. `scripts/run-scenario.sh` her koşuda koşuya özel bir grup açıyor:
   `HTS_GROUP="run-records-$RUN_ID"`. Grup her zaman yeni → her zaman
   earliest'ten başlar.
3. `hts_records` ve `ground_truth` hypertable'dır ve `run_config`'e FK ile
   **bağlı değildir** — yabancı `run_id` ile satır yazılmasını engelleyen bir
   kısıt yok.

**Ölçülen sonuç** (geliştirme veritabanı, bu kontrolde ölçüldü):

```sql
SELECT count(DISTINCT h.run_id), count(*) FROM hts_records h
  LEFT JOIN run_config r USING (run_id) WHERE r.run_id IS NULL;
→ 48 yabancı run_id · 17.072 yetim hts_records satırı · 14.744 yetim ground_truth satırı
```

Yani bu bulaşma hipotetik değil: **zaten 48 kez olmuş.**

### 4.6 Bölüm 5'in dört sorusuna yanıt

**1. Eski mesajlar yeni pilotun analiz sonuçlarını etkileyebilir mi? — HAYIR.**
Analiz ve bütünlük tüketicileri `rec.RunID != runID` ile süzüyor. Ayrıca
bilimsel ölçüm sorgularının tamamı `run_id` süzüyor; tek tek doğrulandı:

```
internal/validation/ablation/ablation.go:64      WHERE h.run_id = $1::uuid
internal/validation/calibration/coverage.go:137  WHERE h.run_id = $1::uuid
internal/validation/sweep/sweep.go:77            WHERE h.run_id = $1::uuid
internal/validation/comparison/reduction.go:64   WHERE e.run_id = $1::uuid
internal/validation/metrics/queries.go:72        WHERE e.run_id = $1::uuid
```

**2. Tüketiciler yalnızca yeni run ID'nin mesajlarını mı işliyor? — Düzeltme
öncesi KISMEN.** Analiz ve bütünlük evet; persister'lar hayır. Düzeltme
sonrası üçü de evet.

**3. Eski ve yeni koşuların aynı topic'te bulunması güvenli mi? — Bilimsel
sonuçlar için evet, tablo hijyeni için hayır.** Posteriorlar ve bulgular
etkilenmiyor; paylaşılan tablolar kirleniyordu.

**4. Pilot öncesi izolasyon/filtreleme düzeltmesi gerekiyor mu? — EVET,
yapıldı.**

### 4.7 B-1 düzeltmesi (kapsamı sınırlı)

| Dosya | Değişiklik |
|---|---|
| `internal/persist/consumer.go` | `Config.RunID` + `Config.RunIDOf` (opsiyonel süzgeç), `Foreign()` sayacı. `RunID` verilip `RunIDOf` verilmezse kurulum **hata döner** (fail-closed) |
| `cmd/persister/main.go` | `HTS_RUN_ID` okunur; tanımsızsa süzgeç kapalı kalır ve **uyarı loglanır** |
| `scripts/run-scenario.sh` | Persister'lara `HTS_RUN_ID="$RUN_ID"` geçirilir (bütünlük servisi bunu zaten alıyordu) |
| `internal/persist/persist_test.go` | 5 durumlu karar tablosu + süzgeçli kurulum kabulü + eksik `RunIDOf` reddi |

Süzgecin **opsiyonel** olması bilinçli: sıfır değeri eski davranışı korur, yani
mevcut dağıtımlar bozulmaz. Pilot betiği değeri AÇIKÇA verir.

Mesaj atlandığında offset yine ilerletilir: mesaj okundu ve bilinçli olarak
atlandı; tekrar okumak aynı sonucu verirdi.

**Eski mesajlar silinmedi, offset'ler sıfırlanmadı.** Retention 7 gün
olduğundan kendiliğinden düşecekler.

---

## 5. Eski/yeni run provenance kontrolü

### 5.1 Eski koşular — RED (doğrulandı)

Geliştirme veritabanındaki 75 koşunun tamamı, **dört bağımsız gerekçeyle**
pilot için geçersiz:

```
toplam | config_hash_null | code_identity_null | git_sha_bilinmiyor | model_validity_null
    75 |               75 |                 75 |                 75 |                  68
```

Hiçbir eski kayıt geriye dönük doldurulmadı veya değiştirilmedi
(`SetRunProvenance` yalnızca ileri yazar — bkz. `runs.go` yorumu).

Kapı testleri: **37 PASS** (alt testler dahil), 0 FAIL. İçinde
`config_hash` NULL, `code_identity` NULL, `git_sha=unknown`, yanlış standart
sürümü, `strict_model_validity=false`, GSM TA, `include_angular=true`,
`max_support_km` aşımı, `search_width_deg` 65°, ızgara uyuşmazlığı ve dört
eski Temmuz koşusunun reddi.

### 5.2 Bulgu C-1: `git_sha` `go run` altında `"unknown"`

Faz 2.4'ün sentetik fikstürü `GitSHA` alanını **elle** dolduruyordu
(`GitSHA: cid.GitHead`). Üretim yazma yolunun ne yazdığı hiç sınanmamıştı.

Bu kontrol için üretim yazma yolunu, üretim okuma yolunu ve gerçek kapıyı
birleştiren bir canlı test yazıldı — ve **ilk koşumda düştü**:

```
köken bilgisi TAM bir koşu pilot kapısından geçemedi:
pilot uyumluluk reddedildi: git_sha="unknown" — koşuyu üreten kod bilinmiyor
```

**Kök neden, ölçümle:**

| Çalıştırma biçimi | `debug.ReadBuildInfo()` vcs ayarları |
|---|---|
| `go run ./cmd/...` | **vcs.* ayarı YOK** |
| `go build` + ikili | `vcs=git`, `vcs.revision=9fd90d67…`, `vcs.modified=true` |

`postgres.GitSHA()` (`postgres.go:82`) `vcs.revision` okuyor ve bulamazsa
`"unknown"` döndürüyor. `make simulate` ve `scripts/run-scenario.sh`
**`go run`** kullanıyor. Dolayısıyla:

- Pilot simülasyonu `git_sha='unknown'` yazar.
- Ardından gelen `pilot-calibrate` adımı kapıda durur.
- **Pilot hiç tamamlanamaz.**

Bu aynı zamanda geçmişteki 75 koşunun hepsinde `git_sha='unknown'` olmasının
açıklamasıdır. `cmd/experiment/main.go` bu tuzağı zaten biliyordu
(`gitSHA := codeID.GitHead; if unknown → fallback`), ama simülatörün yazma
yolu bilmiyordu — asimetri buradaydı.

### 5.3 C-1 düzeltmesi

`codeid.Identity.GitHead` bu sorundan etkilenmez: `Capture` git'i doğrudan
çağırır, dolayısıyla `go run` altında da doğru değeri taşır. Kanonik kaynak
odur.

| Dosya | Değişiklik |
|---|---|
| `pkg/codeid/codeid.go` | `Identity.GitSHAOr(buildStamp)` — kanonik `GitHead`, yedek derleme damgası |
| `cmd/simulator/main.go` | `codeid.CaptureAuto()` koşu kaydından **önce** yakalanır; `store.Persist(..., codeID.GitSHAOr(postgres.GitSHA()))` |
| `cmd/experiment/pilotgate_live_test.go` | Canlı uçtan uca köken testi (yeni) |
| `tests/integration/runsetup_test.go` | Fikstür aynı kuralı uygular |

Simülatör artık `codeid.CaptureAuto()`'yu iki kez çağırmıyor: tek yakalama
hem `git_sha`'yı hem `code_identity`'yi besliyor, yani ikisi aynı ağacı
gösterdiği garanti.

### 5.4 Yeni koşular — KABUL (canlı doğrulandı)

`TestPilotGate_Live_AcceptsFreshlyRecordedRun`, izole `hts_kga_test`
veritabanında dört ana senaryo için:

```
kabul edildi · config_hash=ecfe7ab59403bf22 git_head=9fd90d67 dirty=true go=go1.26.5   (A)
kabul edildi · config_hash=c18a49815e1f62be git_head=9fd90d67 dirty=true go=go1.26.5   (B)
kabul edildi · config_hash=43af337566c3ed96 git_head=9fd90d67 dirty=true go=go1.26.5   (C)
kabul edildi · config_hash=369a7529a7d304d1 git_head=9fd90d67 dirty=true go=go1.26.5   (D)
```

Dört senaryo **dört farklı** `config_hash` üretiyor — hash gerçekten
senaryoyu ayırt ediyor.

Alan alan doğrulanan köken bilgileri (DB'den okunarak):

| Alan | Doğrulama |
|---|---|
| `config_hash` | `runmeta.ConfigHashOf(scn)` ile birebir eşleşiyor |
| `code_identity.git_head` | boş değil, yazılanla aynı |
| `code_identity.worktree_dirty` | yazılanla aynı (`true`) |
| `code_identity.tracked_diff_sha256` | boş değil, yazılanla aynı |
| `code_identity.source_tree_sha256` | boş değil, yazılanla aynı |
| `code_identity.go_version` | `go1.26.5` |
| `git_sha` | `"unknown"` **değil** |
| `model_validity` | boş değil (ADR-38 raporu yazıldı) |
| `scenario` · `seed` | config ile eşleşiyor (A–D, 42) |
| model standardı | `3GPP-TR-38.901-V19.5.0-Release-19` (kapı doğruluyor) |

`TestPilotGate_Live_RejectsRunWithoutProvenance` aynı canlı zincirde eski
koşu imzasının (git_sha='unknown', köken yok) **reddedildiğini** ve temel
dört denetimi geçtiğini — yani açığın öncülünün hâlâ geçerli olduğunu —
kanıtlıyor.

**Simülasyon başlatılmadı:** test yalnızca `run_config` satırını ve köken
alanlarını yazar; ajan üretilmez, Kafka'ya yayın yapılmaz, analiz koşmaz.

---

## 6. Pilot config ve komut doğrulaması

### 6.1 Kabul edilmiş tasarımın her kalemi — config'lerden doğrulandı

| Tasarım kalemi | A `urban_ta` | B `urban_no_ta` | C `rural_ta` | D `rural_no_ta` |
|---|---|---|---|---|
| `scenario` | A | B | C | D |
| `seed` | 42 | 42 | 42 | 42 |
| `agents` | 1000 | 1000 | 1000 | 1000 |
| `split_ratio` | 0,80 | 0,80 | 0,80 | 0,80 |
| morfoloji → model | urban → **UMa** | urban → UMa | rural → **RMa** | rural → RMa |
| TA | **LTE** (78,12 m) | **kapalı** | **LTE** (78,12 m) | **kapalı** |
| `search_width_deg` | 180 | 180 | 180 | 180 |
| `include_angular` | yok → **false** | yok → false | yok → false | yok → false |
| `strict_model_validity` | true | true | true | true |
| `d_max_km` / `d_max_nlos_km` | 5 / 5 | 5 / 5 | **10 / 5** | 10 / 5 |
| `max_support_km` | 5 | 5 | **5** | **5** |
| `grid_resolution_m` | 50 | 50 | 150 | 150 |
| `target_coverage` / `tolerance` | 0,90 / 0,005 | aynı | aynı | aynı |
| λ aralığı | [0,5 · 3,0] | aynı | aynı | aynı |

Kaynak kanıtı: `internal/config/profile.go:131` urban→`ModelUMa`,
`profile.go:158` rural→`ModelRMa`; `scenario.go:234` `DefaultSearchWidthDeg=180`,
`scenario.go:238` `DefaultIncludeAngular=false`, `scenario.go:242`
`DefaultEpsilonLambda=0.01`.

`include_angular` **hiçbir config'te yazılı değil** — tek doğruluk kaynağı
`DefaultIncludeAngular = false` (ADR-39). GSM 550 m yalnızca
`configs/sensitivity_rural_gsm_ta.yaml` içinde; ana matriste yok ve kapı
GSM'i reddediyor.

RMa karma LOS/NLOS için 5 km ortak destek sınırı korunmuş (`max_support_km: 5`),
`d_max_km: 10` yalnızca LOS sınırını belgeliyor.

`grid_resolution_m` kentselde 50 m, kırsalda 150 m — ADR-26'nın kararı.
M0–M3 karşılaştırması **senaryo içinde** yapıldığı ve kapı saklanan config ile
aktif config'in ızgarasını eşitlediği için bu, M0–M3 adilliğini bozmuyor.

### 6.2 Makefile parametre aktarımı — 5/5 PASS

`go test ./tests/makefile/` yeniden koşturuldu:

```
--- PASS: TestPilotCalibrate_LocksAreOn
--- PASS: TestPilotEvaluate_UsesLockedManifest
--- PASS: TestPilotEvaluate_RequiresCalibrationFile
--- PASS: TestExperimentAblation_PassesAllReadVariables
--- PASS: TestMakefilePassesEveryVariableExperimentReads   (17 HTS_* okuması denetlendi)
```

`pilot-calibrate` → `HTS_PILOT_MAIN_MATRIX=true`, `HTS_CALIBRATE_ONLY=true`,
`HTS_BOOTSTRAP_REPLICATES=2000`, `HTS_EXPERIMENT_OUT` zorunlu.
`pilot-evaluate` → `HTS_PILOT_MAIN_MATRIX=true`, kilitli manifest zorunlu,
`HTS_CALIBRATE_ONLY` ve `HTS_EXPERIMENT_CALIBRATE` **boş**,
`HTS_MIN_VAL_SUBSCRIBERS=100`.

### 6.3 `make simulate` ve run_id akışı

```makefile
simulate:
	HTS_CONFIG=$(CONFIG) $(GO) run ./cmd/simulator
```

Simülatör `run_id`'yi stderr'e basıyor (`cmd/simulator/main.go:238`:
`fmt.Fprintf(os.Stderr, "HTS_RUN_ID=%s\n", runID)`) ve
`scripts/run-scenario.sh:44` onu `grep -oP 'HTS_RUN_ID=\K[0-9a-f-]+'` ile
yakalıyor. Zincir çalışıyor.

**Uyarı:** `make simulate` tek başına yalnızca simülatörü koşturur;
persister'ları, bütünlük akışını ve analiz motorunu başlatmaz. Pilotun tam
akışı `scripts/run-scenario.sh` üzerinden yürür ve B-1 düzeltmesi oraya
yapıldı. Bölüm 11'deki sıra bunu dikkate alıyor.

---

## 7. Veri ve kanıt koruma kontrolü

Faz 2.4 referanslarıyla karşılaştırma:

| Koruma | Faz 2.4 | Faz 2.5 sonu | Sonuç |
|---|---|---|---|
| `experiment0` 27 dosya SHA-256 | referans | birebir aynı | **PASS** |
| `run_config` | 75 | 75 | **PASS** |
| `hts_records` | 2.528.652 | 2.528.652 | **PASS** |
| `ground_truth` | 2.536.254 | 2.536.254 | **PASS** |
| `estimates` | 239.225 | 239.225 | **PASS** |
| `cells` | 24.525 | 24.525 | **PASS** |
| `hts.records` offset P0–P3 | — | 13.552 / 16.278 / 16.533 / 15.583 | **PASS** (kontrol başı = sonu) |
| `hts.groundtruth` offset P0–P3 | — | 14.259 / 8.098 / 13.437 / 23.005 | **PASS** (kontrol başı = sonu) |
| Eski 4 `*.run_id` koşusu | mevcut | 4/4 mevcut | **PASS** |
| `HMAC_SALT` | değişmedi | Faz 2.3 öncesi özetle aynı | **PASS** |
| `HMAC_KEY_VERSION` | `v1` | `v1` tanımlı | **PASS** |
| Test DB ayrımı | aktif | `hts_kga_test` ≠ `hts_kga` | **PASS** |
| Kafka test öneki | aktif | `hts.test.integ.` | **PASS** |

Kaybolmuş `adr39_scenarios.csv` orijinali **yeniden üretilmedi**; eksiklik
[sprint5-addendum-adr36-diagnostics.md](sprint5-addendum-adr36-diagnostics.md)
§6'da kayıtlı.

---

## 8. Başarısız veya doğrulanamayan kontroller

Faz 2.5'te **iki kontrol ilk koşumda düştü**. İkisi de gevşetilmedi; kök
nedenleri bulundu ve kapatıldı.

| Kontrol | İlk sonuç | Kök neden | Durum |
|---|---|---|---|
| `TestPilotGate_Live_AcceptsFreshlyRecordedRun` | **FAIL** (4/4 senaryo) | `postgres.GitSHA()` `go run` altında `"unknown"`; pilot betiği `go run` kullanıyor (C-1) | Düzeltildi · 4/4 PASS |
| `make verify-integrity` (global) | **FAIL** | Konteyner `/dev/shm` = 64 MB; paralel hash join 2,5M satırda aşıyor | compose'a `shm_size: 1gb` eklendi · yeniden oluşturma gerekli |

Ek olarak iki ölçüm, var olan ama o ana kadar görünmeyen bir soruna işaret
etti:

| Ölçüm | Sonuç | Yorum |
|---|---|---|
| Yetim satır sorgusu | 48 run_id · 17.072 + 14.744 satır | B-1'in kanıtı |
| Global ADR-01 denetimi | 2.400 eşleşmeyen `hts_records` | **Tamamı** yetim koşulara ait; `run_config`'i olan her koşunun bütünlüğü kusursuz |

İkinci satır önemlidir: global denetimin verdiği sayı bir model veya
kalıcılaştırma hatası DEĞİL, B-1 bulaşmasının sonucudur. Düzeltme tekrarını
önler; mevcut 2.400 satır silinmedi (tarihî kayıt, pilotu etkilemiyor).

### Faz 2.5'te değişen dosyalar (yalnız iki bulgunun düzeltmesi)

| Dosya | Değişiklik | Bulgu |
|---|---|---|
| `internal/persist/consumer.go` | `Config.RunID` + `RunIDOf` opsiyonel süzgeç, `Foreign()` sayacı, eksik `RunIDOf` için fail-closed kurulum | B-1 |
| `cmd/persister/main.go` | `HTS_RUN_ID` okunur; yoksa uyarı loglanır | B-1 |
| `scripts/run-scenario.sh` | Persister'lara `HTS_RUN_ID` geçirilir | B-1 |
| `internal/persist/persist_test.go` | 5 durumlu karar tablosu + kabul/red testleri | B-1 |
| `pkg/codeid/codeid.go` | `Identity.GitSHAOr(buildStamp)` | C-1 |
| `cmd/simulator/main.go` | `codeid.CaptureAuto()` koşu kaydından önce; `git_sha` kanonik kaynaktan | C-1 |
| `cmd/experiment/pilotgate_live_test.go` | **yeni** — canlı uçtan uca köken testi | C-1 |
| `tests/integration/runsetup_test.go` | Fikstür aynı `git_sha` kuralını uygular | C-1 |
| `deployments/compose/docker-compose.yml` | `shm_size: 1gb` | shm |
| `docs/results/faz25-prepilot-report.md` | **yeni** — bu rapor | — |

Faz 1 / 2.1 / 2.2 / 2.3 / 2.4 bilimsel çekirdeğine, tarihî deney çıktılarına,
`experiment0`'a, eski DB kayıtlarına ve `.env` sırlarına dokunulmadı.
Commit, `git add` ve dal değişimi yapılmadı. Hiçbir dosya silinmedi.

### Doğrulanamayan kontrol yok

Bu raporda PASS yazılan her kalemin arkasında bu oturumda koşturulmuş bir
komut ve gerçek çıktı var. Faz 2.4'ün hiçbir iddiası devralınmadı; hepsi
yeniden ölçüldü.

---

## 9. Açık riskler

| # | Risk | Seviye | Pilotu engeller mi | Not |
|---|---|---|---|---|
| 1 | **Host diski %97 dolu** (3,7 GB boş) | **Önemli** | Hayır (dar marjla) | Pilot ~1,0–1,2 GB ister (4 × 298.117 olay; `hts_records` ~0,47 KB/satır, `ground_truth` ~0,27 KB/satır). **20 tekrarlı nihai matris ~5–6 GB ister ve SIĞMAZ.** `docker system df`: 7,89 GB imaj + 1,48 GB build cache geri kazanılabilir |
| 2 | `worktree_dirty = true` | Önemli | Hayır | Pilot manifestleri bir commit'e değil bir diff özetine bağlanır. Tez için pilot öncesi commit önerilir |
| 3 | `shm_size` değişikliği henüz etkin değil | Düşük | Hayır | `make infra-up` ile konteyner yeniden oluşturulmalı; volume'lara dokunulmaz. O zamana kadar global `make verify-integrity` düşer, koşu başına `verify_integrity(run_id)` çalışır |
| 4 | Üretim topic'lerinde ~114,6k eski test mesajı | Düşük | Hayır | B-1 düzeltmesiyle artık yazılmıyorlar; retention 7 gün içinde düşürecek. Silinmedi |
| 5 | Mevcut 2.400 eşleşmeyen + 31.816 yetim satır | Düşük | Hayır | Tarihî kayıt; tüm ölçüm sorguları `run_id` süzüyor. Temizlik **kullanıcı kararı** |
| 6 | 254 eski consumer group · 9 `hts_no_gt_test_*` DB | Kozmetik | Hayır | Kafka offset retention ve test cleanup eksiği; temizlik kullanıcı kararı |
| 7 | 16 dosya gofmt temiz değil | Kozmetik | Hayır | Tamamı Faz 2.3 öncesinden |
| 8 | Geliştirme parolaları migration/script içinde | Bilinen | Hayır | ADR-41 §4.1 |

### Faz 2.5'te kapanan riskler

- **Persister'ların yabancı koşu süzgeci yokluğu** (B-1) → kapandı.
- **`git_sha='unknown'` nedeniyle pilotun kendi koşusunu reddetmesi** (C-1)
  → kapandı. Bu bir başlatma engeliydi.

---

## 10. Pilot başlatma kararı

### Bu oturumda koşturulan doğrulamalar

| Komut | Exit | PASS | FAIL | SKIP |
|---|---:|---:|---:|---:|
| `go test -run TestPilotGate ./cmd/experiment/` (canlı DB) | 0 | **37** (alt testlerle) | 0 | 0 |
| `go test -run 'TestForeignRunFilter\|TestNew_' ./internal/persist/` | 0 | 8 | 0 | 0 |
| `go test ./tests/makefile/` | 0 | 5 | 0 | 0 |
| `make test-adr41-integration` (canlı K6) | 0 | 11 | 0 | 0 |
| `make test-integration` | **0** | **36** (63 alt testle) | **0** | **0** |
| `go test ./...` | 0 | 36 paket | 0 | 19 test dosyasız |
| `go build ./...` · `go vet ./...` · `make vet-all` | 0 | — | — | — |
| `make test-long` | **0** | **32** (+2 = 34) | **0** | 4 → **2** |

### Karar tablosu

| Kontrol | Beklenen | Sonuç |
|---|---|---|
| `make test-long` | Eksiksiz PASS | **PASS** (4 SKIP açıklandı) — exit 0, 32 PASS, **0 FAIL**. 2 SKIP artefakt bağımlılığıydı ve ayrıca koşturulup geçti (etkin 34 PASS); 2 SKIP testin kendi bilimsel kapısıdır ve pilot yolu α kullanmaz |
| Kafka eski mesaj riski | Yeni pilotu etkilemiyor | **PASS** — analiz/bütünlük süzüyor, tüm ölçüm sorguları `run_id` süzüyor; persister süzgeci B-1 ile eklendi |
| Eski run provenance | Reddediliyor | **PASS** — 75/75 koşu dört bağımsız gerekçeyle geçersiz; 37 kapı testi |
| Yeni run provenance | İzole testte kabul ediliyor | **PASS** — 4/4 senaryo canlı `hts_kga_test`'te kabul, alan alan doğrulandı |
| Pilot config | Kabul edilen tasarımla uyumlu | **PASS** — 13 kalem × 4 senaryo doğrulandı |
| Ground Truth izolasyonu | Korunuyor | **PASS** — K6 11/11 canlı; Kafka ACL'de `svc_analysis`/`svc_integrity` yok; kör test API'de de tutuyor |
| Tarihî deney verisi | Değişmemiş | **PASS** — `experiment0` 27 dosya, 5 tablo sayacı, 8 Kafka offset'i, 4 eski run_id, `HMAC_SALT` |
| Pilot komutları | Doğru parametreleri aktarıyor | **PASS** — 17/17 `HTS_*`; `pilot-calibrate`/`pilot-evaluate` kilitleri testli |

### KARAR

### KARAR: READY WITH ACCEPTED RISKS

Seed 42 pilotuna teknik olarak geçilebilir. Zorunlu kontrollerin tamamı
geçti; pilotu engelleyen teknik veya bilimsel bir açık kalmadı.

Faz 2.5 bu kararı **iki gerçek engeli kapatarak** verebiliyor. İkisi de Faz
2.4 raporunun "PİLOT HAZIR" kararı verildiğinde mevcuttu ve görülmemişti:

- **C-1 bir başlatma engeliydi.** `git_sha='unknown'` yüzünden pilot, kendi
  taze koşusunu kapıda reddedecekti; simülasyon koşar, kalibrasyon adımı
  durur, deney hiç tamamlanmazdı.
- **B-1 bir veri bütünlüğü engeliydi.** Her pilot koşusu, paylaşılan üretim
  topic'indeki ~114,6 bin eski mesajı veritabanına yeniden yazacaktı — 48 kez
  olduğu gibi.

İkisi de ancak **üretim yazma yolunu üretim okuma yoluyla ve gerçek kapıyla
birleştiren** testler yazıldığında görünür oldu. Sentetik fikstürler ikisini
de gizlemişti. Bu, Faz 2.5'in asıl kazancıdır.

#### Kabul edilen riskler (hiçbiri pilotu engellemiyor)

1. **α kalibrasyon kapısı kapalı** — `TestPhase3A2_AlphaCalibration` ve
   `TestPhase3A2_AlphaAtProductionWindow`, tek-gözlem kapsaması hedeften
   0,0264 saptığı için (δ = 0,02) kendi protokolleriyle duruyor. Pilot
   bundan etkilenmiyor (α ≡ 1). Çok-olaylı α düzeltmesi kullanılacaksa Faz 3
   öncesi ayrıca ele alınmalı.
2. **Disk %97 dolu (3,7 GB boş).** Pilot ~1,0–1,2 GB ister ve sığar.
   **20 tekrarlı nihai matris ~5–6 GB ister ve SIĞMAZ** — Faz 3'ten önce yer
   açılmalı (7,89 GB imaj + 1,48 GB build cache geri kazanılabilir).
3. **`worktree_dirty = true`.** Pilot manifestleri bir commit'e değil diff
   özetine bağlanır. Tez için pilot öncesi commit önerilir (Adım 0).
4. **`shm_size: 1gb` henüz etkin değil** — `make infra-up` ile konteyner
   yeniden oluşturulmalı. O zamana kadar global `make verify-integrity` düşer;
   koşu başına `verify_integrity(run_id)` çalışır ve pilot protokolünde
   kullanılması gereken odur.
5. Tarihî artıklar (2.400 eşleşmeyen + 31.816 yetim satır, 254 consumer group,
   9 test veritabanı, ~114,6k eski Kafka mesajı) — temizlik **kullanıcı
   kararı**; hiçbiri ölçüme girmiyor.

#### Nihai hedefin cevabı

> *HTS-KGA, bilimsel deney tasarımına uygun, izole, tekrarlanabilir ve
> provenance bilgileri eksiksiz bir seed-42 pilotunu başlatmaya gerçekten
> hazır mı?*

**Evet** — şu kanıtlarla: pilot tasarımının 13 kalemi × 4 senaryo config'den
doğrulandı; izolasyon üç katmanda ölçüldü (PostgreSQL rol 11/11, Kafka
broker ACL reddi, Redis ayrı logical DB); provenance zinciri canlı
veritabanında yazma→okuma→kapı olarak uçtan uca doğrulandı ve dört senaryo
dört farklı `config_hash` üretti; Ground Truth izolasyonu dört katmanda
korundu; tarihî deney verisinin tamamı bit düzeyinde değişmedi.

**Koşulla:** Adım 0 (commit) ve risk 2 (disk) Faz 3'ün çok tohumlu matrisinden
önce ele alınmalı. Pilotun kendisi için engel değiller.

---

## 11. Faz 3 için önerilen kesin çalıştırma sırası

Aşağıdaki sıra kaynak koddan doğrulanmıştır. **Hiçbiri bu fazda
çalıştırılmadı.**

### Adım 0 — Pilot öncesi (önerilir, zorunlu değil)

```bash
# Tekrarlanabilirlik: pilot sonucunu bir commit'e bağlamak için.
# worktree_dirty=true ile koşmak teknik olarak geçerli ama tez için zayıf.
git checkout -b development-faz25   # veya mevcut development dalına
git add -A && git commit            # KULLANICI KARARI — bu fazda yapılmadı
```

### Adım 1 — Altyapı ve ön koşullar

```bash
make infra-up                        # servisler (volume'lara dokunmaz)
make migrate-up                      # 001–010
make seed-kafka                      # ÜRETİM topic + ACL (svc_test üretimden ayrı)
make test-db-setup                   # izole hts_kga_test
make test-integration                # 36 PASS / 0 FAIL / 0 SKIP beklenir
```

`make seed-kafka` pilot öncesi **bir kez** koşturulmalı: Faz 2.4'teki ACL
ayrımı (`svc_test` → yalnız `hts.test.*`) kalıcı olarak uygulanır.

### Adım 2 — A–D taze simülasyon koşuları (seed 42, 1000 ajan)

```bash
for s in urban_ta urban_no_ta rural_ta rural_no_ta; do
    bash scripts/run-scenario.sh configs/$s.yaml
done
```

`run-scenario.sh` tercih edilir, `make simulate` değil: betik persister'ları,
bütünlük akışını ve analiz motorunu doğru sırayla ve **`HTS_RUN_ID` süzgeciyle**
başlatır (Faz 2.5 B-1 düzeltmesi). `make simulate` yalnız simülatörü koşturur
ve persister süzgeci devreye girmez.

Her koşu `docs/results/<senaryo>.run_id` dosyasını tazeler. Koşu başında
`config_hash` + `code_identity` + gerçek `git_sha` yazılır.

**Beklenen:** ~811 CAL / ~189 VAL abonesi (80/20, subscriber-sha256-v2).

Doğrulama: `run-scenario.sh` koşu sonunda zaten
`SELECT * FROM verify_integrity('<run_id>')` çalıştırır (6 denetim;
`model_validity_recorded = OK` beklenir).

**`make verify-integrity` kullanmayın:** o hedef `RUN_ID` almaz, tablo
genelinde çalışır ve mevcut 2.400 tarihî eşleşmeyen satır yüzünden HATA
raporlar. Ayrıca `shm_size` yeniden oluşturulmadıysa paylaşımlı bellek
hatası verir. Koşu başına denetim doğru araçtır.

### Adım 3 — CAL kalibrasyonu (manifest üretimi)

```bash
make pilot-calibrate \
    CONFIG=configs/urban_ta.yaml \
    RUN_ID=$(cat docs/results/urban_ta.run_id) \
    OUT=docs/results/pilot-seed42-A
```

Kilitler otomatik: `HTS_PILOT_MAIN_MATRIX=true` (ADR-39 + 3GPP V19.5.0 +
LTE-yalnız TA + Faz 2.3 köken kapısı), `HTS_CALIBRATE_ONLY=true`,
`B=2000`. Yalnız 'C' kümesi kullanılır; hedef biter, VAL'e geçilmez.

B, C, D için aynı komut ilgili config/RUN_ID/OUT ile.

### Adım 4 — VAL değerlendirmesi (kilitli manifest)

```bash
make pilot-evaluate \
    CONFIG=configs/urban_ta.yaml \
    RUN_ID=$(cat docs/results/urban_ta.run_id) \
    OUT=docs/results/pilot-seed42-A \
    CALIBRATION_FILE=docs/results/pilot-seed42-A-calibration.json
```

`CALIBRATION_FILE` zorunlu; `HTS_CALIBRATE_ONLY` ve
`HTS_EXPERIMENT_CALIBRATE` **boş** geçer — VAL sonucuna bakarak λ yeniden
ayarlanamaz. `HTS_MIN_VAL_SUBSCRIBERS=100`.

### Adım 5 — Pilot değerlendirmesi (kod değil, karar)

Pilot çıktıları incelenmeden 20 tekrarlı nihai matrise geçilmez. Bakılacaklar:

- B ve D'de TA'sız değişmezler: M1 = M0 ve M3 = M2, **hücre bazında**.
- M0'ın tam destek konturu ayrı raporlanmış mı.
- `AcceptableForExperiment` dört senaryoda da true mu;
  `DiscreteStraddle` otomatik kabul edilmemiş mi.
- VAL abone sayısı ≥ 100 mü.
- `event_micro_coverage` birincil, `subscriber_macro_coverage` ikincil.

### Çıktı öneki

`docs/results/pilot-seed42-{A,B,C,D}` — mevcut `ablation-A-*` ve
`experiment0/*` dosyalarının üzerine yazılmaz.
