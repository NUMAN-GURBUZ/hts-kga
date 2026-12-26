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

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Faz 3B · Üretim birleştirme motorunun entegrasyon testi (AC12) ──────────
//
// Deneyin `combine` fonksiyonu ile üretimin `core.Fuse`'u AYNI matematiği
// uygulamalıdır. Bu dosya iki şeyi yapar:
//
//	1. Üretim yolunun deney yoluyla **bit düzeyinde** aynı kütleyi verdiğini
//	   doğrular (aynı gözlemler, aynı α) — modelin üretime aktarılırken
//	   değişmediğinin kanıtı
//	2. Gerçek sentetik ajan dizileriyle N = 1,2,4,8,16 ölçümünü üretim
//	   API'siyle tekrarlar ve Faz 3A-2 sayılarıyla karşılaştırır

// prodAlpha, Faz 3A-2'de ÜRETİM PENCERESİNDE ölçülen α(d) tablosudur.
//
// Kaynak: docs/results/experiment0/alpha_production_window.csv
// (TestPhase3A2_AlphaAtProductionWindow, W = 1 sa, λ* = 1,046875).
//
//	d   kal.grup   α*       yakınsadı   doğ.kapsama@90        Wilson CI    0,90 içinde
//	2       137    0,2650   evet             0,8889        [0,8458, 0,9211]    EVET
//	3        25    0,0201   HAYIR            —  (doğrulamada 0 grup)           —
//	4         5    —        (grup < 25, ölçülemez)
//
// Karşılaştırma için aynı gruplarda düzeltmesiz sonuç (α = 1):
//
//	d = 2   doğ.kapsama 0,7481  [0,6931, 0,7962]   ← belirgin biçimde aşırı keskin
//
// Yani α, uydurulmuş bir yumuşatma katsayısı değildir: onsuz nominal %90
// kontur gerçekte %74,8 kapsıyor, onunla %88,9 kapsıyor ve güven aralığı
// hedefi içeriyor.
//
// # Tabloya YALNIZCA yakınsayan değer alınır
//
// d = 3'te α alt sınıra dayandı ve hedefe ulaşamadı (kal. kapsama 0,75);
// doğrulama kümesinde hiç d = 3 grubu çıkmadı. Yakınsamayan bir α'yı tabloya
// yazmak, ulaşılamayan bir kalibrasyonu kalibre edilmiş göstermek olurdu.
// d ≥ 3 bu yüzden d_max ile kesilir.
//
// # Önceki (havuzlanmış) ölçümün neden kullanılmadığı
//
// İlk α kalibrasyonu grupları W ∈ {1 sa, 6 sa, 24 sa} havuzundan topluyordu
// ve d = 2 için 0,8654 [0,8431, 0,8850] veriyordu — hedefi DIŞLIYOR. Havuzda
// 24 saatlik gruplar vardı; aynı deney o pencerede gerçek konum yayılımını
// 1220 m ölçmüştü, yani tek-konum varsayımı orada zaten geçersizdi.
// Ayrıntı: alpha_window_test.go başlığı ve ADR-40 §Gözlem penceresi.
func prodAlpha() core.AlphaModel {
	return core.AlphaModel{ByDistinct: map[int]float64{2: 0.265}}
}

// prodDMax, Faz 3A-2'nin dejenerasyon ölçümünden gelen sınırdır.
//
//	d = 1  %0,0   dejenere
//	d = 2  %55,4
//	d = 3  %87,6
//	d = 4  %92,3
//	d = 5  %100
//
// Yakınsayan α yalnızca d = 2'de vardır; d_max = 2.
const prodDMax = 2

// prodWindow, Faz 3A-2'nin pencere ölçümünden gelen sınırdır.
//
//	W = 1 sa   kapsama 0,8554 · dejenere %10,7 · GT yayılımı   13,6 m
//	W = 6 sa   kapsama 0,8317 · dejenere %38,6 · GT yayılımı   19,8 m
//	W = 24 sa  kapsama 0,7844 · dejenere %62,8 · GT yayılımı 1220,2 m  ← hedef HAREKET ETTİ
//
// 24 saatte gerçek konumların yayılımı 1,2 km'ye çıkıyor: durağan hedef
// varsayımı o pencerede geçerli değildir.
const prodWindow = time.Hour

// ─── 1. Üretim ⟷ deney eşdeğerliği ───────────────────────────────────────────

// TestProductionFuse_MatchesExperiment, `core.Fuse` ile deneyin `combine`
// fonksiyonunun aynı sonucu verdiğini sınar.
//
// Karşılaştırma **bit düzeyinde değildir** ve olmamalıdır: `combine` her
// zaman log/exp gidiş dönüşü yapar, `core.Fuse` ise d = 1 ve α = 1 durumunda
// onu atlar (N=1 özdeşliği için). Fark yalnızca o kısayoldan gelir ve
// 1e-12'nin altındadır.
func TestProductionFuse_MatchesExperiment(t *testing.T) {
	w := buildWorld(t, calibConfig, calibSeeds[0], calibAgents, calibDays)
	cache := newEstimateCacheAt(t, w, lambdaStar(t).Lambda, calibAngular)

	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	// Pencere burada **kapatılır**: `head` zaten `firstWindow` ile seçilmiştir.
	// İkinci kez süzmek matematiği değil, iki farklı sınır geleneğini
	// karşılaştırırdı — `firstWindow` kapalı aralık (Δt ≤ W), üretimin
	// `applyWindow`'u yarı-açık aralık ([t₀, t₀+W), `pkg/ta` halkalarıyla aynı
	// yön) kullanır. Tam sınırda duran çiftler bu yüzden ayrışır; bu beklenen
	// ve belgeli bir farktır, birleştirme matematiğiyle ilgisi yoktur.
	// Pencere davranışının kendisi TestFuse_WindowFiltering'de sınanır.
	opts := prodOptions(t, w, lambdaStar(t).Lambda)
	opts.Window = 0

	checked, matched := 0, 0
	for _, sub := range w.subscribers() {
		events := w.bySubscriber()[sub]
		head, ok := firstWindow(events, prodWindow, 2)
		if !ok {
			continue
		}

		// Deney yolu
		g, ok := makeAlphaGroup(cache, w.Seed, prodWindow.String(), head)
		if !ok {
			continue
		}
		weights := make([]float64, g.D)
		alpha := prodAlpha().At(g.D)
		for i := range weights {
			weights[i] = alpha
		}
		want, ok := combine(g.Masses, weights)
		if !ok {
			continue
		}

		// Üretim yolu
		got, err := core.Fuse(timedOf(head, w), w.Analysis, grid, opts)
		if err != nil {
			continue
		}
		checked++

		// Karşılaştırma **pozitif destek** üzerinden yapılır.
		//
		// `Estimate` arama bölgesindeki her hücreyi döndürür, sıfır kütleli
		// olanlar dâhil (TA halkası dışında kalanlar). `core.Fuse` d = 1 ve
		// α = 1 durumunda kimlik kısayolunu alır ve o haritayı **olduğu gibi**
		// verir — N=1 özdeşliği (AC1) bunu gerektirir. Deneyin `combine`'ı ise
		// her zaman log uzayına girdiği için sıfırları eler.
		//
		// Yani fark yalnızca sıfırların temsilinden gelir; taşınan olasılık
		// aynıdır. Sıfır olmayan destek ve değerler karşılaştırılır.
		gotPos := map[geo.Axial]float64{}
		for c, v := range got.Mass {
			if v > 0 {
				gotPos[c] = v
			}
		}
		if len(gotPos) != len(want) {
			t.Errorf("abone %s: üretim %d pozitif hücre, deney %d (d=%d/%d N=%d)",
				sub[:8], len(gotPos), len(want), got.DistinctCount, g.D, got.EventCount)
			continue
		}
		maxDiff := 0.0
		for c, v := range want {
			if _, ok := gotPos[c]; !ok {
				t.Errorf("abone %s: hücre %v deneyde var, üretimde yok", sub[:8], c)
				maxDiff = math.Inf(1)
				break
			}
			if d := math.Abs(gotPos[c] - v); d > maxDiff {
				maxDiff = d
			}
		}
		if maxDiff > 1e-12 {
			t.Errorf("abone %s: en büyük fark %.3g (tolerans 1e-12)", sub[:8], maxDiff)
			continue
		}
		matched++

		if checked >= 20 {
			break
		}
	}

	if checked == 0 {
		t.Fatal("karşılaştırılabilir grup bulunamadı")
	}
	t.Logf("%d grup karşılaştırıldı, %d tanesi 1e-12 toleransında eşleşti", checked, matched)
	if matched != checked {
		t.Errorf("%d grup eşleşmedi — üretim yolu deney yolundan ayrışıyor", checked-matched)
	}
}

// prodOptions, üretim birleştirme seçeneklerini kurar.
func prodOptions(t testing.TB, w *world, lambda float64) core.FuseOptions {
	t.Helper()

	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	dom, err := density.NewDominance(w.Analysis, grid, rf.UTHeightM,
		w.Scenario.Analysis.NeighborMaxCount)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}

	opts := core.FuseOptions{
		Options: core.DefaultOptions(density.Config{
			RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
			SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
			Lambda:           lambda,
			UTHeightM:        rf.UTHeightM,
		}, w.Scenario.Analysis.NeighborMaxCount),
		Alpha:       prodAlpha(),
		MaxDistinct: prodDMax,
		DMaxPolicy:  core.DMaxTruncate,
		Window:      prodWindow,
	}
	opts.SearchWidthDeg = w.Scenario.Analysis.SearchWidthDeg
	opts.IncludeAngular = calibAngular
	opts.Dominance = dom
	return opts
}

// timedOf, deney satırlarını üretim kayıtlarına çevirir.
func timedOf(rows []eventRow, w *world) []core.TimedRecord {
	var tech ta.Technology
	if w.Scenario.TimingAdvance.Enabled {
		tech, _ = ta.Parse(w.Scenario.TimingAdvance.Technology)
	}
	out := make([]core.TimedRecord, len(rows))
	for i, e := range rows {
		out[i] = core.TimedRecord{
			Record: core.Record{
				EventID: e.EventID, CellID: e.CellID,
				TAValue: e.TAValue, Technology: tech,
			},
			Time: e.Time,
		}
	}
	return out
}

// ─── 2. N taraması, üretim API'siyle ─────────────────────────────────────────

// prodRow, tek bir (tohum, abone, N) ölçümüdür.
type prodRow struct {
	Seed       int64   `json:"seed"`
	Window     string  `json:"window"`
	Subscriber string  `json:"subscriber"`
	N          int     `json:"n"`
	D          int     `json:"d"`
	Alpha      float64 `json:"alpha"`
	Cells      int     `json:"cells"`
	Truncated  bool    `json:"truncated"`
	C50KM2     float64 `json:"c50_km2"`
	C90KM2     float64 `json:"c90_km2"`
	C95KM2     float64 `json:"c95_km2"`
	Cover50    float64 `json:"cover50"`
	Cover90    float64 `json:"cover90"`
	Cover95    float64 `json:"cover95"`
	ErrorM     float64 `json:"error_m"`
	Entropy    float64 `json:"entropy"`
	SpreadM    float64 `json:"truth_spread_m"`
}

// prodWindows, taramanın pencereleridir.
//
// W = 1 sa üretim önerisidir; 6 sa ve 24 sa yalnızca **ölçülebilirlik**
// göstermek için vardır. Faz 3A-2 bu pencerelerde gerçek konum yayılımını
// 13,6 m → 19,8 m → 1220,2 m olarak ölçtü: 24 saatte hedef artık durağan
// değildir, dolayısıyla oradaki kapsama sayıları modelin başarısı değil,
// varsayımın çöküşüdür.
// prodKey, (pencere, N) çiftidir.
type prodKey struct {
	W string
	N int
}

var prodWindows = []time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour}

// TestProductionFuse_NSweep, üretim motorunu gerçek sentetik ajan dizileriyle
// N = 1,2,4,8,16 için koşturur (AC12).
//
// Pencere de taranır, çünkü N tek başına seçilebilir bir değişken DEĞİLDİR:
// olay yoğunluğu λ = 10 olay/ajan/gün, olaylar arası ~2,4 sa. W = 1 sa'te
// N ≥ 4 diye bir veri yoktur; bu bir eksiklik değil, ölçülen bir kısıttır.
func TestProductionFuse_NSweep(t *testing.T) {
	star := lambdaStar(t)

	seeds := valSeeds
	if testing.Short() {
		seeds = valSeeds[:3]
	}
	ns := []int{1, 2, 4, 8, 16}

	started := time.Now()
	var rows []prodRow
	degenerate := map[prodKey]int{}
	attempted := map[prodKey]int{}

	for _, seed := range seeds {
		w := buildWorld(t, calibConfig, seed, calibAgents, calibDays)
		grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
		if err != nil {
			t.Fatalf("NewGrid: %v", err)
		}
		base := prodOptions(t, w, star.Lambda)
		cellArea := grid.CellAreaM2() / 1e6

		groups := map[string][]eventRow{}
		for _, e := range w.Events {
			if e.PartitionKey == split.Validation.String() {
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
			if measured >= 12 {
				break
			}
			if len(groups[sub]) < 2 {
				continue
			}
			measured++
			events := groups[sub]

			for _, wd := range prodWindows {
				opts := base
				opts.Window = wd

				for _, n := range ns {
					head, ok := firstWindow(events, wd, n)
					if !ok {
						continue
					}
					k := prodKey{wd.String(), n}
					attempted[k]++

					res, err := core.Fuse(timedOf(head, w), w.Analysis, grid, opts)
					if err != nil {
						degenerate[k]++
						continue
					}
					contours, err := core.Contours(res.Mass, grid, contourLevels)
					if err != nil {
						degenerate[k]++
						continue
					}

					truths := make([]geo.Point, 0, len(head))
					for _, e := range head {
						truths = append(truths, e.TruthENU)
					}
					center := centroidOf(truths)

					row := prodRow{
						Seed: seed, Window: wd.String(), Subscriber: sub[:8], N: n,
						D: res.DistinctCount, Alpha: res.Alpha, Cells: res.CellCount,
						Truncated: res.Truncated, Entropy: entropyOf(res.Mass),
						SpreadM: spreadOf(truths, center),
					}
					for _, c := range contours {
						set := make(map[geo.Axial]struct{}, len(c.Cells))
						for _, cell := range c.Cells {
							set[cell] = struct{}{}
						}
						inside := 0
						for _, p := range truths {
							if _, ok := set[grid.At(p)]; ok {
								inside++
							}
						}
						rate := float64(inside) / float64(len(truths))
						area := float64(len(c.Cells)) * cellArea
						switch c.Level {
						case 0.50:
							row.C50KM2, row.Cover50 = area, rate
						case 0.90:
							row.C90KM2, row.Cover90 = area, rate
							row.ErrorM = geo.Distance(c.Centroid, center)
						case 0.95:
							row.C95KM2, row.Cover95 = area, rate
						}
					}
					rows = append(rows, row)
				}
			}
		}
	}

	if len(rows) == 0 {
		t.Fatal("hiç ölçüm yapılamadı")
	}

	t.Logf("ÜRETİM core.Fuse · λ* = %.6f · α(2) = %.3f · d_max = %d · w_ang = %v",
		star.Lambda, prodAlpha().At(2), prodDMax, calibAngular)
	t.Logf("tohum: %d doğrulama tohumu · abone başına ilk pencere · konturlar %v",
		len(seeds), contourLevels)
	t.Log("")
	t.Log("  pencere     N   grup   ort d   ort α   kırp   C50 km²   C90 km²   C95 km²   kaps@50  kaps@90  kaps@95   hata m   entropi   GT yayılım m   dejenere")
	for _, wd := range prodWindows {
		for _, n := range ns {
			sel := selectWN(rows, wd.String(), n)
			k := prodKey{wd.String(), n}
			if len(sel) == 0 {
				if attempted[k] == 0 {
					t.Logf("  %-9s %3d      —  (bu pencerede N = %d dizisi YOK — olay yoğunluğu izin vermiyor)", wd, n, n)
				} else {
					t.Logf("  %-9s %3d      0  (denenen %d, tamamı dejenere)", wd, n, attempted[k])
				}
				continue
			}
			trunc := 0
			for _, r := range sel {
				if r.Truncated {
					trunc++
				}
			}
			degRate := 0.0
			if attempted[k] > 0 {
				degRate = float64(degenerate[k]) / float64(attempted[k])
			}
			t.Logf("  %-9s %3d  %5d   %5.2f   %5.3f  %5d  %8.5f  %8.5f  %8.5f   %6.3f   %6.3f   %6.3f  %7.0f   %7.3f       %8.1f     %5.1f%%",
				wd, n, len(sel),
				meanBy(sel, func(r prodRow) float64 { return float64(r.D) }),
				meanBy(sel, func(r prodRow) float64 { return r.Alpha }), trunc,
				medianBy(sel, func(r prodRow) float64 { return r.C50KM2 }),
				medianBy(sel, func(r prodRow) float64 { return r.C90KM2 }),
				medianBy(sel, func(r prodRow) float64 { return r.C95KM2 }),
				meanBy(sel, func(r prodRow) float64 { return r.Cover50 }),
				meanBy(sel, func(r prodRow) float64 { return r.Cover90 }),
				meanBy(sel, func(r prodRow) float64 { return r.Cover95 }),
				medianBy(sel, func(r prodRow) float64 { return r.ErrorM }),
				meanBy(sel, func(r prodRow) float64 { return r.Entropy }),
				medianBy(sel, func(r prodRow) float64 { return r.SpreadM }),
				100*degRate)
		}
	}
	t.Log("")
	t.Logf("  süre: %s · toplam satır: %d", time.Since(started).Round(time.Second), len(rows))

	// Yapısal denetimler — MOTORUN SÖZLEŞMESİ sınanır, sayısal hedef dayatılmaz.
	// Kapsama hedefi bu testin işi değildir; o Faz 3A-2'de ölçülmüştür ve
	// sonucu ADR-39/ADR-40'ta yazılıdır.
	for _, r := range rows {
		if r.D > prodDMax {
			t.Errorf("d = %d > d_max = %d — sınır uygulanmadı", r.D, prodDMax)
		}
		if r.D == 1 && r.Alpha != 1 {
			t.Errorf("d = 1 için α = %g, tanım gereği 1 olmalı", r.Alpha)
		}
		if r.D > 1 && r.Alpha != prodAlpha().At(r.D) {
			t.Errorf("d = %d için α = %g, tablo %g diyor", r.D, r.Alpha, prodAlpha().At(r.D))
		}
		if r.N == 1 && r.D != 1 {
			t.Errorf("N = 1 iken d = %d — tek kayıttan tek gözlem çıkmalı", r.D)
		}
		if r.C90KM2 < r.C50KM2 || r.C95KM2 < r.C90KM2 {
			t.Errorf("alan sıralaması bozuk: C50 %.5f > C90 %.5f > C95 %.5f",
				r.C50KM2, r.C90KM2, r.C95KM2)
		}
	}

	writeProdOutputs(t, rows, seeds, star.Lambda, degenerate, attempted)
}

func selectWN(rows []prodRow, window string, n int) []prodRow {
	var out []prodRow
	for _, r := range rows {
		if r.N == n && r.Window == window {
			out = append(out, r)
		}
	}
	return out
}

func meanBy(rows []prodRow, f func(prodRow) float64) float64 {
	if len(rows) == 0 {
		return 0
	}
	var s float64
	for _, r := range rows {
		s += f(r)
	}
	return s / float64(len(rows))
}

func medianBy(rows []prodRow, f func(prodRow) float64) float64 {
	v := make([]float64, len(rows))
	for i, r := range rows {
		v[i] = f(r)
	}
	return quantile(v, 0.50)
}

func writeProdOutputs(t testing.TB, rows []prodRow, seeds []int64, lambda float64,
	degenerate, attempted map[prodKey]int) {
	t.Helper()

	var csvRows [][]string
	for _, r := range rows {
		csvRows = append(csvRows, []string{
			strconv.FormatInt(r.Seed, 10), r.Window, r.Subscriber, strconv.Itoa(r.N),
			strconv.Itoa(r.D), ff(r.Alpha), strconv.Itoa(r.Cells),
			strconv.FormatBool(r.Truncated),
			ff(r.C50KM2), ff(r.C90KM2), ff(r.C95KM2),
			ff(r.Cover50), ff(r.Cover90), ff(r.Cover95),
			ff(r.ErrorM), ff(r.Entropy), ff(r.SpreadM),
		})
	}
	writeCSV(t, "production_fusion.csv",
		[]string{"seed", "window", "subscriber", "n", "d", "alpha", "cells", "truncated",
			"c50_km2", "c90_km2", "c95_km2", "cover50", "cover90", "cover95",
			"error_m", "entropy", "truth_spread_m"}, csvRows)

	writeJSON(t, "production_fusion.json", map[string]any{
		"experiment": "3B production fusion", "config": calibConfig,
		"lambda_star": lambda, "alpha": prodAlpha().ByDistinct,
		"d_max": prodDMax, "recommended_window": prodWindow.String(),
		"windows_swept":   durationStrings(prodWindows),
		"include_angular": calibAngular,
		"seeds":           seeds,
		"degenerate":      flattenWN(degenerate), "attempted": flattenWN(attempted),
		"rows": len(rows), "generated_at": time.Now().UTC(),
	})
}

// flattenWN, (pencere, N) haritasını JSON'a yazılabilir hâle getirir.
func flattenWN(m map[prodKey]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k.W+"/N="+strconv.Itoa(k.N)] = v
	}
	return out
}

func durationStrings(ds []time.Duration) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.String()
	}
	return out
}
