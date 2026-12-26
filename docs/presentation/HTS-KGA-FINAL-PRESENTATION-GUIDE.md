# HTS-KGA Final Proje Dökümantasyonu & Sunum Rehberi

> **Proje Adı:** HTS-KGA (Hücresel Trafik Sinyali ile Olasılıksal Konum Güven Alanı Analiz ve Bütünlük Platformu)  
> **Tarih:** 3 Eylül 2026 · **Güncelleme:** 26 Aralık 2026  
> **Doküman Türü:** Final Project Presentation & Technical Brief  
> **Durum:** Nihai deney sonuçlarıyla güncellendi (`docs/results/small-final/FINAL_RESULTS.md`)  
> **Repository:** `github.com/NUMAN-GURBUZ/hts-kga`

---

## İçindekiler

1. [Proje Özeti](#1-proje-özeti)
2. [Kullanılan Teknolojiler ve Araçlar](#2-kullanılan-teknolojiler-ve-araçlar)
3. [Mimari Tasarım](#3-mimari-tasarım)
4. [Proje Çalışma Mantığı (Execution Flow)](#4-proje-çalışma-mantığı-execution-flow)
5. [Simülatör](#5-simülatör)
6. [Radyo Modeli (3GPP TR 38.901)](#6-radyo-modeli-3gpp-tr-38901)
7. [Timing Advance (TA)](#7-timing-advance-ta)
8. [Single Event Analysis](#8-single-event-analysis-tekli-olay-analizi)
9. [Multi-Event Fusion](#9-multi-event-fusion-çoklu-olay-birleştirme)
10. [IncludeAngular Kararı](#10-includeangular--w_ang-kararı)
11. [K1 / K2 / K3 Performans Metrikleri](#11-k1--k2--k3-performans-metrikleri)
12. [Projenin Gelişim Tarihi](#12-projenin-gelişim-tarihi)
13. [Eski Sistem vs Yeni Sistem](#13-eski-sistem-vs-yeni-sistem)
14. [Test ve Doğrulama Altyapısı](#14-test-ve-doğrulama-altyapısı)
15. [Production Architecture ve API Gateway](#15-production-architecture--api-gateway)
16. [Web Arayüzü](#16-web-arayüzü-leaflet-harita)
17. [Gözlemlenebilirlik](#17-gözlemlenebilirlik-observability)
18. [Veritabanı Şeması](#18-veritabanı-şeması-ve-migrationlar)
19. [KVKK ve Gizlilik](#19-kvkk-ve-gizlilik)
20. [Proje İstatistikleri](#20-proje-istatistikleri)
21. [En Güçlü Sonuçlar](#21-en-güçlü-sonuçlar)
22. [Bilimsel Katkı](#22-bilimsel-katkı)
23. [Sınırlamalar ve Gelecek Çalışma](#23-sınırlamalar-ve-gelecek-çalışma)
24. [Projeyi Çalıştırma Rehberi](#24-projeyi-çalıştırma-rehberi)
25. [Makefile Rehberi](#25-makefile-rehberi)
26. [30 Soru ve Cevap](#26-hocanın-sorabileceği-sorular-30-soru--cevap)
27. [5 Dakikada HTS-KGA](#27-5-dakikada-hts-kga)
28. [10 Dakikalık Sunum Planı](#28-10-dakikalık-sunum-planı)
29. [Hocaya Hazır Konuşma Metni](#29-hocaya-hazır-konuşma-metni)

Bu doküman, proje dosyasında `docs/presentation/HTS-KGA-FINAL-PRESENTATION-GUIDE.md` olarak da saklanmaktadır.

---

## 1. Proje Özeti

### Sade (Teknik Olmayan) Açıklama
Bir cep telefonu görüşmesi yapıldığında veya veri kullanıldığında, operatörün sistemlerinde **HTS (Hücresel Trafik Sinyali)** adı verilen bir log kaydı oluşur. Bu kayıt temel olarak şunu söyler:
> *"Şu abone, şu saatte, şu baz istasyonunun şu sektörüne bağlıydı ve sinyal gecikmesi (Timing Advance - TA) şu kadardı."*

* **HTS Kaydı Bize Ne Sağlar?** Abonenin GPS'i kapalı olsa bile şebeke seviyesindeki fiziksel varlık kanıtını verir.
* **Neden Kesin Koordinat Çıkarılamaz?** Baz istasyonları noktasal koordinat ölçmez. Radyo sinyalleri binalardan yansır, tepelerden kıvrılır (shadowing/fading) ve belirli bir açısal dilim ile mesafe halkası içinde yayılır.
* **Projenin Çözdüğü Temel Problem:** HTS kaydından tek bir koordinat noktası tahmin etmek fiziksel olarak hatalıdır. Asıl soru: **"Abone %90 ihtimalle hangi coğrafi sınır içindedir ve bu sınır ne kadar küçültülebilir?"**
* **Nihai Çıktı:** Abonenin bulunabileceği en olası coğrafi bölgeyi gösteren **Olasılık Güven Poligonu (Confidence Polygon)**.
* **Confidence Polygon Kavramı:** Izgara üzerindeki olasılık kütlelerinin en yüksekten en düşüğe sıralanıp kümülatif kütlesi %50, %90, %95'e ulaşan hücrelerin birleştirilmesiyle elde edilen **HPD (Highest Posterior Density)** kontur poligonudur.

### Teknik Açıklama
HTS-KGA, tekli ve çoklu HTS kayıtlarından hareketle 2D coğrafi uzayda bir **Posterior Olasılık Yoğunluk Haritası** hesaplayan ve bu haritadan PostGIS uyumlu MULTIPOLYGON üreten, **5 ana servis ve bir kalıcılaştırıcıdan** oluşan bir analiz platformudur. Bütün sonuçlar simülasyon verisiyle ölçülmüştür.

Posterior formülü:
```
P(p | E) ∝ P_prior(p) · ∏_{o ∈ D(E)} L_o(p)^α(d)
```

---

## 2. Kullanılan Teknolojiler ve Araçlar

### Programlama Dili ve Çalışma Ortamı

| Kategori | Teknoloji | Versiyon | Kullanım Amacı |
| :--- | :--- | :--- | :--- |
| **Programlama Dili** | Go (Golang) | 1.26.5 | Tüm backend servisler, analiz motoru, simülatör |
| **Veritabanı** | PostgreSQL + PostGIS + TimescaleDB | PG 15 + PostGIS 3.4 + TS 2.x | Coğrafi veri saklama, zaman serisi optimizasyonu |
| **Mesaj Kuyruğu** | Apache Kafka (KRaft) | 3.9.0 | Asenkron olay güdümlü iletişim (SASL/SCRAM) |
| **Önbellek** | Redis | 7 (Alpine) | Hücre envanteri önbelleği (LRU 512MB) |
| **İzleme (Metrics)** | Prometheus | v3.4.1 | Metrik toplama, hedef izleme |
| **Gösterge Paneli** | Grafana | 11.6.1 | Metrik görselleştirme, dashboard |
| **Konteynerizasyon** | Docker Compose | v2+ | 5 altyapı servisi orkestrasyonu |
| **API Protokolü** | REST + gRPC | HTTP/1.1 + HTTP/2 | Dış ve iç istemciler |
| **Protobuf** | protoc + Go eklentileri | — | gRPC sözleşme tanımları |
| **Frontend** | Leaflet.js + Vanilla JS/CSS | — | İnteraktif harita görselleştirme |
| **Telemetri** | OpenTelemetry (OTel) | v1.44.0 | Dağıtık izleme (tracing + metrics) |

### Go Bağımlılıkları (Temel)

| Kütüphane | Kullanım Amacı |
| :--- | :--- |
| `github.com/jackc/pgx/v5` | PostgreSQL bağlantısı ve sorguları |
| `github.com/twmb/franz-go` | Kafka producer/consumer (SASL/SCRAM destekli) |
| `github.com/redis/go-redis/v9` | Redis istemcisi (envanter önbelleği) |
| `github.com/google/uuid` | UUID üretimi (event_id, run_id) |
| `github.com/prometheus/client_golang` | Prometheus metrikleri |
| `go.opentelemetry.io/otel/*` | OTel SDK (trace + metric export) |
| `google.golang.org/grpc` | gRPC sunucu/istemci |
| `google.golang.org/protobuf` | Protocol Buffers serileştirme |
| `gopkg.in/yaml.v3` | Senaryo konfigürasyon dosyası okuma |
| `pgregory.net/rapid` | Property-Based Testing (PBT) framework |

### Altyapı Bileşenleri

```
┌──────────────────────────────────────────────────────────┐
│                    Docker Compose                         │
│                                                          │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐   │
│  │  PostgreSQL   │  │    Kafka     │  │    Redis     │   │
│  │  15 + PostGIS │  │  3.9 KRaft  │  │  7 Alpine    │   │
│  │  + TimescaleDB│  │  SASL/SCRAM │  │  LRU 512MB   │   │
│  │  :5432        │  │  :9092      │  │  :6379       │   │
│  └──────────────┘  └──────────────┘  └──────────────┘   │
│                                                          │
│  ┌──────────────┐  ┌──────────────┐                     │
│  │  Prometheus   │  │   Grafana    │                     │
│  │  v3.4.1      │  │   11.6.1    │                     │
│  │  :9090       │  │   :3000     │                     │
│  └──────────────┘  └──────────────┘                     │
└──────────────────────────────────────────────────────────┘
```

---

## 3. Mimari Tasarım

### Servisler ve araçlar

Proje **8 çalıştırılabilir birime** (cmd/) sahiptir: 5 ana servis, kalıcılaştırıcı ve 2 deney aracı.

| # | Servis | Dizin | Görevi | Port |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Simulator** | `cmd/simulator` | 3GPP sentetik HTS kaydı ve Ground Truth üretimi | — |
| 2 | **Analysis Engine** | `cmd/analysis-engine` | Kafka tüketimi, olasılık kütlesi hesabı, fusion | — |
| 3 | **Persister** | `cmd/persister` | `hts_records` ve `ground_truth` kalıcılaştırma | — |
| 4 | **Integrity** | `cmd/integrity` | Bütünlük denetimi (5 kural) — stream ve batch | — |
| 5 | **Gateway** | `cmd/gateway` | REST + gRPC API, web arayüzü servisi | 8080, 50051, 8086 |
| 6 | **Sweep** | `cmd/sweep` | Arama bölgesi parametre süpürmesi (ADR-36) | — |
| 7 | **Validation** | `cmd/validation` | λ kalibrasyonu, F.1-F.4 metrikleri, doğrulama hattı | — |
| 8 | **Experiment** | `cmd/experiment` | M0–M3 model karşılaştırma deneyi (ADR-42); nihai sonuçları üretir | — |

### Paket Yapısı

```
HTS/
├── cmd/                          # 8 çalıştırılabilir birim
│   ├── analysis-engine/          # Kafka consumer → Estimate → Fuse
│   ├── experiment/               # M0–M3 model karşılaştırma deneyi
│   ├── gateway/                  # REST :8080 + gRPC :50051 + health :8086
│   ├── integrity/                # Stream + Batch bütünlük kuralları
│   ├── persister/                # HTS kayıt ve Ground Truth yazımı
│   ├── simulator/                # 3GPP sentetik veri üretimi
│   ├── sweep/                    # Parametre süpürmesi
│   └── validation/               # Kalibrasyon ve doğrulama hattı
│
├── internal/                     # Dışa kapalı iç paketler (10 alt modül)
│   ├── analysis/                 # Analiz motoru çekirdeği (9 alt paket)
│   │   ├── core/                 # estimate.go, fuse.go, contour.go, shape.go
│   │   ├── baseline/             # B0/B1 taban çizgisi geometrileri
│   │   ├── contour/              # Kontur algoritmaları
│   │   ├── density/              # Izgara, yayılım, radial/angular ağırlıklar
│   │   ├── driver/               # Kafka consumer, fusion buffer, engine
│   │   ├── geometry/             # Poligonlaştırma (WKT/GeoJSON dönüşümleri)
│   │   ├── methods/              # Tahmin yöntemleri (B0, B1, M)
│   │   ├── params/               # Envanter ve yapılandırma parametreleri
│   │   └── sampling/             # Örnekleme politikası
│   ├── config/                   # Senaryo ve morfoloji konfigürasyonu
│   ├── gateway/                  # API Gateway (audit, grpcsrv, query, rest)
│   ├── integrity/                # Bütünlük denetimi motoru (detector, source)
│   ├── observability/            # OTel kurulumu, health check
│   ├── persist/                  # Kalıcılaştırma servisi
│   ├── rf/                       # 3GPP radyo frekans modelleri (UMa/UMi/RMa)
│   ├── simulator/                # Simülasyon motoru (agent, event, inventory, radio, run)
│   ├── storage/                  # Veri erişim katmanı (migrations, postgres, redis)
│   └── validation/               # Doğrulama ve kalibrasyon (6 alt paket)
│
├── pkg/                          # Dışa açık paylaşımlı paketler (8 paket)
│   ├── codeid/                   # Kaynak kod kimliği (source_tree_sha256)
│   ├── geo/                      # ENU dönüşüm, axial koordinatlar
│   ├── htswire/                  # Kafka mesaj serileştirme
│   ├── integrityrule/            # Bütünlük kuralı tanımları
│   ├── kafka/                    # Kafka client fabrikası (SASL/SCRAM)
│   ├── privacy/                  # HMAC-SHA256 anonimleştirme
│   ├── split/                    # Topic yönlendirme
│   └── ta/                       # Timing Advance hesaplaması
│
├── proto/hts/v1/                 # gRPC Protobuf sözleşmeleri
├── web/                          # Leaflet.js frontend (HTML + JS + CSS)
├── configs/                      # 10 YAML dosyası
├── scripts/                      # 8 operasyonel bash betiği
├── tests/                        # 6 test kategorisi
├── deployments/                  # Docker Compose + K8s
└── docs/                         # Mimari kararlar, sonuçlar, sunum
    ├── architecture/adr/         # ADR dizini (42 karar; 26'sı ayrı dosyada)
    ├── results/                  # Deney ve koşu sonuçları
    └── presentation/             # Bu doküman
```

### Kör Test (Blind Test) Mimarisi — 4 Katman

| Katman | Mekanizma | Doğrulama |
| :--- | :--- | :--- |
| **K1** | Kafka SASL/SCRAM ACL — `svc_analysis` ve `svc_integrity` rollerinin `hts.groundtruth` topic'ine erişimi engellenir | `make verify-isolation` |
| **K2** | PostgreSQL RLS — `svc_analysis` rolünün `ground_truth` tablosuna erişimi yok | Migration `004_roles.sql` |
| **K3** | Derleme zamanı import graph izolasyonu | `tests/isolation/import_graph_test.go` |
| **K4** | Gateway API — `svc_gateway` rolünün `ground_truth`'a erişimi yok; web arayüzünde gerçek konum katmanı **yoktur** | Migration `007_gateway_role.sql` |

---

## 4. Proje Çalışma Mantığı (Execution Flow)

```
[HTS Record Input]
   │
   ▼
[Kafka Topic: hts.records] (franz-go client, SASL/SCRAM)
   │
   ▼
[Consumer] ── internal/analysis/driver/consumer.go
   │  (OTel span çıkarımı)
   ▼
[Estimate (Single-Event)] ── internal/analysis/core/estimate.go
   │
   ▼
[Probability Mass Grid] ── internal/analysis/density/grid.go
   │
   ├─── [B0/B1 Baseline] ── internal/analysis/baseline/
   ├─── [Kontur (C50/C90/C95)] ── internal/analysis/core/contour.go
   └─── [Shape (5 satır/olay)] ── internal/analysis/core/shape.go
   │
   ▼
[FusionBuffer] ── internal/analysis/driver/fusion.go
   │
   ▼
[Multi-Event Fusion] ── internal/analysis/core/fuse.go
   │
   ▼
[Posterior Grid (Log-Space)]
   │
   ▼
[Polygonization → Confidence Polygon (MULTIPOLYGON)]
   │
   ▼
[Output]
   ├─── [REST :8080] ── 8 endpoint
   ├─── [gRPC :50051]
   ├─── [Health :8086]
   ├─── [Prometheus :2116]
   └─── [PostgreSQL (estimates tablosu)]
```

### Aşama Detayları

1. **HTS Input → Kafka:**
   * `htswire.RecordJSON` paketi SASL/SCRAM ile `hts.records` topic'ine yazılır.
   * Anahtar: `pseudo_msisdn` (HMAC takma adı).

2. **Consumer → Estimate:**
   * Kafka mesajı tüketilir, `core.Record` yapısına dönüştürülür.
   * OTel span bağlamı çıkarılır (dağıtık izleme).

3. **Estimate → Probability Mass:**
   * `w_rad(p) · w_nbr(p)` çarpımı ile hücre bazı kütle hesaplanır ve normalize edilir.
   * Çıktı: `core.Result` (Olasılık kütle haritası + B0, B1, M konturları, 5 geometri).

4. **FusionBuffer → Multi-Event Fusion:**
   * `pseudo_msisdn` ve W=1 saat penceresi bazında kayıtlar gruplanır.
   * Pencere kapanınca `core.Fuse`'a gönderilir.

5. **Multi-Event Fusion (`core.Fuse`) → Posterior:**
   * Deduplication: `(cell_id, ta_value, technology)`.
   * Log-space'de α(d) sönümlendirmeli kütle harmanlanır.

6. **Posterior → Polygonization → Confidence Polygon:**
   * HPD kontur ile C50/C90/C95 GeoJSON/WKT MULTIPOLYGON.

7. **Output / Persistence / API:**
   * `estimates` tablosu + REST/gRPC API + Leaflet harita.

---

## 5. Simülatör

Simülatör zinciri:
```
Scenario YAML → MorphologyProfile → ENU Anchor → Hex Grid → Site/Sector → Coverage/Radio → Agent Trajectory → HTS Event
```

1. **Scenario (`configs/*.yaml`):** 4 bilimsel senaryo (urban_ta, urban_no_ta, rural_ta, rural_no_ta), smoke, k9_scale ve 4 duyarlılık config'i.
2. **MorphologyProfile:** UMa/UMi/RMa frekans, bina yüksekliği, gölgeleme σ parametreleri.
3. **ENU Anchor (`pkg/geo/enu.go`):** WGS84 → local kartezyen (x,y metre) dönüşümü.
4. **Hex Grid (`internal/simulator/inventory/hex.go`):** Altıgen hücre yapısı.
5. **Site & Sector:** 120° açı farkıyla 3 sektör anteni.
6. **Coverage & Radio (`internal/simulator/radio/`):** 3GPP path loss + log-normal shadowing.
7. **Agent (`internal/simulator/agent/`):** Günlük rutin simülasyonu.
8. **HTS Event (`internal/simulator/event/`):** Best Server + TA hesabı → HTS kaydı + Ground Truth.

---

## 6. Radyo Modeli (3GPP TR 38.901)

`internal/rf/` altında 12 kaynak dosya (UMa, UMi, RMa modelleri):

### Matematiksel Formülasyon

1. **Path Loss (UMa LOS/NLOS):**
   ```
   PL_LOS(d) = 28.0 + 22.0·log10(d) + 20.0·log10(f_c)
   PL_NLOS(d) = max(PL_LOS(d), 13.54 + 39.08·log10(d) + 20.0·log10(f_c) - 0.6·(h_UT - 1.5))
   ```

2. **Log-Normal Shadowing:**
   ```
   S ~ N(0, σ_sf²)   (UMa: σ=7.0 dB, RMa: σ=8.0 dB)
   ```

3. **Anten Işıma Deseni (3GPP 7.3-1):**
   ```
   A_dB(φ,θ) = -min[A_H(φ) + A_V(θ), A_max]
   A_H(φ) = -min[12·(φ/φ_3dB)², A_m]    φ_3dB=65°, A_m=30 dB
   ```

4. **Alınan Sinyal Gücü:**
   ```
   P_rx(p) = P_tx + G_ant - PL(d(p)) - A_dB(φ(p),θ(p)) + S
   ```

5. **Best Server Seçimi:**
   ```
   s* = argmax_{s ∈ Sektörler} P_rx,s(p)
   ```

---

## 7. Timing Advance (TA)

* **Nedir?** RTT'nin adımlanmış hali. LTE'de 1 TA ≈ 78.12 m.
* **Fiziksel Anlamı:** Abonenin baz istasyonuna mesafe halkası.
* **Grid Çözünürlük Problemi:** Binary test boş küme üretir.
* **Çözüm (ADR-18):**
  ```
  w_TA(p) = Alan(Hex(p) ∩ Halka_TA) / Alan(Hex(p))  ∈ [0, 1]
  ```

---

## 8. Single Event Analysis (Tekli Olay Analizi)

`internal/analysis/core/estimate.go`:

```
HTS Record → w_rad(p)·w_nbr(p) → Normalizasyon → Olasılık Kütle Haritası → C50/C90/C95
```

**Likelihood:**
```
w_raw(p) = w_rad(p) · w_nbr(p)
w_rad(p) = Φ((P_s(p) - P_sens) / σ_eff) · w_TA(p)
w_nbr(p) = ∏_n Φ((P_s(p) - P_n(p)) / (σ_eff·√2))
σ_eff = λ · σ_nominal
```

**Normalizasyon:**
```
Mass(p) = w_raw(p) / Σ_q w_raw(q)
```

**λ:** σ'yı ölçekleyen kalibrasyon katsayısı. Canlı ardışık düzen sabit 1.046875 kullanır (Eylül kalibrasyonu, σ_eff = 7.33 dB). **Nihai deneylerde λ her koşu ve model için ayrı kalibre edildi**, yalnız CAL abonelerinde.

**Olay Başına 5 Geometri:** B0, B1, M@0.50, M@0.90, M@0.95.

---

## 9. Multi-Event Fusion (Çoklu Olay Birleştirme)

`internal/analysis/core/fuse.go` (ADR-40):

### Formül
```
log P(p | E) = log P_prior(p) + α(d) · Σ_{o ∈ D(E)} log L_o(p)
```

### Parametreler

| Parametre | Değer | Açıklama |
| :--- | :--- | :--- |
| λ* | 1.046875 | Tekil model kalibrasyonu (Eylül 2026) |
| α(2) | 0.265 | d=2 sönümleme katsayısı |
| d_max | 2 | Etkin gözlem üst sınırı |
| W | 1 saat | Durağanlık penceresi |

### FusionBuffer Akışı
* Kayıtlar `pseudo_msisdn` + pencere bazında biriktirilir
* Pencere dışına düşen kayıt grubu kapatır
* `Flush()` kalan grupları kanonik sırayla kapatır (K10)

---

## 10. IncludeAngular / w_ang Kararı

Anten deseni P_s(p) ve Δ(p) içinde zaten mevcuttu. 3. kez çarpılması **çifte sayım** yarattı.

Eylül 2026 ölçümü (tarihsel; kararın gerekçesidir):

| Senaryo | w_ang | K1 Kapsama@90 | K1 Durumu |
| :--- | :--- | :---: | :---: |
| A (Urban TA) | açık | 0.7831 | ❌ |
| A (Urban TA) | **kapalı** | **0.9096** | ✅ |
| B (Urban No-TA) | **kapalı** | **0.9116** | ✅ |
| C (Rural TA) | **kapalı** | **0.9315** | ✅ |
| D (Rural No-TA) | **kapalı** | **0.9394** | ✅ |

**Sonuç:** `IncludeAngular = false` ile o ölçümde 4/4 senaryo K1 bandına girdi. Güncel değerler §11'dedir.

---

## 11. K1 / K2 / K3 Performans Metrikleri

* **K1:** Nominal %90 konturunun gerçek konumları %85–95 oranında kapsaması.
* **K2:** M@90'ın B0'a (naif daire) kıyasla daralması (≥%75).
* **K3:** M@90'ın B1'e (sektör dilimi) kıyasla daralması (TA var ≥%50, TA yok ≥%20).

**Nihai deneyler** (10 koşu, beş seed ortalaması, %90 düzeyi):

| Model | A: alan / medyan hata / kapsama | C: alan / medyan hata / kapsama |
| :--- | :---: | :---: |
| M0 — sektör | 39,3 km² / 1.831 m / 0,996 | 39,3 km² / 1.403 m / 0,994 |
| M1 — sektör + TA | 0,096 / 194 / 0,903 | 0,705 / 792 / 0,897 |
| M2 — sektör + radyo | 5,72 / 1.260 / 0,903 | 10,86 / 1.027 / 0,890 |
| **M3 — hepsi** | **0,080 / 153 / 0,903** | **0,542 / 621 / 0,888** |

**Kabul kriterleri (M3):**

| Senaryo | K1 (%85–95) | K2 (≥%75) | K3 (≥%50/%20) | Kaynak |
| :--- | :---: | :---: | :---: | :--- |
| **A — Urban TA** | %89,2–91,8 ✅ | %99,9 ✅ | %99,4 ✅ | Nihai, 5 seed |
| **C — Rural TA** | %86,4–90,4 ✅ | %99,3 ✅ | %96,0–96,3 ✅ | Nihai, 5 seed |
| **B — Urban No-TA** | %89,5 ✅ | %93,0 ✅ | %61,5 ✅ | Pilot, 1 seed |
| **D — Rural No-TA** | %90,8 ✅ | %85,3 ✅ | **%18,4 ❌** | Pilot, 1 seed |

K1 bandında olmak, %90 hedefinin tam tutturulduğu anlamına gelmez: kırsalda ortalama %88,8'dir. Eylül 2026'nın eski tablosu `docs/results/delivery-report.md`'dedir (tarihsel).

---

## 12. Projenin Gelişim Tarihi

Kronolojik gelişim:

* **Sprint 0:** 5 servis mimarisi, Kafka SASL/SCRAM, Postgres RLS, izolasyon testi
* **Sprint 1:** ENU dönüşümü, hex grid envanteri
* **Sprint 2:** 3GPP UMa/UMi/RMa modelleri, ajan simülasyonu
* **Sprint 3:** Cell-Ring Overlap Weighting, komşu kısıtı
* **Sprint 4:** HPD kontur, PostGIS MULTIPOLYGON üretimi
* **Sprint 5-6:** Doğrulama hattı, K1 negatif bulgu teşhisi, kök neden analizi
* **Phase 3A (ADR-36,37,39):** Arama bölgesi 180°, Dominance Map, w_ang kaldırılması → K1 kabul bandına girdi
* **Phase 3B (ADR-40):** Multi-Event Fusion, α(d) kalibrasyonu → **%65 ek alan daralması**
* **Sprint 7:** REST + gRPC Gateway, Leaflet.js web arayüzü, denetim günlüğü
* **Sprint 8:** OTel entegrasyonu, Prometheus + Grafana, health check, K9/K10
* **Belgeleme:** GeoJSON metrics, README, LICENSE, demo script, çalıştırılabilirlik analizi
* **Model karşılaştırması (ADR-42):** M0–M3 deneyi, dört senaryolu pilot, 10 koşuluk nihai set ve yapay zekâ destekli iç denetim

---

## 13. Eski Sistem vs Yeni Sistem

| Konu | Eski (Sprint 0–5) | Yeni (Final) | Neden? |
| :--- | :--- | :--- | :--- |
| **w_ang** | true (üç çarpanlı) | **false** (iki çarpanlı) | Çifte sayım (ADR-39) |
| **Arama Genişliği** | 65° | **180°** | Sinyal saçılımı (ADR-36) |
| **λ** | 1.0 (kalibre edilmemiş) | **Koşu ve model başına** (nihai deneyler) | Yalnız CAL'da kalibrasyon |
| **Çoklu Olay** | Yok | **core.Fuse** | Alan daraltma |
| **Birleştirme** | Naif çarpım | **Dedup + Log-space + α(d)** | Bağımlılık düzeltmesi (ADR-40) |
| **K1 Kapsama** | %52–58 | **A %90.3 · C %88.8** (5 seed ort.) | ADR-36 + ADR-39 |
| **API** | Yok | **REST + gRPC** | Sonuç sunumu (ADR-12, ADR-33) |
| **Web Arayüzü** | Yok | **Leaflet.js** | Canlı demo |
| **Gözlemlenebilirlik** | Yok | **OTel + Prometheus + Grafana** | İzleme (ADR-34) |

---

## 14. Test ve Doğrulama Altyapısı

| Kategori | Açıklama |
| :--- | :--- |
| **Unit + PBT** | 119 test dosyası, 22 PBT (pgregory.net/rapid) |
| **Golden Tests** | SHA-256 hash ile bit düzeyinde doğrulama |
| **Integration** | PostgreSQL, Kafka, Redis, API uçtan uca |
| **Isolation** | Derleme zamanı import graph izolasyonu |
| **Experiment** | Üretim/deney kod yolu özdeşlik (10⁻¹² tolerans) |
| **Consistency** | Üretici ⟷ analiz tutarlılık, λ monotonluk |

**Toplam:** ~39.200 satır test kodu, kaynak kodun yaklaşık %120'si.

---

## 15. Production Architecture & API Gateway

### Gateway (Sprint 7)

| Yüzey | Port | Protokol |
| :--- | :--- | :--- |
| REST | :8080 | HTTP/1.1 |
| gRPC | :50051 | HTTP/2 |
| Health | :8086 | HTTP/1.1 |
| Prometheus | :2116 | HTTP/1.1 |

### 8 REST Endpoint

| Endpoint | Açıklama |
| :--- | :--- |
| `GET /api/v1/runs` | Koşu listesi |
| `GET /api/v1/subscribers` | Abone listesi |
| `GET /api/v1/cells` | Baz istasyonları (GeoJSON) |
| `GET /api/v1/estimates` | Tahmin geometrileri (B0/B1/M) |
| `GET /api/v1/findings` | Bütünlük bulguları |
| `GET /api/v1/metrics` | K1/K2/K3 ölçümleri |
| `GET /api/v1/integrity-metrics` | K7 metrikleri |
| `GET /api/v1/aggregate/cell-activity` | k-anonim hücre yoğunluğu (k=5) |

---

## 16. Web Arayüzü (Leaflet Harita)

`web/` dizininde 3 dosya: `index.html`, `app.js` (317 satır), `app.css` (37 satır).

**7 Katman:** Baz istasyonları, hücre yoğunluğu (k=5), bütünlük bulguları, B0 (turuncu daire), B1 (yeşil sektör), M@90 (olasılıksal poligon), ölçüm paneli.

**Kör test:** Gerçek konum katmanı **yoktur** ve olmayacaktır (ADR-33/2).

---

## 17. Gözlemlenebilirlik (Observability)

Sprint 8 ile eklendi:
* **OpenTelemetry:** Dağıtık izleme (Kafka → Consumer → Estimate → Fuse span zinciri)
* **Prometheus:** 5 hedef izleme, metrik toplama
* **Grafana:** Provisioning ile otomatik dashboard
* **Health Check:** `/healthz` endpoint (:8086)

---

## 18. Veritabanı Şeması ve Migration'lar

11 SQL migration dosyası:

| # | Dosya | Açıklama |
| :--- | :--- | :--- |
| 001 | schema.sql | Ana şema (run_config, hts_records, ground_truth, estimates, cells, metrics) |
| 002 | hypertables.sql | TimescaleDB hypertable dönüşümleri |
| 003 | integrity_fn.sql | Bütünlük doğrulama fonksiyonları |
| 004 | roles.sql | Servis rolleri ve RLS |
| 005 | run_counters.sql | Koşu sayaçları |
| 006 | integrity_detection.sql | Bütünlük tespit tabloları |
| 007 | gateway_role.sql | Gateway rolü (ground_truth erişimi yok) |
| 008 | model_validity.sql | Model geçerlilik kontrolleri |
| 009 | run_provenance.sql | Koşu kökeni (config özeti, kod kimliği) |
| 010 | verify_integrity_null_issues.sql | Bütünlük denetiminde `null` dayanıklılığı |
| 011 | analysis_counter_grant.sql | Analiz rolünün sayaç yetkisi |

---

## 19. KVKK ve Gizlilik

* **HMAC-SHA256** ile abone numarası pseudonimleştirme (`pkg/privacy`)
* **k-Anonimlik (k=5):** k<5 hücre yoğunlukları API'den gizlenir
* **Denetim Günlüğü:** Her API erişimi `audit.Logger` ile kayıt altına alınır
* **Sentetik Veri:** KVKK gereği 3GPP simülasyon verisi kullanılır

---

## 20. Proje İstatistikleri

| Metrik | Değer |
| :--- | :--- |
| **Go kaynak dosyası** | 137 |
| **Go test dosyası** | 119 |
| **PBT test dosyası** | 22 |
| **Kaynak kodu** | ~32.700 satır |
| **Test kodu** | ~39.200 satır |
| **Toplam Go kodu** | **~71.900 satır** |
| **Test/Kaynak oranı** | **%120** |
| **Mimari karar (ADR)** | 42 (26'sı ayrı dosyada, 16'sı uygulama planında) |
| **Migration dosyası** | 11 |
| **Konfigürasyon** | 10 YAML |
| **Operasyonel betik** | 8 bash |
| **Docker servisi** | 5 altyapı + 1 ölçekleme |
| **REST endpoint** | 8 |
| **cmd/ birimi** | 8 |

---

## 21. En Güçlü Sonuçlar

Hepsi simülasyon verisiyle ölçülmüştür.

1. **M3 on koşunun hepsinde en küçük alanı ve en düşük medyan hatayı verdi.** Kentsel 0,080 km² ve 153 m; kırsal 0,542 km² ve 621 m.
2. **Radyo bilgisinin katkısı:** yalnız TA'ya göre alan %17 (kentsel) ve %23 (kırsal), medyan hata yaklaşık %21–22 azaldı.
3. **Kentselde kapsama hedefe uygun** (%90,3). Kırsalda biraz altında (%88,8).
4. **B0'a göre daralma:** kentselde yaklaşık 985 kat, kırsalda yaklaşık 145 kat.
5. **Çok olaylı birleştirme** (Eylül deneyi, 111 grup): %65 ek daralma, 78 m medyan hata.
6. **Bütünlük kuralları 1, 3 ve 5:** on koşunun hepsinde eşiği geçti. Kural 2 bu sette ölçülemedi, kural 4 kapsam dışı.
7. **Kör test:** izolasyon testlerinde sızıntı bulunmadı.

---

## 22. Bilimsel Katkı

1. **Olasılıksal Kütle Modeli:** Nokta tahmin yerine HPD güven poligonu.
2. **Çifte Sayım Tespiti (ADR-39):** w_ang çıkarılması.
3. **Bağımlılık Düzeltmeli Fusion (ADR-40):** α(d) sönümlendirmesi.
4. **Bileşen Katkısının Ayrıştırılması (ADR-42):** M0–M3 karşılaştırması aynı olaylar üzerinde.
5. **Dürüst Bilimsel Disiplin:** Olumsuz bulguların belgelenmesi.

---

## 23. Sınırlamalar ve Gelecek Çalışma

**Sonuçları iyimser yapan varsayımlar:**

1. **Simülatör ve tahmin motoru aynı radyo paketini kullanıyor.** Rastgele gölgeleme var, ama yol kaybı ve anten formülleri ortak.
2. **TA gürültüsüz.** Gerçek konum her zaman halkanın içinde.
3. **Hücre envanteri hatasız** varsayılıyor.

**Kapsama ve kalibrasyon:**

4. Kırsalda M3 beş seed'in dördünde %90 hedefinin altında; C–102'de güven aralığı da altında.
5. C–105'te M3, M1'den 3,4 puan az kapsıyor (eşleştirilmiş %95 aralık −6,8 ile −0,2).
6. M2'nin %50'lik bölgesi kentselde gerçekte yaklaşık %75 kapsıyor.

**Kapsam:**

7. Senaryo başına beş seed, yedi gün; TA'sız B ve D nihai sette yok. Pilotta D, K3 eşiğinin altında kaldı (%18,4; eşik %20).
8. Bütünlük kuralı 2 hiçbir nihai koşuda ölçülemedi (6–29 bulgu, gereken 30).
9. Çok olaylı birleştirmede d_max=2 ve α yalnız bir senaryoda kalibre edildi.

**Gelecek:** Gerçek veri, gürültülü TA ve hatalı envanterle sınama, ayrı bir radyo modeliyle üretim, hesap hızlandırma, d≥3 dinamik α(d), 3D/ray-tracing, Kalman Filter.

---

## 24. Projeyi Çalıştırma Rehberi

```bash
# Tek komutla her şeyi kur ve başlat:
make up

# Beklenen çıktı: ✅ Hazır — http://localhost:8080/
# Grafana: http://localhost:3000 (parola: .env içindeki GRAFANA_ADMIN_PASSWORD)
# Prometheus: http://localhost:9090/targets

# Canlı kör test gösterimi:
make verify-isolation

# Kapatma:
make down

# Sorun çıkarsa yeniden başlatma (veriler korunur):
make down && make up
```

---

## 25. Makefile Rehberi

| Target | Açıklama | Süre | Sunumda? |
| :--- | :--- | :--- | :--- |
| `make up` | Her şeyi kurar + Gateway başlatır | ~2 dk | **EVET** |
| `make demo` | Altyapı + senaryo koşusu | ~1-2 dk | **EVET** |
| `make down` | Gateway durdurur | 2 sn | **EVET** |
| `make gateway` | REST + web arayüzü (ön plan) | Çalışır | **EVET** |
| `make verify-isolation` | Kör test izolasyonu | ~5 sn | **EVET** |
| `make verify-k7 RUN_ID=...` | Bütünlük tablosu | 2 sn | **EVET** |
| `make test` | Birim + PBT | ~10 sn | **EVET** |
| `make sweep-all` | 4 senaryo taraması | ~15 dk | **HAYIR** |

---

## 26. Hocanın Sorabileceği Sorular (30 Soru & Cevap)

1. **HTS nedir?** — Operatör şebekesinde oluşan hücresel trafik kaydı (hücre ID, TA, zaman).
2. **TA nedir?** — Sinyal gidiş-dönüş süresinden türetilen mesafe halkası (LTE: 78.12 m/adım).
3. **TA neden yeterli değil?** — 360° daire, yön bilgisi yok. Sektör ve komşu kısıtı lazım.
4. **Sektör neden gerekli?** — 120° açısal yönelim ile daireden dilime düşürür.
5. **Shadowing nedir?** — Bina engelleri nedeniyle sinyal gücündeki rastgele dB dalgalanması.
6. **λ nedir?** — Modelin gölgeleme belirsizliğini gerçekle hizalayan kalibrasyon katsayısı.
7. **λ nasıl seçildi?** — Nihai deneylerde her koşu ve model için ayrı, yalnız kalibrasyon abonelerinde, %90 kapsamayı hedefleyerek. Canlı demo sabit 1.046875 kullanır (Eylül kalibrasyonu).
8. **α nedir?** — Çoklu olay birleştirmesinde bağımlılık sönümleme katsayısı.
9. **α(2) neden 0.265?** — d=2'de K1 kapsamasını %90'da tutan deneysel değer.
10. **Neden log-space?** — 10⁻³⁰⁰ seviyesinde float64 underflow'u önlemek için.
11. **Neden dedup?** — Aynı (cell, TA, tech) aynı haritayı üretir; bağımsız gözlem değil.
12. **Neden d_max=2?** — 1 saatlik pencerede d≥3 veri yok; kalibre edilmemiş tahmin tehlikeli.
13. **Neden W=1 saat?** — 1 saatte 13.6 m sapma, 24 saatte 1.2 km. Durağanlık sınırı.
14. **Neden C90?** — Adli standartlarda kabul gören %90 güven sınırı.
15. **K1/K2/K3 nedir?** — K1: Kapsama (%90), K2: Daire daralması (≥%75), K3: Sektör daralması (≥%50).
16. **Ground Truth nedir?** — Simülatördeki ajanların gerçek koordinatları. Analiz asla göremez.
17. **Neden synthetic data?** — KVKK + etiketli Ground Truth gerekliliği.
18. **KVKK nasıl ele alındı?** — HMAC-SHA256, k-anonimlik (k=5), denetim günlüğü.
19. **IncludeAngular neden false?** — Anten deseni zaten P_s ve Δ içinde; 3. çarpım çifte sayım.
20. **Multi-event ne kazandırıyor?** — %90 kapsama + %65 ek alan daralması + 78 m medyan hata.
21. **Fusion neden DB'ye yazılmıyor?** — estimates tablosu atomik tek-olaya bağlı; fusion dinamik sorgu.
22. **Sınırlamalar?** — Simülatör ile tahmin motoru aynı radyo modelini kullanıyor, TA gürültüsüz, envanter hatasız. Kırsalda kapsama %90'ın biraz altında. Beş seed, yedi gün. Ayrıntı: §23.
23. **Bilimsel katkı?** — HPD poligonu, çifte sayım tespiti, bağımlılık düzeltmeli fusion.
24. **Kör test nasıl?** — 4 katman: Kafka ACL, Postgres RLS, import graph, Gateway rolü.
25. **Kentsel vs Kırsal fark?** — Grid: 50 m vs 250 m, σ: 7 dB vs 8 dB.
26. **Dominance Map?** — En güçlü 8 komşu kısıtı için önbellek haritası (ADR-37).
27. **Neden Go?** — Statik tipleme, goroutine eşzamanlılık, Kafka/gRPC ekosistemi, tek binary.
28. **API neden dual (REST+gRPC)?** — REST: dış istemciler + web, gRPC: iç servisler. Aynı query katmanı.
29. **Gelecekte ne?** — Gerçek veri, d≥3, 3D/ray-tracing, Kalman Filter.
30. **Ölçeklenebilir mi?** — Tasarım buna uygun (Kafka partition-paralel), ama kanıtlanmadı: 4 replikada yalnız 1,07× hız ölçüldü, hedef 3,5×. Ölçüm belleği dolu, paylaşılan bir makinede yapıldı.

---

## 27. 5 Dakikada HTS-KGA

1. HTS kaydı gelir (Baz istasyonu ID, Sektör, TA).
2. 180° arama dilimi tanımlanır.
3. 3GPP w_rad ve w_nbr ile hücre olasılık kütlesi hesaplanır.
4. Kümülatif %90 kütle birleştirilerek **M@90 Confidence Region** oluşturulur.
5. İkinci olay gelince W=1 saat penceresinde **deduplication** uygulanır.
6. α(2)=0.265 ile log-space'de birleştirilir (Fusion).
7. Daraltılmış **C90 Confidence Polygon** elde edilir.
8. REST API üzerinden sunulur, Leaflet haritada görselleştirilir.

---

## 28. 10 Dakikalık Sunum Planı

| Süre | Konu | Söylenecek | Sayı |
| :--- | :--- | :--- | :--- |
| 0:00–1:00 | Problem | "HTS'ten nokta konum imkânsız; olasılıksal güven poligonu üretiyoruz." | 78,9 km² → 0,080 km² (kentsel) |
| 1:00–2:00 | Amaç | "Beş ana servisli, 4 katmanlı kör testli mimari." | 5 servis, 4 katman |
| 2:00–4:00 | Sistem | "Kafka → Estimate → Fuse akışı, OTel izleme." | W = 1 saat |
| 4:00–6:00 | Yöntem | "Çifte sayım kaldırıldı; dört modeli aynı olaylarda karşılaştırdık." | M0–M3, 10 koşu |
| 6:00–8:00 | Sonuçlar | "Radyo bilgisi alanı %17–23, hatayı %21–22 azalttı. Kırsalda kapsama hedefin biraz altında." | Kapsama: A %90,3 · C %88,8 |
| 8:00–9:00 | Demo | "Leaflet harita + verify-isolation canlı gösterim." (bkz. `docs/results/demo-script.md`) | A–101 koşusu |
| 9:00–10:00 | Sonuç | "Simülasyonda çalışıyor; sıradaki adım gerçek veri ve gürültülü TA." | 42 mimari karar |

---

## 29. Hocaya Hazır Konuşma Metni

*"Sayın Hocam,*

*Projemiz HTS-KGA, operatör tarafındaki Hücresel Trafik Sinyali kayıtlarından hareketle abonenin bulunabileceği coğrafi alanı olasılıksal bir güven poligonu olarak kestiren uçtan uca bir analiz platformudur.*

*Bir HTS kaydı kesin koordinat vermez. Bu yüzden 3GPP TR 38.901 radyo yayılım standartları, Timing Advance mesafe halkası ve komşu hücre kısıtlarını kullanarak coğrafi uzayda olasılık kütle haritası oluşturuyoruz. Bu haritadan kümülatif %90 güven poligonunu elde ediyoruz. Kentsel senaryoda naif daireye göre alan yaklaşık 985 kat daralıyor.*

*İki kritik bilimsel problemi çözdük: Birincisi, anten deseninin modelde üç kez çarpılarak çifte sayım yaptığını tespit ettik. Arama bölgemizi 180 dereceye açıp çifte sayımı kaldırdığımızda, kapsama yüzde 52–58'den kabul bandımıza, yani yüzde 85–95 aralığına çıktı.*

*Nihai deneyde dört modeli, kentsel ve kırsal iki senaryoda, on koşuda karşılaştırdık. Tam model kentselde 0,080 kilometrekare medyan alan ve 153 metre medyan hata verdi; kırsalda 0,542 kilometrekare ve 621 metre. Radyo bilgisini eklemek, yalnız timing advance kullanımına göre alanı yüzde 17 ile 23, hatayı yaklaşık yüzde 21–22 azalttı.*

*Sınırlarımız da var. Kırsalda kapsama yüzde 88,8 ile hedefin biraz altında. Simülatörümüz ile tahmin motorumuz aynı radyo modelini kullanıyor, timing advance gürültüsüz ve hücre envanteri hatasız. Bu yüzden sonuçlarımız bir simülasyon karşılaştırmasıdır; gerçek şebekede başarı iddia etmiyoruz.*

*İkincisi, peş peşe gelen kayıtların bağımsız olmadığını kanıtladık. Deduplication ve alfa eşittir 0.265 sönümleme katsayılı multi-event fusion motorumuz, ayrı bir deneyde %90 kapsamayı koruyarak alanı yüzde 65 daha küçülttü.*

*Teknik açıdan Go dilinde yaklaşık 72 bin satır kod yazdık; bunun 39 bini test kodudur. PostgreSQL, Kafka, Redis altyapısı üzerinde REST ve gRPC dual API Gateway ile Leaflet.js harita arayüzü sunar. OpenTelemetry, Prometheus ve Grafana ile gözlemlenebilirlik sağladık.*

*Değerlendirmenin tarafsızlığını 4 katmanlı kör test yapısıyla koruyoruz: analiz servisi gerçek konumu göremiyor. 42 mimari karar, 119 test dosyası ve Leaflet web arayüzü ile teslim ediyoruz.*

*Teşekkür ederim, sorularınızı yanıtlamaktan memnuniyet duyarım."*
