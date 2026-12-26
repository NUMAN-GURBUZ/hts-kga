package postgres

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	// RoleAnalysis, Analiz Motoru'nun veritabanı rolüdür (K6, ADR-41).
	RoleAnalysis = "svc_analysis"

	// RoleIntegrity, Bütünlük Motoru'nun veritabanı rolüdür (K6, ADR-41).
	RoleIntegrity = "svc_integrity"

	// EnvAnalysisDBUser, Analiz Motoru DB kullanıcı adı ortam değişkenidir.
	EnvAnalysisDBUser = "HTS_ANALYSIS_DB_USER"

	// EnvAnalysisDBPassword, Analiz Motoru DB parola ortam değişkenidir.
	EnvAnalysisDBPassword = "HTS_ANALYSIS_DB_PASSWORD"

	// EnvIntegrityDBUser, Bütünlük Motoru DB kullanıcı adı ortam değişkenidir.
	EnvIntegrityDBUser = "HTS_INTEGRITY_DB_USER"

	// EnvIntegrityDBPassword, Bütünlük Motoru DB parola ortam değişkenidir.
	EnvIntegrityDBPassword = "HTS_INTEGRITY_DB_PASSWORD"
)

// AnalysisDSNFromEnv, Analiz Motoru için ortam değişkenlerinden fail-closed DSN kurar (ADR-41).
// HTS_ANALYSIS_DB_USER veya HTS_ANALYSIS_DB_PASSWORD eksikse hata döner; hts_admin fallback'i YOKTUR.
func AnalysisDSNFromEnv() (string, error) {
	return serviceDSNFromEnv(EnvAnalysisDBUser, EnvAnalysisDBPassword)
}

// IntegrityDSNFromEnv, Bütünlük Motoru için ortam değişkenlerinden fail-closed DSN kurar (ADR-41).
// HTS_INTEGRITY_DB_USER veya HTS_INTEGRITY_DB_PASSWORD eksikse hata döner; hts_admin fallback'i YOKTUR.
func IntegrityDSNFromEnv() (string, error) {
	return serviceDSNFromEnv(EnvIntegrityDBUser, EnvIntegrityDBPassword)
}

func serviceDSNFromEnv(userKey, passKey string) (string, error) {
	user := strings.TrimSpace(os.Getenv(userKey))
	pass := strings.TrimSpace(os.Getenv(passKey))

	if user == "" {
		return "", fmt.Errorf("veritabanı kimlik bilgisi eksik: %s ortam değişkeni zorunludur (fail-closed, ADR-41)", userKey)
	}
	if pass == "" {
		return "", fmt.Errorf("veritabanı kimlik bilgisi eksik: %s ortam değişkeni zorunludur (fail-closed, ADR-41)", passKey)
	}

	host := envOr("POSTGRES_HOST", "localhost")
	port := envOr("POSTGRES_PORT", "5432")
	dbName := envOr("POSTGRES_DB", "hts_kga")

	// net/url kullanarak paroladaki ve kullanıcı adındaki özel karakterleri (% : @ / ?) RFC 3986 uyumlu kaçış karakterine dönüştür
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + dbName,
		RawQuery: "sslmode=disable",
	}

	return u.String(), nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// AssertSessionRole, verilen bağlantının oturum rolünü, superuser durumunu ve
// Ground Truth izolasyonunu doğrular (ADR-41, K6).
//
// Her yeni fiziksel bağlantıda (pgxpool.Config.AfterConnect) çalışır.
// Aşağıdaki koşullardan herhangi biri sağlanmazsa bağlantı fail-closed olarak reddedilir:
//  1. current_user == expectedRole
//  2. session_user == expectedRole
//  3. current_setting('is_superuser') == 'off'
//  4. expectedRole ∈ {'svc_analysis', 'svc_integrity'} ise:
//     - public.ground_truth tablosu MUTLAKA var olmalıdır (to_regclass IS NOT NULL); yoksa yetki doğrulanamayacağı için fail-closed hata verilir.
//     - ground_truth tablosunda SELECT izni KESİNLİKLE OLMAMALIDIR (can_select_gt == false).
func AssertSessionRole(ctx context.Context, conn *pgx.Conn, expectedRole string) error {
	if expectedRole == "" {
		return nil
	}

	var (
		currentUser string
		sessionUser string
		isSuperuser string
		gtExists    bool
		canSelectGT bool
	)

	const query = `
		SELECT 
			current_user::text, 
			session_user::text, 
			current_setting('is_superuser')::text,
			(to_regclass('public.ground_truth') IS NOT NULL) AS gt_exists,
			CASE 
				WHEN to_regclass('public.ground_truth') IS NOT NULL 
				THEN (has_table_privilege(current_user, 'public.ground_truth', 'SELECT') OR
				      has_any_column_privilege(current_user, 'public.ground_truth', 'SELECT'))
				ELSE false 
			END AS can_select_gt;`

	if err := conn.QueryRow(ctx, query).Scan(&currentUser, &sessionUser, &isSuperuser, &gtExists, &canSelectGT); err != nil {
		return fmt.Errorf("postgres rol doğrulaması sorgulanamadı: %w", err)
	}

	if !strings.EqualFold(currentUser, expectedRole) {
		return fmt.Errorf("postgres rol uyuşmazlığı: beklenen %q, mevcut current_user=%q (fail-closed, ADR-41)",
			expectedRole, currentUser)
	}

	if !strings.EqualFold(sessionUser, expectedRole) {
		return fmt.Errorf("postgres oturum rolü uyuşmazlığı: beklenen %q, mevcut session_user=%q (fail-closed, ADR-41)",
			expectedRole, sessionUser)
	}

	if strings.EqualFold(isSuperuser, "on") {
		return fmt.Errorf("postgres güvenlik ihlali: %q rolü superuser ayrıcalığına sahip; kör test gereği superuser bağlantısı kabul edilemez (fail-closed, ADR-41)",
			currentUser)
	}

	if expectedRole == RoleAnalysis || expectedRole == RoleIntegrity {
		if !gtExists {
			return fmt.Errorf("postgres kör test hatası: public.ground_truth tablosu bulunamadı, yetki doğrulanamıyor (fail-closed, ADR-41)")
		}
		if canSelectGT {
			return fmt.Errorf("postgres kör test ihlali: %q rolünün ground_truth tablosunda SELECT yetkisi var; K6 izolasyonu delinmiş (fail-closed, ADR-41)",
				currentUser)
		}
	}

	return nil
}

