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
	"fmt"
	"math"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/sweep"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── ADR-39 karar deneyi ─────────────────────────────────────────────────────
//
// Tek soru: `IncludeAngular` üretim modeli olarak açık mı kalmalı, kapalı mı
// olmalı? Karar ölçümle verilecek, tercihle değil.
//
// # Tek değişken güvencesi
//
// Dünya (senaryo + tohum + ajan/gün + olaylar + TA + gerçek konumlar) **bir
// kez** kurulur ve AYNI dünya iki kez analiz edilir; aralarındaki tek fark
// `core.Options.IncludeAngular` bayrağıdır. Dünyayı iki kez kurmak, aynı
// tohumla bile, karşılaştırmayı gereksiz bir varsayıma (üreticinin
// belirlenimciliği) bağlardı. Burada o varsayıma gerek yok: olay kümesi
// fiziksel olarak aynı nesnedir.
//
// # Neden `internal/validation/sweep` yeniden kullanılıyor
//
// K1/K2/K3'ün tanımı üretim kodunda zaten var (`sweep.reductionOf`,
// `comparison.Reductions` ile aynı formül: 1 − medyan(M@90)/medyan(taban)).
// Bu deney için paralel bir ölçüm yolu yazmak, ADR-39 kararını **bu deneye
// özel** bir hesaba dayandırmak olurdu. Onun yerine üretim ölçüm yolu, veriyi
// veritabanı yerine bellekten alarak çalıştırılıyor. Üretim kodunda tek satır
// değişmedi.
//
// # Ölçülmeyen şey
//
// Bu deney `IncludeAngular = true` için λ kalibre ETMEZ. λ taraması
// (TestADR39_LambdaSweep) yalnızca hedefin config'in beyan ettiği [0,5 , 3,0]
// aralığında **kuşatılıp kuşatılmadığını** ölçer. Kuşatılmıyorsa kalibrasyon
// zaten tanımsızdır.

// adr39Scenario, karşılaştırılan dört senaryodur (plan F: A, B, C, D).
type adr39Scenario struct {
	Label string
	Path  string
	TA    bool
	K3Min float64 // K3 eşiği: TA var %50 · TA yok %20
}

var adr39Scenarios = []adr39Scenario{
	{"A kentsel TA'lı", "../../configs/urban_ta.yaml", true, 0.50},
	{"B kentsel TA'sız", "../../configs/urban_no_ta.yaml", false, 0.20},
	{"C kırsal TA'lı", "../../configs/rural_ta.yaml", true, 0.50},
	{"D kırsal TA'sız", "../../configs/rural_no_ta.yaml", false, 0.20},
}

// K kriterlerinin eşikleri (plan F, docs/results/final-project-review.md).
const (
	k1Min = 0.85 // kapsama@90 ∈ [%85, %95]
	k1Max = 0.95
	k2Min = 0.75 // M@90 vs B0 daralma ≥ %75
)

// adr39Seeds, ADR-39 deneyinin tohumlarıdır.
//
// λ ve α kalibrasyonunun tohumlarından (201–215 'C', 301–330 'V') **ayrıdır**:
// bu bir kalibrasyon değil, kalibre edilmiş/edilmemiş iki modelin
// karşılaştırmasıdır ve o tohumlarda ölçmek sonucu kalibrasyona borçlu kılardı.
var adr39Seeds = []int64{901, 902, 903, 904, 905}

const (
	adr39Agents    = 20
	adr39Days      = 4
	adr39MaxEvents = 200 // tohum başına 'V' olayı üst sınırı
)

// adr39Levels, ölçülen güven seviyeleridir.
var adr39Levels = []float64{0.50, 0.90, 0.95}

// adr39World, bir dünyayı ve ondan türetilmiş süpürme örneklemini taşır.
type adr39World struct {
	*world
	Samples []sweep.Sample
	Tech    ta.Technology
}

// buildADR39World, dünyayı kurar ve 'V' kümesinden örneklemi çıkarır.
//
// Yalnızca `covered = TRUE` olaylar alınır: kapsanmamış olay için gerçek konum
// hiçbir modelin bölgesinde değildir ve kapsama oranını iki modelde de aynı
// miktarda düşürerek karşılaştırmayı seyreltir (üretim K1 sorgusu da öyle yapar).
func buildADR39World(t testing.TB, sc adr39Scenario, seed int64) adr39World {
	t.Helper()

	w := buildWorld(t, sc.Path, seed, adr39Agents, adr39Days)

	var samples []sweep.Sample
	for _, e := range w.Events {
		if e.PartitionKey != split.Validation.String() || !e.Covered {
			continue
		}
		samples = append(samples, sweep.Sample{
			EventID: e.EventID, CellID: e.CellID, TAValue: e.TAValue, Truth: e.TruthWGS,
		})
		if len(samples) >= adr39MaxEvents {
			break
		}
	}
	if len(samples) == 0 {
		t.Fatalf("%s tohum %d: 'V' kümesinde kapsanan olay yok", sc.Label, seed)
	}

	var tech ta.Technology
	if w.Scenario.TimingAdvance.Enabled {
		var err error
		if tech, err = ta.Parse(w.Scenario.TimingAdvance.Technology); err != nil {
			t.Fatalf("ta.Parse: %v", err)
		}
	}
	return adr39World{world: w, Samples: samples, Tech: tech}
}

// runSweep, tek bir (dünya, λ, w_ang) noktasını ölçer.
func runSweep(t testing.TB, aw adr39World, lambda float64, angular bool) sweep.Reduction {
	t.Helper()

	res, err := sweep.Run(context.Background(), sweep.Config{
		Inventory:       aw.Analysis,
		Samples:         aw.Samples,
		WidthsDeg:       []float64{aw.Scenario.Analysis.SearchWidthDeg},
		Levels:          adr39Levels,
		GridResolutionM: aw.Scenario.Analysis.GridResolutionM,
		Density: density.Config{
			RxSensitivityDBm: aw.Scenario.Network.RxSensitivityDBm,
			SigmaNominalDB:   aw.Scenario.Radio.ShadowingSigmaDB,
			Lambda:           lambda,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: aw.Scenario.Analysis.NeighborMaxCount,
		Technology:        aw.Tech,
		TAEnabled:         aw.Scenario.TimingAdvance.Enabled,
		IncludeAngular:    angular,
	})
	if err != nil {
		t.Fatalf("sweep.Run: %v", err)
	}
	if len(res.Reductions) != 1 {
		t.Fatalf("sweep.Run: %d daralma satırı, 1 bekleniyordu", len(res.Reductions))
	}
	return res.Reductions[0]
}

// sweepRows, aynı çağrının ham satırlarını da döndürür (C50/C95 için).
func runSweepRows(t testing.TB, aw adr39World, lambda float64, angular bool) []sweep.Row {
	t.Helper()

	res, err := sweep.Run(context.Background(), sweep.Config{
		Inventory:       aw.Analysis,
		Samples:         aw.Samples,
		WidthsDeg:       []float64{aw.Scenario.Analysis.SearchWidthDeg},
		Levels:          adr39Levels,
		GridResolutionM: aw.Scenario.Analysis.GridResolutionM,
		Density: density.Config{
			RxSensitivityDBm: aw.Scenario.Network.RxSensitivityDBm,
			SigmaNominalDB:   aw.Scenario.Radio.ShadowingSigmaDB,
			Lambda:           lambda,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: aw.Scenario.Analysis.NeighborMaxCount,
		Technology:        aw.Tech,
		TAEnabled:         aw.Scenario.TimingAdvance.Enabled,
		IncludeAngular:    angular,
	})
	if err != nil {
		t.Fatalf("sweep.Run: %v", err)
	}
	return res.Rows
}

// ─── B/C/D · dört senaryo, iki yapılandırma ──────────────────────────────────

// adr39Row, tek bir (senaryo, w_ang, λ, tohum) ölçümüdür.
type adr39Row struct {
	Scenario string
	Angular  bool
	Lambda   float64
	Seed     int64
	NEvents  int

	K1 float64 // kapsama@90
	K2 float64 // 1 − medyan(M@90)/medyan(B0)
	K3 float64 // 1 − medyan(M@90)/medyan(B1)

	Cov50, Cov95  float64
	C50, C90, C95 float64
	MedB0, MedB1  float64
}

// adr39Lambdas, karşılaştırmanın yapıldığı λ değerleridir.
//
//	1,000000  ADR-02 nominal varsayılanı — İKİ yapılandırmanın da altında
//	          kalibre EDİLMEMİŞTİR, dolayısıyla tarafsız karşılaştırma noktası
//	1,046875  λ*, `w_ang = false` altında bulunmuş değer — §5'in konusu
var adr39Lambdas = []float64{1.0, 1.046875}

// TestADR39_ScenarioComparison, dört senaryoda K1/K2/K3'ü iki yapılandırma
// için ölçer (§3, §4).
func TestADR39_ScenarioComparison(t *testing.T) {
	scenarios := adr39Scenarios
	seeds := adr39Seeds
	if testing.Short() {
		scenarios, seeds = adr39Scenarios[:1], adr39Seeds[:1]
	}

	started := time.Now()
	var rows []adr39Row

	for _, sc := range scenarios {
		for _, seed := range seeds {
			// Dünya BİR kez kurulur; iki yapılandırma AYNI olayları görür.
			aw := buildADR39World(t, sc, seed)

			for _, lambda := range adr39Lambdas {
				for _, angular := range []bool{true, false} {
					sr := runSweepRows(t, aw, lambda, angular)
					red := reductionFromRows(sr)

					row := adr39Row{
						Scenario: sc.Label, Angular: angular, Lambda: lambda,
						Seed: seed, NEvents: len(aw.Samples),
						K1: red.CoverageM90, K2: red.K2, K3: red.K3,
						C90: red.MedianM90, MedB0: red.MedianB0, MedB1: red.MedianB1,
					}
					for _, r := range sr {
						if r.Method != string(core.MethodM) {
							continue
						}
						switch r.Confidence {
						case 0.50:
							row.C50, row.Cov50 = r.MedianAreaKM2, r.CoverageRate
						case 0.95:
							row.C95, row.Cov95 = r.MedianAreaKM2, r.CoverageRate
						}
					}
					rows = append(rows, row)
				}
			}
		}
	}

	reportADR39Scenarios(t, rows)
	t.Logf("  süre: %s · %d ölçüm noktası", time.Since(started).Round(time.Second), len(rows))
	writeADR39Scenarios(t, rows)
}

// reductionFromRows, sweep.Row dizisinden K2/K3'ü çıkarır.
//
// `sweep.reductionOf` dışa açık değildir; formül birebir aynıdır ve
// TestADR39_ReductionMatchesProduction bunu sabitler.
func reductionFromRows(rows []sweep.Row) sweep.Reduction {
	var r sweep.Reduction
	var m90, b0, b1 *sweep.Row
	for i := range rows {
		switch {
		case rows[i].Method == string(core.MethodB0):
			b0 = &rows[i]
		case rows[i].Method == string(core.MethodB1):
			b1 = &rows[i]
		case rows[i].Method == string(core.MethodM) && rows[i].Confidence == 0.90:
			m90 = &rows[i]
		}
	}
	if m90 == nil {
		return r
	}
	r.CoverageM90, r.MedianM90 = m90.CoverageRate, m90.MedianAreaKM2
	if b0 != nil && b0.MedianAreaKM2 > 0 {
		r.MedianB0 = b0.MedianAreaKM2
		r.K2 = 1 - m90.MedianAreaKM2/b0.MedianAreaKM2
	}
	if b1 != nil && b1.MedianAreaKM2 > 0 {
		r.MedianB1 = b1.MedianAreaKM2
		r.K3 = 1 - m90.MedianAreaKM2/b1.MedianAreaKM2
	}
	return r
}

// TestADR39_ReductionMatchesProduction, yerel K2/K3 hesabının üretimin
// `sweep.Run` çıktısıyla birebir aynı olduğunu sabitler.
func TestADR39_ReductionMatchesProduction(t *testing.T) {
	aw := buildADR39World(t, adr39Scenarios[0], adr39Seeds[0])
	for _, angular := range []bool{true, false} {
		want := runSweep(t, aw, 1.0, angular)
		got := reductionFromRows(runSweepRows(t, aw, 1.0, angular))
		if got.K2 != want.K2 || got.K3 != want.K3 || got.CoverageM90 != want.CoverageM90 {
			t.Errorf("w_ang=%v: yerel (K1 %.6f K2 %.6f K3 %.6f) ≠ üretim (K1 %.6f K2 %.6f K3 %.6f)",
				angular, got.CoverageM90, got.K2, got.K3,
				want.CoverageM90, want.K2, want.K3)
		}
	}
}

func reportADR39Scenarios(t testing.TB, rows []adr39Row) {
	t.Helper()

	for _, lambda := range adr39Lambdas {
		t.Log("")
		t.Logf("── λ = %.6f · arama genişliği 180° (ADR-36) · %d tohum ──", lambda, len(adr39Seeds))
		t.Log("")
		t.Log("  w_ang  senaryo             olay   K1 (kapsama@90)      K2 (vs B0)       K3 (vs B1)     C90 medyan km²")
		for _, sc := range adr39Scenarios {
			for _, angular := range []bool{true, false} {
				sel := selectADR39(rows, sc.Label, angular, lambda)
				if len(sel) == 0 {
					continue
				}
				k1 := medianOfRows(sel, func(r adr39Row) float64 { return r.K1 })
				k2 := medianOfRows(sel, func(r adr39Row) float64 { return r.K2 })
				k3 := medianOfRows(sel, func(r adr39Row) float64 { return r.K3 })
				k1lo, k1hi := rangeOfRows(sel, func(r adr39Row) float64 { return r.K1 })

				t.Logf("  %-5s  %-18s %5d   %.4f %-9s  %.4f %-6s  %.4f %-6s     %.5f",
					boolLabel(angular), sc.Label, sel[0].NEvents,
					k1, verdictK1(k1)+fmt.Sprintf("[%.3f–%.3f]", k1lo, k1hi),
					k2, verdictAtLeast(k2, k2Min),
					k3, verdictAtLeast(k3, sc.K3Min),
					medianOfRows(sel, func(r adr39Row) float64 { return r.C90 }))
			}
		}
	}
}

func boolLabel(b bool) string {
	if b {
		return "açık"
	}
	return "KAPALI"
}

func verdictK1(v float64) string {
	if v >= k1Min && v <= k1Max {
		return "✓ "
	}
	return "✗ "
}

func verdictAtLeast(v, min float64) string {
	if v >= min {
		return "✓"
	}
	return "✗"
}

func selectADR39(rows []adr39Row, scenario string, angular bool, lambda float64) []adr39Row {
	var out []adr39Row
	for _, r := range rows {
		if r.Scenario == scenario && r.Angular == angular && r.Lambda == lambda {
			out = append(out, r)
		}
	}
	return out
}

func medianOfRows(rows []adr39Row, f func(adr39Row) float64) float64 {
	v := make([]float64, len(rows))
	for i, r := range rows {
		v[i] = f(r)
	}
	return quantile(v, 0.50)
}

func rangeOfRows(rows []adr39Row, f func(adr39Row) float64) (lo, hi float64) {
	if len(rows) == 0 {
		return 0, 0
	}
	lo, hi = f(rows[0]), f(rows[0])
	for _, r := range rows[1:] {
		v := f(r)
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	return lo, hi
}

func writeADR39Scenarios(t testing.TB, rows []adr39Row) {
	t.Helper()
	var csv [][]string
	for _, r := range rows {
		csv = append(csv, []string{
			r.Scenario, strconv.FormatBool(r.Angular), ff(r.Lambda),
			strconv.FormatInt(r.Seed, 10), strconv.Itoa(r.NEvents),
			ff(r.K1), ff(r.K2), ff(r.K3),
			ff(r.Cov50), ff(r.Cov95),
			ff(r.C50), ff(r.C90), ff(r.C95), ff(r.MedB0), ff(r.MedB1),
		})
	}
	writeCSV(t, "adr39_scenarios.csv",
		[]string{"scenario", "include_angular", "lambda", "seed", "n_events",
			"k1_cover90", "k2_vs_b0", "k3_vs_b1", "cover50", "cover95",
			"c50_km2", "c90_km2", "c95_km2", "med_b0_km2", "med_b1_km2"}, csv)
}

// ─── §5 · λ taraması: hedef kuşatılıyor mu ───────────────────────────────────

// adr39SweepLambdas, taranan λ değerleridir.
//
// Uçlar config'in beyan ettiği kalibrasyon aralığıdır ([0,5 , 3,0];
// configs/*.yaml lambda_min/lambda_max). Aralığın DIŞINA çıkılmaz: dışarıda
// bulunan bir λ, üretimin bisection'ının hiçbir zaman döndürmeyeceği bir
// değerdir ve kararı ona dayandırmak yanıltıcı olurdu.
var adr39SweepLambdas = []float64{0.5, 1.0, 1.046875, 1.5, 2.0, 2.5, 3.0}

// TestADR39_LambdaSweep, hedefin [0,5 , 3,0] aralığında kuşatılıp
// kuşatılmadığını iki yapılandırma için ölçer (§5, §7).
func TestADR39_LambdaSweep(t *testing.T) {
	scenarios := adr39Scenarios
	// λ taraması 3 tohumla koşar, senaryo karşılaştırması 5 ile.
	//
	// Buradaki soru bir kesinlik sorusu değil, bir EVET/HAYIR sorusudur:
	// "kapsama@90 eğrisi 0,90'ı kuşatıyor mu?" Kuşatma, tohum gürültüsünden
	// (ölçülen σ ≈ 0,02) çok daha büyük bir farkla belirlenir — kapsama
	// `w_ang` açıkken 0,77–0,83 bandında doyuyor. Tohum sayısını artırmak bu
	// yanıtı değiştirmez, yalnızca 7 λ × 4 senaryo × 2 yapılandırma
	// maliyetini ikiye katlardı.
	seeds := adr39Seeds[:3]
	lambdas := adr39SweepLambdas
	if testing.Short() {
		scenarios, seeds, lambdas = adr39Scenarios[:1], adr39Seeds[:1], []float64{1.0, 3.0}
	}

	started := time.Now()
	type key struct {
		Scenario string
		Angular  bool
		Lambda   float64
	}
	cov := map[key][]float64{}
	area := map[key][]float64{}

	for _, sc := range scenarios {
		for _, seed := range seeds {
			aw := buildADR39World(t, sc, seed)
			for _, lambda := range lambdas {
				for _, angular := range []bool{true, false} {
					red := runSweep(t, aw, lambda, angular)
					k := key{sc.Label, angular, lambda}
					cov[k] = append(cov[k], red.CoverageM90)
					area[k] = append(area[k], red.MedianM90)
				}
			}
		}
	}

	t.Log("")
	t.Log("── λ taraması · hedef kapsama@90 = 0,90 · config aralığı [0,5 , 3,0] ──")
	var csv [][]string
	for _, sc := range scenarios {
		t.Log("")
		t.Logf("  %s", sc.Label)
		t.Log("       λ    w_ang açık: kapsama@90   C90 km²  │  w_ang KAPALI: kapsama@90   C90 km²  │  Δkapsama  Δalan")
		for _, lambda := range lambdas {
			kOn := key{sc.Label, true, lambda}
			kOff := key{sc.Label, false, lambda}
			cOn, cOff := quantile(cov[kOn], 0.50), quantile(cov[kOff], 0.50)
			aOn, aOff := quantile(area[kOn], 0.50), quantile(area[kOff], 0.50)
			ratio := 0.0
			if aOn > 0 {
				ratio = aOff / aOn
			}
			t.Logf("  %6.4f              %.4f %s   %8.5f  │                %.4f %s   %8.5f  │   %+.4f   ×%.2f",
				lambda, cOn, verdictK1(cOn), aOn, cOff, verdictK1(cOff), aOff, cOff-cOn, ratio)
			csv = append(csv, []string{
				sc.Label, ff(lambda), ff(cOn), ff(aOn), ff(cOff), ff(aOff),
				ff(cOff - cOn), ff(ratio), strconv.Itoa(len(cov[kOn])),
			})
		}
		// Hedef kuşatılıyor mu?
		for _, angular := range []bool{true, false} {
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, lambda := range lambdas {
				c := quantile(cov[key{sc.Label, angular, lambda}], 0.50)
				lo, hi = math.Min(lo, c), math.Max(hi, c)
			}
			verdict := "HAYIR — hedef aralığın dışında, bisection tanımsız"
			if lo <= 0.90 && 0.90 <= hi {
				verdict = "EVET — bisection kök bulabilir"
			}
			t.Logf("    w_ang %-6s kapsama aralığı [%.4f, %.4f] · 0,90 kuşatılıyor mu: %s",
				boolLabel(angular), lo, hi, verdict)
		}
	}

	t.Log("")
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))
	writeCSV(t, "adr39_lambda_sweep.csv",
		[]string{"scenario", "lambda", "cover90_angular_on", "c90_km2_angular_on",
			"cover90_angular_off", "c90_km2_angular_off", "delta_cover", "area_ratio_off_over_on",
			"seeds"}, csv)
}

// ─── §4 · konum hatası ve entropi ────────────────────────────────────────────

// TestADR39_ErrorEntropy, iki yapılandırmanın konum hatasını ve entropisini
// ölçer (§4).
//
// Bu iki metrik `sweep.Row`'da yoktur (süpürme alan/kapsama içindir), bu yüzden
// aynı olaylar üzerinde ayrı bir geçişte ölçülür. Seçenekler süpürmedekiyle
// birebir aynıdır.
func TestADR39_ErrorEntropy(t *testing.T) {
	scenarios := adr39Scenarios
	seeds := adr39Seeds
	if testing.Short() {
		scenarios, seeds = adr39Scenarios[:1], adr39Seeds[:1]
	}

	started := time.Now()
	type key struct {
		Scenario string
		Angular  bool
		Lambda   float64
	}
	errs := map[key][]float64{}
	ents := map[key][]float64{}

	for _, sc := range scenarios {
		for _, seed := range seeds {
			aw := buildADR39World(t, sc, seed)
			grid, err := density.NewGrid(aw.Scenario.Analysis.GridResolutionM)
			if err != nil {
				t.Fatalf("NewGrid: %v", err)
			}
			truthOf := map[string]geo.Point{}
			for _, e := range aw.Events {
				truthOf[e.EventID.String()] = e.TruthENU
			}

			for _, lambda := range adr39Lambdas {
				for _, angular := range []bool{true, false} {
					dom, err := density.NewDominance(aw.Analysis, grid, rf.UTHeightM,
						aw.Scenario.Analysis.NeighborMaxCount)
					if err != nil {
						t.Fatalf("NewDominance: %v", err)
					}
					opts := core.Options{
						Config: density.Config{
							RxSensitivityDBm: aw.Scenario.Network.RxSensitivityDBm,
							SigmaNominalDB:   aw.Scenario.Radio.ShadowingSigmaDB,
							Lambda:           lambda, UTHeightM: rf.UTHeightM,
						},
						NeighbourMaxCount: aw.Scenario.Analysis.NeighborMaxCount,
						IncludeAngular:    angular,
						SearchWidthDeg:    aw.Scenario.Analysis.SearchWidthDeg,
						Dominance:         dom,
					}
					k := key{sc.Label, angular, lambda}
					for _, s := range aw.Samples {
						rec := core.Record{EventID: s.EventID, CellID: s.CellID, Technology: aw.Tech}
						if aw.Scenario.TimingAdvance.Enabled {
							rec.TAValue = s.TAValue
						}
						res, err := core.Estimate(rec, aw.Analysis, grid, opts)
						if err != nil {
							continue
						}
						cs, err := core.Contours(res.Mass, grid, []float64{0.90})
						if err != nil || len(cs) == 0 {
							continue
						}
						ents[k] = append(ents[k], entropyOf(res.Mass))
						errs[k] = append(errs[k], geo.Distance(cs[0].Centroid, truthOf[s.EventID.String()]))
					}
				}
			}
		}
	}

	t.Log("")
	t.Log("── konum hatası (M@90 ağırlık merkezi ↔ gerçek konum) ve entropi ──")
	var csv [][]string
	for _, lambda := range adr39Lambdas {
		t.Log("")
		t.Logf("  λ = %.6f", lambda)
		t.Log("  w_ang  senaryo             olay   medyan hata m   p90 hata m   ort. entropi")
		for _, sc := range scenarios {
			for _, angular := range []bool{true, false} {
				k := key{sc.Label, angular, lambda}
				if len(errs[k]) == 0 {
					continue
				}
				t.Logf("  %-5s  %-18s %5d   %11.0f   %10.0f   %12.3f",
					boolLabel(angular), sc.Label, len(errs[k]),
					quantile(errs[k], 0.50), quantile(errs[k], 0.90), mean(ents[k]))
				csv = append(csv, []string{
					sc.Label, strconv.FormatBool(angular), ff(lambda),
					strconv.Itoa(len(errs[k])),
					ff(quantile(errs[k], 0.50)), ff(quantile(errs[k], 0.90)),
					ff(mean(ents[k])),
				})
			}
		}
	}
	t.Log("")
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))
	writeCSV(t, "adr39_error_entropy.csv",
		[]string{"scenario", "include_angular", "lambda", "n_events",
			"median_error_m", "p90_error_m", "mean_entropy"}, csv)
}

// ─── §5 · çapraz yapılandırma geçerliliği (KALİBRASYON DEĞİLDİR) ─────────────

// TestADR39_CrossConfigValidity, `w_ang = false` altında bulunan λ* ve α(2)'nin
// `w_ang = true` modelinde kullanılması hâlinde ne olduğunu ölçer (§5).
//
// # Bu bir kalibrasyon DEĞİLDİR
//
// Burada hiçbir parametre aranmıyor, hiçbir bisection koşmuyor. Bir
// yapılandırmada bulunmuş sabitler diğerine **taşınıyor** ve sonucun ne olduğu
// ölçülüyor. Sonuç iyi çıkarsa bu, λ*'ın `w_ang = true` için kalibre olduğu
// anlamına GELMEZ; yalnızca taşımanın o noktada felaket olmadığı anlamına gelir.
func TestADR39_CrossConfigValidity(t *testing.T) {
	star := lambdaStar(t)
	seeds := valSeeds
	if testing.Short() {
		seeds = valSeeds[:3]
	}

	started := time.Now()
	grid, err := density.NewGrid(50) // configs/urban_ta.yaml
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}

	t.Log("")
	t.Logf("── λ* = %.6f ve α(2) = %.3f'in `w_ang = true` modelinde davranışı ──",
		star.Lambda, prodAlpha().At(2))
	t.Log("")
	t.Log("  Bu tablo bir KALİBRASYON DEĞİLDİR: parametreler `w_ang = false` altında")
	t.Log("  bulundu ve buraya taşındı. Ölçülen şey taşımanın sonucudur.")
	t.Log("")

	var csv [][]string
	for _, angular := range []bool{false, true} {
		val := buildAlphaGroupsInAngular(t, seeds, split.Validation, star.Lambda,
			alphaMaxSubs, prodAlphaWindows, angular)
		byD := groupByD(val)

		d1, d2 := byD[1], byD[2]
		o1 := evaluateAlpha(d1, grid, 1.0)
		o2 := evaluateAlpha(d2, grid, prodAlpha().At(2))
		o2NoCorr := evaluateAlpha(d2, grid, 1.0)

		lo1, hi1 := wilson(float64(o1.CoveredN)/float64(max(o1.TotalN, 1)), o1.TotalN)
		lo2, hi2 := wilson(float64(o2.CoveredN)/float64(max(o2.TotalN, 1)), o2.TotalN)

		t.Logf("  w_ang = %-6s", boolLabel(angular))
		t.Logf("    d = 1 (tek gözlem, α ≡ 1)   grup %4d   kapsama@90 %.4f (%d/%d)  [%.4f, %.4f]  %s  medyan C90 %.5f km²",
			len(d1), o1.Coverage[0.90], o1.CoveredN, o1.TotalN, lo1, hi1, verdictTarget(lo1, hi1), o1.MedC90)
		t.Logf("    d = 2 · α = %.3f            grup %4d   kapsama@90 %.4f (%d/%d)  [%.4f, %.4f]  %s  medyan C90 %.5f km²",
			prodAlpha().At(2), len(d2), o2.Coverage[0.90], o2.CoveredN, o2.TotalN, lo2, hi2, verdictTarget(lo2, hi2), o2.MedC90)
		t.Logf("    d = 2 · düzeltmesiz          grup %4d   kapsama@90 %.4f (%d/%d)                    medyan C90 %.5f km² · dejenere %d",
			len(d2), o2NoCorr.Coverage[0.90], o2NoCorr.CoveredN, o2NoCorr.TotalN,
			o2NoCorr.MedC90, o2NoCorr.Degenerate)
		t.Log("")

		csv = append(csv,
			[]string{strconv.FormatBool(angular), "1", "1.0", strconv.Itoa(len(d1)),
				ff(o1.Coverage[0.90]), ff(lo1), ff(hi1), ff(o1.MedC90), ff(o1.MedError)},
			[]string{strconv.FormatBool(angular), "2", ff(prodAlpha().At(2)), strconv.Itoa(len(d2)),
				ff(o2.Coverage[0.90]), ff(lo2), ff(hi2), ff(o2.MedC90), ff(o2.MedError)},
		)
	}

	t.Logf("  süre: %s", time.Since(started).Round(time.Second))
	writeCSV(t, "adr39_cross_config.csv",
		[]string{"include_angular", "d", "alpha", "groups", "cover90", "ci_lo", "ci_hi",
			"med_c90_km2", "med_error_m"}, csv)
}

func verdictTarget(lo, hi float64) string {
	if lo <= 0.90 && 0.90 <= hi {
		return "0,90 İÇERİDE"
	}
	return "0,90 DIŞARIDA"
}

// buildAlphaGroupsInAngular, grup toplamayı w_ang bayrağıyla birlikte yapar.
//
// `buildAlphaGroupsIn`'in tek farkı `IncludeAngular`'ın parametre olmasıdır;
// diğer her şey (tohum, bölüm, λ, pencere, abone sınırı) aynıdır.
func buildAlphaGroupsInAngular(t testing.TB, seeds []int64, part split.Partition,
	lambda float64, maxSubs int, windows []time.Duration, angular bool) []alphaGroup {
	t.Helper()

	var out []alphaGroup
	for _, seed := range seeds {
		w := buildWorld(t, calibConfig, seed, calibAgents, calibDays)
		cache := newEstimateCacheAt(t, w, lambda, angular)

		groups := map[string][]eventRow{}
		for _, e := range w.Events {
			if e.PartitionKey == part.String() {
				groups[e.PseudoMSISDN] = append(groups[e.PseudoMSISDN], e)
			}
		}
		subs := make([]string, 0, len(groups))
		for k := range groups {
			subs = append(subs, k)
		}
		sort.Strings(subs)

		measured := 0
		for _, sub := range subs {
			if measured >= maxSubs {
				break
			}
			events := groups[sub]
			if len(events) < 2 {
				continue
			}
			measured++
			for _, wd := range windows {
				for _, n := range alphaNValues {
					head, ok := firstWindow(events, wd, n)
					if !ok {
						continue
					}
					if g, ok := makeAlphaGroup(cache, seed, wd.String(), head); ok {
						out = append(out, g)
					}
				}
			}
		}
	}
	return out
}
