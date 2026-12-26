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
	"testing"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
)

// TestFaz13_EpsilonSensitivityAndJumpAnalysisOnCALOnly, Faz 1.3 Bölüm 3.3 ve 3.4
// uyarınca YALNIZCA 'C' (kalibrasyon) veri kümesi üzerinde (VAL verisine hiç
// dokunmadan!):
//  1. ε_λ ∈ {0.01, 0.02, 0.05} hassasiyet değerlerinin aynı CAL veri kümesinde
//     bulunan λ*, kapsama, aşım (overshoot), sıçrama (bracket_jump) ve iterasyon
//     sayılarına etkisini M2/UMa, M3/UMa, M2/RMa, M3/RMa üzerinde karşılaştırır,
//  2. Farklı abone ve olay sayılarında (`N_cal ∈ {60, 180, tam_küme}`) ayrık
//     kapsama basamaklarının (`BracketJump`, `DiscreteStraddle`) davranışını ölçer.
func TestFaz13_EpsilonSensitivityAndJumpAnalysisOnCALOnly(t *testing.T) {
	epsGrid := []float64{0.01, 0.02, 0.05}

	scenarios := []struct {
		name         string
		cfgPath      string
		gridOverride float64
		agents       int
		days         int
		maxCalEvents int
	}{
		{
			name:         "ScenarioA_UrbanTA_UMa",
			cfgPath:      "../../configs/urban_ta.yaml",
			gridOverride: 150,
			agents:       150,
			days:         1,
			maxCalEvents: 500,
		},
		{
			name:         "ScenarioC_RuralTA_RMa",
			cfgPath:      "../../configs/rural_ta.yaml",
			gridOverride: 600,
			agents:       150,
			days:         1,
			maxCalEvents: 400,
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			w := buildWorld(t, sc.cfgPath, 42, sc.agents, sc.days)
			w.Scenario.Analysis.GridResolutionM = sc.gridOverride

			var allCalib []calibration.Sample
			for _, e := range w.Events {
				if e.Covered && e.PartitionKey == "C" {
					allCalib = append(allCalib, calibration.Sample{
						EventID:      e.EventID,
						PseudoMSISDN: e.PseudoMSISDN,
						AgentID:      e.AgentID,
						CellID:       e.CellID,
						TAValue:      e.TAValue,
						Truth:        e.TruthWGS,
					})
				}
			}
			if len(allCalib) > sc.maxCalEvents {
				allCalib = allCalib[:sc.maxCalEvents]
			}
			if len(allCalib) < 150 {
				t.Fatalf("yeterli CAL olayı üretilmedi: %d", len(allCalib))
			}

			// 1. ε_λ ∈ {0.01, 0.02, 0.05} hassasiyet karşılaştırması (aynı CAL kümesi)
			for _, m := range []core.ModelVariant{core.ModelM2, core.ModelM3} {
				for _, eps := range epsGrid {
					runner, err := calibration.NewFromSamples(calibration.InMemoryConfig{
						RunID:            w.RunID,
						Scenario:         w.Scenario,
						Inventory:        w.Analysis,
						Samples:          allCalib,
						Model:            m,
						EpsilonLambda:    eps,
						ApplySampleLimit: false,
					})
					if err != nil {
						t.Fatalf("NewFromSamples(%s, eps=%g): %v", m, eps, err)
					}
					res, err := runner.Run(context.Background())
					if err != nil {
						t.Fatalf("Run(%s, eps=%g): %v", m, eps, err)
					}
					if !res.Bracketed || !res.SearchConverged || !res.Converged {
						t.Fatalf("%s (eps=%g) CAL üzerinde yakınsamadı: %+v", m, eps, res)
					}
					if res.CoverageAtSelectedLambda < 0.90-1e-9 {
						t.Fatalf("%s (eps=%g) hedef altı kapsama seçti: %.4f", m, eps, res.CoverageAtSelectedLambda)
					}
					width := res.FinalRange.Max - res.FinalRange.Min
					if width > eps+1e-9 {
						t.Fatalf("%s (eps=%g) bitiş genişliği %.6f > %g", m, eps, width, eps)
					}

					t.Logf("[EPS-ANALİZ · %s · %s · N_cal=%d · S_cal=%d] ε_λ=%.2f → λ*=%.6f · aralık=[%.5f, %.5f] (Δλ=%.5f) · cov=%.4f · aşım=%+.4f · sıçrama=%.4f · straddle=%t · target_met=%t · mono_warn=%t · bisect=%d (eval=%d)",
						sc.name, m, res.SampleSize, res.SubscriberCount, eps,
						res.SelectedLambda, res.FinalRange.Min, res.FinalRange.Max, width,
						res.CoverageAtSelectedLambda, res.CoverageOvershoot, res.BracketJump,
						res.DiscreteStraddle, res.TargetMet, res.MonotonicityWarning,
						res.Iterations, res.Evaluations)
				}
			}

			// 2. Farklı abone ve olay sayılarında ayrık kapsama basamağı (`BracketJump`) analizi
			sampleCaps := []int{60, 180, len(allCalib)}
			for _, capN := range sampleCaps {
				subSlice := allCalib[:capN]
				runner, err := calibration.NewFromSamples(calibration.InMemoryConfig{
					RunID:            w.RunID,
					Scenario:         w.Scenario,
					Inventory:        w.Analysis,
					Samples:          subSlice,
					Model:            core.ModelM3,
					EpsilonLambda:    0.01,
					ApplySampleLimit: false,
				})
				if err != nil {
					t.Fatal(err)
				}
				res, err := runner.Run(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("[BASAMAK-ANALİZ · %s · M3 · N_cal=%d · S_cal=%d · 1/N=%.4f] λ*=%.6f · cov_lo=%.4f → cov_hi=%.4f · sıçrama(BracketJump)=%.4f · aşım=%.4f · straddle=%t · target_met=%t",
					sc.name, res.SampleSize, res.SubscriberCount, 1.0/float64(res.SampleSize),
					res.SelectedLambda, res.CoverageLo, res.CoverageAtSelectedLambda,
					res.BracketJump, res.CoverageOvershoot, res.DiscreteStraddle, res.TargetMet)
			}
		})
	}
}
