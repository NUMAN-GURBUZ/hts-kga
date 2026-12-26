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
	"math"
	"testing"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
)

// TestFaz12_NoTAScenarios_BandD_InvariantsAndLambdaConsistency, TA'sız Senaryo B
// (`urban_no_ta.yaml`) ve Senaryo D (`rural_no_ta.yaml`) üzerinde:
//  1. Üretilen tüm HTS kayıtlarında `TAValue == nil` olduğunu,
//  2. Hücre bazlı olasılık dağılımlarında `|P_M1(c) - P_M0(c)| <= 1e-12` ve
//     `|P_M3(c) - P_M2(c)| <= 1e-12` değişmezlerinin sağlandığını,
//  3. Aynı 'C' verisi ve morfoloji üzerinde bağımsız çalıştırılan M2 ve M3
//     kalibrasyonlarının birebir aynı `λ*` ve aynı bisection izini ürettiğini
//  doğrular.
func TestFaz12_NoTAScenarios_BandD_InvariantsAndLambdaConsistency(t *testing.T) {
	const distTol = 1e-12

	cases := []struct {
		name         string
		cfgPath      string
		wantScenario string
		wantRadio    string
		gridOverride float64
	}{
		{
			name:         "ScenarioB_UrbanNoTA_UMa",
			cfgPath:      "../../configs/urban_no_ta.yaml",
			wantScenario: "B",
			wantRadio:    "UMa",
			gridOverride: 150,
		},
		{
			name:         "ScenarioD_RuralNoTA_RMa",
			cfgPath:      "../../configs/rural_no_ta.yaml",
			wantScenario: "D",
			wantRadio:    "RMa",
			gridOverride: 500,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := buildWorld(t, tc.cfgPath, 42, 35, 2)
			w.Scenario.Analysis.GridResolutionM = tc.gridOverride

			if w.Scenario.TimingAdvance.Enabled {
				t.Fatalf("%s: timing_advance.enabled=false olmalıydı", tc.cfgPath)
			}
			w.assertZeroSubscriberLeakage(t)

			var calibSamples []calibration.Sample
			var valSamples []ablation.Sample
			for _, e := range w.Events {
				if e.TAValue != nil {
					t.Fatalf("TA kapalı senaryoda (%s) olay %s TAValue=%d taşıyor!",
						tc.wantScenario, e.EventID, *e.TAValue)
				}
				if !e.Covered {
					continue
				}
				if e.PartitionKey == "C" {
					calibSamples = append(calibSamples, calibration.Sample{
						EventID: e.EventID, PseudoMSISDN: e.PseudoMSISDN, AgentID: e.AgentID,
						CellID: e.CellID, TAValue: nil, Truth: e.TruthWGS,
					})
				} else {
					valSamples = append(valSamples, ablation.Sample{
						EventID: e.EventID, PseudoMSISDN: e.PseudoMSISDN, AgentID: e.AgentID,
						CellID: e.CellID, TAValue: nil, Truth: e.TruthWGS,
					})
				}
			}

			if err := ablation.VerifyDisjointSubscribers(calibSamples, valSamples); err != nil {
				t.Fatalf("VerifyDisjointSubscribers: %v", err)
			}

			// 1. Hücre bazlı olasılık dağılımı özdeşliği (ilk 5 temiz doğrulama olayında)
			grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
			if err != nil {
				t.Fatal(err)
			}
			dom, err := density.NewDominance(w.Analysis, grid, rf.UTHeightM, w.Scenario.Analysis.NeighborMaxCount)
			if err != nil {
				t.Fatal(err)
			}
			opts := core.Options{
				Config: density.Config{
					RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
					SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
					Lambda:           1.15,
					UTHeightM:        rf.UTHeightM,
				},
				NeighbourMaxCount: w.Scenario.Analysis.NeighborMaxCount,
				SearchWidthDeg:    w.Scenario.Analysis.SearchWidthDeg,
				Dominance:         dom,
				IncludeAngular:    false,
			}

			checked := 0
			for _, s := range valSamples {
				rec := core.Record{EventID: s.EventID, CellID: s.CellID, TAValue: s.TAValue}
				m0, err0 := core.EstimateVariant(rec, w.Analysis, grid, opts, core.ModelM0)
				if err0 != nil {
					continue // RuleFakeCell enjeksiyonu
				}
				m1, err1 := core.EstimateVariant(rec, w.Analysis, grid, opts, core.ModelM1)
				m2, err2 := core.EstimateVariant(rec, w.Analysis, grid, opts, core.ModelM2)
				m3, err3 := core.EstimateVariant(rec, w.Analysis, grid, opts, core.ModelM3)
				if err1 != nil || err2 != nil || err3 != nil {
					t.Fatalf("varyant hatası: %v / %v / %v", err1, err2, err3)
				}

				if len(m0.Mass) != len(m1.Mass) || len(m2.Mass) != len(m3.Mass) {
					t.Fatalf("aday hücre sayıları ayrıştı: |M0|=%d |M1|=%d |M2|=%d |M3|=%d",
						len(m0.Mass), len(m1.Mass), len(m2.Mass), len(m3.Mass))
				}
				for cell, p0 := range m0.Mass {
					if math.Abs(p0-m1.Mass[cell]) > distTol {
						t.Fatalf("olay %s hücre %v: |M1-M0| = %g > %g", s.EventID, cell, math.Abs(p0-m1.Mass[cell]), distTol)
					}
				}
				for cell, p2 := range m2.Mass {
					if math.Abs(p2-m3.Mass[cell]) > distTol {
						t.Fatalf("olay %s hücre %v: |M3-M2| = %g > %g", s.EventID, cell, math.Abs(p2-m3.Mass[cell]), distTol)
					}
				}
				checked++
				if checked >= 5 {
					break
				}
			}
			if checked == 0 {
				t.Fatal("hiç temiz doğrulama olayı kontrol edilemedi")
			}

			// 2. Kalibrasyon λ* seçimi tutarlılığı: M2 ve M3 aynı 'C' kümesinde aynı λ* üretmeli
			incAng := false
			rM2, err := calibration.NewFromSamples(calibration.InMemoryConfig{
				RunID: w.RunID, Scenario: w.Scenario, Inventory: w.Analysis,
				Samples: calibSamples, Model: core.ModelM2, IncludeAngular: &incAng,
				ApplySampleLimit: true, GitSHA: "faz12-test",
			})
			if err != nil {
				t.Fatal(err)
			}
			resM2, err := rM2.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}

			rM3, err := calibration.NewFromSamples(calibration.InMemoryConfig{
				RunID: w.RunID, Scenario: w.Scenario, Inventory: w.Analysis,
				Samples: calibSamples, Model: core.ModelM3, IncludeAngular: &incAng,
				ApplySampleLimit: true, GitSHA: "faz12-test",
			})
			if err != nil {
				t.Fatal(err)
			}
			resM3, err := rM3.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}

			if math.Abs(resM2.Lambda-resM3.Lambda) > distTol {
				t.Fatalf("%s: TA kapalıyken λ*_M2 (%.12f) != λ*_M3 (%.12f)",
					tc.name, resM2.Lambda, resM3.Lambda)
			}
			if len(resM2.Trace) != len(resM3.Trace) {
				t.Fatalf("%s: M2 ve M3 bisection iterasyon sayıları ayrıştı (%d != %d)",
					tc.name, len(resM2.Trace), len(resM3.Trace))
			}
			for i := range resM2.Trace {
				if math.Abs(resM2.Trace[i].Coverage-resM3.Trace[i].Coverage) > distTol {
					t.Fatalf("%s iter %d: M2 kapsama %.12f != M3 kapsama %.12f",
						tc.name, i+1, resM2.Trace[i].Coverage, resM3.Trace[i].Coverage)
				}
			}

			t.Logf("[%s · %s] TA=yok değişmezleri doğrulandı: M1==M0, M3==M2 (tol=%g) · λ*_M2 == λ*_M3 = %.6f (C_cov=%.4f, iter=%d)",
				tc.name, tc.wantRadio, distTol, resM2.Lambda, resM2.Coverage, resM2.Iterations)
		})
	}
}
