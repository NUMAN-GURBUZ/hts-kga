// Faz 3 / P-1 — `svc_analysis` rolünün run_config yetkilerinin CANLI sınaması.
//
// Migration 011, `svc_analysis`'e yalnızca `run_config.analyzed_events`
// sütununda UPDATE verir. Bu dosya o yetkinin hem VAR olduğunu hem de
// DAR olduğunu, izole `hts_kga_test` veritabanında gerçek `svc_analysis`
// girişiyle kanıtlar.
//
// # Neden gerçek giriş, SET ROLE değil
//
// Bağlantı, analiz motorunun üretimde kullandığı DSN kurucusuyla
// (`postgres.AnalysisDSNFromEnv`) açılır; her testte `current_user`,
// `session_user` ve süper kullanıcı olmama durumu ayrıca doğrulanır. Böylece
// başarılı bir UPDATE yönetici bağlantısından gelmiş olamaz.
package integration

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
)

// sqlstateInsufficientPrivilege, PostgreSQL'in yetki reddi kodudur.
const sqlstateInsufficientPrivilege = "42501"

// requireAnalysisRolePool, gerçek svc_analysis girişiyle ham bir havuz açar.
//
// Test veritabanı dışına çıkmayı reddeder: POSTGRES_DB, Makefile'ın
// test-integration hedefinde verdiği izole veritabanı olmalıdır.
func requireAnalysisRolePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	requireInfra(t)

	if db := os.Getenv("POSTGRES_DB"); db == "" || db == "hts_kga" {
		t.Fatalf("rol testi yalnız izole test veritabanında koşar; POSTGRES_DB=%q", db)
	}

	dsn, err := postgres.AnalysisDSNFromEnv()
	if err != nil {
		t.Fatalf("svc_analysis DSN kurulamadı (HTS_ANALYSIS_DB_USER/PASSWORD): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("svc_analysis bağlantısı: %v", err)
	}
	t.Cleanup(pool.Close)

	var cur, sess, db string
	var super bool
	if err := pool.QueryRow(ctx, `
        SELECT current_user, session_user, current_database(),
               (SELECT rolsuper FROM pg_roles WHERE rolname = current_user)`).
		Scan(&cur, &sess, &db, &super); err != nil {
		t.Fatalf("oturum kimliği okunamadı: %v", err)
	}
	if cur != "svc_analysis" || sess != "svc_analysis" {
		t.Fatalf("oturum svc_analysis DEĞİL: current_user=%q session_user=%q", cur, sess)
	}
	if super {
		t.Fatal("svc_analysis süper kullanıcı — rol testi anlamsız")
	}
	if db == "hts_kga" {
		t.Fatalf("bağlantı geliştirme veritabanına düştü (%s)", db)
	}
	t.Logf("oturum: current_user=%s session_user=%s db=%s superuser=%t", cur, sess, db, super)
	return pool
}

// expectDenied, hatanın SQLSTATE 42501 olduğunu doğrular.
func expectDenied(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: BEKLENEN RET GELMEDİ — svc_analysis yetkisi fazla geniş", what)
		return
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != sqlstateInsufficientPrivilege {
		t.Errorf("%s: ret bekleniyordu (SQLSTATE %s), başka hata geldi: %v",
			what, sqlstateInsufficientPrivilege, err)
		return
	}
	t.Logf("RED (beklenen) %-45s %s", what, pgErr.Message)
}

// TestP1_AnalysisRole_UpdateAnalyzedEventsAllowed, 011'in verdiği tek yetkiyi
// sınar: sayaç gerçekten yazılır ve geri okunur.
func TestP1_AnalysisRole_UpdateAnalyzedEventsAllowed(t *testing.T) {
	admin, _ := requireInfra(t)
	ana := requireAnalysisRolePool(t)
	runID := seedBareRun(t, admin, "A", "urban")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tag, err := ana.Exec(ctx,
		`UPDATE run_config SET analyzed_events = $2 WHERE run_id = $1::uuid`,
		runID.String(), int64(4242))
	if err != nil {
		t.Fatalf("svc_analysis analyzed_events yazamadı (P-1 sürüyor): %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("UPDATE %d satır etkiledi, 1 bekleniyordu", tag.RowsAffected())
	}

	var got int64
	if err := admin.Querier().QueryRow(ctx,
		`SELECT analyzed_events FROM run_config WHERE run_id = $1::uuid`, runID.String()).
		Scan(&got); err != nil {
		t.Fatalf("sayaç geri okunamadı: %v", err)
	}
	if got != 4242 {
		t.Fatalf("analyzed_events = %d, 4242 bekleniyordu", got)
	}
	t.Logf("PASS analyzed_events UPDATE (svc_analysis) → %d", got)
}

// TestP1_AnalysisRole_ProductionSetterWorks, sayacı analiz motorunun
// GERÇEK yazma yoluyla (`(*Pool).SetAnalyzedEvents`) ve gerçek rol
// doğrulamalı havuzla (`NewPoolWithRole(..., RoleAnalysis)`) yazar.
func TestP1_AnalysisRole_ProductionSetterWorks(t *testing.T) {
	admin, _ := requireInfra(t)
	requireAnalysisRolePool(t) // ortam + kimlik ön denetimi
	runID := seedBareRun(t, admin, "A", "urban")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	dsn, err := postgres.AnalysisDSNFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := postgres.NewPoolWithRole(ctx, dsn, postgres.RoleAnalysis)
	if err != nil {
		t.Fatalf("NewPoolWithRole(RoleAnalysis): %v", err)
	}
	defer pool.Close()

	if err := pool.SetAnalyzedEvents(ctx, runID, 777); err != nil {
		t.Fatalf("SetAnalyzedEvents svc_analysis ile başarısız (P-1): %v", err)
	}
	st, err := admin.RunStatusOf(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if st.AnalyzedEvents == nil || *st.AnalyzedEvents != 777 {
		t.Fatalf("RunStatusOf.AnalyzedEvents = %v, 777 bekleniyordu", st.AnalyzedEvents)
	}
	t.Log("PASS SetAnalyzedEvents (üretim yolu, RoleAnalysis) → 777")
}

// TestP1_AnalysisRole_OtherColumnsDenied, run_config'in analyzed_events
// dışındaki HER sütununa yazmanın reddedildiğini sınar.
func TestP1_AnalysisRole_OtherColumnsDenied(t *testing.T) {
	admin, _ := requireInfra(t)
	ana := requireAnalysisRolePool(t)
	runID := seedBareRun(t, admin, "A", "urban")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Sütun listesi katalogdan okunur: ileride bir sütun eklenirse test onu
	// da kendiliğinden kapsar.
	rows, err := admin.Querier().Query(ctx, `
        SELECT column_name FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name = 'run_config'
          AND column_name <> 'analyzed_events'
        ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	rows.Close()
	if len(cols) < 10 {
		t.Fatalf("run_config sütunları beklenenden az (%d): %v", len(cols), cols)
	}

	for _, c := range cols {
		// Kendine atama: değer değişmese bile yetki denetimi uygulanır.
		_, err := ana.Exec(ctx,
			`UPDATE run_config SET `+pgIdent(c)+` = `+pgIdent(c)+` WHERE run_id = $1::uuid`,
			runID.String())
		expectDenied(t, "UPDATE run_config."+c, err)
	}

	// Tablo düzeyinde UPDATE yetkisi OLMAMALI; sütun yetkisi YALNIZ bir sütunda.
	var tableUpd, colUpd bool
	var colsWithUpdate int
	if err := admin.Querier().QueryRow(ctx, `
        SELECT has_table_privilege('svc_analysis', 'public.run_config', 'UPDATE'),
               has_column_privilege('svc_analysis', 'public.run_config', 'analyzed_events', 'UPDATE'),
               (SELECT count(*) FROM information_schema.columns c
                 WHERE c.table_schema='public' AND c.table_name='run_config'
                   AND has_column_privilege('svc_analysis', 'public.run_config', c.column_name, 'UPDATE'))`).
		Scan(&tableUpd, &colUpd, &colsWithUpdate); err != nil {
		t.Fatal(err)
	}
	if tableUpd {
		t.Error("svc_analysis run_config üzerinde TABLO düzeyinde UPDATE'e sahip")
	}
	if !colUpd {
		t.Error("svc_analysis analyzed_events sütununda UPDATE'e sahip değil")
	}
	if colsWithUpdate != 1 {
		t.Errorf("svc_analysis'in UPDATE yetkili sütun sayısı %d, 1 bekleniyordu", colsWithUpdate)
	}
	t.Logf("katalog: tablo_UPDATE=%t analyzed_events_UPDATE=%t UPDATE_yetkili_sütun=%d",
		tableUpd, colUpd, colsWithUpdate)
}

// TestP1_AnalysisRole_InsertDeleteDenied, run_config'e satır ekleme ve
// silmenin reddedildiğini sınar.
func TestP1_AnalysisRole_InsertDeleteDenied(t *testing.T) {
	admin, _ := requireInfra(t)
	ana := requireAnalysisRolePool(t)
	runID := seedBareRun(t, admin, "A", "urban")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	_, err := ana.Exec(ctx, `
        INSERT INTO run_config (run_id, scenario, morphology, seed, git_sha, config_yaml)
        VALUES ($1::uuid, 'A', 'urban', 42, 'x', '{}'::jsonb)`, uuid.NewString())
	expectDenied(t, "INSERT run_config", err)

	_, err = ana.Exec(ctx, `DELETE FROM run_config WHERE run_id = $1::uuid`, runID.String())
	expectDenied(t, "DELETE run_config", err)

	var n int
	if err := admin.Querier().QueryRow(ctx,
		`SELECT count(*) FROM run_config WHERE run_id = $1::uuid`, runID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("seed koşusu silinmiş (count=%d)", n)
	}
}

// TestP1_AnalysisRole_GroundTruthStillDenied, 011'in GT erişimini
// genişletmediğini sınar (K6 katman 2).
func TestP1_AnalysisRole_GroundTruthStillDenied(t *testing.T) {
	admin, _ := requireInfra(t)
	ana := requireAnalysisRolePool(t)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var n int64
	expectDenied(t, "SELECT ground_truth", ana.QueryRow(ctx, `SELECT count(*) FROM ground_truth`).Scan(&n))
	_, err := ana.Exec(ctx, `
        INSERT INTO ground_truth (run_id, event_id, time, agent_id, true_location, covered, partition_key)
        VALUES ($1::uuid, $2::uuid, now(), 1, 'SRID=4326;POINT(39 38)'::geography, true, 'V')`, uuid.NewString(), uuid.NewString())
	expectDenied(t, "INSERT ground_truth", err)
	_, err = ana.Exec(ctx, `UPDATE ground_truth SET covered = covered WHERE false`)
	expectDenied(t, "UPDATE ground_truth", err)

	var anyGT bool
	if err := admin.Querier().QueryRow(ctx, `
        SELECT has_table_privilege('svc_analysis','public.ground_truth','SELECT')
            OR has_table_privilege('svc_analysis','public.ground_truth','INSERT')
            OR has_table_privilege('svc_analysis','public.ground_truth','UPDATE')
            OR has_any_column_privilege('svc_analysis','public.ground_truth','SELECT')`).
		Scan(&anyGT); err != nil {
		t.Fatal(err)
	}
	if anyGT {
		t.Fatal("svc_analysis ground_truth üzerinde bir yetkiye sahip — kör test delinmiş")
	}
}

// TestP1_AnalysisRole_ExistingReadsKept, 004'ün okuma/yazma yetkilerinin
// korunduğunu sınar: analiz servisi çalışmaya devam edebilmelidir.
func TestP1_AnalysisRole_ExistingReadsKept(t *testing.T) {
	ana := requireAnalysisRolePool(t)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for _, q := range []string{
		`SELECT count(*) FROM run_config`,
		`SELECT count(*) FROM cells`,
		`SELECT count(*) FROM hts_records`,
		`SELECT count(*) FROM estimates`,
	} {
		var n int64
		if err := ana.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Errorf("PASS bekleniyordu, RED geldi: %s → %v", q, err)
			continue
		}
		t.Logf("PASS %s", q)
	}

	var insEst, insAudit bool
	if err := ana.QueryRow(ctx, `
        SELECT has_table_privilege(current_user, 'public.estimates', 'INSERT'),
               has_table_privilege(current_user, 'public.audit_log', 'INSERT')`).
		Scan(&insEst, &insAudit); err != nil {
		t.Fatal(err)
	}
	if !insEst || !insAudit {
		t.Errorf("004 yazma yetkileri kaybolmuş: estimates INSERT=%t audit_log INSERT=%t", insEst, insAudit)
	}
}

// pgIdent, katalogdan gelen sütun adını güvenli biçimde tırnaklar.
func pgIdent(s string) string {
	return pgx.Identifier{s}.Sanitize()
}
