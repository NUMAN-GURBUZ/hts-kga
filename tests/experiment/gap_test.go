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

	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
)

// ─── Faz 3A-2 · N=1 kapısındaki 1,1 puanlık açığın ayrıştırılması ────────────
//
// λ* kalibrasyon kümesinde ('C', 15 tohum) tam 0,9000 verdi; doğrulamada
// ('V', 30 AYRI tohum) 0,8891. Aradaki −0,0109'un iki olası kaynağı var:
//
//	P1  bölüm genellemesi   aynı tohumlarda 'C' → 'V' geçişi
//	P2  tohum genellemesi   farklı şebeke gerçekleşmeleri
//
// Üç ölçüm bunları ayırır:
//
//	calib tohum + 'C'  = uydurulan nokta (referans)
//	calib tohum + 'V'  = yalnızca P1
//	val   tohum + 'V'  = P1 + P2  (raporlanan sayı)
func TestPhase3A2_GapDecomposition(t *testing.T) {
	star := lambdaStar(t)

	cases := []struct {
		label string
		seeds []int64
		part  split.Partition
	}{
		{"kalibrasyon tohumu · 'C' (uydurulan)", calibSeeds, split.Calibration},
		{"kalibrasyon tohumu · 'V' (bölüm genellemesi)", calibSeeds, split.Validation},
		{"doğrulama tohumu · 'V' (bölüm + tohum)", valSeeds, split.Validation},
	}
	if testing.Short() {
		for i := range cases {
			if len(cases[i].seeds) > 3 {
				cases[i].seeds = cases[i].seeds[:3]
			}
		}
	}

	started := time.Now()
	t.Logf("AÇIK AYRIŞTIRMASI · λ* = %.6f · w_ang = %v · hedef %.2f",
		star.Lambda, calibAngular, targetCoverage)
	t.Log("")
	t.Log("  küme                                          olay   kapsama@90   Wilson CI            fark")

	var rows [][]string
	for _, c := range cases {
		worlds := make([]*evalWorld, 0, len(c.seeds))
		for _, s := range c.seeds {
			worlds = append(worlds, prepare(t, s, c.part))
		}
		events := 0
		for _, w := range worlds {
			events += len(w.events)
		}

		stats := measureLevels(worlds, star.Lambda, []float64{targetCoverage}, calibAngular)
		s := stats[targetCoverage]
		cov := s.coverage()
		lo, hi := wilson(cov, s.Total)

		t.Logf("  %-44s %5d      %6.4f   [%.4f , %.4f]      %+.4f",
			c.label, events, cov, lo, hi, cov-targetCoverage)
		rows = append(rows, []string{
			c.label, string(c.part), ff(float64(events)), ff(cov), ff(lo), ff(hi),
			ff(cov - targetCoverage),
		})
	}

	t.Log("")
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))
	writeCSV(t, "gap_decomposition.csv",
		[]string{"set", "partition", "events", "coverage_90", "wilson_lo", "wilson_hi", "delta"},
		rows)
}
