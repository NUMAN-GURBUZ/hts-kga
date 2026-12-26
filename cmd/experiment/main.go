// cmd/experiment — M0–M3 Yöntem Varyantları Ablation Deneyi (ADR-42, Faz 1.3).
//
// Tamamlanmış bir koşunun bağımsız 'V' (doğrulama) abone kümesini alır; aynı
// olayları M0, M1, M2 ve M3 modelleriyle analiz ederek kontrollü ablation
// karşılaştırması, olay-mikro / abone-makro kapsama istatistikleri ve
// abone-kümeli bootstrap güven aralıkları üretir.
//
// # Bilimsel Protokol ve Güvenlik Kontrolleri (Faz 1.3)
//
//   - `IncludeAngular` için tek doğruluk kaynağı aktif senaryo konfigürasyonudur
//     (`scn.Analysis.EffectiveIncludeAngular()`, ADR-39 varsayılanı `false`).
//   - `CalibrationRunID` ile `ExperimentRunID` birbirinden ayrılmıştır. Varsayılan
//     kipte aynı koşunun ayrık 'C'/'V' kümeleri zorunludur; çok-tohumlu (multi-seed)
//     çapraz koşu değerlendirmesine yalnızca `HTS_ALLOW_CROSS_RUN_CALIBRATION=true`
//     ve açık `HTS_EXPECTED_CALIBRATION_RUN_ID=<uuid>` verildiğinde izin verilir.
//   - Kaynak kod kimliği (`code_identity`: `git_head`, `worktree_dirty`,
//     `tracked_diff_sha256`, `source_tree_sha256`, `go_version`) ve gizli tuzdan
//     bağımsız `HMAC_KEY_VERSION` hem manifeste hem `meta.json` çıktısına yazılır.
//   - Doğrulama kümesinde en az 100 bağımsız VAL abonesi kabul kontrolü uygulanır
//     (yalnız küçük duman testleri için `HTS_ALLOW_SMALL_VAL_SAMPLE=true` ile geçilebilir).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/event"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

const manifestLambdaMatchTol = 1e-6

func main() {
	if err := execute(); err != nil {
		slog.Error("ablation deneyi başarısız", "hata", err)
		os.Exit(1)
	}
}

func execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	scn, experimentRunID, err := loadSettings()
	if err != nil {
		return err
	}

	limit, err := envInt("HTS_EXPERIMENT_LIMIT", 0)
	if err != nil {
		return err
	}
	bootReplicates, err := envInt("HTS_BOOTSTRAP_REPLICATES", ablation.DefaultBootstrapReplicates)
	if err != nil {
		return err
	}
	bootSeed, err := envInt64("HTS_BOOTSTRAP_SEED", 0)
	if err != nil {
		return err
	}
	minValSubs, err := envInt("HTS_MIN_VAL_SUBSCRIBERS", ablation.DefaultMinValidationSubscribers)
	if err != nil {
		return err
	}
	allowSmallVal := isTruthy(os.Getenv("HTS_ALLOW_SMALL_VAL_SAMPLE"))
	calibrateOnly := isTruthy(os.Getenv("HTS_CALIBRATE_ONLY"))
	pilotMainMatrix := isTruthy(os.Getenv("HTS_PILOT_MAIN_MATRIX"))
	if pilotMainMatrix {
		if scn.Analysis.EffectiveIncludeAngular() {
			return fmt.Errorf("pilot ana matrisi reddedildi: IncludeAngular=false zorunludur (ADR-39)")
		}
		if !scn.Radio.StrictModelValidity || scn.Radio.MaxSupportKM <= 0 || scn.Radio.MaxSupportKM > 5.0+1e-9 {
			return fmt.Errorf("pilot ana matrisi reddedildi: strict_model_validity=true ve max_support_km <= 5 km zorunludur (3GPP V19.5.0)")
		}
		if scn.TimingAdvance.Enabled && strings.ToUpper(strings.TrimSpace(scn.TimingAdvance.Technology)) != "LTE" {
			return fmt.Errorf("pilot ana matrisi reddedildi: TA açık senaryolarda yalnızca LTE (78.12 m) kullanılabilir; alınan %q",
				scn.TimingAdvance.Technology)
		}
	}

	codeID, err := codeid.CaptureAuto()
	if err != nil {
		return fmt.Errorf("kaynak kod kimliği (code_identity) üretilemedi: %w", err)
	}
	hmacKeyVersion, err := event.ResolveKeyVersionFromEnv(os.Getenv)
	if err != nil {
		return err
	}

	initCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	dsn := dsnFromEnv()
	pool, err := postgres.NewPool(initCtx, dsn)
	if err != nil {
		return fmt.Errorf("PostgreSQL bağlantısı: %w", err)
	}
	defer pool.Close()

	status, err := pool.RunStatusOf(initCtx, experimentRunID)
	if err != nil {
		return err
	}
	// Koşu uyumluluk kapısı (Faz 2.3).
	//
	// Pilot ana matrisinde temel dört denetim yetmez: köken (git_sha,
	// model_validity, config_hash, code_identity) ve bilimsel geçerlilik
	// kilitleri de zorunludur. Ayrıntı ve gerekçe: pilotgate.go.
	if pilotMainMatrix {
		if err := validatePilotRunCompatibility(status, scn, codeID); err != nil {
			return err
		}
		slog.Info("pilot koşu uyumluluk kapısı geçildi (Faz 2.3)",
			"run_id", status.RunID,
			"scenario", status.Scenario,
			"morphology", status.Morphology,
			"seed", status.Seed,
			"git_sha", status.GitSHA,
			"config_hash", status.ConfigHash)
	} else if err := validateRunCompatibility(status, scn); err != nil {
		return err
	}

	gitSHA := codeID.GitHead
	if gitSHA == "" || gitSHA == "unknown" {
		gitSHA = postgres.GitSHA()
	}

	// Tek doğruluk kaynağı: aktif senaryo konfigürasyonu (ADR-39)
	includeAngular := scn.Analysis.EffectiveIncludeAngular()

	calibPlan, err := resolveCalibrationPlan(scn, status, gitSHA, &codeID, hmacKeyVersion, os.Getenv)
	if err != nil {
		return err
	}

	rdb, _ := redis.NewClient(initCtx, envOr("REDIS_ADDR", "localhost:6379"))
	if rdb != nil {
		defer func() { _ = rdb.Close() }()
	}

	cellSource := &fallbackCellSource{redis: rdb, pool: pool}
	inventory, err := params.Load(initCtx, cellSource, experimentRunID, scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		return fmt.Errorf("envanter yüklenemedi: %w", err)
	}

	valSamples, err := ablation.LoadValidationSet(initCtx, pool.Querier(), experimentRunID, limit, scn.Run.Seed)
	if err != nil {
		return err
	}
	if !allowSmallVal {
		if _, err := ablation.VerifyMinimumValidationSubscribers(valSamples, minValSubs); err != nil {
			return err
		}
	}

	calibSamples, err := calibration.LoadCalibrationSet(initCtx, pool.Querier(), experimentRunID)
	if err != nil {
		return err
	}
	if err := ablation.VerifyDisjointSubscribers(calibSamples, valSamples); err != nil {
		return err
	}
	// Çapraz koşu kalibrasyonunda ayrıca kalibrasyon koşusunun 'C' aboneleriyle de
	// çakışma olmadığını doğrula (aynı HMAC_SALT altında sıfır sızıntı).
	if calibPlan.CalibrationRunID != uuid.Nil && calibPlan.CalibrationRunID != experimentRunID {
		extCalibSamples, extErr := calibration.LoadCalibrationSet(initCtx, pool.Querier(), calibPlan.CalibrationRunID)
		if extErr == nil && len(extCalibSamples) > 0 {
			if err := ablation.VerifyDisjointSubscribers(extCalibSamples, valSamples); err != nil {
				return fmt.Errorf("çapraz koşu abone sızıntısı (%s vs %s): %w",
					calibPlan.CalibrationRunID, experimentRunID, err)
			}
		}
	}

	prefix := envOr("HTS_EXPERIMENT_OUT", filepath.Join("docs", "results", fmt.Sprintf("ablation-%s", scn.Run.Scenario)))

	if calibPlan.CalibrateOnC {
		calibResults := make(map[core.ModelVariant]calibration.Result, 2)
		incAng := includeAngular

		minCalSubs := calibration.ProductionMinCalibrationSubscribers
		if allowSmallVal {
			minCalSubs = calibration.DefaultMinCalibrationSubscribers
		}
		for _, m := range []core.ModelVariant{core.ModelM2, core.ModelM3} {
			runner, err := calibration.NewFromSamples(calibration.InMemoryConfig{
				RunID:                     experimentRunID,
				Scenario:                  scn,
				Inventory:                 inventory,
				Samples:                   calibSamples,
				Model:                     m,
				IncludeAngular:            &incAng,
				ApplySampleLimit:          true,
				BootstrapReplicates:       bootReplicates,
				MinCalibrationSubscribers: minCalSubs,
				GitSHA:                    gitSHA,
				CodeIdentity:              &codeID,
				HMACKeyVersion:            hmacKeyVersion,
				Logger:                    logger,
			})
			if err != nil {
				return fmt.Errorf("%s kalibrasyon kurulumu: %w", m, err)
			}
			cRes, err := runner.Run(ctx)
			if err != nil {
				return fmt.Errorf("%s kalibrasyonu başarısız: %w", m, err)
			}
			fmt.Print(cRes.Summary())
			calibResults[m] = cRes
		}

		manifest, err := calibration.NewManifestWithIdentity(
			scn, experimentRunID, &incAng, gitSHA, &codeID, hmacKeyVersion,
			calibResults[core.ModelM2], calibResults[core.ModelM3],
		)
		if err != nil {
			return fmt.Errorf("canlı kalibrasyon kabul kontrolünden geçemedi: %w", err)
		}
		calibOut := prefix + "-calibration.json"
		if err := calibration.SaveManifest(calibOut, manifest); err != nil {
			return fmt.Errorf("kalibrasyon manifesti yazılamadı: %w", err)
		}
		calibPlan.ModelLambdas = map[core.ModelVariant]float64{
			core.ModelM2: manifest.Models[core.ModelM2].Lambda,
			core.ModelM3: manifest.Models[core.ModelM3].Lambda,
		}
		calibPlan.Calibrations = manifest.Models
		calibPlan.CalibrationRunID = manifest.EffectiveCalibrationRunID()
		calibPlan.CalibrationSeed = manifest.EffectiveCalibrationSeed()
		calibPlan.ManifestFile = calibOut
		calibPlan.ManifestSHA256 = manifest.ManifestSHA256
		calibPlan.Source = "calibrated_on_c:" + calibOut
		if calibrateOnly {
			fmt.Printf("✅ Kalibrasyon manifesti üretildi ve kilitlendi (HTS_CALIBRATE_ONLY=true): %s (sha256=%s, M2=%.6f, M3=%.6f)\n",
				calibOut, manifest.ManifestSHA256,
				calibPlan.ModelLambdas[core.ModelM2], calibPlan.ModelLambdas[core.ModelM3])
			return nil
		}
	}

	var tech ta.Technology
	if scn.TimingAdvance.Enabled {
		if tech, err = ta.Parse(scn.TimingAdvance.Technology); err != nil {
			return fmt.Errorf("TA teknolojisi: %w", err)
		}
	}

	searchWidthDeg := scn.Analysis.SearchWidthDeg
	if searchWidthDeg <= 0 {
		searchWidthDeg = config.DefaultSearchWidthDeg
	}
	cfgHash := calibration.ConfigHashOf(scn, includeAngular)

	logger.Info("ablation deneyi başlatılıyor (ADR-42, Faz 1.3)",
		"experiment_run_id", experimentRunID,
		"calibration_run_id", calibPlan.CalibrationRunID,
		"senaryo", scn.Run.Scenario,
		"morphology", string(scn.Morphology),
		"radio_model", string(scn.Profile.PropagationModel),
		"experiment_seed", scn.Run.Seed,
		"calibration_seed", calibPlan.CalibrationSeed,
		"git_head", codeID.GitHead,
		"worktree_dirty", codeID.WorktreeDirty,
		"source_tree_sha256", codeID.SourceTreeSHA256,
		"hmac_key_version", hmacKeyVersion,
		"include_angular", includeAngular,
		"lambda_m2", calibPlan.ModelLambdas[core.ModelM2],
		"lambda_m3", calibPlan.ModelLambdas[core.ModelM3],
		"bootstrap_replicates", bootReplicates,
		"örneklem_sayısı", len(valSamples))

	res, err := ablation.Run(ctx, ablation.Config{
		ExperimentRunID:           experimentRunID,
		RunID:                     experimentRunID,
		ExperimentSeed:            scn.Run.Seed,
		Seed:                      scn.Run.Seed,
		CalibrationRunID:          calibPlan.CalibrationRunID,
		CalibrationSeed:           calibPlan.CalibrationSeed,
		CalibrationManifestFile:   calibPlan.ManifestFile,
		CalibrationManifestSHA256: calibPlan.ManifestSHA256,
		Scenario:                  scn.Run.Scenario,
		Morphology:                string(scn.Morphology),
		RadioModel:                string(scn.Profile.PropagationModel),
		GitSHA:                    gitSHA,
		CodeIdentity:              &codeID,
		HMACKeyVersion:            hmacKeyVersion,
		SplitMode:                 split.ModeSubscriber,
		SplitVersion:              split.Version,
		ConfigHash:                cfgHash,
		LambdaSource:              calibPlan.Source,
		Inventory:                 inventory,
		GridResolutionM:           scn.Analysis.GridResolutionM,
		SearchWidthDeg:            searchWidthDeg,
		Levels:                    scn.Analysis.ContourLevels,
		Density: density.Config{
			RxSensitivityDBm:    scn.Network.EffectiveRxThresholdDBm(),
			SigmaNominalDB:      scn.Radio.ShadowingSigmaDB,
			Lambda:              calibPlan.ModelLambdas[core.ModelM3],
			UTHeightM:           rf.UTHeightM,
			StrictModelValidity: scn.Radio.StrictModelValidity,
		},
		ModelLambdas:             calibPlan.ModelLambdas,
		Calibrations:             calibPlan.Calibrations,
		NeighbourMaxCount:        scn.Analysis.NeighborMaxCount,
		Technology:               tech,
		TAEnabled:                scn.TimingAdvance.Enabled,
		IncludeAngular:           includeAngular,
		Samples:                  valSamples,
		BootstrapReplicates:      bootReplicates,
		BootstrapSeed:            bootSeed,
		MinValidationSubscribers: minValSubs,
		EnforceMinSubscribers:    !allowSmallVal,
	})
	if err != nil {
		return err
	}

	summaryCSV := prefix + "-summary.csv"
	baselinesCSV := prefix + "-baselines.csv"
	eventsCSV := prefix + "-events.csv"
	metaJSON := prefix + "-meta.json"

	if err := ablation.ExportSummaryCSV(res, summaryCSV); err != nil {
		return fmt.Errorf("özet CSV yazılamadı: %w", err)
	}
	if err := ablation.ExportBaselinesCSV(res, baselinesCSV); err != nil {
		return fmt.Errorf("taban çizgisi CSV yazılamadı: %w", err)
	}
	if err := ablation.ExportEventsCSV(res, eventsCSV); err != nil {
		return fmt.Errorf("olay CSV yazılamadı: %w", err)
	}
	if err := ablation.ExportJSON(res, metaJSON); err != nil {
		return fmt.Errorf("meta JSON yazılamadı: %w", err)
	}

	fmt.Println()
	fmt.Println("===========================================================================================================================")
	fmt.Printf(" HTS-KGA FAZ 2.1 M0–M3 ABLATION SONUÇLARI (Senaryo: %s · %s/%s · N=%d · V_Abone=%d · B=%d · EqualEvents=%t)\n",
		scn.Run.Scenario, scn.Morphology, scn.Profile.PropagationModel, res.EvaluatedEventCount, res.SubscriberCount, res.BootstrapReplicates, res.EqualEvaluatedEventSets)
	fmt.Println("===========================================================================================================================")
	fmt.Printf("%-5s | %-9s | %-8s | %-19s | %-8s | %-19s | %-7s | %-11s | %-9s\n",
		"Model", "Lambda", "Micro@90", "Bootstrap Micro CI", "Macro@90", "Bootstrap Macro CI", "Skew>2%", "Med Alan@90", "Med Hata")
	fmt.Println("---------------------------------------------------------------------------------------------------------------------------")
	for _, m := range []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3} {
		s := res.Models[m]
		lamStr := "N/A"
		if s.Lambda != nil {
			lamStr = fmt.Sprintf("%.6f", *s.Lambda)
		}
		fmt.Printf("%-5s | %-9s | %7.2f%% | [%6.2f%%, %6.2f%%] | %7.2f%% | [%6.2f%%, %6.2f%%] | %-7t | %8.4f km²| %7.1f m\n",
			s.Model, lamStr,
			s.EventMicroCoverage*100, s.Bootstrap.EventMicroCI95.Lower*100, s.Bootstrap.EventMicroCI95.Upper*100,
			s.SubscriberMacroCov*100, s.Bootstrap.SubscriberMacroCI95.Lower*100, s.Bootstrap.SubscriberMacroCI95.Upper*100,
			s.HeavyCallerSkewWarn, s.MedianAreaKM2_90, s.MedianErrorM)
	}
	if m0 := res.Models[core.ModelM0]; m0.FullSupportAreaKM2 != nil && m0.ExpectedRandomizedArea != nil {
		fmt.Printf("  [M0 Tie-Inclusive Notu] Tam Destek Alanı=%.4f km² · Tam Destek Kapsama=%.2f%% · Analitik Beklenen (0.90·|R|)=%.4f km² (poligon değildir)\n",
			*m0.FullSupportAreaKM2, (*m0.FullSupportCoverage)*100, m0.ExpectedRandomizedArea.Alpha90)
	}
	fmt.Println("---------------------------------------------------------------------------------------------------------------------------")
	fmt.Println(" OPERATÖR GEOMETRİK TABAN ÇİZGİLERİ (M0–M3 Modellerinden Ayrı Referans — Kalibrasyonsuz / TA'sız)")
	for _, bm := range []core.Method{core.MethodB0, core.MethodB1} {
		if b, ok := res.Baselines[bm]; ok {
			fmt.Printf("  %-3s | Kapsama=%6.2f%% (Makro=%6.2f%%) | Medyan Alan=%8.4f km² | Medyan Hata=%7.1f m | %s\n",
				b.Method, b.EmpiricalCoverage*100, b.SubscriberMacroCov*100, b.MedianAreaKM2, b.MedianErrorM, b.Definition)
		}
	}
	fmt.Println("===========================================================================================================================")
	fmt.Printf("✅ Çıktılar kaydedildi:\n  - Özet (M0–M3): %s\n  - Taban Çizgileri (B0/B1): %s\n  - Olaylar: %s\n  - Meta: %s\n",
		summaryCSV, baselinesCSV, eventsCSV, metaJSON)

	return nil
}

type calibrationPlan struct {
	ModelLambdas     map[core.ModelVariant]float64
	Calibrations     map[core.ModelVariant]calibration.Result
	CalibrationRunID uuid.UUID
	CalibrationSeed  int64
	ManifestFile     string
	ManifestSHA256   string
	CalibrateOnC     bool
	Source           string
}

func validateRunCompatibility(status postgres.RunStatus, scn *config.Scenario) error {
	if !status.Finished() {
		return fmt.Errorf(
			"ablation: koşu %s henüz tamamlanmamış (finished_at NULL) — yarım veri üzerinde ölçüm yapılmaz",
			status.RunID)
	}
	if status.Scenario != scn.Run.Scenario {
		return fmt.Errorf(
			"ablation: koşu senaryosu (%q) ile verilen config senaryosu (%q) uyuşmuyor",
			status.Scenario, scn.Run.Scenario)
	}
	if status.Morphology != "" && status.Morphology != string(scn.Morphology) {
		return fmt.Errorf(
			"ablation: koşu morfolojisi (%q) ile verilen config morfolojisi (%q) uyuşmuyor",
			status.Morphology, scn.Morphology)
	}
	if status.Seed != scn.Run.Seed {
		return fmt.Errorf(
			"ablation: koşu seed değeri (%d) ile verilen config seed değeri (%d) uyuşmuyor",
			status.Seed, scn.Run.Seed)
	}
	return nil
}

// resolveCalibrationPlan, eski `run_config.lambda` aktarımını, tekil λ
// kopyalamasını, manifestsiz `HTS_EXPERIMENT_LAMBDA_M2/M3` kullanımını ve
// yetkisiz çapraz koşu manifestlerini fail-closed olarak engeller.
func resolveCalibrationPlan(scn *config.Scenario, status postgres.RunStatus,
	expectedGitSHA string, expectedCodeID *codeid.Identity, expectedHMACKeyVer string,
	getenv func(string) string) (calibrationPlan, error) {

	if scn == nil {
		return calibrationPlan{}, fmt.Errorf("ablation: senaryo yapılandırması zorunlu")
	}

	if legacyEnv := strings.TrimSpace(getenv("HTS_EXPERIMENT_LAMBDA")); legacyEnv != "" {
		return calibrationPlan{}, fmt.Errorf(
			"HTS_EXPERIMENT_LAMBDA tekil parametresi reddedildi (%q): tek bir λ değeri modellere "+
				"kopyalanamaz. Lütfen uyumlu HTS_CALIBRATION_FILE veya HTS_EXPERIMENT_CALIBRATE=true kullanın",
			legacyEnv)
	}

	rawM2 := strings.TrimSpace(getenv("HTS_EXPERIMENT_LAMBDA_M2"))
	rawM3 := strings.TrimSpace(getenv("HTS_EXPERIMENT_LAMBDA_M3"))
	calibFile := strings.TrimSpace(getenv("HTS_CALIBRATION_FILE"))

	if rawM2 != "" || rawM3 != "" {
		if rawM2 == "" || rawM3 == "" {
			return calibrationPlan{}, fmt.Errorf(
				"HTS_EXPERIMENT_LAMBDA_M2 ve HTS_EXPERIMENT_LAMBDA_M3 birlikte verilmelidir")
		}
		lamM2, err := parseBoundedLambda("HTS_EXPERIMENT_LAMBDA_M2", rawM2,
			scn.Calibration.LambdaMin, scn.Calibration.LambdaMax)
		if err != nil {
			return calibrationPlan{}, err
		}
		lamM3, err := parseBoundedLambda("HTS_EXPERIMENT_LAMBDA_M3", rawM3,
			scn.Calibration.LambdaMin, scn.Calibration.LambdaMax)
		if err != nil {
			return calibrationPlan{}, err
		}
		if calibFile == "" {
			return calibrationPlan{}, fmt.Errorf(
				"HTS_EXPERIMENT_LAMBDA_M2/M3 yalnızca pozitif sayı olmasına güvenilerek tek başına kullanılamaz: " +
					"değerlerin doğrulanacağı uyumlu bir HTS_CALIBRATION_FILE manifesti zorunludur")
		}

		manifest, lambdas, err := loadAndValidateManifest(calibFile, scn, status, expectedGitSHA, expectedCodeID, expectedHMACKeyVer, getenv)
		if err != nil {
			return calibrationPlan{}, err
		}
		if math.Abs(lamM2-lambdas[core.ModelM2]) > manifestLambdaMatchTol {
			return calibrationPlan{}, fmt.Errorf(
				"HTS_EXPERIMENT_LAMBDA_M2 (%g) manifestteki doğrulanmış M2 kalibrasyon kaydıyla (%g) eşleşmiyor",
				lamM2, lambdas[core.ModelM2])
		}
		if math.Abs(lamM3-lambdas[core.ModelM3]) > manifestLambdaMatchTol {
			return calibrationPlan{}, fmt.Errorf(
				"HTS_EXPERIMENT_LAMBDA_M3 (%g) manifestteki doğrulanmış M3 kalibrasyon kaydıyla (%g) eşleşmiyor",
				lamM3, lambdas[core.ModelM3])
		}
		return calibrationPlan{
			ModelLambdas:     lambdas,
			Calibrations:     manifest.Models,
			CalibrationRunID: manifest.EffectiveCalibrationRunID(),
			CalibrationSeed:  manifest.EffectiveCalibrationSeed(),
			ManifestFile:     calibFile,
			ManifestSHA256:   manifest.ManifestSHA256,
			Source:           "verified_manifest_with_env:" + calibFile,
		}, nil
	}

	if calibFile != "" {
		manifest, lambdas, err := loadAndValidateManifest(calibFile, scn, status, expectedGitSHA, expectedCodeID, expectedHMACKeyVer, getenv)
		if err != nil {
			return calibrationPlan{}, err
		}
		return calibrationPlan{
			ModelLambdas:     lambdas,
			Calibrations:     manifest.Models,
			CalibrationRunID: manifest.EffectiveCalibrationRunID(),
			CalibrationSeed:  manifest.EffectiveCalibrationSeed(),
			ManifestFile:     calibFile,
			ManifestSHA256:   manifest.ManifestSHA256,
			Source:           "calibration_file:" + calibFile,
		}, nil
	}

	if isTruthy(getenv("HTS_EXPERIMENT_CALIBRATE")) {
		return calibrationPlan{
			CalibrationRunID: status.RunID,
			CalibrationSeed:  scn.Run.Seed,
			CalibrateOnC:     true,
			Source:           "calibrated_on_c",
		}, nil
	}

	if status.Lambda != nil {
		return calibrationPlan{}, fmt.Errorf(
			"eski run_config.lambda (%g) doğrudan yeni deney motoruna aktarılamaz: "+
				"veritabanındaki skaler λ model, morfoloji, arama açısı ve split_version kimliği taşımaz. "+
				"Lütfen HTS_CALIBRATION_FILE veya HTS_EXPERIMENT_CALIBRATE=true belirtin",
			*status.Lambda)
	}

	return calibrationPlan{}, fmt.Errorf(
		"kalibrasyon kaynağı belirtilmedi (koşu %s için doğrulanmış manifest yok): "+
			"lütfen HTS_CALIBRATION_FILE veya HTS_EXPERIMENT_CALIBRATE=true belirtin",
		status.RunID)
}

func loadAndValidateManifest(calibFile string, scn *config.Scenario, status postgres.RunStatus,
	expectedGitSHA string, expectedCodeID *codeid.Identity, expectedHMACKeyVer string,
	getenv func(string) string) (calibration.Manifest, map[core.ModelVariant]float64, error) {

	manifest, err := calibration.LoadManifest(calibFile)
	if err != nil {
		return calibration.Manifest{}, nil, err
	}

	allowCrossRun := isTruthy(getenv("HTS_ALLOW_CROSS_RUN_CALIBRATION"))
	var expectedCalibRunID uuid.UUID
	if rawCalRun := strings.TrimSpace(getenv("HTS_EXPECTED_CALIBRATION_RUN_ID")); rawCalRun != "" {
		parsed, parseErr := uuid.Parse(rawCalRun)
		if parseErr != nil {
			return calibration.Manifest{}, nil, fmt.Errorf("HTS_EXPECTED_CALIBRATION_RUN_ID geçersiz (%q): %w", rawCalRun, parseErr)
		}
		expectedCalibRunID = parsed
	} else if !allowCrossRun {
		expectedCalibRunID = status.RunID
	}

	expSeed := scn.Run.Seed
	lambdas, err := calibration.ValidateManifestForContext(manifest, calibration.ValidationContext{
		Scenario:                 scn,
		ExperimentRunID:          status.RunID,
		ExperimentSeed:           &expSeed,
		ExpectedCalibrationRunID: expectedCalibRunID,
		AllowCrossRun:            allowCrossRun,
		ExpectedGitSHA:           expectedGitSHA,
		ExpectedCodeIdentity:     expectedCodeID,
		ExpectedHMACKeyVersion:   expectedHMACKeyVer,
		RequirePilotMainMatrix:   isTruthy(getenv("HTS_PILOT_MAIN_MATRIX")),
	})
	if err != nil {
		return calibration.Manifest{}, nil, fmt.Errorf("kalibrasyon dosyası reddedildi (%s): %w", calibFile, err)
	}
	return manifest, lambdas, nil
}

func parseBoundedLambda(name, raw string, minVal, maxVal float64) (float64, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%s geçersiz (%q): %w", name, raw, err)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, fmt.Errorf("%s pozitif ve sonlu olmalı (%g)", name, v)
	}
	if v < minVal-1e-9 || v > maxVal+1e-9 {
		return 0, fmt.Errorf("%s (%g) senaryo kalibrasyon aralığı [%g, %g] dışında",
			name, v, minVal, maxVal)
	}
	return v, nil
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func loadSettings() (*config.Scenario, uuid.UUID, error) {
	path := os.Getenv("HTS_CONFIG")
	if path == "" {
		return nil, uuid.Nil, fmt.Errorf("HTS_CONFIG tanımlı değil (senaryo YAML yolu)")
	}
	scn, err := config.Load(path)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("senaryo config okunamadı: %w", err)
	}

	raw := os.Getenv("HTS_RUN_ID")
	if raw == "" {
		return nil, uuid.Nil, fmt.Errorf("HTS_RUN_ID tanımlı değil (ADR-05)")
	}
	runID, err := uuid.Parse(raw)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("HTS_RUN_ID geçersiz (%q): %w", raw, err)
	}
	return scn, runID, nil
}

func dsnFromEnv() string {
	hostPort := net.JoinHostPort(
		envOr("POSTGRES_HOST", "localhost"),
		envOr("POSTGRES_PORT", "5432"),
	)
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(envOr("POSTGRES_USER", "hts_admin"), envOr("POSTGRES_PASSWORD", "")),
		Host:     hostPort,
		Path:     envOr("POSTGRES_DB", "hts_kga"),
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s negatif olmayan tamsayı olmalı (%q)", key, raw)
	}
	return v, nil
}

func envInt64(key string, fallback int64) (int64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s negatif olmayan tamsayı olmalı (%q)", key, raw)
	}
	return v, nil
}

type fallbackCellSource struct {
	redis *redis.Client
	pool  *postgres.Pool
}

func (f *fallbackCellSource) ScanCells(ctx context.Context, runID uuid.UUID) ([]redis.CellParams, error) {
	if f.redis != nil {
		if cells, err := f.redis.ScanCells(ctx, runID); err == nil && len(cells) > 0 {
			return cells, nil
		}
	}
	rows, err := f.pool.Querier().Query(ctx, `
		SELECT cell_id, site_id, azimuth, beam_width, freq_mhz, eirp_dbm,
		       ant_height, tilt_deg, r_max_m, morphology, model_type,
		       ST_Y(location::geometry) AS lat,
		       ST_X(location::geometry) AS lon
		  FROM cells
		 WHERE run_id = $1::uuid
		 ORDER BY lat, lon, azimuth`, runID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []redis.CellParams
	for rows.Next() {
		var c redis.CellParams
		if err := rows.Scan(
			&c.CellID, &c.SiteID, &c.Azimuth, &c.BeamWidth, &c.FreqMHz,
			&c.EIRPdBm, &c.AntHeightM, &c.TiltDeg, &c.RMaxM, &c.Morphology,
			&c.ModelType, &c.Lat, &c.Lon,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
