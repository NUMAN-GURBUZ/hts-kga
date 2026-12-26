package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
)

func mapEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func testCodeID(gitSHA string) codeid.Identity {
	return codeid.Identity{
		GitHead:           gitSHA,
		WorktreeDirty:     false,
		TrackedDiffSHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		SourceTreeSHA256:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		GoVersion:         "go1.25.0",
	}
}

func makeValidManifestFile(t *testing.T, scn *config.Scenario, calibRunID uuid.UUID, gitSHA string,
	cid codeid.Identity, lamM2, lamM3 float64) string {
	t.Helper()

	now := time.Now()
	incAng := scn.Analysis.EffectiveIncludeAngular()
	cfgHash := calibration.ConfigHashOf(scn, incAng)

	makeRes := func(m core.ModelVariant, lam float64) calibration.Result {
		return calibration.Result{
			CalibrationRunID:         calibRunID,
			RunID:                    calibRunID,
			CalibrationSeed:          scn.Run.Seed,
			Seed:                     scn.Run.Seed,
			Model:                    m,
			Scenario:                 scn.Run.Scenario,
			Morphology:               string(scn.Morphology),
			RadioModel:               string(scn.Profile.PropagationModel),
			SelectedLambda:           lam,
			Lambda:                   lam,
			Target:                   0.90,
			Tolerance:                scn.Calibration.Tolerance,
			EpsilonLambda:            scn.Calibration.EpsilonLambda,
			SelectionRule:            calibration.SelectionRuleSmallestAtLeastTarget,
			CoverageLo:               0.896,
			CoverageAtSelectedLambda: 0.902,
			Coverage:                 0.902,
			CoverageOvershoot:        0.002,
			BracketJump:              0.006,
			InitialRange:             calibration.Bounds{Min: scn.Calibration.LambdaMin, Max: scn.Calibration.LambdaMax},
			BracketRange:             calibration.Bounds{Min: lam - 0.2, Max: lam + 0.1},
			FinalRange:               calibration.Bounds{Min: lam - 0.005, Max: lam},
			Iterations:               6,
			Evaluations:              13,
			Bracketed:                true,
			LocalMonotone:            true,
			SearchConverged:          true,
			TargetMet:                true,
			AcceptableForExperiment:  true,
			AcceptanceReason:         "target_met_within_tolerance",
			Converged:                true,
			SubscriberCount:          160,
			SampleSize:               1600,
			SplitVersion:             split.Version,
			SplitMode:                split.ModeSubscriber,
			HMACKeyVersion:           "v1",
			SearchWidthDeg:           scn.Analysis.SearchWidthDeg,
			IncludeAngular:           incAng,
			ConfigHash:               cfgHash,
			GitSHA:                   gitSHA,
			CodeIdentity:             cid,
			GeneratedAt:              now,
		}
	}

	manifest, err := calibration.NewManifestFromConfig(scn, calibRunID, &cid, "v1",
		makeRes(core.ModelM2, lamM2), makeRes(core.ModelM3, lamM3))
	if err != nil {
		t.Fatalf("NewManifestFromConfig: %v", err)
	}
	p := filepath.Join(t.TempDir(), "calib.json")
	if err := calibration.SaveManifest(p, manifest); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	return p
}

func TestResolveCalibrationPlan_BlocksLegacyAndUnbackedEnvLambdas(t *testing.T) {
	scn, err := config.Load("../../configs/urban_ta.yaml")
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	now := time.Now()
	legacyLambda := 2.999695
	runID := uuid.MustParse("edb59965-3ff6-4353-a3aa-8565e5b591d4")
	gitSHA := "9fd90d67c0234567890abcdef1234567890abcde"
	cid := testCodeID(gitSHA)
	status := postgres.RunStatus{
		RunID:      runID,
		Scenario:   "A",
		Morphology: "urban",
		Seed:       42,
		Lambda:     &legacyLambda,
		FinishedAt: &now,
	}

	if _, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(nil)); err == nil || !strings.Contains(err.Error(), "2.999695") {
		t.Fatalf("eski run_config.lambda (2.999695) açıkça reddedilmeliydi, alınan: %v", err)
	}

	if _, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_EXPERIMENT_LAMBDA": "1.046875",
	})); err == nil {
		t.Fatal("tekil HTS_EXPERIMENT_LAMBDA=1.046875 reddedilmeliydi!")
	}

	if _, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_EXPERIMENT_LAMBDA_M2": "1.38",
		"HTS_EXPERIMENT_LAMBDA_M3": "1.06",
	})); err == nil {
		t.Fatal("manifestsiz HTS_EXPERIMENT_LAMBDA_M2/M3 kabul edilmemeliydi!")
	}

	manifestPath := makeValidManifestFile(t, scn, runID, gitSHA, cid, 1.38, 1.06)

	if _, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":     manifestPath,
		"HTS_EXPERIMENT_LAMBDA_M2": "999.0",
		"HTS_EXPERIMENT_LAMBDA_M3": "1.06",
	})); err == nil {
		t.Fatal("aralık dışı 999.0 λ kabul edilmemeliydi!")
	}

	if _, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":     manifestPath,
		"HTS_EXPERIMENT_LAMBDA_M2": "1.38",
		"HTS_EXPERIMENT_LAMBDA_M3": "2.999695",
	})); err == nil {
		t.Fatal("manifest kaydıyla uyuşmayan 2.999695 kabul edilmemeliydi!")
	}

	plan, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":     manifestPath,
		"HTS_EXPERIMENT_LAMBDA_M2": "1.38",
		"HTS_EXPERIMENT_LAMBDA_M3": "1.06",
	}))
	if err != nil {
		t.Fatalf("manifestle eşleşen M2+M3 değerleri reddedildi: %v", err)
	}
	if plan.ModelLambdas[core.ModelM2] != 1.38 || plan.ModelLambdas[core.ModelM3] != 1.06 {
		t.Fatalf("beklenmeyen lambdalar: %+v", plan.ModelLambdas)
	}

	equalManifestPath := makeValidManifestFile(t, scn, runID, gitSHA, cid, 1.125, 1.125)
	if _, err := resolveCalibrationPlan(scn, status, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":     equalManifestPath,
		"HTS_EXPERIMENT_LAMBDA_M2": "1.125",
		"HTS_EXPERIMENT_LAMBDA_M3": "1.125",
	})); err != nil {
		t.Fatalf("geçerli manifestle eşleşen eşit λ reddedildi: %v", err)
	}
}

func TestResolveCalibrationPlan_EnforcesCalibrationRunIDCodeIdentityAndMultiSeed(t *testing.T) {
	scnCal, err := config.Load("../../configs/urban_ta.yaml")
	if err != nil {
		t.Fatal(err)
	}
	calibRunID := uuid.New()
	gitSHA := "9fd90d67c0234567890abcdef1234567890abcde"
	cid := testCodeID(gitSHA)
	manifestPath := makeValidManifestFile(t, scnCal, calibRunID, gitSHA, cid, 1.38, 1.06)

	now := time.Now()
	expRunID := uuid.New()
	scnExp := *scnCal
	scnExp.Run.Seed = 305 // Multi-seed doğrulama koşusu (Seed=305 != CalibSeed=42)

	expStatus := postgres.RunStatus{
		RunID:      expRunID,
		Scenario:   "A",
		Morphology: "urban",
		Seed:       305,
		FinishedAt: &now,
	}

	// 1. Varsayılan kipte farklı CalibrationRunID kesinlikle reddedilmeli
	if _, err := resolveCalibrationPlan(&scnExp, expStatus, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE": manifestPath,
	})); err == nil {
		t.Fatal("varsayılan kipte farklı CalibrationRunID kabul edildi!")
	}

	// 2. Çapraz koşu açık ama HTS_EXPECTED_CALIBRATION_RUN_ID eksikse reddedilmeli
	if _, err := resolveCalibrationPlan(&scnExp, expStatus, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":            manifestPath,
		"HTS_ALLOW_CROSS_RUN_CALIBRATION": "true",
	})); err == nil {
		t.Fatal("beklenen CalibrationRunID belirtilmeden çapraz koşu kabul edildi!")
	}

	// 3. Çapraz koşu + doğru HTS_EXPECTED_CALIBRATION_RUN_ID ile kabul edilmeli
	crossPlan, err := resolveCalibrationPlan(&scnExp, expStatus, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":             manifestPath,
		"HTS_ALLOW_CROSS_RUN_CALIBRATION":  "true",
		"HTS_EXPECTED_CALIBRATION_RUN_ID": calibRunID.String(),
	}))
	if err != nil {
		t.Fatalf("doğrulanmış multi-seed kalibrasyon planı reddedildi: %v", err)
	}
	if crossPlan.CalibrationRunID != calibRunID || crossPlan.CalibrationSeed != 42 {
		t.Fatalf("kalibrasyon koşu/seed meta verisi yanlış: %+v", crossPlan)
	}

	// 4. Aynı GitHead üzerinde kaynak ağacı (source_tree_sha256) değişmişse reddedilmeli!
	dirtyCID := cid
	dirtyCID.WorktreeDirty = true
	dirtyCID.SourceTreeSHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	sameRunStatus := postgres.RunStatus{
		RunID:      calibRunID,
		Scenario:   "A",
		Morphology: "urban",
		Seed:       42,
		FinishedAt: &now,
	}
	if _, err := resolveCalibrationPlan(scnCal, sameRunStatus, gitSHA, &dirtyCID, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE": manifestPath,
	})); err == nil {
		t.Fatal("aynı GitHead altında farklı source_tree_sha256 taşıyan manifest reddedilmeliydi!")
	}

	// 5. HTS_PILOT_MAIN_MATRIX=true iken GSM duyarlılık senaryosu veya eski V19.3.0 manifesti reddedilmeli!
	gsmScn, err := config.Load("../../configs/sensitivity_rural_gsm_ta.yaml")
	if err != nil {
		t.Fatal(err)
	}
	gsmManifest := makeValidManifestFile(t, gsmScn, calibRunID, gitSHA, cid, 1.20, 1.05)
	gsmStatus := sameRunStatus
	gsmStatus.Scenario = gsmScn.Run.Scenario
	gsmStatus.Morphology = string(gsmScn.Morphology)
	if _, err := resolveCalibrationPlan(gsmScn, gsmStatus, gitSHA, &cid, "v1", mapEnv(map[string]string{
		"HTS_CALIBRATION_FILE":  gsmManifest,
		"HTS_PILOT_MAIN_MATRIX": "true",
	})); err == nil {
		t.Fatal("HTS_PILOT_MAIN_MATRIX=true iken GSM (550 m) manifesti reddedilmeliydi!")
	}
}
