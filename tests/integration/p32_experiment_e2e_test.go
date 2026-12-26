package integration

// Faz 3.2 — Kalibrasyon ve VAL halkasının uçtan uca sınaması.
//
// `TestP1_ProductionPipeline_AnalysisRoleEndToEnd` zinciri
// simülatör → Kafka → persister → bütünlük → analiz → validation
// halkalarını gerçek ikililerle doğrular, ama `cmd/experiment`'i
// (CAL λ kalibrasyonu + bağımsız VAL değerlendirmesi, M0–M3) ÇALIŞTIRMAZ.
// Pilotta bu halka yalnızca gerçek veriyle (66.869 VAL olayı) koşuldu.
//
// Bu test aynı küçük smoke senaryosunu (100 ajan, test DB, test topic'leri)
// üretip GERÇEK `cmd/experiment` ikilisini üç kez çalıştırır:
//
//  1. Varsayılan kabul kontrolüyle: VAL abone sayısı 100'ün altında olduğu
//     için deney AÇIKÇA reddetmeli (yetersiz örneklem sessizce geçmemeli).
//  2. Yalnız-kalibrasyon kipinde (CAL): M2/M3 manifesti üretilmeli; her
//     model kabul gerekçesini ve hedef/tolerans/seçim kuralını taşımalı.
//  3. O manifestle VAL değerlendirmesi: dört model AYNI olay kümesinde,
//     M0 tie-inclusive (50/90/95 = tam destek, kütle 1), bootstrap
//     aralıkları tutarlı, λ'lar manifestle aynı ve CAL/VAL aboneleri ayrık.
//
// Ayrıklık deneyin kendi beyanına bırakılmaz: CAL/VAL kümeleri test
// içinde üretim yükleyicileriyle bağımsızca okunup kesişimi sayılır.

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
)

// p32Bootstrap, testte kullanılan bootstrap tekrar sayısıdır. Üretim 2000
// kullanır; burada yalnızca aralık TUTARLILIĞI sınanır, genişliği değil.
const p32Bootstrap = "200"

// envP32E2E, isteğe bağlı testi açan ortam değişkenidir.
const envP32E2E = "HTS_RUN_P32_E2E"

func TestP32_ExperimentCalibrationAndValidation_EndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("uçtan uca zincir -short ile atlanır")
	}
	// İsteğe bağlı: test ~3,5 dk sürer ve `make test-integration`'ın varsayılan
	// `go test` 10 dk sınırını aşırır (ölçüldü: paket 600 s'de kesildi). Makefile
	// CodeIdentity kapsamında olduğu için sınır orada büyütülmedi.
	// Çalıştırma: make test-integration GOFLAGS='-run=TestP32_ -timeout=60m' HTS_RUN_P32_E2E=1
	if os.Getenv(envP32E2E) != "1" {
		t.Skipf("isteğe bağlı kalibrasyon/VAL uçtan uca testi: %s=1 ile çalıştırın", envP32E2E)
	}
	adminPG, rdb := requireInfra(t)
	topics := requireTestTopics(t).Topics

	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := p32Config(t, filepath.Join(root, "configs", e2eConfig))
	bin := t.TempDir()
	for _, name := range []string{"simulator", "persister", "experiment"} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(bin, name), "./cmd/"+name)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build ./cmd/%s: %v\n%s", name, err, out)
		}
	}

	raw, err := pgxpool.New(context.Background(), os.Getenv(envPGDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(raw.Close) // LIFO: koşu temizliğinden SONRA kapanır

	base := map[string]string{
		"HTS_KAFKA_TEST_MODE":    "1",
		"HTS_KAFKA_TOPIC_PREFIX": strings.TrimSuffix(topics.Records, "records"),
		"HTS_REDIS_DB":           "1",
		"HTS_IDLE_TIMEOUT":       "10s",
		"HTS_CONFIG":             cfgPath,
	}
	if got := kafka.TopicsForPrefix(base["HTS_KAFKA_TOPIC_PREFIX"]); got != topics || !got.IsTest() {
		t.Fatalf("türetilen önek %q teste özel topic'leri vermiyor", base["HTS_KAFKA_TOPIC_PREFIX"])
	}

	// ── 1. Simülasyon + persister'lar (deney yalnız hts_records/GT okur) ──
	simOut := runStep(t, bin, "simulator", base, nil, 5*time.Minute)
	m := regexp.MustCompile(`HTS_RUN_ID=([0-9a-f-]{36})`).FindStringSubmatch(simOut)
	if m == nil {
		t.Fatal("simülatör HTS_RUN_ID basmadı")
	}
	runID := uuid.MustParse(m[1])
	t.Cleanup(func() {
		purgeRunEverywhere(t, raw, runID)
		assertRunPurged(t, raw, runID)
		if _, err := rdb.DeleteRunKeys(context.Background(), runID); err != nil {
			t.Errorf("temizlik (redis %s): %v", runID, err)
		}
	})
	rid := runID.String()
	t.Logf("run_id=%s", rid)

	recC := startStep(t, bin, "persister", base, map[string]string{
		"HTS_PERSIST_MODE": "records", "HTS_GROUP": "run-records-" + rid, "HTS_RUN_ID": rid,
		"HTS_HEALTH_ADDR": ":18093",
	}, "p32-persister-records")
	gtC := startStep(t, bin, "persister", base, map[string]string{
		"HTS_PERSIST_MODE": "groundtruth", "HTS_GROUP": "run-gt-" + rid, "HTS_RUN_ID": rid,
		"HTS_HEALTH_ADDR": ":18094",
	}, "p32-persister-gt")
	recC.wait(t, 5*time.Minute)
	gtC.wait(t, 5*time.Minute)

	ctx := context.Background()
	st, err := adminPG.RunStatusOf(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	nRec, _ := adminPG.CountHTSRecords(ctx, runID)
	nGT, _ := adminPG.CountGroundTruth(ctx, runID)
	if st.PublishedEvents == nil || nRec != *st.PublishedEvents || nGT == 0 {
		t.Fatalf("kalıcılaştırma eksik: published=%v hts_records=%d ground_truth=%d", st.PublishedEvents, nRec, nGT)
	}

	// Bağımsız CAL/VAL ayrıklık ölçümü (üretim yükleyicileriyle).
	calS, err := calibration.LoadCalibrationSet(ctx, raw, runID)
	if err != nil {
		t.Fatal(err)
	}
	valS, err := ablation.LoadValidationSet(ctx, raw, runID, 0, 42)
	if err != nil {
		t.Fatal(err)
	}
	calSubs, valSubs := map[string]bool{}, map[string]bool{}
	for _, s := range calS {
		calSubs[s.PseudoMSISDN] = true
	}
	for _, s := range valS {
		valSubs[s.PseudoMSISDN] = true
	}
	overlap := 0
	for k := range valSubs {
		if calSubs[k] {
			overlap++
		}
	}
	t.Logf("CAL: %d olay / %d abone · VAL: %d olay / %d abone · kesişim=%d",
		len(calS), len(calSubs), len(valS), len(valSubs), overlap)
	if overlap != 0 {
		t.Fatalf("CAL/VAL ABONE SIZINTISI: %d ortak abone", overlap)
	}
	if len(calSubs) == 0 || len(valSubs) == 0 {
		t.Fatalf("boş küme: CAL=%d VAL=%d abone", len(calSubs), len(valSubs))
	}

	outDir := t.TempDir()
	exp := func(label string, extra map[string]string) (string, error) {
		env := map[string]string{"HTS_RUN_ID": rid, "HTS_BOOTSTRAP_REPLICATES": p32Bootstrap}
		for k, v := range extra {
			env[k] = v
		}
		rs := startStep(t, bin, "experiment", base, env, label)
		select {
		case err := <-rs.done:
			out := rs.out.String()
			saveStepLog(t, label, out)
			return out, err
		case <-time.After(p32StepTimeout):
			_ = rs.cmd.Process.Kill()
			t.Fatalf("%s %s içinde bitmedi\n%s", label, p32StepTimeout, tail(rs.out.String(), 40))
		}
		return "", nil
	}

	// ── 2. Yetersiz VAL örneklemi AÇIKÇA reddedilmeli ─────────────────────
	if len(valSubs) >= ablation.DefaultMinValidationSubscribers {
		t.Fatalf("smoke senaryosunda VAL abone sayısı (%d) beklenmedik biçimde ≥ %d; ret yolu sınanamaz",
			len(valSubs), ablation.DefaultMinValidationSubscribers)
	}
	out, err := exp("p32-experiment-small-val-reject", map[string]string{
		"HTS_EXPERIMENT_CALIBRATE": "true",
		"HTS_EXPERIMENT_OUT":       filepath.Join(outDir, "reject"),
	})
	if err == nil {
		t.Fatalf("yetersiz VAL örneklemi (%d < %d) reddedilmedi:\n%s",
			len(valSubs), ablation.DefaultMinValidationSubscribers, tail(out, 20))
	}
	if !strings.Contains(out, "ablation kabul kontrolü reddedildi") ||
		!strings.Contains(out, strconv.Itoa(len(valSubs))+" bağımsız abone") {
		t.Fatalf("ret mesajı yetersiz örneklemi açıkça söylemiyor:\n%s", tail(out, 20))
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "reject-meta.json")); statErr == nil {
		t.Fatal("reddedilen deney yine de meta.json yazdı")
	}
	t.Logf("ret yolu: çıkış=%v, mesaj yetersiz VAL'ı (%d abone) adlandırıyor, çıktı yazılmadı", err, len(valSubs))

	// ── 3. Yalnız-kalibrasyon (CAL) ────────────────────────────────────────
	prefix := filepath.Join(outDir, "p32")
	out, err = exp("p32-experiment-calibrate", map[string]string{
		"HTS_EXPERIMENT_CALIBRATE":   "true",
		"HTS_CALIBRATE_ONLY":         "true",
		"HTS_ALLOW_SMALL_VAL_SAMPLE": "true",
		"HTS_EXPERIMENT_OUT":         prefix,
	})
	if err != nil {
		t.Fatalf("kalibrasyon başarısız: %v\n%s", err, tail(out, 30))
	}
	var manifest struct {
		RunID  string `json:"run_id"`
		Models map[string]struct {
			Lambda           float64 `json:"lambda"`
			Target           float64 `json:"target_coverage"`
			Tolerance        float64 `json:"coverage_tolerance"`
			Rule             string  `json:"selection_rule"`
			Coverage         float64 `json:"actual_calibration_coverage"`
			Acceptable       bool    `json:"acceptable_for_experiment"`
			AcceptanceReason string  `json:"acceptance_reason"`
			SubscriberCount  int     `json:"subscriber_count"`
			SampleSize       int     `json:"sample_size"`
		} `json:"models"`
	}
	readJSON(t, prefix+"-calibration.json", &manifest)
	if manifest.RunID != rid {
		t.Errorf("manifest run_id=%s, beklenen %s", manifest.RunID, rid)
	}
	for _, mv := range []string{"M2", "M3"} {
		c, ok := manifest.Models[mv]
		if !ok {
			t.Fatalf("manifestte %s yok", mv)
		}
		t.Logf("CAL %s: λ=%.6f kapsama=%.4f hedef=%.2f±%.3f kural=%s kabul=%t (%s) örneklem=%d/%d olay, %d/%d abone",
			mv, c.Lambda, c.Coverage, c.Target, c.Tolerance, c.Rule, c.Acceptable, c.AcceptanceReason,
			c.SampleSize, len(calS), c.SubscriberCount, len(calSubs))
		if c.Target != 0.90 || c.Tolerance != 0.005 || c.Rule != "smallest_lambda_at_least_target" {
			t.Errorf("%s kalibrasyon sözleşmesi değişmiş: hedef=%v tol=%v kural=%q", mv, c.Target, c.Tolerance, c.Rule)
		}
		if !c.Acceptable || c.AcceptanceReason == "" || c.Lambda <= 0 {
			t.Errorf("%s manifeste kabul edilmemiş/gerekçesiz kayıt girdi: %+v", mv, c)
		}
		// Kalibrasyon CAL kümesinin tamamını değil, `analysis.sample.
		// calibration_events` kadar olaylık deterministik alt-örneklemini
		// kullanır (bisection.go: selectSample). Abone sayısı bu yüzden CAL
		// abonelerinin bir ALT kümesidir — pilotta da 726/775 (A–D). Eşitlik
		// değil, alt-küme ilişkisi sınanır.
		if c.SampleSize <= 0 || c.SampleSize > len(calS) ||
			c.SubscriberCount <= 0 || c.SubscriberCount > len(calSubs) {
			t.Errorf("%s CAL örneklemi CAL kümesinin alt kümesi değil: %d/%d olay, %d/%d abone",
				mv, c.SampleSize, len(calS), c.SubscriberCount, len(calSubs))
		}
		// Üst sınır CAL kümesinden büyük (p32CalibrationEvents): koşuya özel
		// event_id seçimi devre dışı kalmalı, bütün CAL olayları kullanılmalı.
		if len(calS) < p32CalibrationEvents && c.SampleSize != len(calS) {
			t.Errorf("%s kalibrasyonu CAL kümesinin tamamını kullanmadı: %d/%d olay", mv, c.SampleSize, len(calS))
		}
	}
	if _, statErr := os.Stat(prefix + "-meta.json"); statErr == nil {
		t.Error("HTS_CALIBRATE_ONLY kipinde VAL değerlendirmesi de yazıldı")
	}

	// ── 4. VAL değerlendirmesi (manifestle) ────────────────────────────────
	out, err = exp("p32-experiment-evaluate", map[string]string{
		"HTS_CALIBRATION_FILE":       prefix + "-calibration.json",
		"HTS_ALLOW_SMALL_VAL_SAMPLE": "true",
		"HTS_EXPERIMENT_OUT":         prefix,
	})
	if err != nil {
		t.Fatalf("VAL değerlendirmesi başarısız: %v\n%s", err, tail(out, 30))
	}
	type ci struct {
		Lower float64 `json:"lower"`
		Upper float64 `json:"upper"`
	}
	type model struct {
		Total      int     `json:"total_events"`
		Successful int     `json:"successful_events"`
		C50        float64 `json:"coverage_50"`
		C90        float64 `json:"coverage_90"`
		C95        float64 `json:"coverage_95"`
		Micro      float64 `json:"event_micro_coverage"`
		Macro      float64 `json:"subscriber_macro_coverage"`
		Mass90     float64 `json:"mean_contour_mass_90"`
		Area50     float64 `json:"median_area_km2_50"`
		Area90     float64 `json:"median_area_km2_90"`
		Area95     float64 `json:"median_area_km2_95"`
		FullArea   float64 `json:"full_support_area_km2"`
		Lambda     float64 `json:"lambda"`
		Bootstrap  struct {
			Micro ci `json:"event_micro_ci95"`
			Macro ci `json:"subscriber_macro_ci95"`
		} `json:"bootstrap"`
	}
	var meta struct {
		RunID            string             `json:"run_id"`
		CalibrationRunID string             `json:"calibration_run_id"`
		EqualSets        bool               `json:"equal_evaluated_event_sets"`
		Evaluated        int                `json:"evaluated_event_count"`
		SubscriberCount  int                `json:"subscriber_count"`
		Sufficient       bool               `json:"validation_subscribers_sufficient"`
		IncludeAngular   bool               `json:"include_angular"`
		Lambdas          map[string]float64 `json:"model_lambdas"`
		Models           map[string]model   `json:"models"`
	}
	readJSON(t, prefix+"-meta.json", &meta)

	if meta.RunID != rid || meta.CalibrationRunID != rid {
		t.Errorf("koşu kimlikleri: run_id=%s calibration_run_id=%s, beklenen %s", meta.RunID, meta.CalibrationRunID, rid)
	}
	if !meta.EqualSets {
		t.Error("equal_evaluated_event_sets=false — modeller farklı olay kümelerinde ölçüldü")
	}
	if meta.SubscriberCount != len(valSubs) {
		t.Errorf("VAL abone sayısı %d, bağımsız ölçüm %d", meta.SubscriberCount, len(valSubs))
	}
	if meta.Sufficient {
		t.Error("küçük VAL kümesi 'validation_subscribers_sufficient=true' olarak işaretlendi")
	}
	if meta.IncludeAngular {
		t.Error("include_angular=true (ADR-39 varsayılanı false)")
	}
	for _, mv := range []string{"M2", "M3"} {
		if meta.Lambdas[mv] != manifest.Models[mv].Lambda || meta.Models[mv].Lambda != manifest.Models[mv].Lambda {
			t.Errorf("%s λ: meta=%v model=%v manifest=%v", mv, meta.Lambdas[mv], meta.Models[mv].Lambda, manifest.Models[mv].Lambda)
		}
	}
	m0 := meta.Models["M0"]
	for _, mv := range []string{"M0", "M1", "M2", "M3"} {
		x, ok := meta.Models[mv]
		if !ok {
			t.Fatalf("meta'da %s yok", mv)
		}
		t.Logf("VAL %s: olay=%d/%d M@50=%.4f M@90=%.4f M@95=%.4f mikro CI=[%.4f, %.4f] makro=%.4f CI=[%.4f, %.4f] alan90=%.3f km²",
			mv, x.Successful, x.Total, x.C50, x.C90, x.C95, x.Bootstrap.Micro.Lower, x.Bootstrap.Micro.Upper,
			x.Macro, x.Bootstrap.Macro.Lower, x.Bootstrap.Macro.Upper, x.Area90)
		if x.Successful != meta.Evaluated || x.Total != m0.Total {
			t.Errorf("%s olay kümesi farklı: başarılı=%d toplam=%d (evaluated=%d, M0 toplam=%d)",
				mv, x.Successful, x.Total, meta.Evaluated, m0.Total)
		}
		if !(x.C50 <= x.C90+1e-12 && x.C90 <= x.C95+1e-12) {
			t.Errorf("%s kapsama monoton değil: %v %v %v", mv, x.C50, x.C90, x.C95)
		}
		if x.Micro != x.C90 {
			t.Errorf("%s birincil metrik (event-micro=%v) M@90 (%v) değil", mv, x.Micro, x.C90)
		}
		for name, c := range map[string]struct {
			p  float64
			iv ci
		}{"mikro": {x.Micro, x.Bootstrap.Micro}, "makro": {x.Macro, x.Bootstrap.Macro}} {
			if !(c.iv.Lower >= 0 && c.iv.Upper <= 1 && c.iv.Lower <= c.p+1e-12 && c.p <= c.iv.Upper+1e-12) {
				t.Errorf("%s %s bootstrap aralığı tutarsız: p=%v CI=[%v, %v]", mv, name, c.p, c.iv.Lower, c.iv.Upper)
			}
		}
	}
	// M0 tie-inclusive HPD: üniform sonsal → her güven düzeyinde tam destek.
	if !(m0.C50 == m0.C90 && m0.C90 == m0.C95 && m0.Mass90 == 1 &&
		m0.Area50 == m0.Area90 && m0.Area90 == m0.Area95 && math.Abs(m0.Area90-m0.FullArea) < 1e-9) {
		t.Errorf("M0 tie-inclusive değil: M@50/90/95=%v/%v/%v kütle=%v alan=%v/%v/%v tam=%v",
			m0.C50, m0.C90, m0.C95, m0.Mass90, m0.Area50, m0.Area90, m0.Area95, m0.FullArea)
	}

	// summary.csv meta ile aynı sayıları taşımalı (rapor katmanı).
	f, err := os.Open(prefix + "-summary.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	if len(rows) != 5 {
		t.Fatalf("summary.csv %d model satırı taşıyor, 4 bekleniyordu", len(rows)-1)
	}
	for _, r := range rows[1:] {
		mv := r[col["model"]]
		got, _ := strconv.ParseFloat(r[col["coverage_90"]], 64)
		if math.Abs(got-meta.Models[mv].C90) > 5e-5 {
			t.Errorf("summary.csv %s coverage_90=%v, meta %v", mv, got, meta.Models[mv].C90)
		}
		if n, _ := strconv.Atoi(r[col["subscriber_count"]]); n != len(valSubs) {
			t.Errorf("summary.csv %s subscriber_count=%d, beklenen %d", mv, n, len(valSubs))
		}
	}
}

// p32CalibrationEvents, kalibrasyonun kullanacağı CAL olayı üst sınırıdır.
//
// Neden (Faz 3.5 bulgusu): smoke.yaml'da `calibration_events: 200`. Kalibrasyon
// CAL kümesinden bu kadar olayı event_id üzerinden seçiyor
// (calibration/bisection.go: selectSample); event_id koşuya özel olduğu için
// seçilen küme koşudan koşuya değişiyor ve 200 olayda kapsama ≈2/200 = 0,01'lik
// basamaklarla ilerliyor. ±0,005 toleransa her koşuda ulaşılamıyor
// (`discrete_straddle`, `search_or_bracket_failed`); bu bir test fikstürü
// sorunuydu, kabul kriteri doğru reddediyordu.
//
// Üst sınır CAL kümesinden büyük olunca selectSample bütün CAL olaylarını
// (smoke: ~2.204) kullanır: basamak ≈0,00045, seçim koşudan bağımsız. Kabul
// kriteri, tolerans (0,005) ve seed (42) DEĞİŞMEZ; yalnız örneklem büyür.
// configs/smoke.yaml CodeIdentity kapsamında olduğu için değiştirilmez;
// test geçici bir kopya kullanır.
const p32CalibrationEvents = 100000

// p32StepTimeout, tek bir `cmd/experiment` adımının üst süresidir.
//
// Bütün CAL olaylarıyla (smoke: ~2.204) kentsel (UMa) kalibrasyon ölçüldü:
// olay×değerlendirme başına ~18 ms, model başına ~12 değerlendirme → iki
// model için ~16 dk. Eski 10 dk sınırı bu yüzden aşıldı (Faz 3.6, ilk
// tekrar). Bu bir çalıştırma süresi parametresidir; kabul kriteri değildir.
// Testi çalıştırırken `-timeout` en az 60m verilmelidir.
const p32StepTimeout = 30 * time.Minute

// p32Config, smoke.yaml'ın yalnız `calibration_events` satırı değiştirilmiş
// geçici bir kopyasını yazar ve yolunu döndürür.
func p32Config(t *testing.T, src string) string {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("%s okunamadı: %v", src, err)
	}
	re := regexp.MustCompile(`(?m)^(\s*calibration_events:\s*)\d+`)
	if n := len(re.FindAllIndex(raw, -1)); n != 1 {
		t.Fatalf("%s içinde tam bir calibration_events satırı bekleniyordu, %d bulundu", src, n)
	}
	out := re.ReplaceAll(raw, []byte("${1}"+strconv.Itoa(p32CalibrationEvents)))
	dst := filepath.Join(t.TempDir(), "p32-"+filepath.Base(src))
	if err := os.WriteFile(dst, out, 0o600); err != nil {
		t.Fatal(err)
	}
	return dst
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s okunamadı: %v", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s çözümlenemedi: %v", path, err)
	}
}
