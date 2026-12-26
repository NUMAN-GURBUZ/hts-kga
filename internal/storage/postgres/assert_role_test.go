package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
)

// TestAnalysisDSNFromEnv_MissingUser (Test D), HTS_ANALYSIS_DB_USER eksikse fail-closed hata döndüğünü sınar.
func TestAnalysisDSNFromEnv_MissingUser(t *testing.T) {
	_ = os.Unsetenv(EnvAnalysisDBUser)
	_ = os.Setenv(EnvAnalysisDBPassword, "some_pass")
	defer func() {
		_ = os.Unsetenv(EnvAnalysisDBUser)
		_ = os.Unsetenv(EnvAnalysisDBPassword)
	}()

	dsn, err := AnalysisDSNFromEnv()
	if err == nil {
		t.Fatalf("beklenen fail-closed hata alınamadı; dönen DSN: %s", dsn)
	}
	if !strings.Contains(err.Error(), EnvAnalysisDBUser) {
		t.Errorf("hata iletisi %s içermeli, alınan: %v", EnvAnalysisDBUser, err)
	}
}

// TestAnalysisDSNFromEnv_MissingPassword (Test E), HTS_ANALYSIS_DB_PASSWORD eksikse fail-closed hata döndüğünü sınar.
func TestAnalysisDSNFromEnv_MissingPassword(t *testing.T) {
	_ = os.Setenv(EnvAnalysisDBUser, "svc_analysis")
	_ = os.Unsetenv(EnvAnalysisDBPassword)
	defer func() {
		_ = os.Unsetenv(EnvAnalysisDBUser)
		_ = os.Unsetenv(EnvAnalysisDBPassword)
	}()

	dsn, err := AnalysisDSNFromEnv()
	if err == nil {
		t.Fatalf("beklenen fail-closed hata alınamadı; dönen DSN: %s", dsn)
	}
	if !strings.Contains(err.Error(), EnvAnalysisDBPassword) {
		t.Errorf("hata iletisi %s içermeli, alınan: %v", EnvAnalysisDBPassword, err)
	}
}

// TestIntegrityDSNFromEnv_MissingCredentials, Bütünlük motoru kimlik bilgileri eksikse fail-closed hata döndüğünü sınar.
func TestIntegrityDSNFromEnv_MissingCredentials(t *testing.T) {
	_ = os.Unsetenv(EnvIntegrityDBUser)
	_ = os.Unsetenv(EnvIntegrityDBPassword)

	if _, err := IntegrityDSNFromEnv(); err == nil {
		t.Errorf("HTS_INTEGRITY_DB_USER eksikken hata dönmeli")
	}

	_ = os.Setenv(EnvIntegrityDBUser, "svc_integrity")
	defer func() { _ = os.Unsetenv(EnvIntegrityDBUser) }()

	if _, err := IntegrityDSNFromEnv(); err == nil {
		t.Errorf("HTS_INTEGRITY_DB_PASSWORD eksikken hata dönmeli")
	}
}

// TestDSNFromEnv_Valid, geçerli kimlik bilgileri verildiğinde DSN'in doğru kurulduğunu sınar.
func TestDSNFromEnv_Valid(t *testing.T) {
	_ = os.Setenv(EnvAnalysisDBUser, "svc_analysis")
	_ = os.Setenv(EnvAnalysisDBPassword, "secret123")
	_ = os.Setenv("POSTGRES_HOST", "db.internal")
	_ = os.Setenv("POSTGRES_PORT", "5433")
	_ = os.Setenv("POSTGRES_DB", "test_db")
	defer func() {
		_ = os.Unsetenv(EnvAnalysisDBUser)
		_ = os.Unsetenv(EnvAnalysisDBPassword)
		_ = os.Unsetenv("POSTGRES_HOST")
		_ = os.Unsetenv("POSTGRES_PORT")
		_ = os.Unsetenv("POSTGRES_DB")
	}()

	dsn, err := AnalysisDSNFromEnv()
	if err != nil {
		t.Fatalf("AnalysisDSNFromEnv başarısız: %v", err)
	}

	expected := "postgres://svc_analysis:secret123@db.internal:5433/test_db?sslmode=disable"
	if dsn != expected {
		t.Errorf("beklenen DSN %q, alınan %q", expected, dsn)
	}
}

// TestDSNFromEnv_SpecialCharacters, parolada @, :, /, ?, # gibi özel karakterler olduğunda net/url ile RFC 3986 uyumlu kaçış yapıldığını sınar.
func TestDSNFromEnv_SpecialCharacters(t *testing.T) {
	_ = os.Setenv(EnvAnalysisDBUser, "svc_analysis")
	_ = os.Setenv(EnvAnalysisDBPassword, "p@ss:w/ord?#123%")
	_ = os.Setenv("POSTGRES_HOST", "localhost")
	_ = os.Setenv("POSTGRES_PORT", "5432")
	_ = os.Setenv("POSTGRES_DB", "hts_kga")
	defer func() {
		_ = os.Unsetenv(EnvAnalysisDBUser)
		_ = os.Unsetenv(EnvAnalysisDBPassword)
		_ = os.Unsetenv("POSTGRES_HOST")
		_ = os.Unsetenv("POSTGRES_PORT")
		_ = os.Unsetenv("POSTGRES_DB")
	}()

	dsn, err := AnalysisDSNFromEnv()
	if err != nil {
		t.Fatalf("AnalysisDSNFromEnv başarısız: %v", err)
	}

	// Parolanın URL encode edilmiş olması gerekir: @ -> %40, : -> %3A, / -> %2F, ? -> %3F, # -> %23, % -> %25
	expectedSub := "p%40ss%3Aw%2Ford%3F%23123%25"
	if !strings.Contains(dsn, expectedSub) {
		t.Errorf("DSN özel karakterleri doğru kodlamadı. Beklenen alt dize: %s, alınan DSN: %s", expectedSub, dsn)
	}
}

// TestAssertSessionRole_EmptyRole, rol boş ise assertion'ın atlandığını sınar.
func TestAssertSessionRole_EmptyRole(t *testing.T) {
	if err := AssertSessionRole(context.Background(), nil, ""); err != nil {
		t.Errorf("boş rol verildiğinde nil dönmeli, alınan: %v", err)
	}
}

