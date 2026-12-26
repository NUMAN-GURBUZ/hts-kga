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
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// TestFaz1_VariantAndMorphologyCalibration_EndToEnd, dört zorunlu kalibrasyon
// bileşeninin (M2/UMa, M3/UMa, M2/RMa, M3/RMa) abone-ayrık 'C' kümesi üzerinde
// birbirinden bağımsız çalıştığını ve bağımsız 'V' kümesinde doğrulandığını kanıtlar.
func TestFaz1_VariantAndMorphologyCalibration_EndToEnd(t *testing.T) {
	cases := []struct {
		name       string
		cfgPath    string
		wantScen   string
		wantMorph  string
		wantRadio  string
		agents     int
		days       int
		gridOverride float64
	}{
		{
			name:         "UMa_Urban_ScenarioA",
			cfgPath:      "../../configs/urban_ta.yaml",
			wantScen:     "A",
			wantMorph:    "urban",
			wantRadio:    "UMa",
			agents:       40,
			days:         3,
			gridOverride: 150, // birim/entegrasyon süresini makul tutmak için
		},
		{
			name:         "RMa_Rural_ScenarioC",
			cfgPath:      "../../configs/rural_ta.yaml",
			wantScen:     "C",
			wantMorph:    "rural",
			wantRadio:    "RMa",
			agents:       40,
			days:         3,
			gridOverride: 600, // kırsal 29 km yarıçapta hızlı bisection için
		},
	}

	resultsByCombo := make(map[string]calibration.Result, 4)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := buildWorld(t, tc.cfgPath, 42, tc.agents, tc.days)
			w.Scenario.Analysis.GridResolutionM = tc.gridOverride

			// 1. Abone sızıntısı kontrolü (C_agents ∩ V_agents = ∅)
			cAgents, vAgents := w.assertZeroSubscriberLeakage(t)
			if cAgents == 0 || vAgents == 0 {
				t.Fatalf("boş abone bölümü: |C|=%d, |V|=%d", cAgents, vAgents)
			}

			var calibSamples []calibration.Sample
			var valSamples []ablation.Sample
			for _, e := range w.Events {
				if !e.Covered {
					continue
				}
				switch e.PartitionKey {
				case "C":
					calibSamples = append(calibSamples, calibration.Sample{
						EventID:      e.EventID,
						PseudoMSISDN: e.PseudoMSISDN,
						AgentID:      e.AgentID,
						CellID:       e.CellID,
						TAValue:      e.TAValue,
						Truth:        e.TruthWGS,
					})
				case "V":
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

			if err := ablation.VerifyDisjointSubscribers(calibSamples, valSamples); err != nil {
				t.Fatalf("VerifyDisjointSubscribers: %v", err)
			}

			// 2. M2 ve M3 ayrı ayrı yalnızca 'C' kümesinde kalibre edilir
			incAng := false
			calibMap := make(map[core.ModelVariant]calibration.Result, 2)
			lambdaMap := make(map[core.ModelVariant]float64, 2)

			for _, m := range []core.ModelVariant{core.ModelM2, core.ModelM3} {
				runner, err := calibration.NewFromSamples(calibration.InMemoryConfig{
					RunID:            w.RunID,
					Scenario:         w.Scenario,
					Inventory:        w.Analysis,
					Samples:          calibSamples,
					Model:            m,
					IncludeAngular:   &incAng,
					ApplySampleLimit: true,
					GitSHA:           "faz1-test-sha",
				})
				if err != nil {
					t.Fatalf("NewFromSamples(%s/%s): %v", m, tc.wantRadio, err)
				}
				cRes, err := runner.Run(context.Background())
				if err != nil {
					t.Fatalf("calibration.Run(%s/%s): %v", m, tc.wantRadio, err)
				}

				if cRes.Model != m || cRes.Scenario != tc.wantScen ||
					cRes.Morphology != tc.wantMorph || cRes.RadioModel != tc.wantRadio {
					t.Fatalf("kalibrasyon kimliği hatalı: %+v", cRes)
				}
				if cRes.SplitVersion != split.Version || cRes.SubscriberCount <= 0 {
					t.Fatalf("bölme/abone meta verisi eksik: %+v", cRes)
				}

				comboKey := string(m) + "/" + tc.wantRadio
				resultsByCombo[comboKey] = cRes
				calibMap[m] = cRes
				lambdaMap[m] = cRes.Lambda

				t.Logf("[%s] λ*=%.6f · C_cov@90=%.4f (hedef=%.2f, yakınsadı=%v, iter=%d, C_abone=%d, aralık=[%.2f,%.2f]->[%.4f,%.4f])",
					comboKey, cRes.Lambda, cRes.Coverage, cRes.Target, cRes.Converged,
					cRes.Iterations, cRes.SubscriberCount,
					cRes.InitialRange.Min, cRes.InitialRange.Max,
					cRes.FinalRange.Min, cRes.FinalRange.Max)
			}

			// 3. Bağımsız 'V' kümesinde M0–M3 ablation değerlendirmesi + meta.json doğrulaması
			var tech ta.Technology
			if w.Scenario.TimingAdvance.Enabled {
				var err error
				tech, err = ta.Parse(w.Scenario.TimingAdvance.Technology)
				if err != nil {
					t.Fatal(err)
				}
			}

			abRes, err := ablation.Run(context.Background(), ablation.Config{
				RunID:             w.RunID,
				Scenario:          w.Scenario.Run.Scenario,
				Morphology:        string(w.Scenario.Morphology),
				RadioModel:        string(w.Scenario.Profile.PropagationModel),
				GitSHA:            "faz1-test-sha",
				SplitMode:         split.ModeSubscriber,
				SplitVersion:      split.Version,
				ConfigHash:        calibration.ConfigHashOf(w.Scenario, false),
				LambdaSource:      "calibrated_on_c",
				Inventory:         w.Analysis,
				GridResolutionM:   w.Scenario.Analysis.GridResolutionM,
				SearchWidthDeg:    w.Scenario.Analysis.SearchWidthDeg,
				Levels:            w.Scenario.Analysis.ContourLevels,
				Density: density.Config{
					RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
					SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
					Lambda:           lambdaMap[core.ModelM3],
					UTHeightM:        rf.UTHeightM,
				},
				ModelLambdas:      lambdaMap,
				Calibrations:      calibMap,
				NeighbourMaxCount: w.Scenario.Analysis.NeighborMaxCount,
				Technology:        tech,
				TAEnabled:         w.Scenario.TimingAdvance.Enabled,
				IncludeAngular:    false,
				Samples:           valSamples,
				Seed:              w.Seed,
			})
			if err != nil {
				t.Fatalf("ablation.Run: %v", err)
			}

			metaPath := filepath.Join(t.TempDir(), "meta.json")
			if err := ablation.ExportJSON(abRes, metaPath); err != nil {
				t.Fatalf("ExportJSON: %v", err)
			}
			raw, err := os.ReadFile(metaPath)
			if err != nil {
				t.Fatal(err)
			}
			var meta map[string]any
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatal(err)
			}
			if meta["split_mode"] != split.ModeSubscriber || meta["split_version"] != split.Version {
				t.Fatalf("meta.json split alanları hatalı: %v / %v", meta["split_mode"], meta["split_version"])
			}

			t.Logf("[%s 'V' Doğrulama · V_abone=%d · N=%d] M2(λ=%.4f)->Cov@90=%.2f%% · M3(λ=%.4f)->Cov@90=%.2f%%",
				tc.name, abRes.SubscriberCount, len(valSamples),
				lambdaMap[core.ModelM2], abRes.Models[core.ModelM2].Coverage90*100,
				lambdaMap[core.ModelM3], abRes.Models[core.ModelM3].Coverage90*100)
		})
	}

	for _, req := range []string{"M2/UMa", "M3/UMa", "M2/RMa", "M3/RMa"} {
		if _, ok := resultsByCombo[req]; !ok {
			t.Fatalf("zorunlu kalibrasyon bileşeni çalışmadı: %s", req)
		}
	}
}

