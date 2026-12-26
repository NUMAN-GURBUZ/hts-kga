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
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
)

// ─── Faz 3A-2 · λ kapısı KAPALI — kök neden tanısı ───────────────────────────
//
// λ taraması hedefin (%90) [0,5 , 3,0] aralığında kuşatılmadığını gösterdi:
// kapsama@90 λ = 3,0'da 0,8127'de doyuyor ve C90 medyan alanı λ ≥ 2,0'dan
// itibaren hiç büyümüyor (0,06062 km², sabit).
//
// Bu tanı üç hipotezi ayırır:
//
//	H1  bölge tavanı      gerçek konum arama bölgesinin dışında kalıyor
//	H2  w_ang doygunluğu  λ → ∞ iken w_rad, w_nbr → sabit; geriye YALNIZCA
//	                      anten deseni kalır ve o λ'yı GÖRMEZ. Sınır posterior
//	                      = normalize edilmiş anten deseni.
//	H3  ayrıklaştırma     50 m ızgara, kontur seçimi
//
// H2 özellikle önemlidir çünkü doğrudan ADR-18'in çifte sayım kararına
// dokunur: `w_ang` bir olasılık değildir ve λ ile ölçeklenmez.

// TestPhase3A2_Diagnose, λ doygunluğunun kök nedenini ölçer.
func TestPhase3A2_Diagnose(t *testing.T) {
	seeds := calibSeeds[:6]
	if testing.Short() {
		seeds = calibSeeds[:2]
	}

	started := time.Now()
	worlds := make([]*evalWorld, 0, len(seeds))
	for _, s := range seeds {
		worlds = append(worlds, prepare(t, s, split.Calibration))
	}
	events := 0
	for _, w := range worlds {
		events += len(w.events)
	}
	t.Logf("TANI · %d tohum · %d olay · ızgara 50 m · arama 180°", len(seeds), events)
	t.Log("")

	type diagRow struct {
		Lambda    float64 `json:"lambda"`
		Angular   bool    `json:"include_angular"`
		InRegion  float64 `json:"truth_in_region_rate"`
		Cov90     float64 `json:"coverage_90"`
		Cov95     float64 `json:"coverage_95"`
		CondCov90 float64 `json:"conditional_coverage_90"`
		MedC90    float64 `json:"median_c90_km2"`
		MedRegion float64 `json:"median_region_cells"`
		Evaluated int     `json:"evaluated"`
	}
	var rows []diagRow

	t.Log("      λ  w_ang   bölge içi   kapsama@90   KOŞULLU@90   kapsama@95   C90 km²   bölge hücre")
	for _, angular := range []bool{true, false} {
		for _, lambda := range []float64{1.0, 2.0, 3.0} {
			var inRegion, cov90, cov95, evaluated int
			var areas, regions []float64

			for _, ew := range worlds {
				opts := ew.optionsAt(lambda, angular)
				cellArea := ew.grid.CellAreaM2() / 1e6

				for _, e := range ew.events {
					rec := core.Record{EventID: e.EventID, CellID: e.CellID,
						TAValue: e.TAValue, Technology: ew.tech}
					res, err := core.Estimate(rec, ew.w.Analysis, ew.grid, opts)
					if err != nil {
						continue
					}
					evaluated++
					regions = append(regions, float64(res.CellCount))
					target := ew.grid.At(e.TruthENU)
					_, within := res.Mass[target]
					if within {
						inRegion++
					}

					cs, err := core.Contours(res.Mass, ew.grid, []float64{0.90, 0.95})
					if err != nil {
						continue
					}
					for _, c := range cs {
						hit := false
						for _, cell := range c.Cells {
							if cell == target {
								hit = true
								break
							}
						}
						if c.Level == 0.90 {
							areas = append(areas, float64(len(c.Cells))*cellArea)
							if hit {
								cov90++
							}
						} else if hit {
							cov95++
						}
					}
				}
			}

			r := diagRow{
				Lambda: lambda, Angular: angular, Evaluated: evaluated,
				InRegion:  float64(inRegion) / float64(evaluated),
				Cov90:     float64(cov90) / float64(evaluated),
				Cov95:     float64(cov95) / float64(evaluated),
				MedC90:    quantile(areas, 0.50),
				MedRegion: quantile(regions, 0.50),
			}
			if inRegion > 0 {
				r.CondCov90 = float64(cov90) / float64(inRegion)
			}
			rows = append(rows, r)

			flag := "açık "
			if !angular {
				flag = "KAPALI"
			}
			t.Logf("  %5.2f  %s     %6.4f       %6.4f       %6.4f       %6.4f  %8.5f      %8.0f",
				r.Lambda, flag, r.InRegion, r.Cov90, r.CondCov90, r.Cov95, r.MedC90, r.MedRegion)
		}
	}

	t.Log("")
	t.Log("  KOŞULLU@90 = kapsama@90 / bölge içi  →  modelin BÖLGE İÇİNDEKİ kalibrasyonu")
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))

	var csvRows [][]string
	for _, r := range rows {
		ang := "false"
		if r.Angular {
			ang = "true"
		}
		csvRows = append(csvRows, []string{
			ff(r.Lambda), ang, ff(r.InRegion), ff(r.Cov90), ff(r.CondCov90),
			ff(r.Cov95), ff(r.MedC90), ff(r.MedRegion),
		})
	}
	writeCSV(t, "lambda_diagnosis.csv",
		[]string{"lambda", "include_angular", "truth_in_region_rate", "coverage_90",
			"conditional_coverage_90", "coverage_95", "median_c90_km2", "median_region_cells"},
		csvRows)
	writeJSON(t, "lambda_diagnosis.json", map[string]any{
		"experiment": "3A-2 lambda saturation diagnosis",
		"seeds":      seeds, "events": events, "rows": rows,
		"generated_at": time.Now().UTC(),
	})
}
