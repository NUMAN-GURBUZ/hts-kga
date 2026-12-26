package calibration

import (
	"context"
	"fmt"
	"math"
	"testing"

	"pgregory.net/rapid"
)

func planOptions() bisectOptions {
	return bisectOptions{
		Lo:            0.5,
		Hi:            3.0,
		Target:        0.90,
		Tolerance:     0.005,
		EpsilonLambda: 0.01,
		CoarsePoints:  7,
		MaxIterations: 12,
	}
}

func logistic(mid, steepness float64) func(float64) (float64, error) {
	return func(lambda float64) (float64, error) {
		return 1 / (1 + math.Exp(-steepness*(lambda-mid))), nil
	}
}

// TestBisect_FindsKnownRoot, pürüzsüz monoton eğride bilinen kökü ε_λ hassasiyetinde
// ve cov >= target koşuluyla bulduğunu doğrular.
func TestBisect_FindsKnownRoot(t *testing.T) {
	eval := logistic(1.5, 2.0)
	wantRoot := 1.5 + math.Log(9)/2 // ≈ 2.598612

	result, err := bisect(context.Background(), eval, planOptions())
	if err != nil {
		t.Fatalf("bisect: %v", err)
	}

	if !result.Bracketed || !result.SearchConverged || !result.Converged {
		t.Fatalf("yakınsama bayrakları hatalı: bracketed=%t search=%t conv=%t",
			result.Bracketed, result.SearchConverged, result.Converged)
	}
	if !result.TargetMet {
		t.Errorf("pürüzsüz orta eğimli eğride TargetMet=true beklenirdi (cov=%.5f)", result.CoverageAtSelectedLambda)
	}
	if result.CoverageAtSelectedLambda < 0.90 {
		t.Errorf("seçilen λ kapsaması hedefin altında: %.6f < 0.90", result.CoverageAtSelectedLambda)
	}
	if (result.FinalRange.Max - result.FinalRange.Min) > 0.01+1e-9 {
		t.Errorf("bitiş aralığı ε_λ=0.01 altına inmedi: [%.6f, %.6f]", result.FinalRange.Min, result.FinalRange.Max)
	}
	if result.SelectedLambda < wantRoot-1e-6 || result.SelectedLambda > wantRoot+0.01+1e-6 {
		t.Errorf("λ* %.6f, [%.6f, %.6f] aralığında beklenir", result.SelectedLambda, wantRoot, wantRoot+0.01)
	}
}

// TestBisect_NeverEarlyStopsOnToleranceBand, ilk orta noktada bile kapsama
// tolerans bandına girilse dahi aramanın erken durmayıp ε_λ hassasiyetine kadar
// aralığı daralttığını kanıtlar (Faz 1.3 §3.2).
func TestBisect_NeverEarlyStopsOnToleranceBand(t *testing.T) {
	// λ* = 1.125 civarında çok yumuşak geçiş: geniş bir bölgede |cov - 0.90| < 0.005!
	eval := func(lam float64) (float64, error) {
		return 0.90 + 0.008*(lam-1.125), nil
	}
	opts := planOptions()
	opts.EpsilonLambda = 0.01

	res, err := bisect(context.Background(), eval, opts)
	if err != nil {
		t.Fatalf("bisect: %v", err)
	}
	width := res.FinalRange.Max - res.FinalRange.Min
	if width > opts.EpsilonLambda+1e-9 {
		t.Fatalf("bisection erken durdu! bitiş aralık genişliği %.6f > ε_λ=%.6f", width, opts.EpsilonLambda)
	}
	if !res.SearchConverged || !res.TargetMet || !res.Converged {
		t.Fatalf("beklenmeyen bayraklar: %+v", res)
	}
	if res.Iterations < 4 {
		t.Fatalf("yeterli ikili daraltma yapılmadı: iterations=%d", res.Iterations)
	}
}

// TestBisect_DiscreteStepJump_NeverPicksBelowTarget, basamaklı kapsama eğrisinde
// hedefin hemen altındaki (0.8960, |fark|=0.004 < 0.005) ucun ASLA seçilmediğini,
// cov >= 0.90 sağlayan en küçük λ ucunun seçildiğini ve DiscreteStraddle/BracketJump/
// CoverageOvershoot alanlarının doğru kaydedildiğini doğrular (Faz 1.3 §3.3).
func TestBisect_DiscreteStepJump_NeverPicksBelowTarget(t *testing.T) {
	const jumpLambda = 1.423
	eval := func(lam float64) (float64, error) {
		switch {
		case lam < 0.90:
			return 0.7800, nil
		case lam < jumpLambda:
			return 0.8960, nil // Hedefe (0.90) 0.004 yakın ama ALTINDA -> seçilemez!
		case lam < 2.20:
			return 0.9140, nil // İlk >= 0.90 basamağı (+0.014 aşım > 0.005 tolerans)
		default:
			return 0.9500, nil
		}
	}

	opts := planOptions()
	opts.EpsilonLambda = 0.01

	res, err := bisect(context.Background(), eval, opts)
	if err != nil {
		t.Fatalf("bisect: %v", err)
	}

	if !res.Bracketed || !res.SearchConverged {
		t.Fatalf("ayrık basamak yakınsamadı: bracketed=%t search=%t",
			res.Bracketed, res.SearchConverged)
	}
	if res.TargetMet {
		t.Fatalf("0.9140 kapsama 0.905 üstünde olduğu için TargetMet=false olmalıydı")
	}
	if !res.DiscreteStraddle {
		t.Fatalf("basamak hedefi aştığı için DiscreteStraddle=true olmalıydı")
	}
	// Faz 2.1 Bölüm 6: `DiscreteStraddle` otomatik olarak başarılı kalibrasyon
	// etiketlenmez; abone-kümeli CAL doğrulaması olmadan `AcceptableForExperiment=false` kalır!
	if res.AcceptableForExperiment || res.Converged {
		t.Fatalf("DiscreteStraddle otomatik olarak AcceptableForExperiment=true etiketlenmemeliydi! (%+v)", res)
	}
	if res.SelectedLambda < jumpLambda || res.SelectedLambda > jumpLambda+opts.EpsilonLambda {
		t.Fatalf("SelectedLambda=%.6f, [%.6f, %.6f] aralığında olmalıydı",
			res.SelectedLambda, jumpLambda, jumpLambda+opts.EpsilonLambda)
	}
	if math.Abs(res.CoverageAtSelectedLambda-0.9140) > 1e-12 {
		t.Fatalf("CoverageAtSelectedLambda=%.6f != 0.9140 (hedef altı uç seçilmiş olabilir!)",
			res.CoverageAtSelectedLambda)
	}
	if math.Abs(res.CoverageOvershoot-0.0140) > 1e-12 {
		t.Fatalf("CoverageOvershoot=%.6f != 0.0140", res.CoverageOvershoot)
	}
	if math.Abs(res.BracketJump-0.0180) > 1e-12 {
		t.Fatalf("BracketJump=%.6f != 0.0180 (0.9140 - 0.8960)", res.BracketJump)
	}
}

// TestBisect_MonotonicityViolationAndMultipleRoots, M3 yüksek-λ bükülmesi ve
// çoklu hedef geçişi içeren bir eğride tüm geçişlerin kaydedildiğini,
// MonotonicityWarning bayrağının üretildiğini ve önceden kilitli kurala göre
// hedefi sağlayan EN KÜÇÜK λ kökünün seçildiğini kanıtlar (Faz 1.3 §3.1 & §3.2).
func TestBisect_MonotonicityViolationAndMultipleRoots(t *testing.T) {
	// 1. geçiş (yukarı): λ ≈ 1.10 (0.82 -> 0.93)
	// 2. geçiş (aşağı, monotonluk ihlali): λ ≈ 2.15 (0.93 -> 0.86)
	// 3. geçiş (yukarı): λ ≈ 2.70 (0.86 -> 0.94)
	eval := func(lam float64) (float64, error) {
		switch {
		case lam <= 1.50:
			return 0.80 + 0.10*(lam-0.50)/0.60, nil // λ=1.10'da tam 0.90
		case lam <= 2.40:
			// Tepe noktasından aşağı bükülme: λ=1.50'de 0.9667 -> λ=2.40'ta 0.86
			return 0.9666666667 - 0.1066666667*(lam-1.50)/0.90, nil
		default:
			// Tekrar yükseliş: λ=2.40'ta 0.86 -> λ=3.00'de 0.95 (λ≈2.667'de 0.90)
			return 0.86 + 0.09*(lam-2.40)/0.60, nil
		}
	}

	opts := planOptions()
	opts.EpsilonLambda = 0.01

	res, err := bisect(context.Background(), eval, opts)
	if err != nil {
		t.Fatalf("bisect: %v", err)
	}

	if !res.MonotonicityWarning {
		t.Fatal("monoton olmayan eğride MonotonicityWarning=true beklenirdi")
	}
	if len(res.TargetCrossings) < 3 {
		t.Fatalf("en az 3 hedef geçişi (yukarı, aşağı, yukarı) kaydedilmeliydi, bulunan: %d (%+v)",
			len(res.TargetCrossings), res.TargetCrossings)
	}
	if !res.Bracketed || !res.SearchConverged || !res.Converged {
		t.Fatalf("ilk yerel monoton parantezde yakınsama beklenirdi: %+v", res)
	}
	// En küçük kök λ_1 = 1.10 seçilmeli (2.67 DEĞİL!)
	if res.SelectedLambda < 1.10-1e-6 || res.SelectedLambda > 1.11+1e-6 {
		t.Fatalf("en küçük kök λ≈1.10 yerine λ=%.6f seçildi!", res.SelectedLambda)
	}
	if res.CoverageAtSelectedLambda < 0.90-1e-12 {
		t.Fatalf("seçilen λ kapsaması %.6f < 0.90", res.CoverageAtSelectedLambda)
	}
}

// TestBisect_FlatCurveDoesNotConverge, hedefi hiç parantezlemeyen düz eğride
// Bracketed=false ve Converged=false döndüğünü doğrular.
func TestBisect_FlatCurveDoesNotConverge(t *testing.T) {
	eval := func(float64) (float64, error) { return 0.99, nil }

	result, err := bisect(context.Background(), eval, planOptions())
	if err != nil {
		t.Fatalf("düz eğri hata döndürdü: %v", err)
	}
	if result.Bracketed {
		t.Error("hedefin tamamen üstündeki düz eğride Bracketed=true işaretlendi")
	}
	if result.Converged {
		t.Error("parantezlenemeyen düz eğride Converged=true işaretlendi")
	}
}

// TestBisect_UnreachableRootBelowAndAboveRange, kökün arama aralığı dışında
// kaldığı iki durumda da başarılı kalibrasyon üretilmediğini doğrular.
func TestBisect_UnreachableRootBelowAndAboveRange(t *testing.T) {
	evalAbove := func(lambda float64) (float64, error) { return 0.95 + 0.01*lambda, nil }
	resAbove, err := bisect(context.Background(), evalAbove, planOptions())
	if err != nil {
		t.Fatalf("bisect(above): %v", err)
	}
	if resAbove.Bracketed || resAbove.Converged {
		t.Errorf("kök Lo altındayken başarılı kalibrasyon üretildi: bracketed=%t conv=%t",
			resAbove.Bracketed, resAbove.Converged)
	}

	evalBelow := func(lambda float64) (float64, error) { return 0.65 + 0.05*lambda, nil } // maks 0.80 < 0.90
	resBelow, err := bisect(context.Background(), evalBelow, planOptions())
	if err != nil {
		t.Fatalf("bisect(below): %v", err)
	}
	if resBelow.Bracketed || resBelow.Converged {
		t.Errorf("kök Hi üstündeyken (ADR-39 doygunluğu) başarılı kalibrasyon üretildi: bracketed=%t conv=%t",
			resBelow.Bracketed, resBelow.Converged)
	}
}

func TestBisect_PropagatesEvalError(t *testing.T) {
	eval := func(float64) (float64, error) { return 0, fmt.Errorf("envanter okunamadı") }
	if _, err := bisect(context.Background(), eval, planOptions()); err == nil {
		t.Fatal("değerlendirici hatası yutuldu")
	}
}

func TestBisect_RespectsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := bisect(ctx, logistic(1.5, 2), planOptions()); err == nil {
		t.Fatal("iptal edilen bağlamda çalışmaya devam etti")
	}
}

func TestBisect_Rejects(t *testing.T) {
	eval := logistic(1.5, 2)
	cases := []struct {
		name string
		mut  func(*bisectOptions)
	}{
		{"aralık ters", func(o *bisectOptions) { o.Lo, o.Hi = 3.0, 0.5 }},
		{"aralık dejenere", func(o *bisectOptions) { o.Lo, o.Hi = 1.0, 1.0 }},
		{"hedef 1", func(o *bisectOptions) { o.Target = 1 }},
		{"hedef 0", func(o *bisectOptions) { o.Target = 0 }},
		{"tolerans sıfır", func(o *bisectOptions) { o.Tolerance = 0 }},
		{"epsilon aralık dışı", func(o *bisectOptions) { o.EpsilonLambda = 3.0 }},
		{"iterasyon sıfır", func(o *bisectOptions) { o.MaxIterations = 0 }},
	}
	for _, tc := range cases {
		opts := planOptions()
		tc.mut(&opts)
		if _, err := bisect(context.Background(), eval, opts); err == nil {
			t.Errorf("%s: hata beklenirdi", tc.name)
		}
	}
}

func TestBisect_Deterministic(t *testing.T) {
	eval := logistic(1.5, 2)
	first, err := bisect(context.Background(), eval, planOptions())
	if err != nil {
		t.Fatalf("bisect: %v", err)
	}
	for i := 0; i < 5; i++ {
		got, err := bisect(context.Background(), eval, planOptions())
		if err != nil {
			t.Fatalf("bisect: %v", err)
		}
		if got.SelectedLambda != first.SelectedLambda || len(got.Trace) != len(first.Trace) {
			t.Fatalf("iter %d: determinizm bozuldu %.17g ≠ %.17g", i, got.SelectedLambda, first.SelectedLambda)
		}
	}
}

func TestPBT_BisectionOnMonotoneCurves(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		mid := rapid.Float64Range(-2, 6).Draw(t, "orta")
		steep := rapid.Float64Range(0.5, 8).Draw(t, "diklik")
		eval := logistic(mid, steep)

		opts := planOptions()
		result, err := bisect(context.Background(), eval, opts)
		if err != nil {
			t.Fatalf("bisect: %v", err)
		}

		loCov, _ := eval(opts.Lo)
		hiCov, _ := eval(opts.Hi)
		wantBracketed := loCov <= opts.Target+monoEps && hiCov >= opts.Target-monoEps

		if result.Bracketed != wantBracketed {
			t.Fatalf("Bracketed=%t != beklenen %t (lo=%.5f, hi=%.5f)",
				result.Bracketed, wantBracketed, loCov, hiCov)
		}
		if !wantBracketed {
			if result.Converged {
				t.Fatalf("parantezlenemeyen eğride Converged=true döndü")
			}
			return
		}
		if !result.SearchConverged {
			t.Fatalf("parantezlenen monoton eğride SearchConverged=false döndü: %+v", result)
		}
		if result.TargetMet != result.AcceptableForExperiment {
			t.Fatalf("saf fonksiyon bisection'da AcceptableForExperiment (%t) != TargetMet (%t)",
				result.AcceptableForExperiment, result.TargetMet)
		}
		if (result.FinalRange.Max - result.FinalRange.Min) > opts.EpsilonLambda+1e-9 {
			t.Fatalf("aralık daralmadı: %.6f > %.6f", result.FinalRange.Max-result.FinalRange.Min, opts.EpsilonLambda)
		}
		if result.CoverageAtSelectedLambda < opts.Target-monoEps {
			t.Fatalf("seçilen kapsama hedefin altında: %.6f < %.2f", result.CoverageAtSelectedLambda, opts.Target)
		}
	})
}

func TestPBT_BisectionNarrowsInterval(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		mid := rapid.Float64Range(0.5, 2.5).Draw(t, "orta")
		steep := rapid.Float64Range(1, 5).Draw(t, "diklik")

		opts := planOptions()
		result, err := bisect(context.Background(), logistic(mid, steep), opts)
		if err != nil {
			t.Fatalf("bisect: %v", err)
		}
		if len(result.Trace) == 0 {
			t.Fatal("izleme boş")
		}
		for _, p := range result.Trace {
			if p.Lambda < opts.Lo-1e-12 || p.Lambda > opts.Hi+1e-12 {
				t.Fatalf("λ=%.4f aralık [%.2f, %.2f] dışında", p.Lambda, opts.Lo, opts.Hi)
			}
		}
		if result.Iterations > opts.MaxIterations {
			t.Fatalf("%d iterasyon, üst sınır %d", result.Iterations, opts.MaxIterations)
		}
	})
}
