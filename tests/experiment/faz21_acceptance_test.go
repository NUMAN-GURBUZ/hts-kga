//go:build experiment

// Bu dosya `experiment` build tag'i ile korunur (Faz 2.3, Bölüm 6).
//
// NEDEN: bu paket uzun süren bilimsel λ/α taramalarıdır (tek koşum > 10 dk;
// TestADR39_LambdaSweep tek başına ~5,5 dk) VE sonuçlarını
// `docs/results/experiment0/` içine `os.Create` ile yazar. Tag olmadan düz
// bir `go test ./...` iki şeyi birlikte yapıyordu: varsayılan 10 dakikalık
// timeout'a takılıp kırmızı dönüyordu ve bu arada gerçek deney kanıtlarının
// üzerine yazıyordu. (Faz 2.3 denetiminde `adr39_scenarios.csv`'nin 2 Eylül
// 2026 tarihli sürümünün bu yolla kaybedildiği tespit edildi.)
//
// KOŞUM: `make test-long` — ya da elle
// `go test -tags=experiment -timeout 60m ./tests/experiment/`.
// Hiçbir test silinmedi, hiçbir kapsam daraltılmadı; yalnızca çalıştırma
// açık talebe bağlandı. Çıktı hedefi `HTS_EXPERIMENT_OUT_DIR` ile
// değiştirilebilir (keşif/profil koşuları için).
package experiment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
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
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// TestFaz21_OutOfDomainStrictRejection_AnalysisAndAblation, Faz 2.1 Bölüm 2 & 7 (#8)
// kapsamında out-of-domain bir hücreye (ör. RMa r_max = 8 km > 5 km NLOS sınırı veya
// UMa r_max = 6.6 km > 5 km) strict_model_validity=true iken ne EstimateVariant'ta,
// ne NewStrictDominance'ta, ne calibration'da, ne de ablation.Run'da sessizce
// LOS/NLOS ağırlığı hesaplanmasına izin verilmediğini kanıtlar.
func TestFaz21_OutOfDomainStrictRejection_AnalysisAndAblation(t *testing.T) {
	scn, err := config.Load("../../configs/rural_ta.yaml")
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	runID := uuid.MustParse("aaaa1111-2222-4333-8444-555555555555")
	siteID := uuid.MustParse("bbbb1111-2222-4333-8444-555555555555")
	cellID := uuid.MustParse("cccc1111-2222-4333-8444-555555555555")

	// RMa için 8.000 m: saf LOS (<= 10 km) içinde olsa da NLOS (<= 5 km) dışındadır!
	outOfDomainCell := redis.CellParams{
		CellID: cellID, SiteID: siteID, Azimuth: 0, BeamWidth: 65,
		FreqMHz: 800, EIRPdBm: 62, AntHeightM: 45, TiltDeg: 3,
		RMaxM: 8000, Morphology: "rural", ModelType: "RMa",
		Lat: scn.Area.OriginLat, Lon: scn.Area.OriginLon,
	}
	inv, err := params.Load(context.Background(), staticSource{[]redis.CellParams{outOfDomainCell}},
		runID, scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	grid, err := density.NewGrid(200)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}

	// 1. Strict baskınlık haritası out-of-domain RMa NLOS hücresini reddetmeli
	if _, err := density.NewStrictDominance(inv, grid, rf.UTHeightM, 8); err == nil {
		t.Fatal("NewStrictDominance 8 km RMa karma (NLOS > 5 km) hücresini reddetmeliydi")
	}

	// 2. EstimateVariant tüm varyantlarda (M0–M3) strict modda out-of-domain desteği reddetmeli
	strictOpts := core.DefaultOptions(density.Config{
		RxSensitivityDBm:    -110,
		SigmaNominalDB:      7,
		Lambda:              1.0,
		UTHeightM:           rf.UTHeightM,
		StrictModelValidity: true,
	}, 8)
	strictOpts.SearchWidthDeg = 180
	taVal := 10
	rec := core.Record{EventID: uuid.New(), CellID: cellID, TAValue: &taVal, Technology: ta.LTE}

	for _, mv := range []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3} {
		if _, err := core.EstimateVariant(rec, inv, grid, strictOpts, mv); err == nil {
			t.Fatalf("EstimateVariant(%s) strict modda 8 km RMa out-of-domain hücresini reddetmeliydi", mv)
		}
	}

	// 3. calibration.NewFromSamples strict modda out-of-domain envanteri reddetmeli
	_, err = calibration.NewFromSamples(calibration.InMemoryConfig{
		RunID:     runID,
		Scenario:  scn,
		Inventory: inv,
		Samples: []calibration.Sample{{
			EventID: rec.EventID, PseudoMSISDN: "cal-sub-1", AgentID: 1,
			CellID: cellID, TAValue: &taVal,
			Truth: geo.WGS84{Lat: scn.Area.OriginLat, Lon: scn.Area.OriginLon},
		}},
		Model: core.ModelM3,
	})
	if err == nil {
		t.Fatal("calibration.NewFromSamples strict modda out-of-domain envanteri reddetmeliydi")
	}

	// 4. ablation.Run strict modda out-of-domain envanteri reddetmeli
	_, err = ablation.Run(context.Background(), ablation.Config{
		RunID:           runID,
		Scenario:        "C",
		Inventory:       inv,
		GridResolutionM: 200,
		SearchWidthDeg:  180,
		Density:         strictOpts.Config,
		Technology:      ta.LTE,
		TAEnabled:       true,
		Samples: []ablation.Sample{{
			EventID: rec.EventID, PseudoMSISDN: "val-sub-1", AgentID: 2,
			CellID: cellID, TAValue: &taVal,
			Truth: geo.WGS84{Lat: scn.Area.OriginLat, Lon: scn.Area.OriginLon},
		}},
	})
	if err == nil {
		t.Fatal("ablation.Run strict modda out-of-domain envanteri reddetmeliydi")
	}
}

// TestFaz21_LTEMainScenarios_And_GSMSensitivityIsolation, Faz 2.1 Bölüm 4 & 7 (#9)
// kapsamında:
//   - Ana Senaryo A ve C'nin LTE (78.12 m) kullandığını,
//   - GSM (550.0 m) duyarlılık senaryosunun ayrı tutulduğunu,
//   - Teslim edilmiş resmî TÜBİTAK başvuru dosyalarının üzerine yazılmadığını doğrular.
func TestFaz21_LTEMainScenarios_And_GSMSensitivityIsolation(t *testing.T) {
	mainSpecs := []struct {
		file      string
		wantScen  string
		wantTA    bool
		wantTech  string
		wantStepM float64
	}{
		{"../../configs/urban_ta.yaml", "A", true, "LTE", 78.12},
		{"../../configs/urban_no_ta.yaml", "B", false, "", 0},
		{"../../configs/rural_ta.yaml", "C", true, "LTE", 78.12},
		{"../../configs/rural_no_ta.yaml", "D", false, "", 0},
	}

	for _, sp := range mainSpecs {
		scn, err := config.Load(sp.file)
		if err != nil {
			t.Fatalf("Load(%s): %v", sp.file, err)
		}
		if scn.Run.Scenario != sp.wantScen {
			t.Fatalf("%s: senaryo %q != %q", sp.file, scn.Run.Scenario, sp.wantScen)
		}
		if !scn.Radio.StrictModelValidity || scn.Radio.MaxSupportKM != 5 {
			t.Fatalf("%s: strict_model_validity=%t max_support_km=%g (true ve 5 beklenirdi)",
				sp.file, scn.Radio.StrictModelValidity, scn.Radio.MaxSupportKM)
		}
		if scn.TimingAdvance.Enabled != sp.wantTA {
			t.Fatalf("%s: TA Enabled=%t != %t", sp.file, scn.TimingAdvance.Enabled, sp.wantTA)
		}
		if sp.wantTA {
			if scn.TimingAdvance.Technology != sp.wantTech {
				t.Fatalf("%s: teknoloji %q != %q", sp.file, scn.TimingAdvance.Technology, sp.wantTech)
			}
			tech, err := ta.Parse(scn.TimingAdvance.Technology)
			if err != nil || math.Abs(tech.ResolutionM()-sp.wantStepM) > 1e-9 {
				t.Fatalf("%s: TA adımı %.2f m != %.2f m", sp.file, tech.ResolutionM(), sp.wantStepM)
			}
		}
	}

	// GSM yalnızca ayrı duyarlılık konfigürasyonunda yer almalı
	gsmScn, err := config.Load("../../configs/sensitivity_rural_gsm_ta.yaml")
	if err != nil {
		t.Fatalf("Load(sensitivity_rural_gsm_ta.yaml): %v", err)
	}
	gsmTech, err := ta.Parse(gsmScn.TimingAdvance.Technology)
	if err != nil || gsmTech != ta.GSM || math.Abs(gsmTech.ResolutionM()-550.0) > 1e-9 {
		t.Fatalf("GSM duyarlılık senaryosu 550.0 m olmalıydı: tech=%v err=%v", gsmTech, err)
	}

	// Resmî teslim edilmiş TÜBİTAK dosyalarının SHA-256 bütünlük kontrolü (üzerine YAZILMADI!)
	wantHashes := map[string]string{
		"../../tubitak_2209a_gorseller/create_figure3.py":       "673cfbd149911fa6397be53d82763976cfff252555028bfd7b34170047b3316d",
		"../../tubitak_2209a_gorseller/sekil3_m90_dogrulama.svg": "419e2ff7a243a59bc008fd0a67afc8cb954734273987a1b39da5fd4e156cb470",
	}
	for relPath, wantSHA := range wantHashes {
		raw, err := os.ReadFile(relPath)
		if err != nil {
			t.Fatalf("resmî başvuru dosyası okunamadı (%s): %v", relPath, err)
		}
		sum := sha256.Sum256(raw)
		gotSHA := hex.EncodeToString(sum[:])
		if gotSHA != wantSHA {
			t.Fatalf("İHLAL: resmî başvuru dosyası değiştirilmiş (%s): %s != %s", relPath, gotSHA, wantSHA)
		}
	}
}

// TestFaz21_M0M3Fairness_EqualEvaluatedEventSets_And_SeparateBaselines, Faz 2.1 Bölüm 5 & 7 (#10)
// kapsamında kentsel (Senaryo A) ve kırsal (Senaryo C, <= 5 km in-domain) koşularda:
//   - Ortak 180° arama desteği ve aynı ızgaranın M0–M3 tarafından paylaşıldığını,
//   - `EqualEvaluatedEventSets == true` olduğunu,
//   - M0 için `full_support_area`, `full_support_coverage`, `expected_randomized_area` ayrımını,
//   - B0 ve B1 referanslarının M0–M3 sonuçlarından ayrı raporlandığını kanıtlar.
func TestFaz21_M0M3Fairness_EqualEvaluatedEventSets_And_SeparateBaselines(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cfgPath string
		gridM   float64
	}{
		{"ScenarioA_Urban_LTE_5km", "../../configs/urban_ta.yaml", 100},
		{"ScenarioC_Rural_LTE_5km", "../../configs/rural_ta.yaml", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := buildWorld(t, tc.cfgPath, 42, 25, 2)
			if w.Inventory.MaxRMaxM() > 5000.0+1e-9 {
				t.Fatalf("r_max 5 km sınırını aştı: %.2f m", w.Inventory.MaxRMaxM())
			}

			var valSamples []ablation.Sample
			for _, e := range w.Events {
				if e.Covered && e.PartitionKey == "V" {
					valSamples = append(valSamples, ablation.Sample{
						EventID:      e.EventID,
						PseudoMSISDN: e.PseudoMSISDN,
						AgentID:      e.AgentID,
						CellID:       e.CellID,
						TAValue:      e.TAValue,
						Truth:        e.TruthWGS,
					})
				}
			}
			if len(valSamples) == 0 {
				t.Fatal("hiç VAL olayı yok")
			}

			tech, err := ta.Parse(w.Scenario.TimingAdvance.Technology)
			if err != nil {
				t.Fatal(err)
			}

			res, err := ablation.Run(context.Background(), ablation.Config{
				RunID:             w.RunID,
				Scenario:          w.Scenario.Run.Scenario,
				Morphology:        string(w.Scenario.Morphology),
				RadioModel:        string(w.Scenario.Profile.PropagationModel),
				Inventory:         w.Analysis,
				GridResolutionM:   tc.gridM,
				SearchWidthDeg:    180,
				Levels:            []float64{0.50, 0.90, 0.95},
				Density: density.Config{
					RxSensitivityDBm:    w.Scenario.Network.EffectiveRxThresholdDBm(),
					SigmaNominalDB:      w.Scenario.Radio.ShadowingSigmaDB,
					Lambda:              1.0,
					UTHeightM:           rf.UTHeightM,
					StrictModelValidity: true,
				},
				NeighbourMaxCount:   8,
				Technology:          tech,
				TAEnabled:           true,
				IncludeAngular:      false,
				Samples:             valSamples,
				Seed:                42,
				BootstrapReplicates: 200,
			})
			if err != nil {
				t.Fatalf("ablation.Run: %v", err)
			}

			if !res.EqualEvaluatedEventSets || res.EvaluatedEventCount != len(valSamples) {
				t.Fatalf("EqualEvaluatedEventSets=%t, count=%d != %d",
					res.EqualEvaluatedEventSets, res.EvaluatedEventCount, len(valSamples))
			}

			// Her olayda 4 modelin aday hücre sayısı (CellCount) tam olarak eşit olmalı (ortak 180° ve aynı grid!)
			cellCountByEvt := map[uuid.UUID]int{}
			for _, row := range res.EventRows {
				if prev, ok := cellCountByEvt[row.EventID]; ok && prev != row.CellCount {
					t.Fatalf("olay %s: model %s aday hücre sayısı %d != %d (ortak 180° destek bozuldu)",
						row.EventID, row.Model, row.CellCount, prev)
				}
				cellCountByEvt[row.EventID] = row.CellCount
			}

			m0 := res.Models[core.ModelM0]
			if math.Abs(m0.Coverage50-m0.Coverage90) > 1e-12 || math.Abs(m0.Coverage90-m0.Coverage95) > 1e-12 {
				t.Fatalf("M0 tie-inclusive HPD @50/@90/@95 farklı kapsama verdi: %.4f / %.4f / %.4f",
					m0.Coverage50, m0.Coverage90, m0.Coverage95)
			}
			if math.Abs(m0.MedianAreaKM2_50-m0.MedianAreaKM2_90) > 1e-12 ||
				math.Abs(m0.MedianAreaKM2_90-m0.MedianAreaKM2_95) > 1e-12 {
				t.Fatalf("M0 tie-inclusive HPD @50/@90/@95 farklı alan verdi: %.4f / %.4f / %.4f",
					m0.MedianAreaKM2_50, m0.MedianAreaKM2_90, m0.MedianAreaKM2_95)
			}
			if m0.FullSupportAreaKM2 == nil || m0.FullSupportCoverage == nil || m0.ExpectedRandomizedArea == nil {
				t.Fatalf("M0 zorunlu alanları eksik: %+v", m0)
			}
			if math.Abs(m0.MeanContourMass90-1.0) > 1e-9 {
				t.Fatalf("M0 gerçek sonsal kütle %.6f != 1.0", m0.MeanContourMass90)
			}

			// B0 ve B1 ayrı referans tablosunda olmalı ve area(B1) < area(B0) sağlanmalı
			b0, ok0 := res.Baselines[core.MethodB0]
			b1, ok1 := res.Baselines[core.MethodB1]
			if !ok0 || !ok1 || b0.EvaluatedEvents != len(valSamples) || b1.EvaluatedEvents != len(valSamples) {
				t.Fatalf("B0/B1 taban çizgileri eksik veya olay sayısı farklı: B0=%+v B1=%+v", b0, b1)
			}
			if !(b1.MedianAreaKM2 < b0.MedianAreaKM2) {
				t.Fatalf("B1 alanı (%.4f) < B0 alanı (%.4f) beklenirdi", b1.MedianAreaKM2, b0.MedianAreaKM2)
			}

			baseCSV := filepath.Join(t.TempDir(), "baselines.csv")
			if err := ablation.ExportBaselinesCSV(res, baseCSV); err != nil {
				t.Fatalf("ExportBaselinesCSV: %v", err)
			}
		})
	}
}

// TestFaz21_DiscreteStraddle_PreSpecifiedCALProtocol, Faz 2.1 Bölüm 6 kapsamındaki
// önceden tanımlı abone-kümeli CAL kabul protokolünün tüm karar dallarını doğrular.
func TestFaz21_DiscreteStraddle_PreSpecifiedCALProtocol(t *testing.T) {
	baseStraddle := func() calibration.Result {
		return calibration.Result{
			Target:                   0.90,
			Tolerance:                0.005,
			EpsilonLambda:            0.01,
			SelectionRule:            calibration.SelectionRuleSmallestAtLeastTarget,
			SelectedLambda:           1.25,
			Lambda:                   1.25,
			CoverageLo:               0.896,
			CoverageAtSelectedLambda: 0.911,
			Coverage:                 0.911,
			CalEventMicroCoverage:    0.911,
			CalSubscriberMacroCoverage: 0.908,
			CoverageOvershoot:        0.011,
			BracketJump:              0.015,
			Bracketed:                true,
			LocalMonotone:            true,
			SearchConverged:          true,
			TargetMet:                false,
			DiscreteStraddle:         true,
			SubscriberCount:          120,
			SampleSize:               2400,
			CalBootstrap: &calibration.CalBootstrapSummary{
				ConfidenceLevel:        0.95,
				EventMicroCI95:         calibration.CalConfidenceInterval{Lower: 0.889, Upper: 0.931}, // genişlik = 0.042
				SubscriberMacroCI95:    calibration.CalConfidenceInterval{Lower: 0.886, Upper: 0.930},
				EventMicroSE:           0.0107,
				RequestedReplicates:    2000,
				ValidReplicates:        2000,
				IndependentSubscribers: 120,
				EvaluatedEvents:        2400,
			},
		}
	}

	// 1. CAL abone-kümeli %95 GA içinde kalan ve sıçraması GA genişliğini aşmayan straddle -> KABUL
	okStraddle := baseStraddle()
	calibration.EvaluateAcceptance(&okStraddle, 100)
	if !okStraddle.AcceptableForExperiment || okStraddle.TargetMet || !okStraddle.DiscreteStraddle {
		t.Fatalf("küme belirsizliğiyle uyumlu DiscreteStraddle kabul edilmeliydi (TargetMet=false kalarak!): %+v", okStraddle)
	}

	// 2. Bağımsız abone sayısı yetersizse (12 < 100) geniş GA'ya güvenilerek kabul EDİLEMEZ -> RED
	tooFewSubs := baseStraddle()
	tooFewSubs.SubscriberCount = 12
	tooFewSubs.CalBootstrap.IndependentSubscribers = 12
	calibration.EvaluateAcceptance(&tooFewSubs, 100)
	if tooFewSubs.AcceptableForExperiment {
		t.Fatalf("yetersiz bağımsız CAL abonesinde DiscreteStraddle reddedilmeliydi: %+v", tooFewSubs)
	}

	// 3. Aşım CAL abone-kümeli %95 GA'nın alt sınırını bile hedefin üstüne taşıyorsa (sistematik aşım) -> RED
	systematicOver := baseStraddle()
	systematicOver.CoverageAtSelectedLambda = 0.945
	systematicOver.CalEventMicroCoverage = 0.945
	systematicOver.CoverageOvershoot = 0.045
	systematicOver.CalBootstrap.EventMicroCI95 = calibration.CalConfidenceInterval{Lower: 0.922, Upper: 0.965}
	calibration.EvaluateAcceptance(&systematicOver, 100)
	if systematicOver.AcceptableForExperiment {
		t.Fatalf("hedef 0.90'ı dışlayan sistematik aşım reddedilmeliydi: %+v", systematicOver)
	}

	// 4. BracketJump küme GA genişliğinden büyükse (yapısal süreksizlik: jump=0.075 > width=0.042) -> RED
	hugeJump := baseStraddle()
	hugeJump.CoverageLo = 0.836
	hugeJump.BracketJump = 0.075
	calibration.EvaluateAcceptance(&hugeJump, 100)
	if hugeJump.AcceptableForExperiment {
		t.Fatalf("küme GA genişliğini aşan yapısal sıçrama reddedilmeliydi: %+v", hugeJump)
	}
}
