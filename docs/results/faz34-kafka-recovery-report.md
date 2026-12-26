# Faz 3.4 — Kafka Kurtarma ve Entegrasyon Doğrulaması

**Tarih:** 2026-12-16
**Kapsam:** Kullanıcı onayıyla iki ortam işlemi: (1) `docker builder prune`, (2) `docker restart hts-kafka`; ardından uygulama düzeyinde Kafka doğrulaması ve `make test-integration`. Kod değişikliği yapılmadı.
**Kanıt dizini:** `docs/results/faz34-kafka-recovery/` (680 KB). Kanıtlar `.env`'deki gizli değerlerle tarandı, eşleşme 0.

## Karar: **READY WITH LIMITATIONS**

- **Kafka:** yeniden başlatıldıktan sonra uygulama düzeyinde sağlıklı.
- **Entegrasyon testleri:** `make test-integration` beklenen sonucu verdi: **70 PASS / 0 FAIL / 1 SKIP** (isteğe bağlı `TestP32_…`).
- **Korunan veriler:** üretim verisi, Kafka offset'leri ve kabul edilmiş pilot değişmedi.

**Sınırlamalar:**
- **TestH** (`tests/isolation`) bu fazda bilinçli olarak çalıştırılmadı. İzolasyon ve temizlik sorunu açık (§6).
- **Disk** hâlâ dar: 2,5 GB boş, %98 dolu.
- BuildKit önbelleğinin 3,0 GB'lık "paylaşımlı" kısmı varsayılan `docker builder prune` ile silinmedi (§1).
- Faz 3.2'den devam eden açık maddeler (§6).

---

## 1. Disk alanı ve derleme önbelleği

| An | Boş alan | Doluluk | BuildKit önbelleği |
|---|---|---|---|
| Başlangıç (`00-before-*`) | **2,1 GB** | %98 | 3,56 GB (2,96 GB paylaşımlı + 598 MB özel) |
| `docker builder prune -f` sonrası (`01-after-prune-*`) | **2,7 GB** | %98 | 3,01 GB (2,96 GB paylaşımlı + 45 MB özel) |
| Entegrasyon testleri sonrası (`04-end-*`) | **2,5 GB** | %98 | 3,01 GB |

**Temizlik:**
- Komut: yalnız `docker builder prune -f`. `-f` yalnız onay sorusunu atlıyor, kapsamı değiştirmiyor. Silinen önbellek: **553,4 MB**.
- `docker system prune`, `docker volume prune`, `compose down -v` veya `--all` **kullanılmadı**.

**Temizlik imajlara ve konteynerlere dokunmadı.** Başlangıç ve temizlik sonrası listeler birebir karşılaştırıldı:

```
images: AYNI              (8 imaj, kimlik ve özet dahil)
containers: AYNI          (5 konteyner)
containers-detail: AYNI   (konteyner kimliği, başlangıç zamanı, restart sayısı)
volumes: AYNI             (47 volume)
```

**Kalan 2,96 GB:** BuildKit bu önbelleği imaj katmanlarıyla "paylaşımlı" olarak işaretliyor. Varsayılan `docker builder prune` yalnız kullanılmayan, paylaşımsız önbelleği siliyor. Kalan kısmın içinde eski derlemelerin `COPY . .` katmanları (Faz 3.3 öncesi, `.env` içerebilir) olabilir. Silinmesi için `docker builder prune --all` gerekiyor. Onaylanan kapsam bu olmadığı için **yapılmadı**.

Testler sonrası boş alandaki ~0,2 GB düşüş entegrasyon testlerinin test DB'si ve WAL büyümesinden kaynaklanıyor.

## 2. Host saati

`timedatectl status` (`timedatectl-status.txt`):

```
System clock synchronized: yes
NTP service: active
RTC time = Universal time (08:01:16)
Server: ntp.ubuntu.com · Offset: -5.405ms · Poll interval: 34min 8s (azami) · Leap: normal
```

- Son iki saatteki tek saat değişikliği açılıştaki olay (`09:34:56 systemd-resolved: Clock change detected`); sonrasında atlama yok.
- Yoklama aralığının azami değerde olması senkronizasyonun oturduğunu gösteriyor.
- **Saat stabil** kabul edildi ve restart yapıldı.

## 3. Kafka'nın yeniden başlatılması

| Kontrol | Sonuç |
|---|---|
| Komut | `docker restart hts-kafka` (çıkış 0), zaman 08:01:55Z |
| Konteyner kimliği | Öncesi = sonrası = `230309bb85c9` (yeniden **oluşturulmadı**; konteyner katmanındaki veri korundu) |
| Port healthcheck | `healthy`. Tek başına yeterli kabul edilmedi. |
| Broker yaşam döngüsü | `08:02:11,354 STARTING → RECOVERY`, `08:02:11,388 RECOVERY → RUNNING`, `08:02:11,393 Kafka Server started` |
| Heartbeat hatası | Restart'tan önce açılıştan beri sürekli. Sonra: yalnız 1 satır (08:01:50), o da eski sürecin kapanmadan önceki satırı. **RUNNING'den sonra 0 ERROR, 0 WARN, 0 heartbeat hatası** |

Not: açılıştaki satırlar Docker'a saat atlamasından önceki (ileri) zamanla kaydedildiği için `docker logs --since` eski satırları da getiriyor. Satırlar Kafka'nın kendi zaman damgasına göre süzüldü (`kafka-after-restart.log`).

## 4. Broker ve topic düzeyinde sağlık kontrolleri

`kafka-health-checks.txt`, admin dinleyicisi `localhost:9094`:

| # | Kontrol | Sonuç |
|---|---|---|
| 1 | Broker bağlantısı (`kafka-broker-api-versions`) | `localhost:9094 (id: 1 rack: null) -> (…)`. Yanıt alındı. |
| 2 | Metadata (`kafka-topics --describe hts.records`) | `PartitionCount: 4 · ReplicationFactor: 1 · retention.ms=604800000` |
| 3 | Topic listeleme | `__consumer_offsets hts.groundtruth hts.records` |
| 4 | İzole test topic oluşturma (`hts.test.faz34.5e4e48b6.probe`) | `Created topic …` (1.285 ms). Restart öncesi aynı işlem zaman aşımına düşüyordu. |
| 5 | Mesaj gönderme (3 mesaj) | producer çıkışı 0. Konsol producer'ı idempotent olduğu için producer ID ayırma da çalıştı; restart öncesi `COORDINATOR_LOAD_IN_PROGRESS` ile düşüyordu. |
| 6 | Mesaj alma (tüketici grubu yok, bölüm ataması) | `faz34-probe-1/2/3` · `Processed a total of 3 messages` |
| 7 | Test topic offset'i | `hts.test.faz34.5e4e48b6.probe:0:3` |
| — | Temizlik | Yalnız bu probe topic'i silindi (testlerin kendi topic'lerini silmesiyle aynı). |

SASL/SCRAM uygulama yolu (`svc_test` → `hts.test.integ.<uuid>.*`, `:9092`) entegrasyon testlerinde ayrıca sınandı (§5).

**Restart öncesi ve sonrası Kafka durumu** (`02-before-restart-*` ↔ `03-after-restart-*`):

```
kafka-offsets: AYNI       (hts.records, hts.groundtruth; en erken / en geç, bölüm bazında)
kafka-groups: AYNI        (269 tüketici grubu)
kafka-topics: AYNI        (3 topic)
kafka-scram-users: AYNI   (svc_analysis, svc_gt_persister, svc_integrity, svc_records_persister, svc_simulator, svc_test)
```

Üretim topic'lerine mesaj yazılmadı. Offset sıfırlanmadı, üretim topic'i silinmedi, SCRAM kimlikleri değiştirilmedi.

## 5. Entegrasyon testleri

```
$ make test-integration
make-test-integration exit=0 sure=385s PASS=70 FAIL=0 SKIP=1
--- SKIP: TestP32_ExperimentCalibrationAndValidation_EndToEnd (0.00s)
ok  	github.com/NUMAN-GURBUZ/hts-kga/tests/integration	383.938s
```

- **Tek çalıştırma:** yeniden deneme yapılmadı.
- **Beklenen sonuçla aynı:** 70 / 0 / 1. Tek SKIP, `HTS_RUN_P32_E2E=1` ile açılan isteğe bağlı test.
- **Önceki başarısızlıklar geçti:** Faz 3.3'te Kafka nedeniyle başarısız olan 20 testin hepsi geçti. Bunlar:
  - `TestAnalysisPipeline_EndToEnd` ×4;
  - integrity testleri ×5;
  - `TestKafkaIsolation_*`;
  - `TestP1_ProductionPipeline_…`;
  - `TestPersisters_*`;
  - `TestValidation_*`.
- **Test artıkları:** test sonrası `hts.test.*` topic'i kalmadı (0).
- **TestH çalışmadı:** bu hedef yalnız `./tests/integration/...` paketini koşuyor; TestH `tests/isolation` paketinde.

Tam log: `make-test-integration.log`, gizli değerler maskelenmiş.

## 6. Üretim verileri ve eski pilotun korunması

`protection-checks.txt`:

| Kontrol | Sonuç |
|---|---|
| `pilot-seed42-r2/99-end/outputs.sha256` | **66 / 66 OK** |
| Pilot kalibrasyon manifestleri A–D, `code_identity.source_tree_sha256` | `acc576449c8a…` (değişmedi) |
| `experiment0` SHA-256 | AYNI |
| `run_config` kimlikleri (80 koşu) | AYNI |
| Üretim DB sayımları (`run_config`, `hts_records`, `ground_truth`, `estimates`, `cells`, boyut) | AYNI |
| Üretim Kafka offset'leri | Restart öncesi = sonrası = test sonrası; Faz 3.2 sonuyla da AYNI |
| Tüketici grubu sayısı | 269 (aynı) |
| `hts_no_gt_test_*` veritabanları | 19 (aynı; TestH çalışmadı) |
| CodeIdentity `source_tree_sha256` | `dd1adc998e4e…` (Faz 3.3 parola düzeltmesinden sonraki değer; değişmedi) |
| Docker imajları, volume'lar, konteynerler (faz sonu ↔ başlangıç) | AYNI |
| Git | `git add` / commit yapılmadı; kod dosyası değişmedi |

## 7. Açık kalan sorunlar

| # | Sorun | Önerilen iş |
|---|---|---|
| **TestH** | `tests/isolation/k6_runtime_role_test.go` içindeki `TestH_MissingGroundTruthTableRejected`, `.env`'deki `POSTGRES_DB` üzerinden üretim PostgreSQL sunucusunda `CREATE DATABASE hts_no_gt_test_<n>` çalıştırıyor. `DROP DATABASE … WITH (FORCE)` temizliği çalışmıyor: 19 artık birikmiş. `make test` ve `make test-adr41-integration` her koşuda bir tane daha bırakıyor. | Ayrı bir çalışmada: (1) temizliğin neden başarısız olduğunu bulmak (açık havuz bağlantısı veya bağlam iptali olabilir); (2) testi üretim sunucusundan ayırmak (test DB'sine veya ayrı bir izole örneğe yönlendirmek). Düzeltilene kadar TestH'siz çalıştırma: `GOFLAGS=-skip=TestH_`. Biriken 19 artığın silinmesi kullanıcı kararı. |
| Disk | 2,5 GB boş (%98). | 20 tekrarlı matristen önce: depolama denetimindeki Kafka retention ve koşu sonrası temizlik kararları; isteğe bağlı `docker builder prune --all` (ayrı onayla). |
| Kafka ve saat | Açılışta NTP saat düzeltmesi Kafka KRaft broker'ını bozabiliyor; healthcheck bunu göstermiyor. | İşletim notu: açılıştan sonra `docker logs hts-kafka \| grep 'Unable to send a heartbeat'`; varsa saat stabil olduktan sonra `docker restart hts-kafka`. |
| Test DB büyümesi | `hts_kga_test` içinde 72 koşu; bazı entegrasyon testleri kendi koşusunu silmiyor (bu koşuda +5). | Test hijyeni çalışmasıyla birlikte. |
| Faz 3.2'den devam eden | S-1 gateway `/subscribers` zaman aşımı; S-3 UFW nedeniyle Prometheus'un toplama yapamaması; S-4 admin DB rolüyle çalışan servisler; S-5 açık portlar ve parolasız Redis; S-7 race modunda tutarlılık testlerinin 10 dk sınırına yakınlığı. | Önceki raporlardaki önerilere göre. |

**Faz 3.3 kararının güncellenmesi:** Faz 3.3 raporundaki NOT READY yalnız Kafka engeline bağlıydı. Bu fazda `make test-integration` 70/0/1 ile geçtiği için o engel kalktı.
