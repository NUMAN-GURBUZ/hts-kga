// Faz 3 / P-1 — Üretim zincirinin UÇTAN UCA sınaması (gerçek ikililer).
//
// Faz 3 seed-42 pilotunun ilk A koşusu, analiz motoru `svc_analysis` rolüyle
// `run_config.analyzed_events` sayacını yazamadığı için durdu (P-1). Faz 2.5
// bunu göremedi: canlı köken testi yalnız `run_config` satırı yazıyordu,
// analiz motorunu üretim rolüyle hiç koşturmuyordu.
//
// Bu test o boşluğu kapatır. `scripts/run-scenario.sh` ile AYNI sırada,
// AYNI ikilileri (`go build ./cmd/...`) alt süreç olarak koşturur:
//
//	simülatör → Kafka → persister'lar (+ bütünlük akışı) → bütünlük toplu fazı
//	→ analysis-engine (svc_analysis) → validation → verify_integrity
//
// Hiçbir sayaç elle yazılmaz: `analyzed_events`'i yalnız gerçek analiz motoru
// yazabilir; test yalnızca okur ve karşılaştırır.
//
// # İzolasyon
//
//   - PostgreSQL: Makefile'ın verdiği izole `hts_kga_test` (POSTGRES_DB).
//   - Kafka: teste özel `hts.test.integ.<uuid>.` topic'leri (svc_test,
//     HTS_KAFKA_TEST_MODE=1). Üretim topic'lerine dokunulmaz.
//   - Redis: HTS_REDIS_DB=1.
//
// Topic'lere persister'lar başlamadan ÖNCE yabancı bir koşunun bir kaydı ve
// bir GT mesajı yazılır: persister run_id süzgecinin (Faz 2.5 B-1) bunları
// atması ve veritabanına hiçbirini yazmaması beklenir.
package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/pipeline"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
)

// envE2ELogDir verilirse alt süreç logları oraya da kopyalanır (kanıt).
const envE2ELogDir = "HTS_P1_E2E_LOG_DIR"

// e2eConfig, hattı doğrulamak için küçültülmüş A senaryosudur (100 ajan,
// 3 gün). Şebeke/radyo/TA parametreleri urban_ta.yaml ile aynıdır.
const e2eConfig = "smoke.yaml"

func TestP1_ProductionPipeline_AnalysisRoleEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("uçtan uca zincir -short ile atlanır")
	}
	adminPG, rdb := requireInfra(t)
	topics := requireTestTopics(t).Topics
	requireAnalysisRolePool(t) // svc_analysis kimlik bilgisi + izole DB ön denetimi

	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "configs", e2eConfig)
	bin := buildPipelineBinaries(t, root)

	raw, err := pgxpool.New(context.Background(), os.Getenv(envPGDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(raw.Close) // LIFO: koşu temizliğinden SONRA kapanır

	// Temel ortam: test kipi + teste özel önek. KAFKA_SASL_* = svc_test
	// (Makefile verir); svc_test yalnız hts.test.* üzerinde yetkilidir.
	base := map[string]string{
		"HTS_KAFKA_TEST_MODE":    "1",
		"HTS_KAFKA_TOPIC_PREFIX": strings.TrimSuffix(topics.Records, "records"),
		"HTS_REDIS_DB":           "1",
		"HTS_IDLE_TIMEOUT":       "10s",
		"HTS_CONFIG":             cfgPath,
	}
	if got := kafka.TopicsForPrefix(base["HTS_KAFKA_TOPIC_PREFIX"]); got != topics || !got.IsTest() {
		t.Fatalf("türetilen önek %q teste özel topic'leri vermiyor: %s ≠ %s",
			base["HTS_KAFKA_TOPIC_PREFIX"], got, topics)
	}

	// ── 1. Simülasyon ─────────────────────────────────────────────────────
	simOut := runStep(t, bin, "simulator", base, nil, 5*time.Minute)
	m := regexp.MustCompile(`HTS_RUN_ID=([0-9a-f-]{36})`).FindStringSubmatch(simOut)
	if m == nil {
		t.Fatal("simülatör HTS_RUN_ID basmadı")
	}
	runID := uuid.MustParse(m[1])
	foreignID := uuid.New()
	t.Cleanup(func() {
		purgeRunEverywhere(t, raw, runID)
		purgeRunEverywhere(t, raw, foreignID)
		assertRunPurged(t, raw, runID)
		// Simülatör ikilisi hücre envanterini Redis'e (HTS_REDIS_DB=1) de yazar;
		// PostgreSQL temizliği onu kapsamaz (Faz 3.5: her koşu 328 anahtar bırakıyordu).
		if _, err := rdb.DeleteRunKeys(context.Background(), runID); err != nil {
			t.Errorf("temizlik (redis %s): %v", runID, err)
		}
	})
	t.Logf("run_id=%s (yabancı süzgeç sınaması için foreign=%s)", runID, foreignID)

	st, err := adminPG.RunStatusOf(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if st.PublishedEvents == nil || *st.PublishedEvents == 0 || !st.Finished() {
		t.Fatalf("simülasyon kapanmamış: %+v", st)
	}
	if st.GitSHA == "" || st.GitSHA == "unknown" || st.ConfigHash == "" {
		t.Fatalf("köken eksik: git_sha=%q config_hash=%v", st.GitSHA, st.ConfigHash)
	}
	published := *st.PublishedEvents

	// Yabancı koşu mesajları (persister'lar başlamadan önce).
	publishForeign(t, topics, foreignID)

	// ── 2. Persister'lar + bütünlük akışı (paralel, betikle aynı) ──────────
	rid := runID.String()
	recC := startStep(t, bin, "persister", base, map[string]string{
		"HTS_PERSIST_MODE": "records", "HTS_GROUP": "run-records-" + rid, "HTS_RUN_ID": rid,
		"HTS_HEALTH_ADDR": ":18083",
	}, "persister-records")
	gtC := startStep(t, bin, "persister", base, map[string]string{
		"HTS_PERSIST_MODE": "groundtruth", "HTS_GROUP": "run-gt-" + rid, "HTS_RUN_ID": rid,
		"HTS_HEALTH_ADDR": ":18084",
	}, "persister-gt")
	intC := startStep(t, bin, "integrity", base, map[string]string{
		"HTS_INTEGRITY_MODE": "stream", "HTS_RUN_ID": rid, "HTS_GROUP": "run-integrity-" + rid,
	}, "integrity-stream")
	recOut, gtOut := recC.wait(t, 5*time.Minute), gtC.wait(t, 5*time.Minute)
	intC.wait(t, 5*time.Minute)

	recClose := logLine(t, recOut, "persister kapatıldı")
	gtClose := logLine(t, gtOut, "persister kapatıldı")
	if got := int64(recClose["yazılan"].(float64)); got != published {
		t.Errorf("records persister %d yazdı, yayınlanan %d", got, published)
	}
	if recClose["yabancı_koşu"].(float64) < 1 || gtClose["yabancı_koşu"].(float64) < 1 {
		t.Errorf("yabancı mesaj atılmadı: records=%v gt=%v", recClose["yabancı_koşu"], gtClose["yabancı_koşu"])
	}
	var fRec, fGT int64
	_ = raw.QueryRow(context.Background(), `SELECT count(*) FROM hts_records WHERE run_id=$1::uuid`, foreignID.String()).Scan(&fRec)
	_ = raw.QueryRow(context.Background(), `SELECT count(*) FROM ground_truth WHERE run_id=$1::uuid`, foreignID.String()).Scan(&fGT)
	if fRec != 0 || fGT != 0 {
		t.Fatalf("YABANCI KOŞU VERİTABANINA YAZILDI: hts_records=%d ground_truth=%d", fRec, fGT)
	}
	t.Logf("persister: records yazılan=%v yabancı=%v · gt yazılan=%v yabancı=%v · foreign DB satırı=0",
		recClose["yazılan"], recClose["yabancı_koşu"], gtClose["yazılan"], gtClose["yabancı_koşu"])

	runStep(t, bin, "integrity", base, map[string]string{
		"HTS_INTEGRITY_MODE": "batch", "HTS_RUN_ID": rid,
	}, 5*time.Minute)

	// ── 3. Analiz — GERÇEK svc_analysis rolüyle ────────────────────────────
	// Kimlik bilgisi .env'den (HTS_ANALYSIS_DB_USER/PASSWORD) gelir;
	// NewPoolWithRole her bağlantıda current_user=svc_analysis olduğunu
	// doğrular, aksi hâlde süreç başlamaz.
	anaOut := runStep(t, bin, "analysis-engine", base, map[string]string{
		"HTS_RUN_ID": rid, "HTS_SAMPLE_MODE": "validation",
	}, 10*time.Minute)
	if strings.Contains(anaOut, "analiz sayacı yazılamadı") {
		t.Fatal("P-1 SÜRÜYOR: analiz motoru sayacı yazamadı")
	}
	closing := logLine(t, anaOut, "analysis-engine kapatıldı")
	processed := int64(closing["işlenen_olay"].(float64))
	estRows := int64(closing["tahmin_satırı"].(float64))
	if processed <= 0 {
		t.Fatalf("analiz hiç olay işlemedi: %v", closing)
	}

	st, err = adminPG.RunStatusOf(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if st.AnalyzedEvents == nil {
		t.Fatal("run_config.analyzed_events NULL — P-1 sürüyor")
	}
	if *st.AnalyzedEvents != processed {
		t.Fatalf("analyzed_events=%d, analiz motorunun işlediği=%d", *st.AnalyzedEvents, processed)
	}
	nEst, err := adminPG.CountEstimates(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if nEst != 5*processed || nEst != estRows {
		t.Fatalf("estimates=%d, beklenen 5×%d=%d (motor logu %d)", nEst, processed, 5*processed, estRows)
	}
	t.Logf("analiz: işlenen=%d analyzed_events=%d estimates=%d (=5×)", processed, *st.AnalyzedEvents, nEst)

	// ── 4. Validation — önkoşul artık geçmeli ──────────────────────────────
	checks, err := pipeline.CheckPreconditions(context.Background(), adminPG, runID)
	if err != nil {
		t.Fatalf("önkoşul reddi: %v", err)
	}
	for _, c := range checks {
		t.Logf("önkoşul %-24s passed=%t %s", c.Name, c.Passed, c.Detail)
	}
	valOut := runStep(t, bin, "validation", base, map[string]string{
		"HTS_RUN_ID": rid, "HTS_CALIBRATE": "false", "HTS_RECOMPUTE": "true", "HTS_INTEGRITY": "true",
	}, 10*time.Minute)
	if strings.Contains(valOut, "doğrulamaya hazır değil") {
		t.Fatal("cmd/validation koşuyu hâlâ hazır kabul etmiyor")
	}

	// ── 5. verify_integrity — altı denetimin TAMAMI OK ─────────────────────
	res := runVerifyIntegrity(t, adminPG, runID)
	for name, c := range res {
		t.Logf("verify_integrity %-34s %s %d", name, c.status, c.count)
		if c.status != "OK" {
			t.Errorf("verify_integrity %s = %s (count %d), OK bekleniyordu", name, c.status, c.count)
		}
	}
	if len(res) != 6 {
		t.Errorf("verify_integrity %d denetim döndürdü, 6 bekleniyordu", len(res))
	}

	// ── 6. Ground Truth izolasyonu ─────────────────────────────────────────
	// Analiz motoru GT'yi ne okuyabilir ne yazabilir; test aynı rolle bir kez
	// daha sınar (011 yetkiyi genişletmemiş olmalı).
	ana := requireAnalysisRolePool(t)
	var n int64
	expectDenied(t, "SELECT ground_truth (e2e sonrası)", ana.QueryRow(context.Background(),
		`SELECT count(*) FROM ground_truth WHERE run_id=$1::uuid`, rid).Scan(&n))
}

// ── yardımcılar ──────────────────────────────────────────────────────────────

// buildPipelineBinaries, üretim ikililerini bir kez derler.
func buildPipelineBinaries(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"simulator", "persister", "integrity", "analysis-engine", "validation"} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(dir, name), "./cmd/"+name)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build ./cmd/%s: %v\n%s", name, err, out)
		}
	}
	return dir
}

func stepEnv(base, extra map[string]string) []string {
	env := os.Environ()
	for k, v := range base {
		env = append(env, k+"="+v)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

type runningStep struct {
	name string
	cmd  *exec.Cmd
	out  *bytes.Buffer
	done chan error
}

func startStep(t *testing.T, bin, name string, base, extra map[string]string, label string) *runningStep {
	t.Helper()
	var buf bytes.Buffer
	cmd := exec.Command(filepath.Join(bin, name))
	cmd.Env = stepEnv(base, extra)
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("%s başlatılamadı: %v", label, err)
	}
	rs := &runningStep{name: label, cmd: cmd, out: &buf, done: make(chan error, 1)}
	go func() { rs.done <- cmd.Wait() }()
	return rs
}

func (rs *runningStep) wait(t *testing.T, timeout time.Duration) string {
	t.Helper()
	select {
	case err := <-rs.done:
		out := rs.out.String()
		saveStepLog(t, rs.name, out)
		if err != nil {
			t.Fatalf("%s başarısız: %v\n%s", rs.name, err, tail(out, 40))
		}
		return out
	case <-time.After(timeout):
		_ = rs.cmd.Process.Kill()
		t.Fatalf("%s %s içinde bitmedi\n%s", rs.name, timeout, tail(rs.out.String(), 40))
	}
	return ""
}

func runStep(t *testing.T, bin, name string, base, extra map[string]string, timeout time.Duration) string {
	t.Helper()
	label := name
	if mode := extra["HTS_INTEGRITY_MODE"]; mode != "" {
		label += "-" + mode
	}
	return startStep(t, bin, name, base, extra, label).wait(t, timeout)
}

func saveStepLog(t *testing.T, name, out string) {
	dir := os.Getenv(envE2ELogDir)
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Logf("log dizini: %v", err)
		return
	}
	_ = os.WriteFile(filepath.Join(dir, name+".log"), []byte(out), 0o644)
}

// logLine, JSON slog çıktısında msg'si eşleşen SON satırı döndürür.
func logLine(t *testing.T, out, msg string) map[string]any {
	t.Helper()
	var last map[string]any
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["msg"] == msg {
			last = m
		}
	}
	if last == nil {
		t.Fatalf("log satırı bulunamadı: %q\n%s", msg, tail(out, 30))
	}
	return last
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// publishForeign, başka bir koşuya ait bir kayıt ve bir GT mesajı yazar.
func publishForeign(t *testing.T, topics kafka.Topics, foreign uuid.UUID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	p, err := kafka.NewProducer([]string{os.Getenv(envKafkaBrokers)})
	if err != nil {
		t.Fatalf("kafka.NewProducer: %v", err)
	}
	defer p.Close()

	ev := uuid.New()
	now := time.Now().UTC()
	rec, err := htswire.EncodeRecord(htswire.Record{
		RunID: foreign, EventID: ev, Time: now, PseudoMSISDN: "foreign", PseudoIMEI: "foreign",
		EventType: "call", CellID: uuid.New(), Scenario: "A",
	})
	if err != nil {
		t.Fatal(err)
	}
	gt, err := htswire.EncodeGroundTruth(htswire.GroundTruth{
		RunID: foreign, EventID: ev, Time: now, AgentID: 1, Lat: 38.67, Lon: 39.22,
		Covered: true, PartitionKey: "V",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Publish(ctx,
		kafka.Message{Topic: topics.Records, Key: []byte("foreign"), Value: rec},
		kafka.Message{Topic: topics.GroundTruth, Key: []byte("foreign"), Value: gt},
	); err != nil {
		t.Fatalf("yabancı mesaj yayınlanamadı: %v", err)
	}
}

// purgeRunEverywhere, test veritabanında run_id taşıyan her tablodan koşuyu
// siler. Yalnız izole test veritabanında çağrılır.
func purgeRunEverywhere(t *testing.T, pool *pgxpool.Pool, runID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var db string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&db); err != nil || db == "hts_kga" {
		t.Errorf("temizlik reddedildi: veritabanı %q (err=%v)", db, err)
		return
	}
	rows, err := pool.Query(ctx, `
        SELECT c.table_name FROM information_schema.columns c
        JOIN information_schema.tables tb USING (table_schema, table_name)
        WHERE c.table_schema='public' AND c.column_name='run_id'
          AND tb.table_type='BASE TABLE' AND c.table_name <> 'run_config'`)
	if err != nil {
		t.Errorf("temizlik: %v", err)
		return
	}
	var tables []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		tables = append(tables, s)
	}
	rows.Close()
	for _, tb := range append(tables, "run_config") {
		if _, err := pool.Exec(ctx, fmt.Sprintf(`DELETE FROM %q WHERE run_id = $1::uuid`, tb), runID.String()); err != nil {
			t.Logf("temizlik (%s): %v", tb, err)
		}
	}
}
