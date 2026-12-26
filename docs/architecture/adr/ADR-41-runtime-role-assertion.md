# ADR-41 — Çalışma Zamanı Rol Doğrulaması ve Ground Truth Yetki Ayrımı

- **Durum:** Kabul edildi (uygulanmış, canlı doğrulanmış)
- **Bağlam:** K6 kör testi · ADR-09 · ADR-32 · migration 004, 007
- **Karar kaydının yazıldığı tarih:** 2026-12-11 (Faz 2.3)

> **Bu kaydın gecikmesi hakkında.** Karar ve kodu Faz 2.1/2.2'de uygulandı;
> `Makefile` hedefi (`test-adr41-integration`), sabitler (`RoleAnalysis`,
> `RoleIntegrity`) ve hata mesajları ADR-41'e atıf yapıyordu ama dosya
> yoktu. Faz 2.3 devir denetiminde eksiklik tespit edildi. Bu kayıt, **mevcut
> kaynak koddan ve canlı test çıktılarından** geriye dönük olarak yazılmıştır;
> koddan doğrulanamayan hiçbir güvenlik iddiası içermez.

---

## 1. Bağlam

Projenin temel bilimsel güvenlik koşulu, analiz motorunun Ground Truth'u
görmemesidir. Analiz motoru GT'yi görebilseydi, ürettiği konum güven
bölgeleri bir tahmin değil, bilinen cevabın etrafına çizilmiş bir çember
olurdu ve bütün ablation karşılaştırması anlamsızlaşırdı.

K6 kör testi bu izolasyonu **dört katmanda** kurar:

| Katman | Mekanizma | Nerede |
|---|---|---|
| 1 | Kafka ACL: `svc_analysis` → `hts.groundtruth` → DENY | ADR-32, `scripts/seed-kafka.sh` |
| 2 | PostgreSQL rol yetkisi: `ground_truth` üzerinde GRANT yok | migration 004 |
| 3 | `injected_rule` sütunu yalnızca `ground_truth`'ta | migration 001, 006 |
| 4 | Go import grafiği: `internal/analysis/*` → `internal/simulator/*` yasak | ADR-20 |

İkinci katmanın bir boşluğu vardı: **GRANT'ın yokluğu, bağlantının o rolle
kurulduğunu garanti etmez.** Servis yanlışlıkla `hts_admin` DSN'iyle
başlatılırsa, migration 004'ün bütün REVOKE'ları etkisiz kalır — çünkü
`hts_admin` her şeyi görür. Yetki modeli doğruydu, ama **hangi kimlikle
bağlanıldığı denetlenmiyordu.**

Bu, sessiz bir başarısızlık biçimidir: sistem çalışmaya devam eder, testler
geçer, sonuçlar üretilir — ve hiçbiri kör değildir.

## 2. Karar

Analiz ve Bütünlük motorları için üç kural, **fail-closed** olarak uygulanır:

### 2.1 Kimlik ortamdan gelir, fallback yoktur

`postgres.AnalysisDSNFromEnv()` ve `postgres.IntegrityDSNFromEnv()`
([assert_role.go](../../../internal/storage/postgres/assert_role.go)) DSN'i
yalnızca servise ait ortam değişkenlerinden kurar:

```
HTS_ANALYSIS_DB_USER      HTS_ANALYSIS_DB_PASSWORD
HTS_INTEGRITY_DB_USER     HTS_INTEGRITY_DB_PASSWORD
```

Biri eksikse **hata döner**. `hts_admin`'e ya da genel `PGDSN`'e düşen bir
yedek yol yoktur; eksik yapılandırma servisin yanlış kimlikle çalışmasına
değil, hiç çalışmamasına yol açar.

Parola ve kullanıcı adı `net/url` ile RFC 3986 uyumlu kaçışlanır: `%`, `:`,
`@`, `/`, `?` içeren bir parola DSN'i bozup bağlantıyı beklenmedik bir
kullanıcıya yöneltemez.

### 2.2 Her bağlantı rolünü kanıtlar

`postgres.NewPoolWithRole` (`postgres.go:29`) havuzun
`pgxpool.Config.AfterConnect` kancasına `AssertSessionRole`'ü bağlar. Denetim
**her yeni fiziksel bağlantıda** koşar — havuz büyüdüğünde sonradan açılan
bağlantılar da denetlenir; tek seferlik bir açılış kontrolü bunu kaçırırdı.

Tek SQL sorgusuyla beş değer okunur ve dördü zorlanır:

1. `current_user = expectedRole`
2. `session_user = expectedRole` — `SET ROLE` ile maskelenmiş bir superuser
   oturumunu yakalar.
3. `current_setting('is_superuser') = 'off'`
4. `expectedRole ∈ {svc_analysis, svc_integrity}` ise:
   - `to_regclass('public.ground_truth') IS NOT NULL` — tablo **var olmalıdır**;
   - `has_table_privilege(...) OR has_any_column_privilege(...)` **false olmalıdır**.

Herhangi biri sağlanmazsa bağlantı reddedilir ve havuz açılmaz.

### 2.3 Tablonun yokluğu "güvenli" sayılmaz

Dördüncü kuralın ilk yarısı ilk bakışta gereksiz görünür: `ground_truth` yoksa
analiz onu zaten okuyamaz. Ama o durumda **yetki doğrulanamaz**, yani
izolasyonun kanıtı kaybolur. Boş bir şemaya, yanlış bir veritabanına veya
migration'ı koşmamış bir ortama bağlanan servis "GT'ye erişimim yok" diye
rapor ederdi — doğru cümle ama yanlış gerekçeyle, ve o ortamda hiçbir
izolasyon iddiası sınanmamış olurdu.

Bu yüzden tablonun yokluğu da fail-closed hatadır. `has_any_column_privilege`
de aynı nedenle eklendi: tablo düzeyinde GRANT olmadan tek bir sütun üzerinde
verilmiş bir yetki, tablo düzeyi denetimini atlatırdı.

## 3. Test kanıtları

Canlı PostgreSQL üzerinde 11 test
([k6_runtime_role_test.go](../../../tests/isolation/k6_runtime_role_test.go)):

| Test | Ne kanıtlar |
|---|---|
| A | `svc_analysis` doğru rolle bağlanabilir (kapı aşırı kısıtlı değil) |
| B | Analysis beklenen rol dışı bir kimlikle bağlanamaz |
| C | `svc_analysis` → `ground_truth` SELECT reddedilir |
| D | `HTS_ANALYSIS_DB_USER` eksikse DSN kurulmaz |
| E | `HTS_ANALYSIS_DB_PASSWORD` eksikse DSN kurulmaz |
| F | Integrity yanlış rolle bağlanamaz |
| G | Superuser bağlantısı her hâlde reddedilir |
| H | `ground_truth` tablosu yoksa bağlantı reddedilir |
| I | Özel karakterli parola doğru kaçışlanır |
| J | `svc_integrity` doğru rolle bağlanabilir |
| K | `svc_integrity` → `ground_truth` SELECT reddedilir |

Koşum: `make test-adr41-integration` (veya `go test ./tests/isolation/`).
Faz 2.3 ölçümü: **11/11 PASS**, canlı `hts-postgres` üzerinde, SKIP yok.

Dördüncü katmanın (import grafiği) testleri aynı pakette ayrıca koşar ve
`internal/analysis/*`'ın bağımlılık kapanışında `internal/simulator/*`
bulunmadığını doğrular.

Faz 2.3'te ayrıca ayrı `hts_kga_test` veritabanı kuruldu ve orada da
`svc_analysis`'in `ground_truth` üzerinde **hiçbir** yetkisi olmadığı
doğrulandı: yetki modeli şemayla birlikte taşınıyor, tek bir veritabanına
elle verilmiş bir ayrıcalık değil.

## 4. Bilinen sınırlamalar

Bu kayıt yalnızca koddan doğrulanabilen şeyi iddia eder. Sınırlar:

1. **Geliştirme parolaları kaynak kontrolünde.** migration 004/007 rolleri
   `analysis_dev_pw`, `integrity_dev_pw`, `gateway_dev_pw` gibi sabit
   parolalarla oluşturur. Bu bir geliştirme kolaylığıdır; üretim dağıtımında
   rollerin parolaları dışarıdan verilmelidir. Mevcut tehdit modeli tek
   makinede koşan sentetik veridir.

2. **Kapı yalnızca iki rolü kapsar.** `AssertSessionRole`'ün GT denetimi
   `svc_analysis` ve `svc_integrity` için çalışır. `svc_gateway`,
   `svc_validation` ve `svc_gt_persister` için rol/superuser denetimi
   uygulanır ama GT yasağı uygulanmaz — `svc_validation` ve
   `svc_gt_persister` GT'yi **görmek zorundadır** (doğrulama katmanı), bu
   tasarım gereğidir. `svc_gateway`'in GT yetkisi migration 007 ile
   yönetilir ve bu kapı tarafından ayrıca sınanmaz.

3. **Denetim bağlantı kurulurken yapılır, sorgu başına değil.** Havuz
   açıldıktan sonra DBA tarafından verilen bir GRANT, mevcut bağlantılarda
   fark edilmez; yeni bir bağlantıda yakalanır. Sorgu başına denetim sıcak
   yolda kabul edilemez maliyettedir.

4. **Kafka katmanı bu kapının dışındadır.** Katman 1 (ACL) ADR-32'ye aittir
   ve `scripts/verify-isolation.sh` ile ayrıca sınanır. Bu ADR yalnızca
   PostgreSQL katmanını kapsar.

5. **`hts_no_gt_test_*` artığı.** Test H, GT tablosu olmayan geçici bir
   veritabanı kurar ve **silmez**: her koşum bir tane daha bırakır (Faz 2.3
   denetiminde dokuz adet sayıldı). Güvenlik etkisi yoktur — bu
   veritabanları GT içermez ve yalnızca `svc_analysis`'e CONNECT verir — ama
   testin cleanup'ı eksiktir ve sayı koşum başına artar. Mevcut artıklar
   silinmedi; silmek kullanıcı kararıdır:
   `DROP DATABASE hts_no_gt_test_<n>`.

## 5. Alternatifler

- **Yalnızca GRANT'a güvenmek.** Reddedildi: yetki modeli doğru olsa da
  yanlış kimlikle bağlanmayı engellemez; tam olarak kapatılan boşluk budur.
- **Row-level security.** Reddedildi: `ground_truth`'a erişim ikili bir
  karardır (var/yok), satır bazlı bir süzgece ihtiyaç yoktur; RLS maliyeti ve
  karmaşıklığı karşılığını vermez.
- **Ayrı veritabanı sunucusu.** Reddedildi: tek makinede koşan bir bitirme
  çalışması için işletme maliyeti karşılığını vermiyor; rol ayrımı aynı
  iddiayı kanıtlıyor ve testle sınanabiliyor.
