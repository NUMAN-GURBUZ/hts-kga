package core

import (
	"math"
	"reflect"
	"testing"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
)

// TestEstimateVariant_AllModelsSumToOne, M0, M1, M2 ve M3 modellerinin tümünün
// olasılık kütlelerinin toplamının 1'e normalize edildiğini (sum == 1.0 ± 1e-9) doğrular (ADR-42).
func TestEstimateVariant_AllModelsSumToOne(t *testing.T) {
	p := urbanProfile()
	inv := buildNetwork(t, p)
	grid := mustGrid(t, 250)
	opts := DefaultOptions(testConfig(p), 8)

	models := []ModelVariant{ModelM0, ModelM1, ModelM2, ModelM3}

	for n := 0; n < 5; n++ {
		rec := record(inv, n, intPtr(5+n))
		for _, m := range models {
			res, err := EstimateVariant(rec, inv, grid, opts, m)
			if err != nil {
				t.Fatalf("Model %s hata verdi: %v", m, err)
			}

			sum := 0.0
			for _, prob := range res.Mass {
				if math.IsNaN(prob) || math.IsInf(prob, 0) {
					t.Fatalf("Model %s: kütlede NaN/Inf tespit edildi: %g", m, prob)
				}
				sum += prob
			}

			if math.Abs(sum-1.0) > 1e-9 {
				t.Errorf("Model %s: kütle toplamı 1 değil: %g (fark %g)", m, sum, math.Abs(sum-1.0))
			}
		}
	}
}

// TestEstimateVariant_AblationOrthogonality, bileşenlerin ortogonalliğini doğrular:
// 1. M0 ne TA'dan ne de radyo parametresinden etkilenir.
// 2. M1 TA'dan etkilenir ama radyo parametresinden etkilenmez.
// 3. M2 radyo parametresinden etkilenir ama TA'dan etkilenmez.
// 4. M3 hem TA'dan hem de radyo parametresinden etkilenir.
func TestEstimateVariant_AblationOrthogonality(t *testing.T) {
	p := urbanProfile()
	inv := buildNetwork(t, p)
	grid := mustGrid(t, 250)

	recTA1 := record(inv, 0, intPtr(5))
	recTA2 := record(inv, 0, intPtr(15))

	optsRF1 := DefaultOptions(testConfig(p), 8)
	optsRF1.Config.Lambda = 1.0
	optsRF2 := optsRF1
	optsRF2.Config.Lambda = 2.5

	// ─── 1. M0 Doğrulaması: TA ve RF bağımsızlığı ─────────────────────────
	m0_base, err := EstimateVariant(recTA1, inv, grid, optsRF1, ModelM0)
	if err != nil {
		t.Fatal(err)
	}
	m0_diffTA, err := EstimateVariant(recTA2, inv, grid, optsRF1, ModelM0)
	if err != nil {
		t.Fatal(err)
	}
	m0_diffRF, err := EstimateVariant(recTA1, inv, grid, optsRF2, ModelM0)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(m0_base.Mass, m0_diffTA.Mass) {
		t.Errorf("Kural ihlali: M0 TA değişiminden ETKİLENDİ!")
	}
	if !reflect.DeepEqual(m0_base.Mass, m0_diffRF.Mass) {
		t.Errorf("Kural ihlali: M0 Radyo parametresi değişiminden ETKİLENDİ!")
	}

	// M0'da tüm hücreler eşit kütleye sahip olmalıdır (tekbiçimli dağılım)
	expectedMass := 1.0 / float64(m0_base.CellCount)
	for _, prob := range m0_base.Mass {
		if math.Abs(prob-expectedMass) > 1e-9 {
			t.Errorf("M0 tekbiçimli değil: beklenen %g, bulunan %g", expectedMass, prob)
			break
		}
	}

	// ─── 2. M1 Doğrulaması: TA bağımlı, RF bağımsız ────────────────────────
	m1_base, err := EstimateVariant(recTA1, inv, grid, optsRF1, ModelM1)
	if err != nil {
		t.Fatal(err)
	}
	m1_diffTA, err := EstimateVariant(recTA2, inv, grid, optsRF1, ModelM1)
	if err != nil {
		t.Fatal(err)
	}
	m1_diffRF, err := EstimateVariant(recTA1, inv, grid, optsRF2, ModelM1)
	if err != nil {
		t.Fatal(err)
	}

	if reflect.DeepEqual(m1_base.Mass, m1_diffTA.Mass) {
		t.Errorf("Kural ihlali: M1 TA değişiminden ETKİLENMEDİ!")
	}
	if !reflect.DeepEqual(m1_base.Mass, m1_diffRF.Mass) {
		t.Errorf("Kural ihlali: M1 Radyo parametresi değişiminden ETKİLENDİ!")
	}

	// ─── 3. M2 Doğrulaması: TA bağımsız, RF bağımlı ────────────────────────
	m2_base, err := EstimateVariant(recTA1, inv, grid, optsRF1, ModelM2)
	if err != nil {
		t.Fatal(err)
	}
	m2_diffTA, err := EstimateVariant(recTA2, inv, grid, optsRF1, ModelM2)
	if err != nil {
		t.Fatal(err)
	}
	m2_diffRF, err := EstimateVariant(recTA1, inv, grid, optsRF2, ModelM2)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(m2_base.Mass, m2_diffTA.Mass) {
		t.Errorf("Kural ihlali: M2 TA değişiminden ETKİLENDİ!")
	}
	if reflect.DeepEqual(m2_base.Mass, m2_diffRF.Mass) {
		t.Errorf("Kural ihlali: M2 Radyo parametresi değişiminden ETKİLENMEDİ!")
	}

	// ─── 4. M3 Doğrulaması: Hem TA hem RF bağımlı ─────────────────────────
	m3_base, err := EstimateVariant(recTA1, inv, grid, optsRF1, ModelM3)
	if err != nil {
		t.Fatal(err)
	}
	m3_diffTA, err := EstimateVariant(recTA2, inv, grid, optsRF1, ModelM3)
	if err != nil {
		t.Fatal(err)
	}
	m3_diffRF, err := EstimateVariant(recTA1, inv, grid, optsRF2, ModelM3)
	if err != nil {
		t.Fatal(err)
	}

	if reflect.DeepEqual(m3_base.Mass, m3_diffTA.Mass) {
		t.Errorf("Kural ihlali: M3 TA değişiminden ETKİLENMEDİ!")
	}
	if reflect.DeepEqual(m3_base.Mass, m3_diffRF.Mass) {
		t.Errorf("Kural ihlali: M3 Radyo parametresi değişiminden ETKİLENMEDİ!")
	}

	// M3'ün mevcut Estimate() ile bit-düzeyinde özdeş olduğunu doğrula
	m3_legacy, err := Estimate(recTA1, inv, grid, optsRF1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m3_base.Mass, m3_legacy.Mass) {
		t.Errorf("Kural ihlali: ModelM3 ile Estimate() kütleleri bit düzeyinde uyuşmuyor!")
	}
}

// TestEstimateVariant_Deterministic, aynı girdilerle tekrarlanan çağrıların
// bit düzeyinde özdeş kütle ürettiğini (K10 deterministiklik) sınar.
func TestEstimateVariant_Deterministic(t *testing.T) {
	p := urbanProfile()
	inv := buildNetwork(t, p)
	grid := mustGrid(t, 250)
	opts := DefaultOptions(testConfig(p), 8)
	models := []ModelVariant{ModelM0, ModelM1, ModelM2, ModelM3}

	for n := 0; n < 3; n++ {
		rec := record(inv, n, intPtr(8+n))
		for _, m := range models {
			run1, err1 := EstimateVariant(rec, inv, grid, opts, m)
			run2, err2 := EstimateVariant(rec, inv, grid, opts, m)
			if err1 != nil || err2 != nil {
				t.Fatalf("Model %s hata: %v / %v", m, err1, err2)
			}
			if !reflect.DeepEqual(run1.Mass, run2.Mass) {
				t.Fatalf("Model %s deterministik değil!", m)
			}
		}
	}
}

// TestEstimateVariant_InvalidModel, geçersiz model varyantı verildiğinde fail-closed hata döndüğünü sınar.
func TestEstimateVariant_InvalidModel(t *testing.T) {
	p := urbanProfile()
	inv := buildNetwork(t, p)
	grid := mustGrid(t, 250)
	opts := DefaultOptions(testConfig(p), 8)
	rec := record(inv, 0, intPtr(5))

	_, err := EstimateVariant(rec, inv, grid, opts, ModelVariant("M99"))
	if err == nil {
		t.Fatal("Geçersiz model 'M99' için hata bekleniyordu ama nil döndü")
	}
}

// assertCellDistributionsEqual, iki model çıktısının aynı aday hücre kümesi
// üzerinde hücre bazında `tol` toleransı içinde özdeş olasılık dağılımı
// ürettiğini doğrular.
func assertCellDistributionsEqual(t *testing.T, label string, a, b Result, tol float64) {
	t.Helper()

	if a.CellCount != b.CellCount {
		t.Fatalf("%s: CellCount uyuşmuyor (%d != %d)", label, a.CellCount, b.CellCount)
	}
	if len(a.Mass) != len(b.Mass) {
		t.Fatalf("%s: kütle haritası hücre sayısı uyuşmuyor (%d != %d)", label, len(a.Mass), len(b.Mass))
	}
	var maxDiff float64
	for cell, probA := range a.Mass {
		probB, ok := b.Mass[cell]
		if !ok {
			t.Fatalf("%s: hücre (%d,%d) ikinci dağılımda eksik", label, cell.Q, cell.R)
		}
		diff := math.Abs(probA - probB)
		if diff > maxDiff {
			maxDiff = diff
		}
		if diff > tol {
			t.Fatalf("%s: hücre (%d,%d) olasılık farkı %g > tolerans %g (pA=%.15g, pB=%.15g)",
				label, cell.Q, cell.R, diff, tol, probA, probB)
		}
	}
}

// TestEstimateVariant_NoTAInvariants_ScenariosBAndD, Senaryo B (`urban_no_ta.yaml`)
// ve Senaryo D (`rural_no_ta.yaml`) yapılandırmalarında TA bulunmadığında
// (`TAValue == nil`) hücre bazında `M1 = M0` ve `M3 = M2` matematiksel
// değişmezlerini açık kayan nokta toleransıyla (`1e-12`) doğrudan doğrular.
func TestEstimateVariant_NoTAInvariants_ScenariosBAndD(t *testing.T) {
	const probTol = 1e-12

	scenarios := []struct {
		name      string
		cfgPath   string
		prof      profileSpec
		testGridM float64
	}{
		{"ScenarioB_UrbanNoTA_UMa", "../../../configs/urban_no_ta.yaml", urbanProfile(), 200},
		{"ScenarioD_RuralNoTA_RMa", "../../../configs/rural_no_ta.yaml", ruralProfile(), 600},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			scn, err := config.Load(sc.cfgPath)
			if err != nil {
				t.Fatalf("config.Load(%s): %v", sc.cfgPath, err)
			}
			if scn.TimingAdvance.Enabled {
				t.Fatalf("%s içinde timing_advance.enabled=false bekleniyordu", sc.cfgPath)
			}

			inv := buildNetwork(t, sc.prof)
			grid := mustGrid(t, sc.testGridM)
			dom, err := density.NewDominance(inv, grid, rf.UTHeightM, scn.Analysis.NeighborMaxCount)
			if err != nil {
				t.Fatalf("NewDominance: %v", err)
			}

			for _, useDom := range []bool{true, false} {
				for _, lam := range []float64{0.50, 1.05, 2.25} {
					opts := Options{
						Config: density.Config{
							RxSensitivityDBm: scn.Network.RxSensitivityDBm,
							SigmaNominalDB:   scn.Radio.ShadowingSigmaDB,
							Lambda:           lam,
							UTHeightM:        rf.UTHeightM,
						},
						NeighbourMaxCount: scn.Analysis.NeighborMaxCount,
						SearchWidthDeg:    scn.Analysis.SearchWidthDeg,
						IncludeAngular:    false,
					}
					if useDom {
						opts.Dominance = dom
					}

					for cellIdx := 0; cellIdx < 3; cellIdx++ {
						// TA gerçekten yok: TAValue == nil
						rec := record(inv, cellIdx, nil)
						if rec.TAValue != nil {
							t.Fatal("TAValue nil olmalıydı")
						}

						m0, err := EstimateVariant(rec, inv, grid, opts, ModelM0)
						if err != nil {
							t.Fatalf("M0 hata: %v", err)
						}
						m1, err := EstimateVariant(rec, inv, grid, opts, ModelM1)
						if err != nil {
							t.Fatalf("M1 hata: %v", err)
						}
						m2, err := EstimateVariant(rec, inv, grid, opts, ModelM2)
						if err != nil {
							t.Fatalf("M2 hata: %v", err)
						}
						m3, err := EstimateVariant(rec, inv, grid, opts, ModelM3)
						if err != nil {
							t.Fatalf("M3 hata: %v", err)
						}

						if m0.TAUsed || m1.TAUsed || m2.TAUsed || m3.TAUsed {
							t.Fatalf("TA yokken TAUsed=true döndü (M0=%v M1=%v M2=%v M3=%v)",
								m0.TAUsed, m1.TAUsed, m2.TAUsed, m3.TAUsed)
						}

						assertCellDistributionsEqual(t, "TA_yok_M1==M0", m1, m0, probTol)
						assertCellDistributionsEqual(t, "TA_yok_M3==M2", m3, m2, probTol)

						// Güvence: tekbiçimli M0 ile radyo-ağırlıklı M2 birbirinden farklı olmalı
						sameM0M2 := true
						for c, p0 := range m0.Mass {
							if math.Abs(p0-m2.Mass[c]) > 1e-6 {
								sameM0M2 = false
								break
							}
						}
						if sameM0M2 {
							t.Fatalf("M2 dağılımı tekbiçimli M0 ile özdeş çıktı (radyo modeli devreye girmedi)")
						}
					}
				}
			}
		})
	}
}
