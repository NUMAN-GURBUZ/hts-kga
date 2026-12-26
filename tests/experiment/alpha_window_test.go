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
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
)

// ─── α'nın ÜRETİM PENCERESİNDE kalibrasyonu ve doğrulaması ───────────────────
//
// # Neden bu test var
//
// İlk α kalibrasyonu (alpha_test.go) grupları **üç pencereyi birleştirerek**
// topladı: W ∈ {1 sa, 6 sa, 24 sa}. Bu bir hataydı ve doğrulamayı düşürdü:
//
//	d = 2, üç pencere birlikte   kapsama@90 = 0,8654  CI [0,8431, 0,8850]  ✗
//
// Havuzun içinde, aynı deneyin DAHA ÖNCE ölçtüğü şu bulgu duruyordu:
//
//	W = 1 sa   gerçek konum yayılımı    13,6 m
//	W = 6 sa                            19,8 m
//	W = 24 sa                         1220,2 m   ← hedef HAREKET ETMİŞ
//
// Yani 24 saatlik gruplar, tek-konum varsayımının geçersiz olduğu gruplardır.
// Onları α'nın kalibrasyon havuzuna koymak, α'ya iki farklı işi birden
// yaptırmaya çalışmaktır: artık bağımlılığı düzeltmek VE hedefin hareketini
// telafi etmek. İkincisi α'nın işi değildir; pencerenin işidir.
//
// # Bu bir sonuç seçmesi (results shopping) DEĞİLDİR
//
// W = 1 sa, α'nın herhangi bir sonucu görülmeden önce, yalnızca durağanlık
// ölçümüne dayanarak seçilmiş üretim penceresidir (Faz 3A-2 pencere taraması,
// docs/results/experiment0/window_effect.csv). Kısıtlama, kapsama sayısına
// bakılarak değil, varsayımın geçerli olduğu bölgeye bakılarak konulmuştur.
//
// Kısıtlamanın bedeli açıktır ve gizlenmez: W = 1 sa'te olay yoğunluğu
// (λ = 10 olay/ajan/gün, olaylar arası ~2,4 sa) N ≥ 4 dizisi ÜRETMEZ.
// Dolayısıyla bu pencerede α yalnızca d = 2 için ölçülebilir — ki d_max = 2
// zaten odur.

// prodAlphaWindows, üretim penceresidir. Tek elemanlıdır; liste olmasının
// nedeni buildAlphaGroupsIn imzasıdır.
var prodAlphaWindows = []time.Duration{time.Hour}

// TestPhase3A2_AlphaAtProductionWindow, α'yı W = 1 sa'te kalibre eder ve
// ayrık doğrulama tohumlarında sınar.
func TestPhase3A2_AlphaAtProductionWindow(t *testing.T) {
	star := lambdaStar(t)
	passed, n1cov, strict := gateOpen(t)
	t.Logf("KAPI · N=1 kapsama@90 = %.4f · sapma %+.4f · δ ölçütü: %v · katı ölçüt: %v",
		n1cov, n1cov-targetCoverage, passed, strict)
	if !passed {
		t.Skipf("KAPI KAPALI: |%.4f − %.2f| > δ = %.2f", n1cov, targetCoverage, gateDeltaTolerance)
	}

	cSeeds, vSeeds := calibSeeds, valSeeds
	if testing.Short() {
		cSeeds, vSeeds = calibSeeds[:2], valSeeds[:3]
	}

	grid, err := density.NewGrid(50) // configs/urban_ta.yaml: grid_resolution_m
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}

	started := time.Now()
	cal := buildAlphaGroupsIn(t, cSeeds, split.Calibration, star.Lambda,
		alphaMaxSubs, prodAlphaWindows)
	val := buildAlphaGroupsIn(t, vSeeds, split.Validation, star.Lambda,
		alphaMaxSubs, prodAlphaWindows)

	t.Logf("α · ÜRETİM PENCERESİ W = %s · λ* = %.6f · w_ang = %v",
		prodAlphaWindows[0], star.Lambda, calibAngular)
	t.Logf("kalibrasyon %d tohum / %d grup · doğrulama %d tohum / %d grup",
		len(cSeeds), len(cal), len(vSeeds), len(val))

	byDCal := groupByD(cal)
	byDVal := groupByD(val)

	ds := make([]int, 0, len(byDCal))
	for d := range byDCal {
		ds = append(ds, d)
	}
	sort.Ints(ds)

	t.Log("")
	t.Log("    d   kal.grup   α*      yakınsadı   kal.kapsama   doğ.grup   doğ.kapsama        %90 Wilson CI    0,90 içinde   medyan C90 km²")

	var rows [][]string
	table := map[int]float64{}
	for _, d := range ds {
		gs := byDCal[d]
		if len(gs) < alphaMinGroups {
			t.Logf("  %3d  %8d    —  (grup < %d, ölçülemez)", d, len(gs), alphaMinGroups)
			continue
		}

		res, err := bisectMirror(func(a float64) (float64, error) {
			return evaluateAlpha(gs, grid, a).Coverage[0.90], nil
		}, alphaMin, alphaMax, targetCoverage, alphaTol, alphaMaxIter, false, nil)
		if err != nil {
			t.Fatalf("d=%d bisection: %v", d, err)
		}
		calOut := evaluateAlpha(gs, grid, res.Param)

		vg := byDVal[d]
		valOut := evaluateAlpha(vg, grid, res.Param)
		lo, hi := wilson(float64(valOut.CoveredN)/float64(max(valOut.TotalN, 1)), valOut.TotalN)
		inside := lo <= targetCoverage && targetCoverage <= hi

		mark := "HAYIR"
		if inside {
			mark = "EVET"
		}
		conv := "hayır"
		if res.Converged {
			conv = "evet"
		}
		t.Logf("  %3d  %8d  %.4f      %-6s      %.4f   %8d      %.4f    [%.4f, %.4f]        %-6s        %.5f",
			d, len(gs), res.Param, conv, calOut.Coverage[0.90],
			len(vg), valOut.Coverage[0.90], lo, hi, mark, valOut.MedC90)

		if res.Converged {
			table[d] = res.Param
		}
		rows = append(rows, []string{
			strconv.Itoa(d), strconv.Itoa(len(gs)), ff(res.Param),
			strconv.FormatBool(res.Converged), ff(calOut.Coverage[0.90]),
			strconv.Itoa(len(vg)), ff(valOut.Coverage[0.90]), ff(lo), ff(hi),
			strconv.FormatBool(inside), ff(valOut.MedC90), ff(valOut.MedError),
			strconv.Itoa(valOut.Degenerate),
		})

		// Karşılaştırma dayanağı: aynı gruplarda düzeltmesiz (α = 1) sonuç
		one := evaluateAlpha(vg, grid, 1.0)
		lo1, hi1 := wilson(float64(one.CoveredN)/float64(max(one.TotalN, 1)), one.TotalN)
		t.Logf("        └ düzeltmesiz (α=1): doğ.kapsama %.4f [%.4f, %.4f] · medyan C90 %.5f km² · dejenere %d/%d",
			one.Coverage[0.90], lo1, hi1, one.MedC90, one.Degenerate, one.Groups)
	}

	t.Log("")
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))
	t.Log("")
	t.Log("  NOT: Wilson CI grup içindeki gerçek konumları BAĞIMSIZ sayar. Aynı")
	t.Log("  abonenin 1 saat içindeki konumları bağımsız değildir (medyan yayılım")
	t.Log("  13 m), dolayısıyla gerçek belirsizlik bu aralıktan GENİŞTİR. Aralık")
	t.Log("  iyimserdir; hedefi dışlıyorsa sonuç kesin, içeriyorsa 'çelişmiyor'.")

	writeCSV(t, "alpha_production_window.csv",
		[]string{"d", "calib_groups", "alpha", "converged", "calib_cover90",
			"val_groups", "val_cover90", "ci_lo", "ci_hi", "target_inside",
			"val_med_c90_km2", "val_med_error_m", "val_degenerate"}, rows)
	writeJSON(t, "alpha_production_window.json", map[string]any{
		"experiment":  "3A-2 alpha at production window",
		"window":      prodAlphaWindows[0].String(),
		"lambda_star": star.Lambda, "include_angular": calibAngular,
		"calib_seeds": cSeeds, "val_seeds": vSeeds,
		"alpha_table":  table,
		"generated_at": time.Now().UTC(),
	})

	if len(table) == 0 {
		t.Log("")
		t.Log("  SONUÇ: üretim penceresinde yakınsayan α YOK.")
		return
	}
	t.Log("")
	t.Logf("  SONUÇ: yakınsayan α tablosu = %v", table)

	// Üretim tablosunun (prodAlpha) burada ölçülenle tutarlı olduğunu sabitle.
	for d, a := range table {
		got := prodAlpha().At(d)
		if math.Abs(got-a) > alphaTol {
			t.Errorf("α(%d): üretim tablosu %.4f diyor, ölçüm %.4f — tablo güncel değil",
				d, got, a)
		}
	}
}

func groupByD(gs []alphaGroup) map[int][]alphaGroup {
	out := map[int][]alphaGroup{}
	for _, g := range gs {
		out[g.D] = append(out[g.D], g)
	}
	return out
}
