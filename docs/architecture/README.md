# HTS-KGA — Mimari Özet

Bu belge güncel mimariyi, veri akışını ve M0–M3 modellerini özetler. Kararların
gerekçeleri [ADR dizinindedir](adr/README.md).

## 1. Veri akışı

Kısa zincir:

```
Simulator → Kafka → Persister → PostgreSQL → Integrity → Analysis → Validation → Results
```

Gerçekte bazı adımlar paralel çalışır. Üç tüketici aynı Kafka topic'ini
birbirinden bağımsız okur:

```
Simulator ─► Kafka hts.records ─┬─► Persister (records) ───► PostgreSQL hts_records
                                ├─► Integrity, akış fazı ──► integrity_findings (kural 1, 3)
                                └─► Analysis Engine ───────► estimates (B0, B1, M)

Simulator ─► Kafka hts.groundtruth ─► Persister (ground truth) ─► PostgreSQL ground_truth

hts_records ───────────────► Integrity, toplu faz ─► integrity_findings (kural 2, 5)
estimates + ground_truth ──► Validation ───────────► metrics, integrity_metrics
hts_records + ground_truth ► Experiment (M0–M3) ───► CSV / JSON (nihai sonuçlar)

estimates, findings, metrics ─► API Gateway ─► Leaflet haritası
```

`scripts/run-scenario.sh` adımları şu sırayla çalıştırır:

| # | Adım | Bileşen | Not |
|---|---|---|---|
| 1 | Simülasyon | `cmd/simulator` | Kayıtları ve gerçek konumu **ayrı** topic'lere yazar |
| 2 | Kalıcılaştırma + bütünlük akış fazı | `cmd/persister` × 2, `cmd/integrity` | Üç süreç paralel |
| 3 | Bütünlük toplu fazı | `cmd/integrity` | Bütün kayıtlar yazıldıktan sonra |
| 4 | Analiz | `cmd/analysis-engine` | Kafka'dan okur, hücre envanterini Redis'ten alır |
| 5 | Ölçüm | `cmd/validation` | Gerçek konumu okuyabilen tek analiz sonrası adım |
| 6 | Bütünlük denetimi | `verify_integrity(run_id)` | 6 SQL denetimi |

Nihai deneylerin M0–M3 karşılaştırması ayrı bir adımdır: `cmd/experiment`
kayıtları PostgreSQL'den okur, λ'yı yalnız CAL abonelerinde kalibre eder ve VAL
abonelerinde ölçer. Sonuç `estimates` tablosuna değil, dosyalara yazılır
([ADR-42](adr/ADR-42-model-ablation-variants.md)).

## 2. Kör test

Tahmin üreten kod gerçek konumu görürse ölçüm değersizdir. Bunu dört katman engeller:

1. **Kafka ACL:** analiz ve bütünlük servisleri `hts.groundtruth` topic'ini okuyamaz.
2. **PostgreSQL rolü:** aynı servislerin `ground_truth` tablosunda yetkisi yoktur.
   Servisler yönetici hesabıyla başlamayı reddeder (ADR-41).
3. **Veri modeli:** manipülasyon etiketi kaydın kendisinde bulunmaz.
4. **İçe alma grafiği:** analiz kodu simülatör paketlerini import edemez; test ile denetlenir.

Kör test bilgi sızıntısını önler, ama **model ortaklığını** önlemez: simülatör ve
tahmin motoru aynı `internal/rf` ve `pkg/ta` paketlerini kullanır. Sonuçların
iyimser olmasının nedeni budur (§4).

## 3. M0–M3 modelleri

Model, hizmet veren sektörün çevresindeki 180°'lik arama bölgesini küçük
hücrelere böler (kentselde 50 m, kırsalda 150 m) ve her hücreye bir olasılık verir:

```
P(p)  ∝  w_geo(p) × w_TA(p) × w_radyo(p)
```

| Model | w_geo | w_TA | w_radyo | Sade anlatım |
|---|:-:|:-:|:-:|---|
| **M0** | ✓ | | | "Abone bu sektörün baktığı yönde, menzil içinde." Her yer eşit olasılıklı |
| **M1** | ✓ | ✓ | | Ek olarak: "İstasyona uzaklığı şu halkanın içinde." |
| **M2** | ✓ | | ✓ | Ek olarak: "Bu noktada en güçlü sinyal gerçekten bu hücreden gelir miydi?" |
| **M3** | ✓ | ✓ | ✓ | Üçü birden |

- **w_geo = 1.** Bölge içinde tekbiçimlidir.
- **w_TA**, ızgara hücresinin TA halkasıyla örtüşen alan oranıdır (0–1). LTE'de
  bir TA adımı 78,12 m'dir (ADR-18).
- **w_radyo** iki olasılığın çarpımıdır: sinyalin alım eşiğini aşması ve en güçlü
  komşuyu geçmesi. Yol kaybı 3GPP TR 38.901'den gelir. Belirsizlik
  `σ_eff = λ · σ_nominal` ile ölçeklenir.
- **λ kalibrasyonu** yalnız M2 ve M3'te vardır. CAL abonelerinde %90'lık bölge
  gerçekten yaklaşık %90 kapsayacak biçimde seçilir (0,90 ± 0,005). M0 ve M1'de
  ayarlanacak radyo belirsizliği yoktur.
- **Güven bölgesi**, en olası hücrelerden başlanarak toplam olasılık %50, %90 veya
  %95 olana kadar seçilen hücrelerdir (HPD).

Canlı ardışık düzenin `M` yöntemi M3'ün formülünü sabit λ = 1,046875 ile kullanır.
B0 (tam daire) ve B1 (65° sektör dilimi) ayrı taban çizgileridir; M0 ile aynı şey
değildir.

## 4. Mimariden gelen sınırlar

- **Ortak radyo modeli:** `internal/rf` hem üretimde hem tahminde kullanılır (ADR-20).
  Simülatör rastgele gölgeleme ve LOS ekler; formüller aynıdır.
- **Gürültüsüz TA:** üretim ve tahmin aynı `pkg/ta`'yı kullanır.
- **Hatasız envanter:** hücre konumu, azimutu ve gücü tam doğru bilinir.
- **Kafka verisi konteyner katmanındadır**, adlandırılmış volume'da değildir.
  Konteyner yeniden oluşturulursa topic'ler silinir. Kalıcı kayıt PostgreSQL'dedir.

Etkileri: [`FINAL_RESULTS.md` §8](../results/small-final/FINAL_RESULTS.md).
