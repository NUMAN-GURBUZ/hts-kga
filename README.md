# HTS-KGA — Konum Güven Alanı Analiz Platformu

**HTS-KGA**, operatör tarafında tutulan HTS/CDR (Hücresel Trafik Sinyali /
Call Detail Record) kayıtlarından bir abonenin olası konumunu **olasılıksal
bir güven alanı** olarak kestiren, uçtan uca çalışan bir bilimsel simülasyon
ve analiz platformudur. Beş ana servis ve bir kalıcılaştırıcı, 3GPP TR 38.901
tabanlı bir radyo yayılım simülatörü, akış + toplu bütünlük denetimi,
ölçülebilir bir kör test mimarisi ve 42 mimari karardan (ADR) oluşur.

**Bütün sonuçlar simülasyon verisiyle ölçülmüştür.** Gerçek operatör
kayıtlarında doğrulama yapılmamıştır; bkz. [Nihai Sonuçlar](#nihai-sonuçlar).

> Bu proje bir bitirme (lisans) projesi kapsamında geliştirilmiştir. Kod ve
> bulgular akademik değerlendirme amaçlıdır.

---

## İçindekiler

1. [Projenin Amacı](#projenin-amacı)
2. [Kullanılan Teknolojiler](#kullanılan-teknolojiler)
3. [Sistem Mimarisi](#sistem-mimarisi)
4. [Gereksinimler](#gereksinimler)
5. [Kurulum](#kurulum)
6. [Çalıştırma](#çalıştırma)
7. [Demo Senaryosu](#demo-senaryosu)
8. [Testlerin Çalıştırılması](#testlerin-çalıştırılması)
9. [Proje Yapısı](#proje-yapısı)
10. [Nihai Sonuçlar](#nihai-sonuçlar)
11. [Sonuçları Yeniden Üretme](#sonuçları-yeniden-üretme)
12. [Sprint Özeti](#sprint-özeti)
13. [Kabul Kriterleri (K1–K10)](#kabul-kriterleri-k1k10)
14. [Bilimsel Katkılar](#bilimsel-katkılar)
15. [Güvenlik Notları](#güvenlik-notları)
16. [Dokümantasyon](#dokümantasyon)
17. [Lisans](#lisans)

---

## Projenin Amacı

Bir HTS kaydı yalnızca şunu söyler: *"bu abone, şu anda, şu baz istasyonu
sektörüne bağlıydı, timing advance değeri şuydu."* Bundan **"abone tam olarak
nerede?"** sorusuna geçmek, tek doğru cevabı olmayan, olasılıksal bir çıkarım
problemidir. HTS-KGA bu problemi üç artan karmaşıklıkta yöntemle çözer ve
her birinin gerçek konuma göre ne kadar isabetli olduğunu **ölçer**:

| Yöntem | Tanım | Medyan alan (kentsel, nihai deneyler) |
|---|---|---|
| **B0** | Naif daire — hücrenin tüm kapsama alanı | 78,9 km² |
| **B1** | Sektör dilimi — antenin yatay hüzmesiyle sınırlı | 14,2 km² |
| **M** | Olasılıksal model — 3GPP yayılım + TA + komşu hücre kısıtlarıyla ağırlıklandırılmış yoğunluk ızgarasının kümülatif konturu (%50/%90/%95 güven) | 0,080 km² (M@90) |

Bunun ötesinde platform iki soruyu daha, aynı bilimsel titizlikle
cevaplamaya çalışır:

- **Bu kayıt gerçek mi, yoksa manipüle mi edilmiş?** Beş kural (envanter
  tutarlılığı, kinematik imkânsızlık, zaman sıralaması, yörünge bütünlüğü,
  cihaz kimliği) ile **precision/recall ölçülerek** tespit edilir.
- **Bu sonuçlara nasıl güvenebiliriz?** Modelin "doğruluğunu" ölçen her
  bileşen, ölçtüğü şeyin **gerçek konumunu asla görmeyen** ayrı bir
  servistir — dört katmanlı, otomatik test edilen bir "kör test" mimarisiyle
  garanti altına alınır (bkz. [Sistem Mimarisi](#sistem-mimarisi)).

---

## Kullanılan Teknolojiler

| Katman | Teknoloji |
|---|---|
| Dil | Go 1.26.5 |
| Mesajlaşma | Apache Kafka 3.9 (KRaft modu, Zookeeper'sız), `franz-go` istemcisi |
| Veritabanı | PostgreSQL 15 + PostGIS 3.4 (coğrafi geometri) + TimescaleDB 2.x (zaman serisi hypertable) |
| Önbellek | Redis 7 (koşu ömürlü hücre envanteri) |
| API | gRPC (iç tüketiciler) + elle yazılmış REST/GeoJSON (dış istemciler) |
| Görselleştirme | Leaflet.js (statik, sunucusuz, harici CDN yok) |
| Gözlemlenebilirlik | OpenTelemetry (metrik + W3C TraceContext) → Prometheus 3.4 → Grafana 11.6 |
| Test | Go `testing` + `pgregory.net/rapid` (property-based testing) |
| Altyapı | Docker Compose (geliştirme) + Kubernetes manifestleri (dağıtım belgesi) |
| Konteynerleşme | Çok aşamalı Docker build (`golang:1.26-alpine` → `alpine:3.20`) |

---

## Sistem Mimarisi

```
┌──────────────────────────────────────────────────────────────────────────┐
│  Simülatör (3GPP TR 38.901 UMa/UMi/RMa; ölçek config'ten)                 │
│    │                                                                      │
│    ├──► Kafka hts.records      (4 partition, key=pseudo_msisdn) ──┬─────► │ Analiz Motoru
│    │      (operatör kaydı, HMAC-pseudonimleştirilmiş)             │       │ (B0/B1/M kestirimi)
│    │      + bilinçli enjekte edilmiş manipülasyonlar (K10)        └─────► │ Bütünlük Denetimi
│    │                                                                      │ (5 kural, akış+toplu)
│    └──► Kafka hts.groundtruth  (gerçek konum + manipülasyon etiketi)      │
│           ACL: Analiz & Bütünlük servisleri buraya ERİŞEMEZ ◄── KÖR TEST  │
│                                                                            │
│  Doğrulama (S3b, toplu) ── estimates ⋈ ground_truth → metrics + K1–K10   │
│                                                                            │
│  API Gateway ── gRPC (iç) + REST/GeoJSON (dış) + statik Leaflet sayfası  │
│                 svc_gateway rolü de ground_truth'u GÖREMEZ                │
│                                                                            │
│  PostgreSQL 15 + PostGIS 3.4 + TimescaleDB  ·  Redis 7                   │
│  OpenTelemetry → Prometheus → Grafana                                    │
└──────────────────────────────────────────────────────────────────────────┘
```

### Kör test — projenin mimari omurgası

Bir konum-kestirim sisteminin "doğruluğunu" ölçen kod, test edilen gerçek
konumu **görebiliyorsa** o ölçüm değersizdir — model, cevabı bilerek
"doğru" tahmin üretebilir. HTS-KGA bunu **dört bağımsız, otomatik test
edilen katmanla** engeller:

| Katman | Mekanizma |
|---|---|
| 1 — Kafka ACL | `svc_analysis`/`svc_integrity` principal'leri `hts.groundtruth` topic'ine **yetkisiz** (SASL/SCRAM + StandardAuthorizer, ACL yoksa reddet) |
| 2 — PostgreSQL rolü | Aynı roller `ground_truth` tablosunda **SELECT yetkisine sahip değil** |
| 3 — Veri modeli | Manipülasyon etiketi (`injected_rule`) yalnızca `ground_truth`'ta yazılı; kayıtların kendisinde hiçbir iz yok |
| 4 — İçe alma grafiği | `internal/simulator/*` paketlerinin analiz/bütünlük servislerince import edilemeyeceği **derleme zamanı testiyle** kanıtlanıyor (`tests/isolation`) |

```bash
make verify-isolation   # dört katmanı da canlı olarak sınar
```

Beş servisin tamamı (`simulator`, `analysis-engine`, `integrity`,
`validation`, `gateway`) bu ilkeye göre tasarlanmıştır — `svc_gateway`
rolü bile `ground_truth`'u göremez (ADR-33).

---

## Gereksinimler

| Araç | Zorunlu mu | Not |
|---|---|---|
| **Go ≥ 1.26** | ✅ | `go.mod`'da sabitlenmiş |
| **Docker** | ✅ | Beş altyapı servisi (Postgres/Kafka/Redis/Prometheus/Grafana) konteynerde çalışır |
| **Docker Compose v2** (`docker compose`, tireli değil) | ✅ | |
| **`psql`** (PostgreSQL istemcisi) | ✅ | Sunucu Docker'da çalışır, istemci host'ta kurulu olmalı. `make check-psql` denetler ve eksikse kurulum komutunu gösterir. |
| `protoc` | ❌ Opsiyonel | Yalnızca `make proto` (gRPC kodu yeniden üretme) için; üretilmiş dosyalar zaten commit'li |
| `golangci-lint` | ❌ Opsiyonel | Yalnızca `make lint` için |

Beş Docker servisinin hiçbiri elle kurulmaz — sürümleri
`deployments/compose/docker-compose.yml`'de sabitlenmiştir
(`timescale/timescaledb-ha:pg15-latest`, `apache/kafka:3.9.0`,
`redis:7-alpine`, `prom/prometheus:v3.4.1`, `grafana/grafana:11.6.1`).

---

## Kurulum

```bash
git clone <repo-url>
cd hts-kga
make demo
```

Bu tek komut:

1. `.env` yoksa `.env.example`'dan oluşturur ve `HMAC_SALT`'ı otomatik
   üretir (kriptografik olarak rastgele, 32 bayt).
2. Beş Docker servisini indirir/başlatır ve **gerçekten sağlıklı olana
   kadar bekler** (`docker compose up --wait`).
3. Veritabanı migration'larını uygular (11 dosya, idempotent).
4. Kafka topic'lerini, SASL/SCRAM kimliklerini ve ACL'leri kurar.
5. Küçük bir örnek senaryo (`configs/smoke.yaml`) koşturur — simülasyon →
   Kafka → analiz → bütünlük denetimi → doğrulama, uçtan uca.
6. Bir sonraki adımı ekrana yazar.

**Ölçülen gerçek süre: ~1-2 dakika** (ilk çalıştırmada Docker imaj
indirmesi hariç).

`make env-init` (ve `.env` yoksa `make demo`) `HMAC_SALT`, `POSTGRES_PASSWORD`
ve `GRAFANA_ADMIN_PASSWORD` değerlerini rastgele üretir. Servis hesaplarının
parolaları ise yalnız yerel geliştirme içindir; bkz.
[Güvenlik Notları](#güvenlik-notları). `.env` asla Git'e eklenmez (`.gitignore`).

### Elle, adım adım (ne olduğunu görmek isterseniz)

```bash
make env-init      # .env oluştur (zaten varsa dokunmaz)
make setup         # infra-up + migrate-up + seed-kafka
make simulate CONFIG=configs/urban_ta.yaml   # yalnızca simülasyon
```

---

## Çalıştırma

`make demo`'dan sonra veri hazırdır. Görselleştirmeyi başlatmak için:

```bash
make gateway
```

REST `:8080`, gRPC `:50051`, health `:8086`. Tarayıcıda
**`http://localhost:8080/`** — bir koşu seçin, katmanları (baz
istasyonları, hücre yoğunluğu, B0/B1/olasılık poligonları, bütünlük
bulguları) tek tek açın.

| Arayüz | Adres |
|---|---|
| Leaflet harita | http://localhost:8080/ |
| REST API | http://localhost:8080/api/v1/... |
| Grafana | http://localhost:3000 (kullanıcı `admin`, parola `.env` içindeki `GRAFANA_ADMIN_PASSWORD`) |
| Prometheus | http://localhost:9090/targets |

Başka bir senaryo koşturmak için: `bash scripts/run-scenario.sh
configs/<senaryo>.yaml` (`urban_ta`, `urban_no_ta`, `rural_ta`,
`rural_no_ta` — dört bilimsel senaryo; `smoke` — hızlı doğrulama).

---

## Demo Senaryosu

**~10-15 dakikalık gösterim için önerilen akış:**

1. **Mimari** (1,5 dk) — beş servis diyagramı, kör test vurgusu.
2. **Kör test canlı** (1,5 dk) — `make verify-isolation`; "permission
   denied" çıktısı.
3. **Simülasyon + Kafka** (1,5 dk) — Grafana'da canlı artan sayaçlar.
4. **Veritabanı** (1 dk) — `psql \dt`, `metrics`/`integrity_metrics`
   tabloları.
5. **Olasılık poligonları** (3 dk) — Leaflet'te tek kayıt: B0 → B1 → M@90,
   kentselde B0'a göre yaklaşık 985× daralma (K2/K3).
6. **Bilimsel dürüstlük** (2 dk) — K1'in ilk sürümde neden tutmadığı, nasıl
   düzeltildiği ve kalan sınırlar: kırsalda hedef altı kapsama, ortak radyo
   modeli, gürültüsüz TA (bkz. [Nihai Sonuçlar](#nihai-sonuçlar)).
7. **Bütünlük tespiti** (2,5 dk) — bir bulguya tıkla, `evidence` JSON'u;
   `make verify-k7 RUN_ID=...`.
8. **Dashboard** (1 dk) — Grafana genel bakış, Prometheus hedefleri.
9. **Kapanış** (1,5 dk) — 42 mimari karar, K1–K10 tablosu, "eşikler ölçümden önce
   beyan edildi, tutmayanlar açıklandı."

Ayrıntılı, dakika dakika senaryo ve her ekranın ne gösterdiği:
[`docs/results/demo-script.md`](docs/results/demo-script.md).

---

## Testlerin Çalıştırılması

```bash
make test               # birim + PBT + golden + tutarlılık (-race) — canlı DB varsa rol testleri de
make test-integration   # altyapı gerektiren testler, AYRI test DB'si + test topic'leri — önce: make setup
```

### Test çalıştırma standardı

Projede CI yoktur. Aşağıdaki komutlar yereldeki **zorunlu** doğrulamayı oluşturur.
**Atlanan (SKIP) test, geçen (PASS) test değildir.** `go test` paket satırında
`ok` yazar, ama atlanan testler bu satırda görünmez.

| Komut | Kapsam | Ortam eksikse |
|---|---|---|
| `go test ./...` (`.env` yüklü değil) | Birim, PBT, golden, tutarlılık. Dev parolalı rol testleri (`tests/isolation` A, C, F, I, J, K) canlı DB'ye ulaşırsa çalışır. | **SKIP:** admin parolası gerektiren TestB, TestG, TestH ve bütün `tests/integration` testleri. Yalnız hızlı yerel kontrol içindir, zorunlu doğrulama yerine geçmez. |
| `make test` | Yukarıdakiler, `-race` ile. `.env` dışa aktarıldığı için TestB, TestG, TestH de çalışır. | Canlı DB'ye erişilemezse `tests/isolation` testleri **SKIP** olur. `tests/integration` bu komutta her zaman **SKIP** olur (Makefile bunu notla belirtir). |
| `make test-integration` | Kafka/Postgres/Redis uçtan uca testleri, `hts_kga_test` ve `hts.test.integ.<uuid>.*` üzerinde. | Makefile bütün `HTS_TEST_*` değişkenlerini verir, yani altyapı yüzünden atlama olmaz. Bağlantı kurulamazsa testler **FAIL** olur. Beklenen tek SKIP: `TestP32_…` (isteğe bağlı). |
| `make test-adr41-integration` | ADR-41 rol ve GT izolasyonu, `HTS_REQUIRE_LIVE_DB=1` ile. | Canlı DB veya admin parolası yoksa **FAIL** olur (atlama yok). |
| `HTS_RUN_P32_E2E=1 make test-integration GOFLAGS='-run=TestP32_ -timeout=60m'` | CAL kalibrasyonu (bütün CAL olaylarıyla) ve VAL değerlendirmesinin uçtan uca testi (~20 dk). | — |

**Kurallar:**

- **Zorunlu set:** `make test` + `make test-integration` + `make test-adr41-integration`.
  `go test ./...` tek başına yeterli değildir.
- **SKIP sayısını görmek için `-v` kullanın:** `make test GOFLAGS=-v 2>&1 | grep -c -- '--- SKIP'`.
  `make test-integration`'da `TestP32_…` dışında bir SKIP görülürse sonuç başarılı sayılmaz.
- **`HTS_REQUIRE_LIVE_DB=1`:** `tests/isolation` canlı DB testlerinde "erişilemedi → atla" kuralını "erişilemedi → başarısız" kuralına çevirir.
  Canlı DB'nin zorunlu olduğu her koşumda verilmelidir.
- **Uyarı:** `tests/isolation`'daki `TestH` her çalıştırmada kalıcı bir `hts_no_gt_test_<n>` veritabanı bırakır (ADR-41 §4/5).

- **119 test dosyası**; çekirdek bilimsel paketlerde (radyo yayılımı,
  geometri, coğrafi dönüşümler, bütünlük kuralları) **%85–98 satır
  kapsamı** (Sprint 8 ölçümü).
- **22 dosyada property-based test** (`pgregory.net/rapid`) — kütle
  toplamının 1'e eşitliği, geometri iç içeliği (%50⊆%90⊆%95), TA'nın
  fiziksel imkânsızlığı gibi matematiksel değişmezler rastgele girdilerle
  sınanır.
- `tests/isolation/` — kör testin 4. katmanı (içe alma grafiği).
- `tests/integration/` — Kafka/Postgres/Redis gerektiren uçtan uca
  senaryolar (KT9.1–9.7 API sözleşmesi dahil).

---

## Proje Yapısı

```
hts-kga/
├── cmd/                        Servis ve araç giriş noktaları
│   ├── simulator/              Ağ + ajan + olay + enjeksiyon simülasyonu
│   ├── analysis-engine/        Kafka tüketici → B0/B1/M kestirimi
│   ├── integrity/              Bütünlük denetimi (akış + toplu faz)
│   ├── validation/             Doğrulama + kalibrasyon (S3b, tek seferlik)
│   ├── gateway/                gRPC + REST + statik web sunucusu
│   ├── persister/              Kafka → PostgreSQL kalıcılaştırma (S3a)
│   ├── experiment/             M0–M3 model karşılaştırma deneyi (ADR-42)
│   └── sweep/                  Parametre taraması (ADR-36)
├── internal/
│   ├── simulator/              radio (3GPP yayılım) · agent · event · inventory · run
│   ├── analysis/               core (B0/B1/M) · density · geometry · params · driver
│   ├── integrity/              detector (5 kural) · source
│   ├── validation/             calibration · metrics · comparison · pipeline · ablation
│   ├── gateway/                query (GeoJSON) · rest · grpcsrv · audit
│   ├── storage/                postgres · redis · migrations (11 dosya)
│   ├── observability/          OTel init + health
│   ├── config/                 Senaryo YAML şeması + morfoloji profilleri
│   ├── persist/                Kafka → tablo kalıcılaştırma mantığı
│   └── rf/                     Link budget / path-loss modelleri
├── pkg/                        Bağımlılıksız, saf yardımcı paketler
│   ├── geo/                    Haversine, ENU/axial dönüşümleri
│   ├── kafka/                  SASL istemci, üretici, trace propagation, lag
│   ├── integrityrule/          Kural kimlik/öncelik tanımları (tek doğruluk kaynağı)
│   ├── codeid/                 Kaynak kod kimliği (source_tree_sha256)
│   ├── privacy/ · split/ · ta/ · htswire/
├── proto/hts/v1/                gRPC sözleşmesi
├── deployments/
│   ├── compose/                 Docker Compose (geliştirme)
│   └── k8s/                     Kubernetes manifestleri (dağıtım belgesi)
├── configs/                      10 YAML (4 bilimsel + smoke + k9_scale + 4 duyarlılık)
├── scripts/                      Kurulum/doğrulama/ölçüm kabuk betikleri
├── tests/{consistency,experiment,golden,integration,isolation,makefile}/
├── web/                          Leaflet statik sayfası
└── docs/
    ├── architecture/             Mimari özet ve ADR dizini
    ├── planning/                 Sprint planları, demo analizi
    ├── results/                  Nihai sonuçlar, sprint raporları, ölçüm kanıtları
    └── scientific/                Çapraz doğrulama, ajan rutini notları
```

---

## Nihai Sonuçlar

Nihai deney seti: kentsel (A) ve kırsal (C) senaryo × 5 seed (101–105),
koşu başına 650 abone ve 7 gün. 10 koşunun hepsi doğrulandı. Değerler beş
seed'in ortalamasıdır; alan ve kapsama %90 güven düzeyindedir.

| Model | Kullandığı bilgi | A: alan / medyan hata / kapsama | C: alan / medyan hata / kapsama |
|---|---|---|---|
| M0 | Sektör geometrisi | 39,3 km² / 1.831 m / 0,996 | 39,3 km² / 1.403 m / 0,994 |
| M1 | Sektör + TA | 0,096 km² / 194 m / 0,903 | 0,705 km² / 792 m / 0,897 |
| M2 | Sektör + radyo | 5,72 km² / 1.260 m / 0,903 | 10,86 km² / 1.027 m / 0,890 |
| **M3** | Hepsi | **0,080 km² / 153 m / 0,903** | **0,542 km² / 621 m / 0,888** |

- **En güçlü bilgi TA'dır.** Radyo modelini eklemek (M3), yalnız TA
  kullanımına (M1) göre alanı kentselde ortalama %17, kırsalda %23; medyan
  hatayı iki senaryoda da yaklaşık %21–22 azaltır. Yön 10 koşunun hepsinde aynıdır.
- **Kırsalda M3 %90 hedefinin biraz altındadır** (ortalama 0,888; beş seed'in
  dördünde 0,90'ın altında). 10 koşu da K1 kabul bandındadır (%85–95), ama bu
  %90 hedefinin tam tutturulduğu anlamına gelmez.
- **C–105'te M3, M1'den 3,4 puan daha az kapsar.** Kırsaldaki alan kazancının
  bir kısmı düşük kapsamadan geliyor olabilir.
- **M2'nin olasılıkları kentselde iyi kalibre değildir:** %50'lik bölgesi
  gerçekte yaklaşık %75 kapsar.

**Sonuçları iyimser yapan varsayımlar:** simülatör ile tahmin motoru aynı radyo
modelini kullanır, TA gürültüsüzdür ve hücre envanteri hatasız varsayılır.
Bu nedenle sonuçlar simülasyon içi bir model karşılaştırmasıdır; gerçek
şebekedeki başarımı göstermez.

Tam tablolar, güven aralıkları ve bütün sınırlılıklar:
[`FINAL_RESULTS.md`](docs/results/small-final/FINAL_RESULTS.md) ·
yapay zekâ destekli iç denetim (üçüncü taraf denetimi değildir): [`FINAL_AUDIT.md`](docs/results/small-final/FINAL_AUDIT.md) ·
hangi sonuç güncel, hangisi tarihsel: [`docs/results/README.md`](docs/results/README.md)

---

## Sonuçları Yeniden Üretme

**1) Kayıtlı sonuçları denetlemek** (altyapı gerekmez):

```bash
cd docs/results/small-final
sha256sum -c --quiet SHA256SUMS.final
for d in runs/*/; do (cd "$d" && sha256sum -c --quiet SHA256SUMS); done
python3 runner/tools/combine.py && python3 runner/tools/make_report.py
git diff --stat .     # çıktı boş olmalı: rapor aynı dosyalardan birebir üretilir
```

**2) Bir koşuyu baştan yapmak** (altyapı gerekir; kentselde yaklaşık 40 dakika):

```bash
make setup
CFG=docs/results/small-final/runs/A-s101/config.yaml
OUT=/tmp/hts-a101; mkdir -p $OUT/exp
bash scripts/run-scenario.sh $CFG $OUT
RUN_ID=$(cat $OUT/*.run_id)
(set -a; . ./.env; PGPASSWORD="$POSTGRES_PASSWORD" psql -h localhost -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c ANALYZE)
make pilot-calibrate CONFIG=$CFG RUN_ID=$RUN_ID OUT=$OUT/exp/A
make pilot-evaluate  CONFIG=$CFG RUN_ID=$RUN_ID OUT=$OUT/exp/A CALIBRATION_FILE=$OUT/exp/A-calibration.json
```

- Koşuları üreten kodun kimliği `source_tree_sha256 = dd1adc99…`'dur ve
  `910c18f` commit'ine karşılık gelir. Sonraki güvenlik düzeltmesi yalnız
  `docker-compose.yml` ve `Makefile`'ı değiştirdi; Go kodu, migration'lar ve
  config'ler aynıdır, ama kimlik bu iki dosyayı da kapsadığından değişmiştir.
- Yeni koşunun `run_id`'si farklı olacağından kalibrasyon alt örneklemi ve λ
  biraz değişir; sonuçlar birebir değil, yakın çıkar. `HMAC_SALT` farklıysa
  abonelerin CAL/VAL dağılımı da değişir.
- `ANALYZE` adımı atlanırsa veri yükleme 120 saniyelik sınırı aşabilir (C–103'te yaşandı).

---

## Sprint Özeti

Proje 9 sprintte (S0–S8), plan BÖLÜM A–N'de tanımlanan 133 SP kapsamıyla
tamamlanmıştır.

| Sprint | Kapsam | Kapanış |
|---|---|---|
| S0 | Altyapı + kör test temeli + `run_id` şeması | ✅ |
| S1 | Hex ızgara + hücre envanteri + ajan yerleşimi | ✅ |
| S2 | 3GPP yayılım + best-server + olay üretimi + enjeksiyon + Kafka | ✅ |
| S3 | Sektör/TA ağırlıkları + yoğunluk ızgarası + komşu kısıtı | ✅ |
| S4 | Kümülatif kontur + MULTIPOLYGON + B0/B1/M kestirimi | ✅ |
| S5 | Doğrulama hattı + kalibrasyon + 4 bilimsel senaryo | ✅ (K1 o aşamada tutmadı; ADR-36 ve ADR-39 ile düzeltildi) |
| S6 | 5 bütünlük kuralı + precision/recall ölçümü | ✅ (kural 2 kısmi) |
| S7 | gRPC + REST + statik Leaflet arayüzü | ✅ |
| S8 | OpenTelemetry + Kafka trace + Compose ölçekleme + Grafana | ✅ (K9 negatif, K10 kritik hata bulundu+düzeltildi) |

Her sprintin ayrıntılı kapanış raporu `docs/results/sprint{5,6,7,8}-report.md`
altındadır (S0–S4'ün ölçüm kanıtları ilgili ADR'lerin içindedir).
Proje içi mimari inceleme: [`docs/results/final-project-review.md`](docs/results/final-project-review.md).

---

## Kabul Kriterleri (K1–K10)

| # | Kriter | Eşik | Sonuç |
|---|---|---|---|
| K1 | Kalibrasyon kapsaması@90% | %85–95 | ✅ A %89,2–91,8 · C %86,4–90,4 (10/10 koşu). B %89,5 · D %90,8 (tek pilot koşusu) |
| K2 | M@90 vs B0 alan daralması | ≥%75 | ✅ A %99,9 · C %99,3. Pilot: B %93,0 · D %85,3 |
| K3 | M@90 vs B1 alan daralması | TA:≥%50 · TA yok:≥%20 | ⚠️ A %99,4 ✅ · C %96,0–96,3 ✅. Pilot: B %61,5 ✅ · **D %18,4 ❌** |
| K4 | Kalibrasyon/doğrulama ayrımı | Karışık sorgu → hata | ✅ |
| K5 | 4 senaryo koşulmuş | A,B,C,D | ✅ |
| K6 | Kör test bütünlüğü | 4 katman geçer | ✅ |
| K7 | Bütünlük tespiti precision | ≥%90 (kural bazında) | ⚠️ 3/5 tam, 1/5 kısmi, 1/5 kapsam dışı |
| K8 | Geometri kararlılığı | `repaired<%1`, `p95≤3` | ✅ |
| K9 | Ölçeklenebilirlik (4 replika) | ≥3,5× verim | ❌ 1,07× (ortam kaynaklı) |
| K10 | Tekrarlanabilirlik | Bit-identical | ⚠️ %99,91 (kalıntı kayan nokta gürültüsü) |

K1–K3'te A ve C değerleri nihai deneylerden, B ve D değerleri tek seed'li
pilottan (`docs/results/pilot-seed42-r2/`) gelir. K1 ilk sürümde %52–58 ile
tutmamıştı; arama bölgesinin 180°'ye açılması (ADR-36) ve açısal çifte sayımın
kaldırılması (ADR-39) ile düzeldi. D'de (kırsal, TA'sız) M, sektör dilimine
göre yalnız %18,4 daralma verdi ve %20 eşiğinin altında kaldı.

Tutmayan ve kısmi kriterler ölçüldüğü gibi raporlanmıştır. Ayrıntı:
[`docs/results/final-project-review.md`](docs/results/final-project-review.md#2-kabul-kriterleri-k1k10).

---

## Bilimsel Katkılar

- **3GPP TR 38.901 tabanlı, çapraz doğrulanmış yayılım simülasyonu**
  (UMa/UMi/RMa), Okumura-Hata/COST-231 ile ≤10 dB fark içinde doğrulandı
  (`docs/scientific/cross-validation-3gpp.md`).
- **HPD (highest posterior density) kontur yöntemi**: kümülatif kütle
  ızgarasından üretilen %50/%90/%95 güven bölgeleri, aynı kütleyi kaplayan
  bölgeler arasında **alanı en küçük** olandır — sektör dilimine göre
  ölçülen daralma bu tanımın sonucudur (K2/K3).
- **K1 açığının kök nedeni bulundu ve giderildi**: ilk sürümde 65°'lik arama
  dilimi gerçek konumun ancak %58–60'ını içeriyordu. Arama bölgesi 180°'ye
  açıldı (ADR-36), anten deseninin iki kez sayılması kaldırıldı (ADR-39).
- **Bileşen katkısının ayrıştırılması (ADR-42)**: M0–M3 karşılaştırması TA'nın
  ve radyo modelinin katkısını aynı olaylar üzerinde ayrı ayrı ölçer.
- **Beş kurallı bütünlük tespiti**, precision/recall'u Wilson güven
  aralığıyla birlikte ölçülmüş: üç kural %100,00 precision, kural 2
  (kinematik) fiziksel olarak açıklanabilir bir sınırla kentselde tutmuyor
  (olaylar arası ortalama süre × eşik hız < şehir çapı).
- **Dört katmanlı, otomatik test edilen kör test mimarisi** — Kafka ACL +
  PostgreSQL rolü + veri modeli + derleme zamanı içe alma grafiği testi.
  API katmanına kadar uzatıldı (`svc_gateway` de `ground_truth`'u göremez).
- **K10 ölçümü sırasında bulunan ve düzeltilen mimari hata (ADR-35)**:
  run_id-salted bir veritabanı kimliğinin üç ayrı yerde yanlışlıkla
  fiziksel belirlenirlik için de kullanıldığı tespit edildi (%43,7 satır
  uyuşmazlığı), kök nedeniyle birlikte düzeltildi (%0,09'a indirildi).
  Bu bulgunun kendisi de bir ADR olarak belgelendi — "hata bulundu,
  kanıtlandı, düzeltildi" disiplini projenin geneline yayılmıştır.

Tüm ölçümler **ölçümden önce beyan edilmiş eşiklere karşı** yapılmıştır ve
sonuca göre değiştirilmemiştir (plan BÖLÜM J disiplini).

---

## Güvenlik Notları

**Bu kurulum yalnız yerel geliştirme ve gösterim içindir; üretime uygun değildir.**

- **Depodaki servis parolaları gizli değildir.** `*_dev_pw` biçimindeki Kafka ve
  veritabanı rol parolaları (`.env.example`, `Makefile`,
  `004_roles.sql`) herkese açık geliştirme varsayılanlarıdır. Gerçek bir
  dağıtımda hepsi değiştirilmelidir.
- **Portlar yeni kurulumda yalnız `127.0.0.1`'e bağlanır.** Redis'te parola,
  API Gateway'de kimlik doğrulama yoktur; bu servisleri ağa açmayın.
- **Kafka adresi `.env` içindeki `HTS_KAFKA_BIND` ile belirlenir.** Eski bir
  kurulumda bu değeri eklemek Kafka konteynerini yeniden oluşturur. Kafka verisi
  konteyner katmanında durduğundan **topic'ler ve offset'ler silinir.**
- **Grafana parolası** ilk açılışta `GRAFANA_ADMIN_PASSWORD`'dan alınır ve
  `grafana_data` volume'unda saklanır; sonradan `.env`'i değiştirmek yetmez.
- Trafik şifrelenmez (Kafka `SASL_PLAINTEXT`, PostgreSQL `sslmode=disable`).

---

## Dokümantasyon

| Belge | İçerik |
|---|---|
| [`docs/results/small-final/FINAL_RESULTS.md`](docs/results/small-final/FINAL_RESULTS.md) | **Nihai deney sonuçları** ve sınırlılıklar |
| [`docs/results/README.md`](docs/results/README.md) | Sonuç dosyalarının dizini: güncel ve tarihsel ayrımı |
| [`docs/architecture/README.md`](docs/architecture/README.md) | Mimari özet, veri akışı, M0–M3 modelleri |
| [`docs/architecture/adr/`](docs/architecture/adr/README.md) | 42 mimari karar: ADR-01 ve ADR-18–42 ayrı dosyalarda, ADR-02–17 `implementation_plan_v3.0.md` içinde |
| [`docs/results/demo-script.md`](docs/results/demo-script.md) | Adım adım gösterim metni |
| `docs/results/sprint{5,6,7,8}-report.md` | Sprint kapanış raporları, ölçüm kanıtları |
| `docs/results/final-project-review.md` | Mimari inceleme (Temmuz 2026; güncelleme notlarıyla) |
| `docs/results/runnability-analysis.md` | Sıfırdan çalıştırılabilirlik analizi |
| `docs/planning/` | Sprint planları, demo analizi |
| `docs/scientific/` | Çapraz doğrulama, ajan rutini modellemesi notları |
| `make help` | Tüm komutların listesi |

---

## Lisans

Bu proje [MIT Lisansı](LICENSE) ile lisanslanmıştır.
