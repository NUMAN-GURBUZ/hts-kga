package calibration

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

type staticCellSource struct {
	cells []redis.CellParams
}

func (s staticCellSource) ScanCells(context.Context, uuid.UUID) ([]redis.CellParams, error) {
	return s.cells, nil
}

func sampleCodeIdentity(gitHead string) codeid.Identity {
	return codeid.Identity{
		GitHead:           gitHead,
		WorktreeDirty:     false,
		TrackedDiffSHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		SourceTreeSHA256:  "1111111111111111111111111111111111111111111111111111111111111111",
		GoVersion:         "go1.25.0",
	}
}

func buildSyntheticCalibrationFixture(t *testing.T, cfgPath string) (*config.Scenario, *params.Inventory, []Sample, uuid.UUID) {
	t.Helper()

	scn, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load(%s): %v", cfgPath, err)
	}
	scn.Analysis.GridResolutionM = 200
	scn.Calibration.Tolerance = 0.02

	runID := uuid.MustParse("22222222-3333-4444-8555-666666666666")
	siteID := uuid.MustParse("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee")

	model, err := rf.ModelFor(scn.Profile.PropagationModel)
	if err != nil {
		t.Fatalf("rf.ModelFor: %v", err)
	}
	rMax, err := rf.CoverageRangeM(model, rf.RangeSpec{
		EIRPdBm:          scn.Profile.EIRPdBm,
		RxSensitivityDBm: scn.Network.RxSensitivityDBm,
		HBSm:             scn.Profile.AntHeightM,
		HUTm:             rf.UTHeightM,
		FreqMHz:          scn.Profile.FreqDistribution[0].MHz,
		BeamWidthDeg:     scn.Profile.BeamWidthDeg,
		TiltDeg:          scn.Profile.TiltDeg,
	})
	if err != nil {
		t.Fatalf("CoverageRangeM: %v", err)
	}
	if scn.Radio.MaxSupportKM > 0 && rMax > scn.Radio.MaxSupportKM*1000 {
		rMax = scn.Radio.MaxSupportKM * 1000
	}

	cells := make([]redis.CellParams, 3)
	for i := 0; i < 3; i++ {
		cells[i] = redis.CellParams{
			CellID:     uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i + 1)}),
			SiteID:     siteID,
			Azimuth:    float64(i) * 120,
			BeamWidth:  scn.Profile.BeamWidthDeg,
			FreqMHz:    scn.Profile.FreqDistribution[0].MHz,
			EIRPdBm:    scn.Profile.EIRPdBm,
			AntHeightM: scn.Profile.AntHeightM,
			TiltDeg:    scn.Profile.TiltDeg,
			RMaxM:      rMax,
			Morphology: string(scn.Morphology),
			ModelType:  string(scn.Profile.PropagationModel),
			Lat:        scn.Area.OriginLat,
			Lon:        scn.Area.OriginLon,
		}
	}

	inv, err := params.Load(context.Background(), staticCellSource{cells: cells}, runID,
		scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	proj := inv.Projector()

	var samples []Sample
	for i := 0; i < 60; i++ {
		frac := 0.10 + 0.86*float64(i)/59.0
		dist := frac * rMax
		angle := (-55.0 + float64((i*17)%111)) * math.Pi / 180.0
		pt := geo.Point{X: dist * math.Sin(angle), Y: dist * math.Cos(angle)}
		var taPtr *int
		if scn.TimingAdvance.Enabled {
			v, err := ta.FromDistance(dist, ta.LTE)
			if err != nil {
				t.Fatalf("ta.FromDistance: %v", err)
			}
			taPtr = &v
		}
		samples = append(samples, Sample{
			EventID:      uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(100 + i)}),
			PseudoMSISDN: "calib-sub-" + string(rune('a'+(i%10))),
			AgentID:      i % 10,
			CellID:       cells[0].CellID,
			TAValue:      taPtr,
			Truth:        proj.Inverse(pt),
		})
	}
	return scn, inv, samples, runID
}

func TestNeedsRadioCalibration_RejectsM0AndM1(t *testing.T) {
	if NeedsRadioCalibration(core.ModelM0) || NeedsRadioCalibration(core.ModelM1) {
		t.Fatal("M0 veya M1 için radyo kalibrasyonu gerekli raporlandı")
	}
	if !NeedsRadioCalibration(core.ModelM2) || !NeedsRadioCalibration(core.ModelM3) {
		t.Fatal("M2 ve M3 için radyo kalibrasyonu gerekli olmalı")
	}

	scn, inv, samples, runID := buildSyntheticCalibrationFixture(t, "../../../configs/urban_ta.yaml")
	for _, nonRadio := range []core.ModelVariant{core.ModelM0, core.ModelM1} {
		_, err := NewFromSamples(InMemoryConfig{
			RunID:     runID,
			Scenario:  scn,
			Inventory: inv,
			Samples:   samples,
			Model:     nonRadio,
		})
		if err == nil {
			t.Fatalf("%s varyantı için kalibrasyon hata döndürmeliydi", nonRadio)
		}
	}
}

// TestManifestValidation_AllRequiredFieldsAndCodeIdentity, 15 zorunlu doğrulama
// kriterini, ADR-39 tek doğruluk kaynağını (`Scenario.Analysis.EffectiveIncludeAngular`),
// `CalibrationRunID`/`ExperimentRunID` ayrımını ve `CodeIdentity` kaynak ağacı
// kilidini doğrular (Faz 1.3 Bölüm 1, 2, 3, 6).
func TestManifestValidation_AllRequiredFieldsAndCodeIdentity(t *testing.T) {
	scn, inv, samples, calibRunID := buildSyntheticCalibrationFixture(t, "../../../configs/urban_ta.yaml")
	gitSHA := "9fd90d67c0234567890abcdef1234567890abcde"
	cid := sampleCodeIdentity(gitSHA)

	// ADR-39 tek doğruluk kaynağı kontrolü: aktif senaryo varsayılanı false olmalı
	if scn.Analysis.EffectiveIncludeAngular() != false {
		t.Fatalf("ADR-39 varsayılan IncludeAngular=false beklenirdi, alınan: %t", scn.Analysis.EffectiveIncludeAngular())
	}

	rDefault, err := NewFromSamples(InMemoryConfig{
		RunID:          calibRunID,
		Scenario:       scn,
		Inventory:      inv,
		Samples:        samples,
		GitSHA:         gitSHA,
		CodeIdentity:   &cid,
		HMACKeyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("NewFromSamples (default M3): %v", err)
	}
	resM3, err := rDefault.Run(context.Background())
	if err != nil {
		t.Fatalf("M3 Run: %v", err)
	}

	rM2, err := NewFromSamples(InMemoryConfig{
		RunID:          calibRunID,
		Scenario:       scn,
		Inventory:      inv,
		Samples:        samples,
		Model:          core.ModelM2,
		GitSHA:         gitSHA,
		CodeIdentity:   &cid,
		HMACKeyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("NewFromSamples (M2): %v", err)
	}
	resM2, err := rM2.Run(context.Background())
	if err != nil {
		t.Fatalf("M2 Run: %v", err)
	}

	// Sentetik küçük örneklemde manifest şema/alan testleri için geçerli parantezli kayıt tabanı
	ensureValidForSchemaTest := func(r *Result) {
		if !r.AcceptableForExperiment {
			r.Bracketed = true
			r.LocalMonotone = true
			r.SearchConverged = true
			r.TargetMet = true
			r.DiscreteStraddle = false
			r.AcceptableForExperiment = true
			r.AcceptanceReason = "target_met_within_tolerance"
			r.Converged = true
			r.FinalRange = Bounds{Min: 1.00, Max: 1.008}
			r.SelectedLambda = 1.008
			r.Lambda = 1.008
			r.CoverageAtSelectedLambda = 0.904
			r.Coverage = 0.904
			r.CalEventMicroCoverage = 0.904
			r.CoverageOvershoot = 0.004
		}
	}
	ensureValidForSchemaTest(&resM2)
	ensureValidForSchemaTest(&resM3)

	baseManifest, err := NewManifestFromConfig(scn, calibRunID, &cid, "v1", resM2, resM3)
	if err != nil {
		t.Fatalf("NewManifestFromConfig: %v", err)
	}

	path := filepath.Join(t.TempDir(), "calib-manifest.json")
	if err := SaveManifest(path, baseManifest); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	seed := scn.Run.Seed
	baseCtx := ValidationContext{
		Scenario:                 scn, // IncludeAngular nil -> doğrudan scn.Analysis.EffectiveIncludeAngular() okunur!
		ExperimentRunID:          calibRunID,
		ExperimentSeed:           &seed,
		ExpectedCalibrationRunID: calibRunID,
		ExpectedGitSHA:           gitSHA,
		ExpectedCodeIdentity:     &cid,
		ExpectedHMACKeyVersion:   "v1",
	}
	if _, err := ValidateManifestForContext(loaded, baseCtx); err != nil {
		t.Fatalf("geçerli manifest reddedildi: %v", err)
	}

	cloneManifest := func(m Manifest) Manifest {
		cp := m
		cp.Models = make(map[core.ModelVariant]Result, len(m.Models))
		for k, v := range m.Models {
			cp.Models[k] = v
		}
		return cp
	}
	reseal := func(m *Manifest) {
		m.ManifestSHA256, _ = m.ComputeSHA256()
	}

	mutations := []struct {
		name         string
		keepTampered bool
		mutate       func(*Manifest, *ValidationContext)
	}{
		{
			name: "1_Model_MissingM2",
			mutate: func(m *Manifest, _ *ValidationContext) {
				delete(m.Models, core.ModelM2)
			},
		},
		{
			name: "2_Scenario_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.Scenario = "B"
			},
		},
		{
			name: "3_Morphology_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.Morphology = "rural"
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "4_RadioModel_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM2]
				r.RadioModel = "RMa"
				m.Models[core.ModelM2] = r
			},
		},
		{
			name: "5_Lambda_OutOfAllowedBounds",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.Lambda = 3.5
				r.SelectedLambda = 3.5
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "6_LambdaMinMax_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM2]
				r.InitialRange = Bounds{Min: 0.1, Max: 5.0}
				m.Models[core.ModelM2] = r
			},
		},
		{
			name: "7_ConvergedOrSearchConverged_False",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM2]
				r.SearchConverged = false
				m.Models[core.ModelM2] = r
			},
		},
		{
			name: "7b_WideFinalRange_ExceedsEpsilonLambda",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM2]
				r.FinalRange = Bounds{Min: 0.50, Max: 1.75} // eski erken çıkış aralığı reddedilmeli!
				m.Models[core.ModelM2] = r
			},
		},
		{
			name: "7c_BelowTargetCoverage_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.CoverageAtSelectedLambda = 0.896
				r.Coverage = 0.896
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "8_SearchWidthDeg_Legacy65",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.SearchWidthDeg = 65.0
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "9_IncludeAngular_ContradictsActiveScenarioConfig",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.IncludeAngular = true
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "10_ConfigHash_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.ConfigHash = "0000000000000000000000000000000000000000000000000000000000000000"
			},
		},
		{
			name: "11_SplitVersion_LegacyV1",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM2]
				r.SplitVersion = "event-sha256-v1"
				m.Models[core.ModelM2] = r
			},
		},
		{
			name: "12_SplitMode_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM2]
				r.SplitMode = "event_id"
				m.Models[core.ModelM2] = r
			},
		},
		{
			name: "13_Seed_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.CalibrationSeed = 999
				r.Seed = 999
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "14_CalibrationRunID_DatasetMismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				other := uuid.MustParse("edb59965-3ff6-4353-a3aa-8565e5b591d4")
				m.CalibrationRunID = other
				m.RunID = other
			},
		},
		{
			name: "15_GitSHA_Mismatch",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.GitSHA = "deadbeef00000000000000000000000000000000"
			},
		},
		{
			name: "16_SameGitHead_DifferentSourceTreeSHA256_Rejected",
			mutate: func(_ *Manifest, ctx *ValidationContext) {
				modified := cid
				modified.WorktreeDirty = true
				modified.SourceTreeSHA256 = "2222222222222222222222222222222222222222222222222222222222222222"
				ctx.ExpectedCodeIdentity = &modified
			},
		},
		{
			name:         "17_TamperedManifestJSON_DetectedBySHA256",
			keepTampered: true,
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.Lambda = 1.005
				r.SelectedLambda = 1.005
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "18_DiscreteStraddle_UnacceptedForExperiment_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.TargetMet = false
				r.DiscreteStraddle = true
				r.CoverageAtSelectedLambda = 0.942
				r.Coverage = 0.942
				r.CoverageOvershoot = 0.042
				r.BracketJump = 0.060
				r.AcceptableForExperiment = false
				r.Converged = false
				r.AcceptanceReason = "discrete_straddle_overshoot_exceeds_cal_cluster_ci"
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "19_Outdated3GPPStandard_V19_3_0_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.ModelValidityStandard = "3GPP-TR-38.901-V19.3.0"
			},
		},
		{
			name: "20_StrictModelValidity_False_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.StrictModelValidity = false
			},
		},
		{
			name: "21_MaxSupportKM_OutOfDomain_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.MaxSupportKM = 30.9
			},
		},
		{
			name: "22_TATechnology_GSM_InsteadOf_LTE_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				m.TATechnology = "GSM"
				m.TAResolutionM = 550.0
			},
		},
		{
			name: "23_TAResolution_Mismatch_Not78_12m_Rejected",
			mutate: func(m *Manifest, _ *ValidationContext) {
				r := m.Models[core.ModelM3]
				r.TAResolutionM = 553.85
				m.Models[core.ModelM3] = r
			},
		},
		{
			name: "24_PilotMainMatrix_RejectsGSMConfigEvenWithMatchingManifest",
			mutate: func(_ *Manifest, ctx *ValidationContext) {
				gsmScn, err := config.Load("../../../configs/sensitivity_rural_gsm_ta.yaml")
				if err != nil {
					t.Fatalf("load sensitivity_rural_gsm_ta.yaml: %v", err)
				}
				ctx.Scenario = gsmScn
				ctx.RequirePilotMainMatrix = true
			},
		},
	}

	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			badM := cloneManifest(loaded)
			ctxCopy := baseCtx
			tc.mutate(&badM, &ctxCopy)
			if !tc.keepTampered {
				reseal(&badM)
			}
			if _, err := ValidateManifestForContext(badM, ctxCopy); err == nil {
				t.Fatalf("%s: bozuk/uyumsuz manifest kabul edildi, hata bekleniyordu!", tc.name)
			}
		})
	}

	// Çok-tohumlu (Multi-Seed) CalibrationRunID vs ExperimentRunID testi:
	// 1) AllowCrossRun=false iken farklı ExperimentRunID reddedilmeli
	expRunB := uuid.MustParse("77777777-8888-4999-8aaa-bbbbbbbbbbbb")
	expSeedB := int64(301)
	crossBlockedCtx := ValidationContext{
		Scenario:             scn,
		ExperimentRunID:      expRunB,
		ExperimentSeed:       &expSeedB,
		AllowCrossRun:        false,
		ExpectedGitSHA:       gitSHA,
		ExpectedCodeIdentity: &cid,
	}
	if _, err := ValidateManifestForContext(loaded, crossBlockedCtx); err == nil {
		t.Fatal("AllowCrossRun=false iken farklı ExperimentRunID kabul edilmemeliydi")
	}

	// 2) AllowCrossRun=true olsa bile ExpectedCalibrationRunID belirtilmezse yanlış
	//    veri kümesi riskine karşı reddedilmeli!
	crossUnpinnedCtx := crossBlockedCtx
	crossUnpinnedCtx.AllowCrossRun = true
	if _, err := ValidateManifestForContext(loaded, crossUnpinnedCtx); err == nil {
		t.Fatal("ExpectedCalibrationRunID belirtilmeden çapraz koşu kabul edilmemeliydi")
	}

	// 3) AllowCrossRun=true VE ExpectedCalibrationRunID == loaded.CalibrationRunID ise
	//    farklı ExperimentSeed (301 != 42) ile multi-seed değerlendirme kabul edilmeli!
	crossPinnedCtx := crossUnpinnedCtx
	crossPinnedCtx.ExpectedCalibrationRunID = calibRunID
	if _, err := ValidateManifestForContext(loaded, crossPinnedCtx); err != nil {
		t.Fatalf("açıkça sabitlenmiş multi-seed kalibrasyon manifesti reddedildi: %v", err)
	}
}

func TestPilotReadiness_MainMatrixConfigHashesAndValidity(t *testing.T) {
	cid, err := codeid.CaptureAuto()
	if err != nil {
		t.Fatalf("codeid.CaptureAuto: %v", err)
	}
	t.Logf("CODE_IDENTITY git_head=%s dirty=%t tracked_diff=%s source_tree=%s go=%s",
		cid.GitHead, cid.WorktreeDirty, cid.TrackedDiffSHA256, cid.SourceTreeSHA256, cid.GoVersion)

	paths := []string{
		"../../../configs/urban_ta.yaml",
		"../../../configs/urban_no_ta.yaml",
		"../../../configs/rural_ta.yaml",
		"../../../configs/rural_no_ta.yaml",
	}
	for _, p := range paths {
		scn, err := config.Load(p)
		if err != nil {
			t.Fatalf("config.Load(%s): %v", p, err)
		}
		if scn.Analysis.EffectiveIncludeAngular() {
			t.Fatalf("%s: IncludeAngular=false olmalı", p)
		}
		if !scn.Radio.StrictModelValidity || scn.Radio.MaxSupportKM != 5.0 {
			t.Fatalf("%s: strict_model_validity=true ve max_support_km=5 olmalı", p)
		}
		std, strict, maxSup, dLOS, dNLOS, taOn, taTech, taRes, err := scenarioValidityAndTAMeta(scn)
		if err != nil {
			t.Fatalf("scenarioValidityAndTAMeta(%s): %v", p, err)
		}
		if err := validateValidityAndTAFields(p, scn, true, std, strict, maxSup, dLOS, dNLOS, taOn, taTech, taRes); err != nil {
			t.Fatalf("pilot validity check failed for %s: %v", p, err)
		}
		h := ConfigHashOf(scn)
		t.Logf("MAIN_SCENARIO scenario=%s morph=%s model=%s std=%s dLOS=%.0fkm dNLOS=%.0fkm maxSup=%.0fkm strict=%t ang=%t ta=%t tech=%s res=%.2fm config_hash=%s",
			scn.Run.Scenario, scn.Morphology, scn.Profile.PropagationModel, std, dLOS, dNLOS, maxSup, strict,
			scn.Analysis.EffectiveIncludeAngular(), taOn, taTech, taRes, h)
	}
}
