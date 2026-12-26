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
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
)

// ─── Faz 3A-2 · şebeke gerçekleşmeleri arası varyans ─────────────────────────
//
// Açık ayrıştırması, N=1 kapısındaki −0,0109'un neredeyse tamamının **tohum
// genellemesinden** geldiğini gösterdi (bölüm genellemesi yalnızca −0,0021).
//
// Bu ölçüm o varyansı sayıya çevirir: tohum başına kapsama@90'ın standart
// sapması σ_seed ise, K tohumla kalibre edilen λ*'ın genelleme hatası
// yaklaşık σ_seed/√K'dır. Buradan "kaç tohum gerekir" sorusu yanıtlanır —
// tahminle değil, ölçümle.
func TestPhase3A2_SeedVariance(t *testing.T) {
	star := lambdaStar(t)

	seeds := valSeeds
	if testing.Short() {
		seeds = valSeeds[:5]
	}

	started := time.Now()
	t.Logf("TOHUM VARYANSI · λ* = %.6f · %d tohum ('V') · tohum başına %d olay",
		star.Lambda, len(seeds), eventsPerSeed)
	t.Log("")

	var covs []float64
	var rows [][]string
	for _, s := range seeds {
		ew := prepare(t, s, split.Validation)
		stats := measureLevels([]*evalWorld{ew}, star.Lambda,
			[]float64{targetCoverage}, calibAngular)
		c := stats[targetCoverage].coverage()
		covs = append(covs, c)
		rows = append(rows, []string{strconv.FormatInt(s, 10), ff(c),
			strconv.Itoa(stats[targetCoverage].Total)})
	}

	m := mean(covs)
	var ss float64
	for _, c := range covs {
		ss += (c - m) * (c - m)
	}
	sd := math.Sqrt(ss / float64(len(covs)-1))

	t.Logf("  tohum başına kapsama@90: ort %.4f · sd %.4f · min %.4f · max %.4f · medyan %.4f",
		m, sd, minOf(covs), maxOf(covs), quantile(covs, 0.50))
	t.Log("")
	t.Log("  K kalibrasyon tohumu → beklenen genelleme hatası σ/√K")
	t.Log("      K    σ/√K")
	for _, k := range []int{15, 30, 60, 100, 150, 200} {
		t.Logf("  %5d  %.4f", k, sd/math.Sqrt(float64(k)))
	}
	t.Log("")

	// Gözlenen açığın bu varyansla tutarlılığı.
	observed := 0.0109
	z := observed / (sd / math.Sqrt(15))
	t.Logf("  gözlenen açık %.4f · 15 tohumda beklenen σ %.4f · z = %.2f",
		observed, sd/math.Sqrt(15), z)
	if math.Abs(z) < 2 {
		t.Logf("  → açık, tohum varyansıyla TUTARLI (|z| < 2): model kusuru değil, " +
			"kalibrasyon örnekleminin küçüklüğü")
	} else {
		t.Logf("  → açık tohum varyansından BÜYÜK (|z| = %.2f): başka bir sistematik "+
			"kaynak aranmalı", math.Abs(z))
	}

	// Hedefi ±δ içinde tutmak için gereken K.
	for _, delta := range []float64{0.02, 0.01, 0.005} {
		k := math.Ceil(math.Pow(sd/(delta/1.96), 2))
		t.Logf("  |actual − nominal| ≤ %.3f (%%95 güvenle) için K ≥ %.0f tohum", delta, k)
	}
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))

	writeCSV(t, "seed_variance.csv", []string{"seed", "coverage_90", "events"}, rows)
	writeJSON(t, "seed_variance.json", map[string]any{
		"experiment": "3A-2 seed variance", "lambda_star": star.Lambda,
		"seeds": seeds, "mean": m, "sd": sd,
		"observed_gap": observed, "z": z,
		"generated_at": time.Now().UTC(),
	})
}
