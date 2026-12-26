package isolation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
)

// TestD_AnalysisMissingUser, HTS_ANALYSIS_DB_USER tanımlanmadığında fail-closed hata alındığını doğrular.
func TestD_AnalysisMissingUser(t *testing.T) {
	_ = os.Unsetenv(postgres.EnvAnalysisDBUser)
	_ = os.Setenv(postgres.EnvAnalysisDBPassword, "pass")
	defer func() {
		_ = os.Unsetenv(postgres.EnvAnalysisDBUser)
		_ = os.Unsetenv(postgres.EnvAnalysisDBPassword)
	}()

	dsn, err := postgres.AnalysisDSNFromEnv()
	if err == nil {
		t.Fatalf("Test D başarısız: eksik kullanıcıya rağmen DSN üretildi: %s", dsn)
	}
	if !strings.Contains(err.Error(), postgres.EnvAnalysisDBUser) {
		t.Errorf("Test D: beklenen hata %s, alınan: %v", postgres.EnvAnalysisDBUser, err)
	}
	t.Logf("Test D (OK): %v", err)
}

// TestE_AnalysisMissingPassword, HTS_ANALYSIS_DB_PASSWORD tanımlanmadığında fail-closed hata alındığını doğrular.
func TestE_AnalysisMissingPassword(t *testing.T) {
	_ = os.Setenv(postgres.EnvAnalysisDBUser, "svc_analysis")
	_ = os.Unsetenv(postgres.EnvAnalysisDBPassword)
	defer func() {
		_ = os.Unsetenv(postgres.EnvAnalysisDBUser)
		_ = os.Unsetenv(postgres.EnvAnalysisDBPassword)
	}()

	dsn, err := postgres.AnalysisDSNFromEnv()
	if err == nil {
		t.Fatalf("Test E başarısız: eksik parolaya rağmen DSN üretildi: %s", dsn)
	}
	if !strings.Contains(err.Error(), postgres.EnvAnalysisDBPassword) {
		t.Errorf("Test E: beklenen hata %s, alınan: %v", postgres.EnvAnalysisDBPassword, err)
	}
	t.Logf("Test E (OK): %v", err)
}

// requireAdminPassword, admin parolasını YALNIZCA ortamdan okur (Faz 3.3).
//
// Kaynakta varsayılan parola yoktur: eskiden boş ortamda gerçek admin
// parolasına düşülüyordu ve repo public. Değer `.env` → `make` (`include` +
// `export`) yoluyla gelir. Tanımsızsa canlı DB'ye erişilemeyen durumla aynı
// kural uygulanır: HTS_REQUIRE_LIVE_DB=1 ise fatal, değilse atla.
func requireAdminPassword(t *testing.T) string {
	t.Helper()
	pw := os.Getenv("POSTGRES_PASSWORD")
	if pw != "" {
		return pw
	}
	if os.Getenv("HTS_REQUIRE_LIVE_DB") == "1" {
		t.Fatal("POSTGRES_PASSWORD tanımlı değil (.env); kaynakta varsayılan parola yok")
	}
	t.Skip("POSTGRES_PASSWORD tanımlı değil (.env); canlı DB testi atlandı — kaynakta varsayılan parola yok")
	return ""
}

// requireLivePostgres, canlı PostgreSQL bağlantısını dener; erişilemiyorsa testi atlar veya HTS_REQUIRE_LIVE_DB=1 ise fatal ile durur.
func requireLivePostgres(t *testing.T, user, password string) string {
	t.Helper()

	host := os.Getenv("POSTGRES_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("POSTGRES_PORT")
	if port == "" {
		port = "5432"
	}
	db := os.Getenv("POSTGRES_DB")
	if db == "" {
		db = "hts_kga"
	}

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + db,
		RawQuery: "sslmode=disable",
	}
	dsn := u.String()

	// Canlı bağlantı testi
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	p, err := postgres.NewPool(ctx, dsn)
	if err != nil {
		if os.Getenv("HTS_REQUIRE_LIVE_DB") == "1" {
			t.Fatalf("Zorunlu canlı PostgreSQL erişilemedi (%s:%s/%s, kullanıcı: %s): %v",
				host, port, db, user, err)
		}
		t.Skipf("canlı PostgreSQL erişilemedi (%s:%s/%s, kullanıcı: %s); test atlandı: %v",
			host, port, db, user, err)
		return ""
	}
	p.Close()
	return dsn
}

// TestA_AnalysisCorrectRole, svc_analysis rolüyle bağlantının ve rol doğrulamasının başarılı olduğunu doğrular.
func TestA_AnalysisCorrectRole(t *testing.T) {
	dsn := requireLivePostgres(t, "svc_analysis", "analysis_dev_pw")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleAnalysis)
	if err != nil {
		t.Fatalf("Test A başarısız: svc_analysis ile bağlantı açılamadı: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Test A ping başarısız: %v", err)
	}
	t.Logf("Test A (OK): svc_analysis rolüyle havuz doğrulandı")
}

// TestB_AnalysisWrongRoleRejected, hts_admin kullanıcısıyla başlatılan Analysis Engine bağlantısının reddedildiğini doğrular.
func TestB_AnalysisWrongRoleRejected(t *testing.T) {
	adminPw := requireAdminPassword(t)
	dsn := requireLivePostgres(t, "hts_admin", adminPw)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// hts_admin ile bağlanıp svc_analysis bekleniyor
	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleAnalysis)
	if err == nil {
		pool.Close()
		t.Fatalf("Test B başarısız: hts_admin ile svc_analysis rol denetimi HATA VERMEDİ!")
	}

	if !strings.Contains(err.Error(), "rol uyuşmazlığı") && !strings.Contains(err.Error(), "superuser") {
		t.Errorf("Test B: beklenen rol reddi hatası, alınan: %v", err)
	}
	t.Logf("Test B (OK): hts_admin bağlantısı beklendiği gibi reddedildi: %v", err)
}

// TestC_GroundTruthAccessDenied, svc_analysis kullanıcısının ground_truth tablosunu okuyamadığını (SQLSTATE 42501) doğrular.
func TestC_GroundTruthAccessDenied(t *testing.T) {
	dsn := requireLivePostgres(t, "svc_analysis", "analysis_dev_pw")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleAnalysis)
	if err != nil {
		t.Fatalf("Test C bağlantı hatası: %v", err)
	}
	defer pool.Close()

	var count int
	err = pool.Querier().QueryRow(ctx, "SELECT count(*) FROM ground_truth").Scan(&count)
	if err == nil {
		t.Fatalf("Test C KRİTİK GÜVENLİK İHLALİ: svc_analysis ground_truth tablosunu OKUYABİLDİ!")
	}

	// PostgreSQL permission denied hata kontrolü (42501 veya permission denied)
	if !strings.Contains(strings.ToLower(err.Error()), "permission denied") &&
		!strings.Contains(err.Error(), "42501") {
		t.Errorf("Test C: beklenen 42501 permission denied, alınan: %v", err)
	}
	t.Logf("Test C (OK): ground_truth SELECT erişimi PostgreSQL tarafından engellendi: %v", err)
}

// TestF_IntegrityWrongRoleRejected, svc_analysis ile bağlanan havuzun svc_integrity beklentisinde reddedildiğini doğrular.
func TestF_IntegrityWrongRoleRejected(t *testing.T) {
	dsn := requireLivePostgres(t, "svc_analysis", "analysis_dev_pw")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleIntegrity)
	if err == nil {
		pool.Close()
		t.Fatalf("Test F başarısız: svc_analysis ile svc_integrity rol denetimi HATA VERMEDİ!")
	}
	if !strings.Contains(err.Error(), "rol uyuşmazlığı") {
		t.Errorf("Test F: beklenen rol uyuşmazlığı hatası, alınan: %v", err)
	}
	t.Logf("Test F (OK): svc_analysis ile svc_integrity beklentisi reddedildi: %v", err)
}

// TestG_SuperuserAlwaysRejected, superuser rolünün role assertion ile kesinlikle reddedildiğini doğrular.
func TestG_SuperuserAlwaysRejected(t *testing.T) {
	adminPw := requireAdminPassword(t)
	adminUser := os.Getenv("POSTGRES_USER")
	if adminUser == "" {
		adminUser = "hts_admin"
	}
	dsn := requireLivePostgres(t, adminUser, adminPw)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Beklenen rol adminUser olarak verilse bile, is_superuser 'on' olduğu için reddedilmeli
	pool, err := postgres.NewPoolWithRole(ctx, dsn, adminUser)
	if err == nil {
		pool.Close()
		t.Fatalf("Test G KRİTİK GÜVENLİK İHLALİ: superuser rolü (%s) role assertion'dan GEÇTİ!", adminUser)
	}

	if !strings.Contains(err.Error(), "superuser ayrıcalığına sahip") {
		t.Errorf("Test G: beklenen superuser reddi hatası, alınan: %v", err)
	}
	t.Logf("Test G (OK): superuser bağlantısı fail-closed olarak reddedildi: %v", err)
}

// TestH_MissingGroundTruthTableRejected, ground_truth tablosu bulunmayan bir
// veritabanında rol doğrulamasının fail-closed hata verdiğini doğrular.
//
// # İzolasyon (Faz 3.5)
//
// Kapı `to_regclass('public.ground_truth')`'u bağlanılan veritabanında sorar;
// bu yüzden test GT tablosu olmayan ayrı bir veritabanına ihtiyaç duyar.
// Eskiden bu veritabanı `.env`'deki POSTGRES_DB (üretim `hts_kga`) bağlantısı
// üzerinden oluşturuluyordu ve `defer adminPool.Close()` t.Cleanup'tan ÖNCE
// çalıştığı için DROP kapalı havuza gidiyor, hata `_, _ =` ile yutuluyordu:
// her koşum kalıcı bir `hts_no_gt_test_<n>` bırakıyordu.
//
// Şimdi:
//   - Bağlantı YALNIZCA açıkça tanımlı izole test veritabanına yapılır
//     (TEST_POSTGRES_DB; Makefile bunu dışa aktarır). POSTGRES_DB'ye geri
//     düşüş yoktur; tanımsızsa atla, HTS_REQUIRE_LIVE_DB=1 ise başarısız ol.
//   - Geçici veritabanı benzersiz `hts_test_nogt_<id>` adıyla oluşturulur.
//   - Temizlik kendi bağlantısını açar, DROP'u yapar ve pg_database'de
//     kalmadığını doğrular; kalırsa test kaynağın adıyla BAŞARISIZ olur.
func TestH_MissingGroundTruthTableRejected(t *testing.T) {
	testDB := requireIsolatedTestDB(t)
	adminPw := requireAdminPassword(t)
	adminUser := os.Getenv("POSTGRES_USER")
	if adminUser == "" {
		adminUser = "hts_admin"
	}
	host, port := pgHostPort()
	adminDSN := pgDSN(adminUser, adminPw, host, port, testDB)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		if os.Getenv("HTS_REQUIRE_LIVE_DB") == "1" {
			t.Fatalf("izole test DB'sine (%s) bağlanılamadı: %v", testDB, err)
		}
		t.Skipf("izole test DB'sine (%s) bağlanılamadı; test atlandı: %v", testDB, err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) }) // LIFO: DROP'tan SONRA kapanır

	// Bağlantının gerçekten izole test DB'sinde olduğu sunucu tarafında doğrulanır.
	var current string
	if err := admin.QueryRow(ctx, `SELECT current_database()`).Scan(&current); err != nil {
		t.Fatalf("current_database okunamadı: %v", err)
	}
	if current != testDB || current == productionDBName {
		t.Fatalf("izolasyon ihlali: bağlanılan veritabanı %q, beklenen izole test DB'si %q", current, testDB)
	}
	warnStaleScratchDBs(t, ctx, admin)

	scratch := scratchDBPrefix + randomHex(t, 6)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{scratch}.Sanitize()); err != nil {
		t.Fatalf("geçici test DB oluşturulamadı: %v", err)
	}
	t.Cleanup(func() { dropScratchDB(t, adminDSN, scratch) })
	t.Logf("scratch_db=%s (izole test sunucusu, bağlantı DB'si %s)", scratch, current)

	if _, err := admin.Exec(ctx, fmt.Sprintf("GRANT CONNECT ON DATABASE %s TO %s",
		pgx.Identifier{scratch}.Sanitize(), pgx.Identifier{postgres.RoleAnalysis}.Sanitize())); err != nil {
		t.Fatalf("geçici DB'ye CONNECT izni verilemedi: %v", err)
	}

	// Yalnız temizlik sınaması için (TestH_CleanupAfterForcedFailure):
	// kaynak oluşturulduktan sonra test bilerek düşürülür.
	if os.Getenv(envForceTestHFailure) == "1" {
		t.Fatal("zorla başarısız (temizlik sınaması)")
	}

	analysisDSN := pgDSN(postgres.RoleAnalysis, "analysis_dev_pw", host, port, scratch)
	noGTPool, err := postgres.NewPoolWithRole(ctx, analysisDSN, postgres.RoleAnalysis)
	if err == nil {
		noGTPool.Close()
		t.Fatalf("Test H KRİTİK GÜVENLİK İHLALİ: ground_truth tablosu olmayan veritabanında rol doğrulama fail-closed OLMADI!")
	}

	expectedErr := "public.ground_truth tablosu bulunamadı, yetki doğrulanamıyor"
	if !strings.Contains(err.Error(), expectedErr) {
		t.Errorf("Test H: beklenen hata alt dizesi %q, alınan: %v", expectedErr, err)
	}
	t.Logf("Test H (OK): ground_truth tablosu eksik olduğunda bağlantı beklendiği gibi fail-closed reddedildi: %v", err)
}

// TestH_CleanupAfterForcedFailure, TestH kaynak oluşturduktan sonra
// BAŞARISIZ olsa bile geçici veritabanının silindiğini doğrular.
//
// Test ikilisi alt süreç olarak yeniden çalıştırılır; TestH kaynağı
// oluşturup bilerek düşer. Alt sürecin başarısız olması ve bildirdiği
// `scratch_db` adının pg_database'de KALMAMASI beklenir.
func TestH_CleanupAfterForcedFailure(t *testing.T) {
	if os.Getenv(envForceTestHFailure) == "1" {
		t.Skip("alt süreçte iç içe çalıştırılmaz")
	}
	testDB := requireIsolatedTestDB(t)
	adminPw := requireAdminPassword(t)
	adminUser := os.Getenv("POSTGRES_USER")
	if adminUser == "" {
		adminUser = "hts_admin"
	}
	host, port := pgHostPort()

	cmd := exec.Command(os.Args[0], "-test.run=^TestH_MissingGroundTruthTableRejected$", "-test.v", "-test.count=1")
	cmd.Env = append(os.Environ(), envForceTestHFailure+"=1")
	out, subErr := cmd.CombinedOutput()
	if subErr == nil {
		t.Fatalf("zorla başarısız edilen TestH alt süreci başarılı döndü:\n%s", out)
	}
	m := regexp.MustCompile(`scratch_db=(` + scratchDBPrefix + `[0-9a-f]+)`).FindSubmatch(out)
	if m == nil || !strings.Contains(string(out), "zorla başarısız") {
		t.Fatalf("alt süreç kaynak oluşturma aşamasına ulaşmadı (beklenen başarısızlık değil):\n%s", out)
	}
	scratch := string(m[1])

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, pgDSN(adminUser, adminPw, host, port, testDB))
	if err != nil {
		t.Fatalf("doğrulama bağlantısı: %v", err)
	}
	defer conn.Close(context.Background())
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, scratch).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("başarısız TestH sonrası geçici veritabanı KALDI: %s", scratch)
	}
	t.Logf("başarısız TestH (alt süreç çıkışı: %v) sonrası %s silinmiş: pg_database'de 0 satır", subErr, scratch)
}

const (
	// productionDBName, hiçbir koşulda izole test DB'si sayılmayan addır.
	productionDBName = "hts_kga"
	// scratchDBPrefix, TestH'nin oluşturduğu geçici veritabanlarının önekidir
	// (eski, temizlenemeyen `hts_no_gt_test_` önekinden bilinçli olarak farklı).
	scratchDBPrefix = "hts_test_nogt_"
	// envForceTestHFailure, TestH'yi kaynak oluşturduktan sonra düşürür
	// (yalnız TestH_CleanupAfterForcedFailure kullanır).
	envForceTestHFailure = "HTS_TESTH_FORCE_FAIL"
)

// requireIsolatedTestDB, açıkça tanımlı izole test veritabanının adını döndürür.
//
// Kaynak yalnızca TEST_POSTGRES_DB'dir (Makefile dışa aktarır). POSTGRES_DB'ye
// ya da bir varsayılana geri düşülmez. Ad üretim adıysa veya "test" içermiyorsa
// her durumda başarısız olunur (yanlış yapılandırma sessizce atlanmaz).
func requireIsolatedTestDB(t *testing.T) string {
	t.Helper()
	db := strings.TrimSpace(os.Getenv("TEST_POSTGRES_DB"))
	if db == "" {
		if os.Getenv("HTS_REQUIRE_LIVE_DB") == "1" {
			t.Fatal("TEST_POSTGRES_DB tanımlı değil; izole test DB'si olmadan çalışılmaz (üretime geri düşüş yok)")
		}
		t.Skip("TEST_POSTGRES_DB tanımlı değil; izole test DB'si gerektiren test atlandı (make test / make test-adr41-integration bunu verir)")
	}
	if db == productionDBName || !strings.Contains(db, "test") {
		t.Fatalf("TEST_POSTGRES_DB=%q izole test DB'si değil (üretim adı veya 'test' içermiyor)", db)
	}
	return db
}

func pgHostPort() (string, string) {
	host := os.Getenv("POSTGRES_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("POSTGRES_PORT")
	if port == "" {
		port = "5432"
	}
	return host, port
}

func pgDSN(user, password, host, port, db string) string {
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + db,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rastgele ad üretilemedi: %v", err)
	}
	return hex.EncodeToString(b)
}

// dropScratchDB, geçici veritabanını KENDİ bağlantısıyla siler ve kalmadığını
// doğrular. Test bağlamından ve test kapsamlı havuzlardan bağımsızdır; silme
// başarısızsa test, kalan kaynağın adıyla başarısız olur.
func dropScratchDB(t *testing.T, adminDSN, name string) {
	t.Helper()
	if !strings.HasPrefix(name, scratchDBPrefix) {
		t.Errorf("temizlik reddedildi: %q geçici test DB'si öneki taşımıyor", name)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Errorf("TestH temizliği başarısız: bağlantı kurulamadı, %s KALDI: %v", name, err)
		return
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
		t.Errorf("TestH temizliği başarısız: DROP DATABASE %s: %v", name, err)
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&n); err != nil {
		t.Errorf("TestH temizliği doğrulanamadı (%s): %v", name, err)
		return
	}
	if n != 0 {
		t.Errorf("TestH temizliği başarısız: %s veritabanı KALDI", name)
		return
	}
	t.Logf("temizlik: %s silindi (pg_database'de 0 satır)", name)
}

// warnStaleScratchDBs, önceki (öldürülmüş) koşumlardan kalan geçici
// veritabanlarını SİLMEDEN bildirir; kimin olduğu bilinmeyen kaynağa dokunulmaz.
func warnStaleScratchDBs(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	rows, err := conn.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE $1 ORDER BY 1`, scratchDBPrefix+"%")
	if err != nil {
		t.Logf("eski geçici DB denetimi yapılamadı: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			t.Logf("UYARI: önceki bir koşumdan kalmış geçici DB var (silinmedi): %s", n)
		}
	}
}

// TestI_SpecialCharactersInPassword, şifrede URL özel karakterleri (@, :, /, ?) olduğunda DSN ayrıştırmasının çalıştığını doğrular.
func TestI_SpecialCharactersInPassword(t *testing.T) {
	_ = os.Setenv(postgres.EnvAnalysisDBUser, "svc_analysis")
	_ = os.Setenv(postgres.EnvAnalysisDBPassword, "p@ss:w/ord?#123%")
	defer func() {
		_ = os.Unsetenv(postgres.EnvAnalysisDBUser)
		_ = os.Unsetenv(postgres.EnvAnalysisDBPassword)
	}()

	dsn, err := postgres.AnalysisDSNFromEnv()
	if err != nil {
		t.Fatalf("AnalysisDSNFromEnv başarısız: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Geçersiz parola ile de olsa DSN parse işlemi hata vermemeli (parse error yerine dial/auth error vermelidir)
	_, err = postgres.NewPool(ctx, dsn)
	if err != nil && strings.Contains(err.Error(), "postgres DSN çözümlenemedi") {
		t.Fatalf("Test I başarısız: DSN çözümlenemedi: %v", err)
	}
	t.Logf("Test I (OK): Özel karakterli parola URL RFC 3986 formatında başarıyla işlendi")
}

// TestJ_IntegrityCorrectRole, svc_integrity rolüyle bağlantının ve rol doğrulamasının başarılı olduğunu doğrular.
func TestJ_IntegrityCorrectRole(t *testing.T) {
	dsn := requireLivePostgres(t, "svc_integrity", "integrity_dev_pw")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleIntegrity)
	if err != nil {
		t.Fatalf("Test J başarısız: svc_integrity ile bağlantı açılamadı: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Test J ping başarısız: %v", err)
	}
	t.Logf("Test J (OK): svc_integrity rolüyle havuz doğrulandı")
}

// TestK_IntegrityGroundTruthAccessDenied, svc_integrity kullanıcısının ground_truth tablosunu okuyamadığını (SQLSTATE 42501) doğrular.
func TestK_IntegrityGroundTruthAccessDenied(t *testing.T) {
	dsn := requireLivePostgres(t, "svc_integrity", "integrity_dev_pw")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleIntegrity)
	if err != nil {
		t.Fatalf("Test K bağlantı hatası: %v", err)
	}
	defer pool.Close()

	var count int
	err = pool.Querier().QueryRow(ctx, "SELECT count(*) FROM ground_truth").Scan(&count)
	if err == nil {
		t.Fatalf("Test K KRİTİK GÜVENLİK İHLALİ: svc_integrity ground_truth tablosunu OKUYABİLDİ!")
	}

	if !strings.Contains(strings.ToLower(err.Error()), "permission denied") &&
		!strings.Contains(err.Error(), "42501") {
		t.Errorf("Test K: beklenen 42501 permission denied, alınan: %v", err)
	}
	t.Logf("Test K (OK): ground_truth SELECT erişimi PostgreSQL tarafından engellendi: %v", err)
}


