package ablation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

type memCellSource struct{ cells []redis.CellParams }

func (m memCellSource) ScanCells(context.Context, uuid.UUID) ([]redis.CellParams, error) {
	return m.cells, nil
}

// TestVerifyDisjointSubscribers_AllEdgeCases, Faz 1.2 §1.3 kapsamındaki 6 zorunlu
// senaryonun tamamını sınar.
func TestVerifyDisjointSubscribers_AllEdgeCases(t *testing.T) {
	t.Run("1_NormalAgentIDs_Disjoint", func(t *testing.T) {
		calib := []calibration.Sample{
			{EventID: uuid.New(), PseudoMSISDN: "sub-c-1", AgentID: 1},
			{EventID: uuid.New(), PseudoMSISDN: "sub-c-2", AgentID: 2},
		}
		val := []Sample{
			{EventID: uuid.New(), PseudoMSISDN: "sub-v-3", AgentID: 3},
			{EventID: uuid.New(), PseudoMSISDN: "sub-v-4", AgentID: 4},
		}
		if err := VerifyDisjointSubscribers(calib, val); err != nil {
			t.Fatalf("ayrık normal agent_id kümesinde hata: %v", err)
		}
	})

	t.Run("2_AgentIDZero_DisjointAndLeaked", func(t *testing.T) {
		// AgentID=0 geçerli ilk simülasyon ajanıdır: ayrık olduğunda geçmeli
		calibZero := []calibration.Sample{
			{EventID: uuid.New(), PseudoMSISDN: "sub-agent-zero", AgentID: 0},
		}
		valOne := []Sample{
			{EventID: uuid.New(), PseudoMSISDN: "sub-agent-one", AgentID: 1},
		}
		if err := VerifyDisjointSubscribers(calibZero, valOne); err != nil {
			t.Fatalf("ayrık AgentID=0 vs AgentID=1 hata verdi: %v", err)
		}

		// AgentID=0 hem CAL hem VAL kümesindeyse kesinlikle yakalanmalı!
		valZeroLeak := []Sample{
			{EventID: uuid.New(), PseudoMSISDN: "different-sub-same-agent0", AgentID: 0},
		}
		if err := VerifyDisjointSubscribers(calibZero, valZeroLeak); err == nil {
			t.Fatal("AgentID=0 hem CAL hem VAL kümesindeyken sızıntı yakalanmadı!")
		}
	})

	t.Run("3_EmptyOrMalformedPseudoMSISDN_Rejected", func(t *testing.T) {
		validCal := []calibration.Sample{{EventID: uuid.New(), PseudoMSISDN: "sub-c-0", AgentID: 0}}
		validVal := []Sample{{EventID: uuid.New(), PseudoMSISDN: "sub-v-1", AgentID: 1}}

		for _, bad := range []string{"", "   ", "has space"} {
			badCal := []calibration.Sample{{EventID: uuid.New(), PseudoMSISDN: bad, AgentID: 0}}
			if err := VerifyDisjointSubscribers(badCal, validVal); err == nil {
				t.Fatalf("CAL içinde geçersiz pseudo_msisdn (%q) kabul edildi", bad)
			}
			badVal := []Sample{{EventID: uuid.New(), PseudoMSISDN: bad, AgentID: 1}}
			if err := VerifyDisjointSubscribers(validCal, badVal); err == nil {
				t.Fatalf("VAL içinde geçersiz pseudo_msisdn (%q) kabul edildi", bad)
			}
		}
	})

	t.Run("4_SingleSubscriberDataset", func(t *testing.T) {
		// CAL tek abone (çoklu olay), VAL tek farklı abone (çoklu olay)
		cal := []calibration.Sample{
			{EventID: uuid.New(), PseudoMSISDN: "only-cal-sub", AgentID: 0},
			{EventID: uuid.New(), PseudoMSISDN: "only-cal-sub", AgentID: 0},
		}
		val := []Sample{
			{EventID: uuid.New(), PseudoMSISDN: "only-val-sub", AgentID: 1},
			{EventID: uuid.New(), PseudoMSISDN: "only-val-sub", AgentID: 1},
		}
		if err := VerifyDisjointSubscribers(cal, val); err != nil {
			t.Fatalf("tek aboneli ayrık kümeler reddedildi: %v", err)
		}

		// Tüm veri tek bir aboneye aitse hem CAL hem VAL dolu olamaz -> sızıntı!
		valSame := []Sample{
			{EventID: uuid.New(), PseudoMSISDN: "only-cal-sub", AgentID: 0},
		}
		if err := VerifyDisjointSubscribers(cal, valSame); err == nil {
			t.Fatal("tek abonenin hem CAL hem VAL'da bulunması yakalanmadı!")
		}
	})

	t.Run("5_MultipleSubscribers_ManyEvents", func(t *testing.T) {
		var cal []calibration.Sample
		var val []Sample
		for i := 0; i < 40; i++ {
			cal = append(cal, calibration.Sample{
				EventID:      uuid.New(),
				PseudoMSISDN: "cal-sub-" + string(rune('A'+(i%8))),
				AgentID:      i % 8,
			})
		}
		for i := 0; i < 20; i++ {
			val = append(val, Sample{
				EventID:      uuid.New(),
				PseudoMSISDN: "val-sub-" + string(rune('a'+(i%4))),
				AgentID:      100 + (i % 4),
			})
		}
		if err := VerifyDisjointSubscribers(cal, val); err != nil {
			t.Fatalf("çok aboneli ayrık kümelerde hata: %v", err)
		}
	})

	t.Run("6_SameSubscriberInCALAndVAL_Detected", func(t *testing.T) {
		cal := []calibration.Sample{
			{EventID: uuid.New(), PseudoMSISDN: "sub-shared", AgentID: 7},
			{EventID: uuid.New(), PseudoMSISDN: "sub-c-only", AgentID: 8},
		}
		val := []Sample{
			{EventID: uuid.New(), PseudoMSISDN: "sub-v-only", AgentID: 9},
			{EventID: uuid.New(), PseudoMSISDN: "sub-shared", AgentID: 7},
		}
		if err := VerifyDisjointSubscribers(cal, val); err == nil {
			t.Fatal("ortak abone sızıntısı yakalanmadı!")
		}
	})
}

func TestRun_PerModelLambdasAndMetadataExport(t *testing.T) {
	scn, err := config.Load("../../../configs/urban_ta.yaml")
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	runID := uuid.MustParse("33333333-4444-4555-8666-777777777777")
	siteID := uuid.MustParse("99999999-8888-4777-8666-555555555555")
	cellID := uuid.MustParse("12345678-1234-4234-8234-1234567890ab")

	inv, err := params.Load(context.Background(), memCellSource{
		cells: []redis.CellParams{{
			CellID: cellID, SiteID: siteID, Azimuth: 0, BeamWidth: 65,
			FreqMHz: 2100, EIRPdBm: 58, AntHeightM: 25, TiltDeg: 6,
			RMaxM: 3000, Morphology: "urban", ModelType: "UMa",
			Lat: scn.Area.OriginLat, Lon: scn.Area.OriginLon,
		}},
	}, runID, scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}

	taVal := 10
	truthWGS := inv.Projector().Inverse(geo.Point{X: 0, Y: 800})
	samples := []Sample{{
		EventID:      uuid.New(),
		PseudoMSISDN: "val-sub-01",
		AgentID:      10,
		CellID:       cellID,
		TAValue:      &taVal,
		Truth:        truthWGS,
	}}

	// TA kapalıyken M2 != M3 λ verilmesi reddedilmeli
	taOffMismatch := Config{
		RunID: runID, Scenario: "B", Inventory: inv, GridResolutionM: 200, SearchWidthDeg: 180,
		Density:      density.Config{RxSensitivityDBm: -110, SigmaNominalDB: 7, Lambda: 1, UTHeightM: rf.UTHeightM},
		ModelLambdas: map[core.ModelVariant]float64{core.ModelM2: 1.20, core.ModelM3: 1.05},
		TAEnabled:    false,
		Samples:      samples,
	}
	if _, err := Run(context.Background(), taOffMismatch); err == nil {
		t.Fatal("TA kapalıyken M2 ve M3 için farklı λ değerleri kabul edilmemeliydi")
	}

	// TA açıkken M2 ve M3 kendi ayrı λ değerleriyle çalışmalı
	goodCfg := Config{
		RunID:             runID,
		Scenario:          "A",
		Morphology:        "urban",
		RadioModel:        "UMa",
		GitSHA:            "abc1234",
		SplitMode:         split.ModeSubscriber,
		SplitVersion:      split.Version,
		ConfigHash:        "cfg-hash-demo",
		LambdaSource:      "unit_test",
		Inventory:         inv,
		GridResolutionM:   200,
		SearchWidthDeg:    180,
		Density:           density.Config{RxSensitivityDBm: -110, SigmaNominalDB: 7, Lambda: 1, UTHeightM: rf.UTHeightM},
		ModelLambdas:      map[core.ModelVariant]float64{core.ModelM2: 1.35, core.ModelM3: 1.05},
		NeighbourMaxCount: 8,
		Technology:        ta.LTE,
		TAEnabled:         true,
		Samples:           samples,
		Seed:              42,
	}

	res, err := Run(context.Background(), goodCfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if res.Models[core.ModelM0].Lambda != nil || res.Models[core.ModelM1].Lambda != nil {
		t.Fatal("M0 ve M1 modellerinin Lambda alanı nil olmalıdır")
	}
	if res.Models[core.ModelM2].Lambda == nil || *res.Models[core.ModelM2].Lambda != 1.35 {
		t.Fatalf("M2 Lambda = %v, beklenen 1.35", res.Models[core.ModelM2].Lambda)
	}
	if res.Models[core.ModelM3].Lambda == nil || *res.Models[core.ModelM3].Lambda != 1.05 {
		t.Fatalf("M3 Lambda = %v, beklenen 1.05", res.Models[core.ModelM3].Lambda)
	}

	metaPath := filepath.Join(t.TempDir(), "ablation-A-meta.json")
	if err := ExportJSON(res, metaPath); err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"scenario", "git_sha", "split_mode", "split_version",
		"model_lambdas", "models", "baselines", "equal_evaluated_event_sets",
	} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("meta.json içinde zorunlu %q alanı eksik", key)
		}
	}
	if !res.EqualEvaluatedEventSets || res.EvaluatedEventCount != len(samples) {
		t.Fatalf("EqualEvaluatedEventSets=%t, EvaluatedEventCount=%d (beklenen %d)",
			res.EqualEvaluatedEventSets, res.EvaluatedEventCount, len(samples))
	}
	m0 := res.Models[core.ModelM0]
	if m0.FullSupportAreaKM2 == nil || m0.FullSupportCoverage == nil || m0.ExpectedRandomizedArea == nil {
		t.Fatalf("M0 tam destek ve analitik beklenen alan metrikleri eksik: %+v", m0)
	}
	if !m0.ExpectedRandomizedArea.AnalyticalScalarOnly {
		t.Fatal("ExpectedRandomizedArea.AnalyticalScalarOnly=true olmalıydı")
	}
	if _, ok := res.Baselines[core.MethodB0]; !ok {
		t.Fatal("ayrı B0 taban çizgisi raporu eksik")
	}
	if _, ok := res.Baselines[core.MethodB1]; !ok {
		t.Fatal("ayrı B1 taban çizgisi raporu eksik")
	}
	if _, mixedInModels := res.Models[core.ModelVariant("B0")]; mixedInModels {
		t.Fatal("B0 taban çizgisi M0–M3 modelleri arasına karıştırılmamalıdır")
	}

	// VerifyEqualEvaluatedEventSets uyuşmazlık yakalama testi
	id1, id2 := uuid.New(), uuid.New()
	badSets := map[core.ModelVariant][]uuid.UUID{
		core.ModelM0: {id1, id2},
		core.ModelM1: {id1, id2},
		core.ModelM2: {id1}, // eksik olay!
		core.ModelM3: {id1, id2},
	}
	if err := VerifyEqualEvaluatedEventSets(badSets); err == nil {
		t.Fatal("farklı olay kümeleri VerifyEqualEvaluatedEventSets tarafından reddedilmeliydi")
	}
}
