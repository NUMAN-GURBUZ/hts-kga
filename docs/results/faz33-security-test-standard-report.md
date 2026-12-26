# Faz 3.3 — Güvenlik Hijyeni ve Test Çalıştırma Standardı

**Tarih:** 2026-12-16
**Kanıt dizini:** `docs/results/faz33-security-test/`
(build logları, bağlam yoklaması, test logları, `summary.txt`). Bu dosyalarda ve bu raporda gizli değer yok; kanıt dosyaları `.env`'deki 8 parola/tuz değeriyle tarandı, eşleşme 0.

## Karar: **NOT READY** (ortam engeli)

**Bu fazın kendi değişiklikleri doğrulandı:**
- `.dockerignore`: derleme bağlamında ve imajlarda `.env` yok.
- Test standardı belgelendi.
- `go test ./...` ve `make test` PASS.
- Korunan verilerin tamamı aynı.

**Tamamlanma ölçütü sağlanamadı:**
- `make test-integration` **20 FAIL** verdi. Hepsinin nedeni aynı: `test topic'leri oluşturulamadı: context deadline exceeded`.
- **Kök neden ortam:** makine açılışında sistem saati NTP tarafından 3 saat geri çekildi. Kafka bu atlamadan önce başlamıştı ve o andan beri broker kendi KRaft controller'ına heartbeat gönderemiyor (§9, A-1).
- Sorun bu fazdaki değişikliklerden **önce** başlamış; Kafka logunda ilk hata, testlerden yaklaşık 1 saat önce görülüyor. Değişikliklerle ilgisi yok.
- Ancak Kafka'ya bağlı uçtan uca davranışın bozulmadığı bu fazda **kanıtlanamadı**.

**Karar READY'ye nasıl çıkar:** Kafka konteyneri yeniden başlatılır (`docker restart hts-kafka`; yeniden oluşturma değil) ve `make test-integration` yeniden koşulur. Restart üretim altyapısına dokunduğu için kullanıcı onayı olmadan yapılmadı.

---

## 1. Başlangıçtaki durum

| Konu | Bulgu |
|---|---|
| `.dockerignore` | **Yoktu** |
| Docker derleme bağlamı | Repo kökü (`docker-compose.yml`: `context: ../..`; `deployments/k8s/README.md`: `docker build … .`) |
| Dockerfile'lar | `deployments/compose/analysis-engine.Dockerfile`, `deployments/compose/integrity.Dockerfile`, `deployments/k8s/Dockerfile` (SERVICE argümanı). Üçü de derleme aşamasında **`COPY . .`** yapıyor; son aşamaya yalnız ikiliyi kopyalıyor. |
| Sonuç | Gerçek `.env` (parolalar, `HMAC_SALT`), `.git` ve 522 MB'lık `docs/` derleme bağlamına ve derleme aşamasının katmanına giriyordu. Son imajda `.env` yoktu (Faz 3.3 parola raporu: `docker export` ile 0). |
| Yerel BuildKit önbelleği | Faz başında 1,48 GB, eski derlemelerden kalma. Önceki derlemelerin bağlam kopyaları `.env` içeriyor olabilir; silinmedi. |
| `.gitignore` | `.env`, `*.log`, `bin/`, `.run/` var. `.env` izlenmiyor ve geçmişte hiç commit edilmemiş. |
| CI | **Yok.** `.github/`, `.gitlab-ci.yml`, `.circleci/`, `Jenkinsfile`, `.drone.yml` bulunmuyor. |
| `HTS_REQUIRE_LIVE_DB` | Yalnız `make test-adr41-integration` (`Makefile:524`) veriyor; yalnız `tests/isolation/k6_runtime_role_test.go` okuyor (erişilemedi/parola yok → atla yerine fatal). |
| README | `make test` için "altyapı gerekmez" diyordu. **Yanlış:** `tests/isolation` canlı DB'ye ulaşırsa ona bağlanıyor, ulaşamazsa sessizce atlıyor. |

## 2. Yapılan değişiklikler

1. **`.dockerignore` eklendi** (repo kökü). Dışlananlar:
   - sırlar: `.env`, `.env.*`, `**/.env`, `**/.env.*`;
   - Git: `.git`, `.gitignore`, `.dockerignore`;
   - yerel çıktılar: `**/*.log`, `.run/`, `bin/`, `**/*.test`, `**/*.out`;
   - derlemeyle ilgisi olmayan büyük dizinler: `docs/`, `tubitak_2209a_gorseller/`, `tests/`;
   - editör ve işletim sistemi dosyaları.

   **Gerekli dosyalar dışlanmadı.** Derleme `go.mod`, `go.sum`, `cmd/`, `internal/`, `pkg/` ve `proto/`'ya ihtiyaç duyuyor, `go:embed` yok.

   **`.env.example` da dışarıda.** Sır içermiyor, ama derlemede veya imajda kullanılmıyor.

   **`.git`'i dışlamak davranış değiştirmedi.** Mevcut imajın ikilisinde zaten VCS bilgisi yok (`go version -m`: yalnız `go1.26.5`). Alpine'da git olmadığı için Go `vcs.revision` gömmüyor.

2. **README "Test çalıştırma standardı" bölümü** (§4). Yanlış "altyapı gerekmez" ifadesi düzeltildi. Her komutun kapsamı, ortam eksikken ne yaptığı, zorunlu set, SKIP'in nasıl görüleceği ve `HTS_REQUIRE_LIVE_DB=1` kuralı belgelendi.

**Değiştirilmeyenler:**
- Makefile, test kodu, ürün kodu, Dockerfile'lar ve Compose dosyası.
- Mevcut test komutları zaten doğru davranıyor (§4). CI olmadığı için yeni bir mekanizma yerine belgeleme tercih edildi.

## 3. `.dockerignore` ve derleme bağlamı doğrulaması

**Bağlam yoklaması:** bağlam, katman oluşturmayan bir bind mount ile listelendi (`build-context-probe.log`):

```
transferring context: 1.21MB
ust_duzey: LICENSE Makefile README.md cmd configs deployments go.mod go.sum implementation_plan_v3.0.md internal pkg proto scripts web
env_benzeri_dosya_sayisi: 0
git_dizini: YOK
log_dosyasi: 0
docs_dizini: YOK
go_mod: VAR  proto: VAR
toplam_dosya: 281  boyut: 3.2M
```

Bağlam yaklaşık 528 MB'tan 3,2 MB'a indi.

**Gerçek derlemeler:** çıktı `--output type=tar` ile alınıp dosya listesi tarandı. Diske yeni imaj etiketi yazılmadı.

| Derleme | Çıkış | Dosya | `.env*` | `.git/` |
|---|---|---|---|---|
| analysis-engine son imaj | 0 | 963 | **0** | 0 |
| analysis-engine **derleme aşaması** (`--target build`, `COPY . .` katmanı) | 0 | 31.371 | **0** | 0 |
| integrity son imaj | 0 | 963 | **0** | 0 |
| k8s Dockerfile, `SERVICE=gateway`, son imaj | 0 | 963 | **0** | 0 |

- Son imajlar `usr/local/bin/{analysis-engine,integrity,service}` içeriyor.
- `docker compose … config --quiet` geçerli.
- Derleme loglarında gizli değer eşleşmesi 0.

## 4. Hangi komut hangi kapsamda çalışıyor

| Komut | Gerçek davranış (bu fazda ölçüldü) |
|---|---|
| `go test ./...` (`.env` yok, `env -i`) | 36 paket `ok`; **1097 PASS / 0 FAIL / 53 SKIP**. SKIP'ler: 47 `tests/integration` altyapı testi, P32 (isteğe bağlı), TestB/TestG/TestH (admin parolası yok). Dev parolalı rol testleri (A, C, F, I, J, K) yerel DB'ye ulaşıp **çalıştı**. |
| `make test` (`-race`, `.env` dışa aktarılıyor) | 36 paket `ok`; **1099 PASS / 0 FAIL / 50 SKIP**. TestB ve TestG **PASS**. SKIP'ler: 47 `tests/integration` + P32 + 2 alt test. |
| `make test-integration` | `HTS_TEST_*` değişkenlerinin hepsi Makefile'dan geliyor; altyapı yüzünden atlama yok, bağlantı kurulamazsa FAIL. Faz 3.2'deki ölçüm: 70 PASS / 0 FAIL / 1 SKIP (P32). Bu fazda Kafka nedeniyle 41 PASS / **20 FAIL** / 1 SKIP. **Testler başarısızlığı gizlemedi.** |
| `make test-adr41-integration` | `HTS_REQUIRE_LIVE_DB=1`; erişim veya parola yoksa FAIL. Faz 3.3 parola raporunda 10/10 PASS. |

**Sorulara cevaplar:**

1. **`make test` TestB, TestG ve TestH'yi çalıştırıyor mu?** Evet. `.env` `include` + `export` ile dışa aktarılıyor; TestB ve TestG PASS. TestH de normalde çalışıyor; bu fazda yalnız artık veritabanı bırakmaması için `-skip=TestH_` ile dışarıda tutuldu (§6).
2. **CI hangi komutu çalıştırıyor?** CI yok.
3. **CI canlı DB testlerini sessizce atlıyor olabilir mi?** CI olmadığı için geçerli değil. Yerelde iki risk var:
   - `make test`, `tests/integration` paketini `ok` olarak gösterip 47 testi atlıyor. Makefile bunu bir notla söylüyor ve zorunlu set ayrıca `make test-integration`'ı içeriyor.
   - DB'ye erişilemezse `tests/isolation` testleri `make test`'te atlanıyor; zorunlu yol `make test-adr41-integration` (`HTS_REQUIRE_LIVE_DB=1`).
4. **`HTS_REQUIRE_LIVE_DB=1` nerede?** Yalnız `test-adr41-integration` veriyor, yalnız `tests/isolation` okuyor.
5. **Yalnız `go test ./...` çalıştıran geliştirici eksikliği anlar mı?** `-v` olmadan anlamaz; paket satırı `ok` yazar. README artık bunu açıkça yazıyor ve SKIP sayısının nasıl görüleceğini gösteriyor.

## 5. CI

Mevcut değil. Yeni bir CI kurulmadı (görevin talimatı).

## 6. Çalıştırılan testler

| Komut | Çıkış | Süre | PASS | FAIL | SKIP |
|---|---|---|---|---|---|
| `go vet ./...` | 0 | — | — | — | — |
| `make vet-all` | 0 | — | — | — | — |
| `env -i … go test -count=1 -v ./...` | 0 | 57 s | 1097 | 0 | 53 |
| `make test GOFLAGS='-v -skip=TestH_ -timeout=30m'` | 0 | 295 s | 1099 | 0 | 50 |
| `make test-integration` | **2** | 600 s | 41 | **20** | 1 |
| Docker derlemeleri (4) + bağlam yoklaması | 0 | 7–39 s | — | — | — |

**`make test` notları:**
- **`-skip=TestH_`:** TestH her koşuda üretim PostgreSQL sunucusunda kalıcı bir `hts_no_gt_test_<n>` veritabanı oluşturuyor ve temizliği çalışmıyor. Bu faz veritabanı silmeyi yasakladığı için yeni artık bırakmamak adına test dışarıda tutuldu. TestH, Faz 3.3 parola fazında PASS'ti.
- **`-timeout=30m`:** race modunda `tests/consistency` 10 dk varsayılan sınırına yakın (Faz 3.2, S-7).

**`make test-integration` başarısızlıkları:** 20'sinin 20'si `test topic'leri oluşturulamadı: context deadline exceeded`. Etkilenen testler:
- `TestAnalysisPipeline_EndToEnd` (×4 alt test);
- integrity testleri (×5);
- `TestKafkaIsolation_*` (×2);
- `TestP1_ProductionPipeline_…`;
- `TestPersisters_*` (×2);
- `TestValidation_*` (×5).

Birikmiş 30 s'lik beklemeler paketi 10 dk sınırına taşıdı; o anda çalışan `TestValidation_HaversineCrossCheck` kesildi. Kafka gerektirmeyen 41 test PASS.

## 7. Değiştirilen dosyalar

| Dosya | Durum | CodeIdentity kapsamında mı? |
|---|---|---|
| `.dockerignore` | yeni | Hayır |
| `README.md` | "Testlerin Çalıştırılması" bölümü | Hayır |
| `docs/results/faz33-security-test-standard-report.md` | yeni | Hayır |
| `docs/results/faz33-security-test/` | yeni (kanıtlar, 472 KB) | Hayır (`docs/results` dışlanıyor) |

**CodeIdentity değişmedi:**
- `source_tree_sha256` = `dd1adc998e4e…`
- `tracked_diff_sha256` = `5e2646e0a782…`

İkisi de Faz 3.3 parola düzeltmesinden sonraki değerle aynı. `git add` veya commit yapılmadı.

## 8. Eski pilot ve üretim verilerinin korunması

| Kontrol | Sonuç |
|---|---|
| `pilot-seed42-r2/99-end/outputs.sha256` | **66 / 66 OK** |
| Pilot kalibrasyon manifestleri A–D, `code_identity.source_tree_sha256` | `acc576449c8a…` (değişmedi) |
| `experiment0` SHA-256 | AYNI |
| `run_config` kimlikleri (80 koşu) | AYNI |
| Üretim DB sayımları (`run_config`, `hts_records`, `ground_truth`, `estimates`, `cells`, boyut) | AYNI |
| Üretim Kafka offset'leri (`hts.records`, `hts.groundtruth`; en erken/en geç) | AYNI. Eski anlık görüntü dosyasının fazladan satırı olan `groups: 269` ayrıca ölçüldü: 269, aynı. |
| `hts_no_gt_test_*` veritabanı sayısı | 19 (fazdan önceyle aynı) |
| Test topic'leri | 0 kaldı |

Üretim veritabanına ve üretim topic'lerine yazılmadı. Veritabanı, Kafka verisi, Docker imajı, volume ya da önbellek silinmedi.

## 9. Açık kalan sorunlar

| # | Önem | Sorun | Gerekli işlem |
|---|---|---|---|
| A-1 | **Yüksek (engelleyici)** | Kafka broker controller'a heartbeat gönderemiyor (`Unable to send a heartbeat because the RPC got timed out`, 06:35Z'den beri sürekli). Topic oluşturma ve producer ID ayırma zaman aşımına düşüyor. Healthcheck yalnız portu kontrol ettiği için "healthy" görünüyor. Neden: makine açılışından ~20 s sonra NTP saati 3 saat geri çekti (`systemd-resolved: Clock change detected`, 09:34:56 → yerel saat 12:34'ten 09:34'e); Docker ve Kafka atlamadan önce başlamıştı. | Kullanıcı onayıyla `docker restart hts-kafka` (yeniden oluşturma değil: veri konteyner katmanında `/tmp/kafka-logs` içinde, restart'ta korunur), sonra `make test-integration`. Recreate (`docker compose up -d kafka`) SCRAM kimliklerini ve mesajları siler (Sprint 8 notu); **yapılmamalı**. |
| A-2 | Orta | Disk **%99 dolu, 1,9 GB boş.** Bu fazdaki doğrulama derlemeleri BuildKit önbelleğini 1,48 GB'tan 3,56 GB'a çıkardı (+2,08 GB). | Kullanıcı kararı: `docker builder prune`. Yalnız önbelleği siler, imaj ve volume'lara dokunmaz. Faz öncesindeki 1,48 GB eski derlemelerden kalma; o derlemelerin bağlam kopyalarında `.env` bulunabilir, bu yüzden temizlenmesi önerilir. |
| A-3 | Orta | `tests/isolation`'daki TestH her koşuda kalıcı bir `hts_no_gt_test_<n>` bırakıyor (19 adet birikmiş); `DROP DATABASE … WITH (FORCE)` temizliği çalışmıyor. `make test` bunu her koşuda tekrarlıyor. | Faz 3.4: temizlik hatasını bulup düzeltmek (test kodu, CodeIdentity dışı). |
| A-4 | Düşük | `make test`, `tests/isolation` canlı rol testlerini `.env`'deki `POSTGRES_DB` üzerinden **üretim** veritabanına (`hts_kga`) bağlıyor. TestH dışında yalnız okuma ve yetki reddi sınanıyor. | Faz 3.4: bu testleri `hts_kga_test`'e yönlendirmek veya ayrı bir hedefe taşımak. |
| A-5 | Düşük | Test DB'sinde koşu birikiyor (şu an 67). Bazı entegrasyon testleri kendi koşusunu silmiyor (Faz 3.2, S-6). | Faz 3.4 (test hijyeni). |
| A-6 | Düşük | Race modunda `tests/consistency` 10 dk sınırına yakın (Faz 3.2, S-7). | Faz 3.4: `make test`'e açık bir `-timeout` eklemek (Makefile değişikliği CodeIdentity'yi değiştirir). |

Faz 3.2'den devam eden açık maddeler: S-1 gateway `/subscribers` zaman aşımı, S-3 UFW nedeniyle Prometheus'un toplama yapamaması, S-4 admin DB rolüyle çalışan servisler, S-5 açık portlar.

## 10. Faz 3.4 için yalnız gerekli teknik işler

1. **Kafka'yı onarmak ve doğrulamak (A-1):** kullanıcı onayıyla `docker restart hts-kafka`, ardından broker loglarında heartbeat hatasının kesildiğini görmek ve `make test-integration`'ı koşmak (beklenen: 70 PASS / 0 FAIL / 1 SKIP). Bu fazın kararı ancak o zaman READY'ye çıkar. Kalıcı önlem olarak, saat atlaması sonrasında Kafka'nın yeniden başlatılması işletim notuna eklenmeli.
2. **Disk (A-2):** kullanıcı kararıyla `docker builder prune`. 20 tekrarlı matristen önce depolama denetimindeki Kafka retention ve temizlik kararlarıyla birlikte ele alınmalı.
3. **Test hijyeni (A-3, A-5):** TestH temizlik hatasının düzeltilmesi ve kendi koşusunu silmeyen entegrasyon testlerinin bulunması. Yalnız test kodu; CodeIdentity etkilenmez.
4. **İsteğe bağlı (A-4, A-6):** canlı rol testlerinin test DB'sine yönlendirilmesi ve `make test` için açık zaman aşımı. Makefile'a dokunduğu için CodeIdentity değişir; yeni deneylerden önce tek seferde yapılması önerilir.
