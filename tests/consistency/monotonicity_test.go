package consistency

import (
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── T-E09-03 · P0-3: coverage(λ) monotonluk varsayımı ───────────────────────
//
// ADR-02 şunu **varsayar**:
//
//	"coverage(λ) λ'da monoton artandır (daha büyük belirsizlik → daha geniş
//	 bölge → daha yüksek kapsama). Monoton tek değişkenli fonksiyonda ikili
//	 arama garantili yakınsar."
//
// Bütün kalibrasyon döngüsü (internal/validation/calibration) bu varsayıma
// dayanır. Varsayım yanlışsa bisection **sessizce yanlış kök verir**: λ* yazılır,
// `Converged=true` işaretlenir ve hiçbir şey uyarmaz.
//
// Mevcut testler bunu kapsamıyordu: `TestPBT_BisectionOnMonotoneCurves`
// algoritmayı *sentetik* monoton eğrilerde sınar — yani varsayımın kendisini
// değil, varsayım doğruyken algoritmanın doğruluğunu. `Sweep` altyapısı eğriyi
// ölçebiliyordu ama sonucu hiçbir teste bağlı değildi.
//
// Bu dosya boşluğu kapatır: gerçek üretici modelden (radio.Selector) gelen
// gerçek konumlar üzerinde gerçek coverage(λ) ölçülür ve monotonluk sınanır.
//
// # Tolerans neden sıfır değil
//
// Kapsama, kümülatif kütle sıralamasının bir **ön ekidir**; λ değiştiğinde
// sıralama değişir ve konturlar λ boyunca iç içe DEĞİLDİR. Dolayısıyla tek bir
// olay, bölge büyürken bile %90 kümesinden çıkabilir. Monotonluk toplulaştırma
// düzeyinde beklenir, olay düzeyinde değil.
//
// Tolerans bu yüzden örneklem tanesine bağlanır: en çok `monotoneSlackEvents`
// olayın ters yönde dönmesine izin verilir. Bu bir gevşetme değil, değişmezin
// doğru ifadesidir — eşiği örneklem büyüklüğünden bağımsız bir sabit yapmak
// (ör. 0,01) testi N büyüdükçe anlamsızlaştırırdı.

// monotoneSlackEvents, monotonluk denetiminde tolere edilen olay sayısıdır.
const monotoneSlackEvents = 3

// coverageSample, kapsama ölçümü için tek bir olaydır.
//
// Simülatörün ürettiğiyle birebir aynı bilgi: kayıt tarafı (hücre, TA) ve
// gerçek konum. Motor yalnızca kayıt tarafını görür.
type coverageSample struct {
	cellID  uuid.UUID
	taValue *int
	truth   geo.Point
}

// buildSamples, üretici modeli koşturup kapsama örneklemi üretir.
//
// `radio.Selector.Select` best-server'ı ve kapsama durumunu verir; TA,
// simülatörle **aynı** `pkg/ta` tanımından türetilir (T-E02-15). Yani örneklem,
// `hts_records` + `ground_truth` çiftinin bellekteki karşılığıdır.
func buildSamples(t testing.TB, f *fixture, taEnabled bool, n int) []coverageSample {
	t.Helper()

	out := make([]coverageSample, 0, n)
	for _, p := range samplePoints(f.spec.areaRadiusM*0.95, n) {
		sv := f.selector.Select(p)
		if !sv.Covered {
			continue
		}
		cell, ok := f.cellByID(sv.CellID)
		if !ok {
			t.Fatalf("serving hücre envanterde yok")
		}

		s := coverageSample{cellID: cell.ID, truth: p}
		if taEnabled {
			// Simülatörle aynı tanım: yatay mesafeden floor bölmesi.
			v, err := ta.FromDistance(geo.Distance(cell.Site, p), ta.LTE)
			if err != nil {
				t.Fatalf("ta.FromDistance: %v", err)
			}
			s.taValue = &v
		}
		out = append(out, s)
	}
	if len(out) < n/3 {
		t.Fatalf("yalnızca %d kapsanan örnek (%d denendi)", len(out), n)
	}
	return out
}

// coverageAt, verilen λ'da kapsama oranını ölçer.
//
// Hesap, `internal/validation/calibration.coverageAt` ile **aynı** yoldur:
// kütle → hedef seviyede kontur → gerçek konumun hücresi konturda mı.
// Poligon üretilmez (kalibrasyonun kısayolu, ADR-24).
func coverageAt(t testing.TB, f *fixture, samples []coverageSample,
	lambda, searchWidthDeg, level float64) float64 {
	t.Helper()

	opts := f.options(lambda, searchWidthDeg)

	covered, evaluated := 0, 0
	for _, s := range samples {
		rec := core.Record{EventID: uuid.New(), CellID: s.cellID, TAValue: s.taValue, Technology: ta.LTE}

		res, err := core.Estimate(rec, f.inventory, f.grid, opts)
		if err != nil {
			continue
		}
		contours, err := core.Contours(res.Mass, f.grid, []float64{level})
		if err != nil {
			continue
		}
		evaluated++

		target := f.grid.At(s.truth)
		for _, c := range contours[0].Cells {
			if c == target {
				covered++
				break
			}
		}
	}
	if evaluated == 0 {
		t.Fatalf("λ=%g: hiçbir olay değerlendirilemedi", lambda)
	}
	return float64(covered) / float64(evaluated)
}

// lambdaGrid, ADR-02'nin arama aralığını tarar (calibration.lambda_min/max).
var lambdaGrid = []float64{0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 2.5, 3.0}

// TestCoverageIsMonotoneInLambda, ADR-02'nin monotonluk varsayımını sınar.
//
// Dört yapılandırma taranır: TA'lı/TA'sız × dar/geniş arama bölgesi. Dördü de
// aynı varsayıma dayanır ve bisection dördünde de koşar.
func TestCoverageIsMonotoneInLambda(t *testing.T) {
	f := build(t, urbanSpec(), 100, 42)

	cases := []struct {
		name      string
		taEnabled bool
		width     float64
	}{
		{"TA yok · arama 180°", false, 180},
		{"TA var · arama 180°", true, 180},
		{"TA yok · arama 65° (eski)", false, 65},
		{"TA var · arama 65° (eski)", true, 65},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			samples := buildSamples(t, f, tc.taEnabled, 220)
			slack := float64(monotoneSlackEvents) / float64(len(samples))

			curve := make([]float64, len(lambdaGrid))
			for i, lambda := range lambdaGrid {
				curve[i] = coverageAt(t, f, samples, lambda, tc.width, 0.90)
				t.Logf("λ=%.2f (σ_eff=%.1f dB) → kapsama@90 = %.4f",
					lambda, lambda*f.spec.sigmaNominal, curve[i])
			}

			// 1) Monotonluk: örneklem tanesi kadar tolerans.
			for i := 1; i < len(curve); i++ {
				if curve[i] < curve[i-1]-slack {
					t.Errorf("MONOTONLUK İHLALİ: λ %.2f→%.2f arasında kapsama düştü "+
						"(%.4f → %.4f, tolerans %.4f = %d olay). ADR-02 bisection'ı "+
						"monoton eğri varsayar; ihlal sessizce yanlış λ* üretir.",
						lambdaGrid[i-1], lambdaGrid[i], curve[i-1], curve[i],
						slack, monotoneSlackEvents)
				}
			}

			// 2) Uç noktalar: λ_max, λ_min'den küçük kapsama vermemeli.
			if lo, hi := curve[0], curve[len(curve)-1]; hi < lo-slack {
				t.Errorf("uç nokta ihlali: coverage(%.1f)=%.4f < coverage(%.1f)=%.4f",
					lambdaGrid[len(lambdaGrid)-1], hi, lambdaGrid[0], lo)
			}

			// 3) λ kaldıracı: eğrinin toplam yayılımı raporlanır (ADR-25).
			//    Düz bir eğri hata değildir ama bisection'ın yakınsayamayacağını
			//    söyler ve bunun görünür olması gerekir.
			span := curve[len(curve)-1] - curve[0]
			t.Logf("λ kaldıracı: coverage(3,0) − coverage(0,5) = %.4f", span)
			if span < 0.01 {
				t.Logf("UYARI: λ'nın kaldıracı %.4f — bisection bu yapılandırmada "+
					"hedefi tutturamaz (ADR-25). Bu bir hata değil, modelin sınırıdır.", span)
			}
		})
	}
}

// TestContourLevelIsMonotone, kapsamanın **güven seviyesinde** de monoton
// olduğunu sınar.
//
// Bu, λ monotonluğundan farklı ve daha güçlü bir değişmezdir: konturlar aynı
// sıralı listenin ön ekleri olduğu için C(0,50) ⊆ C(0,90) ⊆ C(0,95) küme
// düzeyinde **kesindir** (T-E03-10). Dolayısıyla kapsama burada toleranssız
// monoton olmalıdır — tek bir ters dönüş bile kontur ön ek ilişkisinin
// bozulduğu anlamına gelir.
func TestContourLevelIsMonotone(t *testing.T) {
	f := build(t, urbanSpec(), 100, 42)
	samples := buildSamples(t, f, false, 150)

	levels := []float64{0.10, 0.25, 0.50, 0.75, 0.90, 0.95, 0.99}
	prev := -1.0
	for _, level := range levels {
		got := coverageAt(t, f, samples, 1.0, 180, level)
		t.Logf("seviye %.2f → kapsama %.4f", level, got)
		if got < prev {
			t.Errorf("kapsama seviye %.2f'de düştü (%.4f < %.4f) — konturların ön ek "+
				"ilişkisi bozulmuş olmalı", level, got, prev)
		}
		prev = got
	}
}

// TestCalibrationCurveIsMeasurable, kalibrasyon eğrisinin uçlarında hedefin
// (%90) gerçekten kuşatılıp kuşatılmadığını **ölçer ve raporlar**.
//
// Bisection ancak hedef [f(λ_min), f(λ_max)] aralığındaysa yakınsar. Bu test
// hiçbir şeyi başarısız kılmaz — negatif bulgu da bir bulgudur (ADR-25) — ama
// sonucu görünür kılar. Sprint 5'te λ* dört senaryoda da 2,9997'ye, yani üst
// sınıra dayanmıştı; bunun nedeni tam olarak burada okunabilir.
func TestCalibrationCurveIsMeasurable(t *testing.T) {
	const target = 0.90
	f := build(t, urbanSpec(), 100, 42)

	for _, width := range []float64{65, 180} {
		for _, taEnabled := range []bool{false, true} {
			samples := buildSamples(t, f, taEnabled, 200)
			lo := coverageAt(t, f, samples, 0.5, width, target)
			hi := coverageAt(t, f, samples, 3.0, width, target)

			label := "TA yok"
			if taEnabled {
				label = "TA var"
			}
			bracketed := lo <= target && target <= hi
			t.Logf("arama %3.0f° · %s → coverage(0,5)=%.4f · coverage(3,0)=%.4f · "+
				"hedef %.2f kuşatıldı mı: %v", width, label, lo, hi, target, bracketed)

			if !bracketed {
				t.Logf("  → bisection bu yapılandırmada yakınsayamaz: hedef aralığın "+
					"%s. λ* uç değere dayanır ve Converged=false işaretlenir (ADR-25).",
					map[bool]string{true: "üstünde", false: "altında"}[target > hi])
			}
		}
	}
}
