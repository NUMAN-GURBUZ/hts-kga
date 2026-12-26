# Admin Parolasının Kaynak Koddan Kaldırılması (Faz 3.3)

**Tarih:** 2026-12-16
**Kapsam:** Faz 3.2 raporundaki S-2 bulgusu. `Makefile:525` admin veritabanı parolasını açık metin olarak varsayılan değer şeklinde taşıyordu.
**Kanıt dizini:** `docs/results/secret-removal-faz33/`

Bu raporda ve kanıt dosyalarında parolanın kendisi geçmez. Bütün aramalar değeri `.env`'den okuyup yalnız eşleşme **sayısını** yazdırdı (kanıt dosyalarında eşleşme: 0).

---

## 1. Parola kaynak koddan kaldırıldı

**Özet:**
- **Bulunan kopyalar:** `Makefile` içinde 1 kopya ve testlerde 5 kopya, toplam 6.
- **Kopyaların durumu:** hepsi commit edilmemiş çalışma ağacı değişiklikleriydi (§4).
- **Sonuç:** değişiklikten sonra `.env` dışında hiçbir dosyada parola yok.

```
$ grep -rIlF --exclude-dir=.git -- "$POSTGRES_PASSWORD" . | grep -v '^./.env$'
yok (.env dışında)
```

| Dosya | Önce | Sonra |
|---|---|---|
| `Makefile:525` (`test-adr41-integration`) | `POSTGRES_PASSWORD=$${POSTGRES_PASSWORD:-<gerçek parola>}` | `POSTGRES_PASSWORD="$${POSTGRES_PASSWORD:?…}"` |
| `tests/isolation/k6_runtime_role_test.go` (TestB, TestG, TestH) | `if adminPw == "" { adminPw = "<gerçek parola>" }` | `adminPw := requireAdminPassword(t)` |
| `tests/experiment/ablation_test.go` | aynı geri düşüş | parola yoksa `t.Skip(…)` |
| `tests/experiment/ablation_diagnose_test.go` | aynı geri düşüş | parola yoksa `t.Skip(…)` |

**Komut çıktısında açılan parola da kapatıldı.** Görev, parolanın komut satırlarında ve loglarda görünmemesini istiyordu. Makefile parolayı yalnız bir varsayılan olarak taşımakla kalmıyordu, **Make aşamasında da açıyordu**:
- `make test-integration` normal çıktısında DSN parolayla birlikte basılıyordu; önceki fazlarda logların elle maskelenmesi gerekmişti.
- `@` ile sessizleştirilmiş `psql` satırları da `make -n` çıktısında parolayı gösteriyordu.

Bu yüzden şu kullanımlar da değiştirildi:
- 8 adet `PGPASSWORD=$(POSTGRES_PASSWORD)` kullanımı (`test-db-setup`, `migrate-up`, `migrate-down`, `migrate-status`, `verify-integrity`, `verify-k7`);
- `TEST_PGDSN` tanımı.

**Bilinçli olarak değiştirilmeyenler:**
- `*_dev_pw` geliştirme rol parolaları (`analysis_dev_pw`, `test_dev_pw` …). Bunlar migration 004/007'de ve `.env.example`'da tasarım gereği duruyor; ADR-41 §4/1'de belgelenmiş.
- `PGDSN` (satır 31). Hiçbir tarifte kullanılmıyor, yalnız ortam değişkeni olarak dışa aktarılıyor; çıktıya basılmıyor.
- Bilimsel kod: `cmd/`, `internal/`, `pkg/` değişmedi.

## 2. Yeni parola aktarım yöntemi

Makefile `.env`'i zaten `include .env` + `export` ile yüklüyor (`Makefile:22-28`). Dolayısıyla `POSTGRES_PASSWORD` her tarif kabuğunun ortamında **hazır**. Yeni yazım, değeri Make'in açmasına izin vermiyor, kabuğa bırakıyor:

```make
PGPASSWORD="$${POSTGRES_PASSWORD:?POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin}" psql …
```

- `$$` → Make bunu `$` olarak bırakıyor. Basılan komutta değişkenin **adı** görünüyor, değeri görünmüyor.
- `:?` → tanımsız **veya boş** parolada kabuk komutu çalıştırmadan duruyor. Varsayılan bir parolaya düşülmüyor.
- Parola komut argümanı olarak geçmiyor, yalnız ortam değişkeni (`PGPASSWORD`) olarak aktarılıyor.

Test dosyaları için `requireAdminPassword(t)`, canlı DB'ye erişilemediği durumdaki kuralı uyguluyor: `HTS_REQUIRE_LIVE_DB=1` ise fatal, değilse atla.

**Davranış değişikliği:** `.env` yüklenmeden çalıştırılan düz `go test ./...` içinde TestB, TestG ve TestH artık atlanıyor. Eskiden bu testler sabit parolayla bağlanıyordu. `make test` ve `make test-adr41-integration` `.env`'i dışa aktardığı için bu testleri eskisi gibi çalıştırıyor.

## 3. `.env` ve Git ignore doğrulaması

```
$ git check-ignore -v .env
.gitignore:9:.env	.env
$ git ls-files --error-unmatch .env
error: pathspec '.env' did not match any file(s) known to git
.env geçmişte commit sayısı: 0
```

`.env.example` gerçek parolayı içermiyor (eşleşme 0).

## 4. Git geçmişi ve uzak depo

| Kontrol | Sonuç |
|---|---|
| `git log --all -S<parola>` (17 commit) | **0** commit |
| `git grep` ile tüm commit ağaçlarının içeriği | **0** eşleşme |
| Reflog'daki 34 commit | **0** eşleşme |
| Stash | boş |
| Uzak depo başları (`git ls-remote --heads origin`, salt-okunur) | `main 9fd90d67c`, `development e7c57b909`; **ikisi de yerelde var** ve yukarıdaki taramaya dahil |
| `.env`'in geçmişte commit edilmesi | 0 |

**Sonuç:** parola Git yoluyla **yayımlanmamış**. Bütün kopyalar commit edilmemiş çalışma ağacı değişikliklerindeydi. Geçmiş temizliği gerekmiyor. Parolanın değiştirilmesi Git açısından zorunlu değil. Ancak bu değer başka bir kanalla paylaşıldıysa (ekran görüntüsü, sohbet, yedek) değiştirilmesi önerilir.

**Ek gözlem (düzeltilmedi, kapsam dışı):**
- Docker derlemesinin bağlamı repo kökü ve kökte `.dockerignore` yok. `analysis-engine.Dockerfile` ve `integrity.Dockerfile` derleme aşamasında `COPY . .` yapıyor, yani `.env` **yerel derleme önbelleğine** giriyor.
- Son imaja yalnız ikili kopyalanıyor. `hts-kga-analysis-engine:latest` içinde `.env` dosyası **yok** (`docker export` ile tarandı: 0).
- Önerilen önlem: kökte `.env` satırı içeren bir `.dockerignore`.

## 5. Makefile test sonuçları

### 5.1 Komut çıktısında parola (`make -n`)

| Hedef | Önce | Sonra |
|---|---|---|
| `test-integration` | 1 | **0** |
| `test-adr41-integration` | 1 | **0** |
| `test-db-setup` | 3 | **0** |
| `migrate-up` | 1 | **0** |
| `migrate-status` | 1 | **0** |
| `verify-integrity` | — | **0** |

### 5.2 Fail-closed: `make POSTGRES_PASSWORD= <hedef>`

| Hedef | Çıkış | Parola sızıntısı | Mesaj |
|---|---|---|---|
| `migrate-status` | 2 | 0 | `POSTGRES_PASSWORD tanimli degil - .env dosyasina ekleyin` |
| `test-db-setup` | 2 | 0 | aynı |
| `test-integration` | 2 | 0 | aynı. `go test` **hiç çalışmadı**, kabuk ortam ataması aşamasında durdu |
| `test-adr41-integration` | 2 | 0 | aynı |
| `verify-integrity` | 2 | 0 | aynı |

### 5.3 Geçerli `.env` ile (yalnız test ortamı)

| Komut | Çıkış | Sonuç | Parola sızıntısı |
|---|---|---|---|
| `make migrate-status` | 0 | 10 tablo listelendi (salt-okunur) | 0 |
| `make test-db-setup` | 0 | `hts_kga_test` 001–011 yeniden uygulandı | 0 |
| `make test-integration GOFLAGS=-run=TestP1_AnalysisRole_` | 0 | 6 PASS / 0 FAIL | 0 |
| `make test-adr41-integration POSTGRES_DB=hts_kga_test GOFLAGS=-skip=TestH_` | 0 | 10 PASS / 0 FAIL (A, B, C, D, E, F, G, I, J, K) | 0 |

`TestH` bu koşudan bilinçli olarak çıkarıldı (`-skip`). Bu test her çalıştırmada kalıcı bir `hts_no_gt_test_*` veritabanı bırakıyor; kendi `DROP DATABASE … WITH (FORCE)` temizliği çalışmıyor.

### 5.4 Test dosyalarında fail-closed

```
# POSTGRES_PASSWORD yok
--- SKIP: TestB_AnalysisWrongRoleRejected  (POSTGRES_PASSWORD tanımlı değil (.env); … kaynakta varsayılan parola yok)
--- SKIP: TestG_SuperuserAlwaysRejected
--- SKIP: TestDiagnoseMissingEvents        (-tags=experiment)
# POSTGRES_PASSWORD yok + HTS_REQUIRE_LIVE_DB=1
--- FAIL: TestB_AnalysisWrongRoleRejected
--- FAIL: TestG_SuperuserAlwaysRejected
```

### 5.5 Regresyon

| Komut | Sonuç |
|---|---|
| `go build ./...` | OK |
| `make vet-all` (`-tags=experiment` dahil) | OK |
| `go test ./tests/makefile/ ./tests/isolation/ ./pkg/codeid/` (`.env` yüklü) | 3 paket `ok` |

**Yan etki ve geri alınması:**
- `tests/isolation` paketinin tamamı koşulduğunda `TestH` `hts_no_gt_test_53076` adlı boş bir veritabanı bıraktı (10 MB, tablosu yok).
- Bu fazda oluşturulduğu kesin olduğu için silindi; sayı fazdan önceki 19'a döndü.
- 12 Aralık tarihli `hts_no_gt_test_9156` Faz 3.2'deki `go test ./...` koşusundan kalmış; ona ve daha eski artıklara dokunulmadı.

## 6. Yeni CodeIdentity

| Alan | Pilot (seed 42, r2) | Bu değişiklikten sonra |
|---|---|---|
| `git_head` | `9fd90d67c023…` | `9fd90d67c023…` |
| `worktree_dirty` | true | true |
| `tracked_diff_sha256` | `b23351af2dcf4f95153e58e937877c018a42a157ccc3cc117f34723914ee911b` | **`5e2646e0a78292b437641ba768088d069cd1179537cfd8ad8bc340c2b2b561d2`** |
| `source_tree_sha256` | `acc576449c8a3df9319963cf18f3f8ec216e44ca351077231377958d123f86c3` | **`dd1adc998e4e06b5684db56790cefc427790378852ba43da3c62bb231ce76597`** |
| `go_version` | go1.26.5 | go1.26.5 |

**Değişikliğin tek kaynağı Makefile.** Makefile geçici olarak değişiklik öncesi hâline alınıp kimlik yeniden hesaplandı; sonuç tam olarak pilotun kimliği oldu (`acc57644…` / `b23351af…`). Ardından Makefile geri yüklendi ve SHA-256 eşleşti. Test dosyaları (`tests/`) CodeIdentity kapsamında değil.

**Uyumluluk kuralı gevşetilmedi.** Üretim kodundaki `codeid.Identity.CompatibleWith` ile yapılan karşılaştırma:

```
A-calibration.json: manifest source_tree=acc576449c8a… → UYUMSUZ
B-calibration.json: manifest source_tree=acc576449c8a… → UYUMSUZ
C-calibration.json: manifest source_tree=acc576449c8a… → UYUMSUZ
D-calibration.json: manifest source_tree=acc576449c8a… → UYUMSUZ
```

Pilot kalibrasyon manifestleri yeni kodla **yeniden kullanılamaz**; bu doğru davranış. Yeni deneyler `dd1adc99…` kimliğiyle yeni kalibrasyon üretmelidir. Kimlik ileride yeniden değişirse (ör. Faz 3.2 S-1 gateway düzeltmesi) yeni deneyler o kimliği kullanacaktır.

## 7. Eski seed-42 pilotu değişmeden korundu

| Kontrol | Sonuç |
|---|---|
| `pilot-seed42-r2/99-end/outputs.sha256` | **66 / 66 OK** |
| Pilot manifestlerindeki `code_identity.source_tree_sha256` (A–D) | `acc576449c8a…` (değişmedi) |
| r2 koşularının `run_config.code_identity` değeri (4 koşu) | tek kimlik: `acc576449c8a…` |
| `experiment0` SHA-256 | AYNI |
| `run_config` kimlik listesi (80 koşu) | AYNI |
| Üretim DB sayımları (`run_config`, `hts_records`, `ground_truth`, `estimates`, `cells`, boyut) | AYNI |

Pilot sonuçları tarihsel kimlikleri (`acc57644…`) altında aynen korunuyor. Hiçbir manifest veya kayıt yeni kimlikle uyumluymuş gibi işaretlenmedi.

---

**Değişen dosyalar:**
- `Makefile`
- `tests/isolation/k6_runtime_role_test.go`
- `tests/experiment/ablation_test.go`
- `tests/experiment/ablation_diagnose_test.go`

**Bu fazda yapılmayanlar:** `git add` / commit yapılmadı; deney başlatılmadı; Docker volume'larına ve `HMAC_SALT`'a dokunulmadı.
