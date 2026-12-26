# Mimari Karar Kayıtları (ADR)

Projede **42 mimari karar** vardır:

- **26'sı bu klasörde ayrı dosyadır:** ADR-01 ve ADR-18–42.
- **16'sı uygulama planının içindedir:** ADR-02–17,
  [`implementation_plan_v3.0.md`](../../../implementation_plan_v3.0.md). Bunlar için
  ayrı dosya yoktur; numaralar atlanmış değildir. ADR-01 hem planda hem burada vardır.

Bir karar sonradan değiştiyse eski metin silinmez, geçersiz olduğu belirtilir.

## Ayrı dosyalar

| ADR | Konu | Durum |
|---|---|---|
| [ADR-01](ADR-01-referential-integrity.md) | Referansiyel Bütünlük (TimescaleDB Kısıtları) | Kabul |
| [ADR-18](ADR-18-radial-weight-ta-window.md) | Radyal Ağırlık ve TA Penceresi | Kabul; `w_ang` kararı ADR-39 ile geçersiz |
| [ADR-19](ADR-19-los-mixture-sigma.md) | LOS Bilgi Asimetrisi ve σ_eff'in Kaynağı | Kabul |
| [ADR-20](ADR-20-deterministic-rf-package.md) | Deterministik RF Paketinin Ayrılması ve Import Kısıtı | Kabul |
| [ADR-21](ADR-21-go-side-polygonization.md) | Poligonlaştırma, Alan Hesabı ve Merkez Tanımı | Kabul |
| [ADR-22](ADR-22-record-persistence.md) | `hts_records` Kalıcılaştırma Mimarisi | Kabul |
| [ADR-23](ADR-23-run-counters-and-completion.md) | Koşu Sayaçları ve Tamamlanma Ölçütü | Kabul |
| [ADR-24](ADR-24-analysis-sampling.md) | Analiz Örneklemesinin Uygulanma Yeri | Kabul |
| [ADR-25](ADR-25-calibration-channel.md) | Kalibrasyonun Bilgi Kanalı ve λ'nın Kaldıraç Sınırı | Kabul |
| [ADR-26](ADR-26-grid-resolution.md) | Izgara Çözünürlüğü ve K8 Parçalanması | Kabul |
| [ADR-27](ADR-27-integrity-execution-model.md) | Bütünlük Tespitinin Çalışma Modeli: Akış + Toplu Melez | Kabul |
| [ADR-28](ADR-28-rule-precedence-single-claim.md) | Kural Motoru: Kanıt Gücü Önceliği ve Tek-Atıf | Kabul |
| [ADR-29](ADR-29-velocity-rule-attribution.md) | Kural 2: Kinematik Tutarlılık, Atıf ve Karar Verilemezlik | Kabul |
| [ADR-30](ADR-30-gap-rule-scope.md) | Kural 4 (Kayıt Boşluğu): Olay Çıpasının İmkânsızlığı ve K7 Kapsamı | Kabul |
| [ADR-31](ADR-31-findings-model-and-measurement.md) | Bulgu Veri Modeli, İdempotanslık ve K7 Ölçüm Sözleşmesi | Kabul |
| [ADR-32](ADR-32-kafka-sasl-authorization.md) | Kafka Kimlik Doğrulama ve Yetkilendirme: Kör Testin 1. Katmanı | Kabul |
| [ADR-33](ADR-33-api-contract-and-kt9.md) | API Sözleşmesi, k=5 Kapsamı ve KT9'un Tanımı | Kabul |
| [ADR-34](ADR-34-sprint8-observability-and-scaling.md) | Sprint 8 Gözlemlenebilirlik Mimarisi, K9/K10 Ölçüm Metodolojisi | Kabul |
| [ADR-35](ADR-35-run-independent-physical-identity.md) | Fiziksel Belirlenirlik İçin Kimlik Run_id'den Bağımsız Olmalı (K10 Kökeni) | Kabul |
| [ADR-36](ADR-36-search-region-width.md) | Arama Bölgesi Genişliği, Fiziksel Hüzme Genişliğinden Ayrılır (K1 Kökeni) | Kabul |
| [ADR-37](ADR-37-dominance-map.md) | Komşu Kısıtı Bölge Merkezinden Değil, Izgara Hücresi Başına Çözülür | Kabul |
| [ADR-38](ADR-38-model-validity-check.md) | Yayılım Modeli Geçerlilik Denetimi Koşu Başında Çalışır ve Kaydedilir | Kabul |
| [ADR-39](ADR-39-angular-double-counting-blocks-calibration.md) | `w_ang` Çifte Sayımı Kalibrasyonu Engelliyor (ADR-18 Kararının Yeniden Ölçümü) | Kabul |
| [ADR-40](ADR-40-multi-event-posterior-fusion.md) | Çok-Olaylı Posterior Birleştirme Motoru | Kabul |
| [ADR-41](ADR-41-runtime-role-assertion.md) | Çalışma Zamanı Rol Doğrulaması ve Ground Truth Yetki Ayrımı | Kabul |
| [ADR-42](ADR-42-model-ablation-variants.md) | M0–M3 Konum Tahmin Yöntem Varyantları ve Kontrollü Bileşen Çıkarma (Ablation) Deneyi | Kabul; §6 ön ölçümdür |

## Uygulama planındaki kararlar

| ADR | Konu | Yer |
|---|---|---|
| ADR-02 | Kalibrasyon hedef fonksiyonu ve algoritması | [satır 67](../../../implementation_plan_v3.0.md#L67) |
| ADR-03 | Komşu hücre kısıtı: olasılıksal türetme | [satır 96](../../../implementation_plan_v3.0.md#L96) |
| ADR-04 | Doğrulamanın toplu iş (batch) olması | [satır 130](../../../implementation_plan_v3.0.md#L130) |
| ADR-05 | Koşu kimliği (`run_id`) | [satır 148](../../../implementation_plan_v3.0.md#L148) |
| ADR-06 | Klasik model çapraz doğrulamasının anlamı | [satır 163](../../../implementation_plan_v3.0.md#L163) |
| ADR-07 | Hex ızgara yönelimi ve koordinat dönüşümü | [satır 181](../../../implementation_plan_v3.0.md#L181) |
| ADR-08 | Kapsama alanı, ajan yerleşimi ve kapsama dışı durum | [satır 214](../../../implementation_plan_v3.0.md#L214) |
| ADR-09 | Manipülasyon enjeksiyon mekanizması | [satır 239](../../../implementation_plan_v3.0.md#L239) |
| ADR-10 | Kütle ağırlıklı merkez | [satır 264](../../../implementation_plan_v3.0.md#L264) |
| ADR-11 | PBT kütüphanesi | [satır 278](../../../implementation_plan_v3.0.md#L278) |
| ADR-12 | API katmanı ve GeoJSON üretimi | [satır 288](../../../implementation_plan_v3.0.md#L288) |
| ADR-13 | Görselleştirme veri hacmi | [satır 304](../../../implementation_plan_v3.0.md#L304) |
| ADR-14 | Analiz örnekleme stratejisi | [satır 316](../../../implementation_plan_v3.0.md#L316) |
| ADR-15 | Denetim izi | [satır 332](../../../implementation_plan_v3.0.md#L332) |
| ADR-16 | Ölçekleme ölçümünün yeri | [satır 356](../../../implementation_plan_v3.0.md#L356) |
| ADR-17 | Senaryo farklarının koda bağlanması | [satır 370](../../../implementation_plan_v3.0.md#L370) |
