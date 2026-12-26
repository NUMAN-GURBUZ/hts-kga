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
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Experiment 0 · B · Birleştirme davranışı ────────────────────────────────
//
// # Bu dosya ÜRETİM KODU DEĞİLDİR
//
// Burada tanımlanan `combine`, Faz 3'te önerilecek `core.Fuse`'un yerine
// geçmez ve geçmemelidir. Deneyin amacı, hangi birleştirme modelinin
// savunulabilir olduğunu **ölçmektir**; o karar verilmeden üretim API'si
// yazılırsa ölçüm, kendi sonucunu doğrulayan bir tören hâline gelir.
//
// # Ölçülen üç varyant
//
//	naive     her olay bağımsız kanıt sayılır      Σ_k log L_k          (üs = N)
//	dedup     ayrık gözlem bir kez sayılır         Σ_{o∈D} log L_o      (üs = d)
//	tempered  naif üs, ölçülen d/N ile temperlenir α·Σ_k log L_k, α=d/N (üs = d)
//
// Üçüncüsü ikincisiyle **aynı toplam üsse** sahiptir ama ağırlığı olaylara
// düzgün dağıtır; ikisi arasındaki fark, tekrarlanan gözlemin ayrık olanlara
// göre göreli ağırlığıdır. İkisini birlikte ölçmek, farkın ölçülebilir olup
// olmadığını gösterir.

// fusionMode, birleştirme varyantıdır.
type fusionMode string

const (
	modeNaive    fusionMode = "naive"
	modeDedup    fusionMode = "dedup"
	modeTempered fusionMode = "tempered"
)

var fusionModes = []fusionMode{modeNaive, modeDedup, modeTempered}

// contourLevels, ölçülen güven seviyeleridir (senaryo config'iyle aynı).
var contourLevels = []float64{0.50, 0.90, 0.95}

// combine, log-uzayında ağırlıklı birleştirme yapar (YALNIZCA DENEY).
//
//	ℓ(p) = Σ_o w_o · log mass_o(p)      p ∈ ∩ supp(mass_o)
//	sonuç = softmax(ℓ)                   log-sum-exp ile normalize
//
// Öncül tekdüze olduğu için normalize kütlelerin çarpımı, ham olabilirliklerin
// çarpımıyla yeniden normalizasyona kadar özdeştir (Faz 3 tasarımı §1) —
// bu yüzden `core.Estimate` çıktısı doğrudan kullanılabilir.
//
// Destek kesişimdir: bir hücre herhangi bir gözlemin bölgesinde yoksa, o
// gözlem oraya sıfır olasılık atamıştır ve çarpım sıfırdır.
func combine(masses []map[geo.Axial]float64, weights []float64) (map[geo.Axial]float64, bool) {
	if len(masses) == 0 || len(masses) != len(weights) {
		return nil, false
	}

	// En küçük haritadan başla: kesişim ondan büyük olamaz.
	smallest := 0
	for i := range masses {
		if len(masses[i]) < len(masses[smallest]) {
			smallest = i
		}
	}

	logs := make(map[geo.Axial]float64, len(masses[smallest]))
	for cell := range masses[smallest] {
		sum := 0.0
		ok := true
		for i, m := range masses {
			v, present := m[cell]
			if !present || !(v > 0) {
				ok = false
				break
			}
			sum += weights[i] * math.Log(v)
		}
		if ok {
			logs[cell] = sum
		}
	}
	if len(logs) == 0 {
		return nil, false // dejenere: kesişim boş ya da her yerde sıfır kütle
	}

	// Kanonik sıra (r, q): log-sum-exp toplamı kayan noktada sıraya duyarlıdır.
	cells := make([]geo.Axial, 0, len(logs))
	for c := range logs {
		cells = append(cells, c)
	}
	sort.Slice(cells, func(i, j int) bool {
		if cells[i].R != cells[j].R {
			return cells[i].R < cells[j].R
		}
		return cells[i].Q < cells[j].Q
	})

	maxLog := math.Inf(-1)
	for _, c := range cells {
		if logs[c] > maxLog {
			maxLog = logs[c]
		}
	}
	if math.IsInf(maxLog, -1) || math.IsNaN(maxLog) {
		return nil, false
	}

	vals := make([]float64, len(cells))
	for i, c := range cells {
		vals[i] = math.Exp(logs[c] - maxLog)
	}
	total := density.KahanSum(vals)
	if !(total > 0) || math.IsInf(total, 0) || math.IsNaN(total) {
		return nil, false
	}

	out := make(map[geo.Axial]float64, len(cells))
	for i, c := range cells {
		out[c] = vals[i] / total
	}
	return out, true
}

// ─── Ölçüm ────────────────────────────────────────────────────────────────────

// fusionRow, tek bir (tohum, abone, N, varyant) ölçümüdür.
type fusionRow struct {
	Seed       int64
	Scenario   string
	Subscriber string // kısaltılmış pseudo_msisdn
	AgentID    int
	Mode       string
	Window     string
	N          int
	Distinct   int
	Alpha      float64
	SpanHours  float64
	Cells      int
	Entropy    float64
	EffAreaKM2 float64
	C50KM2     float64
	C90KM2     float64
	C95KM2     float64
	// Katılımcı kapsaması: N gerçek konumun kaçı kontur içinde.
	Cover50 float64
	Cover90 float64
	Cover95 float64
	// Merkez kapsaması: N konumun ağırlık merkezi kontur içinde mi (0/1).
	CenterIn50 int
	CenterIn90 int
	CenterIn95 int
	// TruthSpreadM, katkı veren gerçek konumların yayılımıdır — posterior
	// bunun altına inerse kapsama YAPISAL olarak düşer.
	TruthSpreadM float64
	ErrorM       float64 // posterior merkezi ↔ gerçek konumların merkezi
	Injected     int     // gruptaki enjekte olay sayısı
	EventIDs     string
}

// estimateCache, gözlem demeti başına kütleyi önbellekler.
//
// `core.Estimate` saf bir fonksiyondur: aynı (CellID, TAValue, Technology) →
// bit düzeyinde aynı harita. Önbellek sonucu değiştirmez, yalnızca deneyi
// koşulabilir kılar.
type estimateCache struct {
	w     *world
	grid  *density.Grid
	opts  core.Options
	tech  ta.Technology
	cache map[observation]map[geo.Axial]float64
	fails map[observation]bool
}

func newEstimateCache(t testing.TB, w *world) *estimateCache {
	return newEstimateCacheAt(t, w, 1.0, true)
}

// newEstimateCacheAt, verilen λ ile önbellek kurar.
func newEstimateCacheAt(t testing.TB, w *world, lambda float64, angular bool) *estimateCache {
	t.Helper()

	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("density.NewGrid: %v", err)
	}
	dom, err := density.NewDominance(w.Analysis, grid, rf.UTHeightM, w.Scenario.Analysis.NeighborMaxCount)
	if err != nil {
		t.Fatalf("density.NewDominance: %v", err)
	}

	var tech ta.Technology
	if w.Scenario.TimingAdvance.Enabled {
		if tech, err = ta.Parse(w.Scenario.TimingAdvance.Technology); err != nil {
			t.Fatalf("ta.Parse: %v", err)
		}
	}

	// Üretimle birebir aynı seçenekler (ADR-36 arama genişliği, ADR-37 harita).
	opts := core.DefaultOptions(density.Config{
		RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
		SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
		Lambda:           lambda,
		UTHeightM:        rf.UTHeightM,
	}, w.Scenario.Analysis.NeighborMaxCount)
	opts.SearchWidthDeg = w.Scenario.Analysis.SearchWidthDeg
	opts.Dominance = dom
	opts.IncludeAngular = angular

	return &estimateCache{
		w: w, grid: grid, opts: opts, tech: tech,
		cache: map[observation]map[geo.Axial]float64{},
		fails: map[observation]bool{},
	}
}

// massFor, gözlem demetinin kütlesini döndürür.
func (c *estimateCache) massFor(o observation) (map[geo.Axial]float64, bool) {
	if m, ok := c.cache[o]; ok {
		return m, true
	}
	if c.fails[o] {
		return nil, false
	}

	rec := core.Record{EventID: uuid.New(), CellID: o.CellID, Technology: c.tech}
	if o.TAValue >= 0 {
		v := o.TAValue
		rec.TAValue = &v
	}
	res, err := core.Estimate(rec, c.w.Analysis, c.grid, c.opts)
	if err != nil {
		// Enjeksiyon kural 1: envanterde olmayan hücre. Beklenen durum.
		c.fails[o] = true
		return nil, false
	}
	c.cache[o] = res.Mass
	return res.Mass, true
}

// measureGroup, bir abonenin ilk N olayı için üç varyantı da ölçer.
func measureGroup(cache *estimateCache, w *world, sub string, head []eventRow,
	window string) []fusionRow {

	n := len(head)

	// Gözlem çokluğu (kanonik sırada: cell, sonra TA).
	order := make([]observation, 0, n)
	mult := map[observation]int{}
	for _, e := range head {
		o := e.observation()
		if _, seen := mult[o]; !seen {
			order = append(order, o)
		}
		mult[o]++
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].CellID != order[j].CellID {
			return order[i].CellID.String() < order[j].CellID.String()
		}
		return order[i].TAValue < order[j].TAValue
	})

	masses := make([]map[geo.Axial]float64, 0, len(order))
	kept := make([]observation, 0, len(order))
	for _, o := range order {
		m, ok := cache.massFor(o)
		if !ok {
			continue // üretilemeyen gözlem (enjeksiyon kural 1)
		}
		masses = append(masses, m)
		kept = append(kept, o)
	}
	if len(masses) == 0 {
		return nil
	}

	d := len(kept)
	usable := 0
	for _, o := range kept {
		usable += mult[o]
	}
	alpha := float64(d) / float64(usable)

	// Gerçek konumlar ve yayılımları (yalnızca ölçüm).
	truths := make([]geo.Point, 0, n)
	injected := 0
	var ids string
	for i, e := range head {
		truths = append(truths, e.TruthENU)
		if e.InjectedRule != nil {
			injected++
		}
		if i < 4 {
			if i > 0 {
				ids += "|"
			}
			ids += e.EventID.String()[:8]
		}
	}
	center := centroidOf(truths)
	spread := spreadOf(truths, center)
	span := head[n-1].Time.Sub(head[0].Time).Hours()

	var out []fusionRow
	for _, mode := range fusionModes {
		weights := make([]float64, d)
		for i, o := range kept {
			switch mode {
			case modeNaive:
				weights[i] = float64(mult[o])
			case modeDedup:
				weights[i] = 1
			case modeTempered:
				weights[i] = alpha * float64(mult[o])
			}
		}

		fused, ok := combine(masses, weights)
		if !ok {
			continue // dejenere; sayımı satır yokluğundan görülür
		}

		contours, err := core.Contours(fused, cache.grid, contourLevels)
		if err != nil {
			continue
		}

		cellArea := cache.grid.CellAreaM2() / 1e6 // km²
		row := fusionRow{
			Seed: w.Seed, Scenario: w.Scenario.Run.Scenario,
			Subscriber: sub[:8], AgentID: head[0].AgentID,
			Mode: string(mode), Window: window, N: n, Distinct: d, Alpha: alpha,
			SpanHours: span, Cells: len(fused),
			Entropy: entropyOf(fused), TruthSpreadM: spread,
			Injected: injected, EventIDs: ids,
		}
		row.EffAreaKM2 = math.Exp(row.Entropy) * cellArea

		for _, c := range contours {
			set := make(map[geo.Axial]struct{}, len(c.Cells))
			for _, cell := range c.Cells {
				set[cell] = struct{}{}
			}
			area := float64(len(c.Cells)) * cellArea

			inside := 0
			for _, p := range truths {
				if _, ok := set[cache.grid.At(p)]; ok {
					inside++
				}
			}
			rate := float64(inside) / float64(len(truths))
			_, centerIn := set[cache.grid.At(center)]

			switch c.Level {
			case 0.50:
				row.C50KM2, row.Cover50, row.CenterIn50 = area, rate, boolToInt(centerIn)
			case 0.90:
				row.C90KM2, row.Cover90, row.CenterIn90 = area, rate, boolToInt(centerIn)
			case 0.95:
				row.C95KM2, row.Cover95, row.CenterIn95 = area, rate, boolToInt(centerIn)
			}
			if c.Level == 0.90 {
				row.ErrorM = geo.Distance(c.Centroid, center)
			}
		}
		out = append(out, row)
	}
	return out
}

// ─── Deney koşumu ─────────────────────────────────────────────────────────────

// fusionSeeds, birleştirme ölçümünün tohumlarıdır (20 tohum).
var fusionSeeds = []int64{
	101, 102, 103, 104, 105, 106, 107, 108, 109, 110,
	111, 112, 113, 114, 115, 116, 117, 118, 119, 120,
}

// maxSubscribersPerSeed, tohum başına ölçülen abone sayısını sınırlar.
//
// Süreyi sınırlar; aboneler kanonik sırada seçildiği için tekrarlanabilirdir.
const maxSubscribersPerSeed = 12

// TestExperiment0_Fusion, Experiment 0'ın B bölümüdür.
//
// İki değişken taranır ve **birbirine bağlı olduğu ölçülür**:
//
//	W  gözlem penceresi — hedefin durağan kalma olasılığını belirler
//	N  olay sayısı      — λ = 10 olay/ajan/gün ile W'ye bağlıdır
//
// Kısa W çok sayıda olay içeremez; büyük N kaçınılmaz olarak uzun W ister ve
// uzun W'de hedef ev↔iş arasında yer değiştirir. Bu gerilim ölçülür.
//
// Hiçbir eşik dayatmaz. Sonuçlar kötü çıkarsa öyle raporlanır.
func TestExperiment0_Fusion(t *testing.T) {
	const (
		configPath = "../../configs/urban_ta.yaml"
		agents     = 40
		days       = 10 // N=32 için ~77 saatlik pencere gerekiyor
	)

	seeds := fusionSeeds
	if testing.Short() {
		seeds = fusionSeeds[:2]
	}

	var rows []fusionRow
	// availability[W][N] = o pencerede N olay bulunabilen abone sayısı
	availability := map[string]map[int]int{}
	// degenerate[W][N][mode] = kesişimi boş çıkan ölçüm sayısı
	degenerate := map[string]map[int]int{}
	for _, wd := range fusionWindows {
		availability[wd.String()] = map[int]int{}
		degenerate[wd.String()] = map[int]int{}
	}

	started := time.Now()
	for _, seed := range seeds {
		w := buildWorld(t, configPath, seed, agents, days)
		cache := newEstimateCache(t, w)

		measured := 0
		for _, sub := range w.subscribers() {
			if measured >= maxSubscribersPerSeed {
				break
			}
			events := w.bySubscriber()[sub]
			if len(events) < 2 {
				continue
			}
			measured++

			for _, wd := range fusionWindows {
				for _, n := range nValues {
					if n < 2 && wd != fusionWindows[0] {
						continue // N=1 pencereden bağımsız; bir kez ölçülür
					}
					head, ok := firstWindow(events, wd, n)
					if !ok {
						continue
					}
					availability[wd.String()][n]++

					got := measureGroup(cache, w, sub, head, wd.String())
					if missing := len(fusionModes) - len(got); missing > 0 {
						degenerate[wd.String()][n] += missing
					}
					rows = append(rows, got...)
				}
			}
		}
	}

	if len(rows) == 0 {
		t.Fatal("hiç ölçüm yapılamadı")
	}

	reportAvailability(t, availability, degenerate)
	report(t, rows, seeds, agents, days, time.Since(started))
	writeFusionOutputs(t, rows, seeds, agents, days)
}

// fusionWindows, taranan gözlem pencereleridir.
//
// Değerler olay yoğunluğundan türetilmiştir (λ = 10 olay/ajan/gün → olaylar
// arası ~2,4 saat): 1 saat tek evre içi, 6 saat bir gece, 24 saat en az bir
// yolculuk, 72 saat çok gün.
var fusionWindows = []time.Duration{
	1 * time.Hour,
	6 * time.Hour,
	24 * time.Hour,
	72 * time.Hour,
}

// firstWindow, W süresi içinde en az n olay barındıran ilk pencereyi döndürür.
//
// Kaydırmalı: her başlangıç indeksi denenir, ilk uyan alınır. Olaylar zaten
// zaman sıralıdır (joinEvents), bu yüzden tarama tek geçiştir.
func firstWindow(events []eventRow, window time.Duration, n int) ([]eventRow, bool) {
	if len(events) < n {
		return nil, false
	}
	for i := 0; i+n <= len(events); i++ {
		if events[i+n-1].Time.Sub(events[i].Time) <= window {
			return events[i : i+n], true
		}
	}
	return nil, false
}

// reportAvailability, (W, N) çiftinin ölçülebilirliğini raporlar.
//
// Bu tablo tek başına bir bulgudur: küçük W ile büyük N **bulunamaz**, çünkü
// olay yoğunluğu buna izin vermez.
func reportAvailability(t testing.TB, availability, degenerate map[string]map[int]int) {
	t.Helper()
	t.Log("")
	t.Log("── (W, N) ölçülebilirliği ve dejenerasyon ──")
	t.Log("  W ile N birbirine bağlıdır: λ = 10 olay/ajan/gün, olaylar arası ~2,4 sa")
	t.Log("")
	t.Log("  pencere      N=2      N=4      N=8     N=16     N=32     (grup / dejenere ölçüm)")
	for _, wd := range fusionWindows {
		line := "  " + padRight(wd.String(), 10)
		for _, n := range nValues {
			if n < 2 {
				continue
			}
			a := availability[wd.String()][n]
			d := degenerate[wd.String()][n]
			line += padLeft(strconv.Itoa(a)+"/"+strconv.Itoa(d), 9)
		}
		t.Log(line)
	}
	t.Log("")
}

func padRight(s string, n int) string {
	for len(s) < n {
		s += " "
	}
	return s
}

func padLeft(s string, n int) string {
	for len(s) < n {
		s = " " + s
	}
	return s
}

// report, sonuçları terminale yazar.
func report(t testing.TB, rows []fusionRow,
	seeds []int64, agents, days int, elapsed time.Duration) {
	t.Helper()

	t.Log("")
	t.Logf("EXPERIMENT 0-B · birleştirme davranışı · %d tohum × %d ajan × %d gün · senaryo A",
		len(seeds), agents, days)
	t.Logf("λ = 1,0 (kalibre edilmemiş) · ızgara 50 m · arama 180° · üç varyantta AYNI")
	t.Log("")

	for _, wd := range fusionWindows {
		win := wd.String()
		if len(filter(rows, string(modeDedup), win, 4)) == 0 &&
			len(filter(rows, string(modeDedup), win, 2)) == 0 {
			continue
		}
		t.Logf("════ pencere W ≤ %s ════", win)
		for _, mode := range fusionModes {
			t.Logf("  ── %s ──", mode)
			t.Log("       N     d      α   grup   C90 km²   C95 km²   kaps@50  kaps@90  kaps@95  merkez@90   hata m   GT yayılım")
			for _, n := range nValues {
				if n < 2 {
					continue
				}
				sel := filter(rows, string(mode), win, n)
				if len(sel) == 0 {
					continue
				}
				t.Logf("    %4d  %4.2f  %5.3f  %5d  %8.5f  %8.5f   %6.3f   %6.3f   %6.3f     %6.3f  %7.0f    %6.1f m",
					n, meanOf(sel, func(r fusionRow) float64 { return float64(r.Distinct) }),
					meanOf(sel, func(r fusionRow) float64 { return r.Alpha }),
					len(sel),
					medianOf(sel, func(r fusionRow) float64 { return r.C90KM2 }),
					medianOf(sel, func(r fusionRow) float64 { return r.C95KM2 }),
					meanOf(sel, func(r fusionRow) float64 { return r.Cover50 }),
					meanOf(sel, func(r fusionRow) float64 { return r.Cover90 }),
					meanOf(sel, func(r fusionRow) float64 { return r.Cover95 }),
					meanOf(sel, func(r fusionRow) float64 { return float64(r.CenterIn90) }),
					medianOf(sel, func(r fusionRow) float64 { return r.ErrorM }),
					medianOf(sel, func(r fusionRow) float64 { return r.TruthSpreadM }))
			}
		}
		t.Log("")
	}

	// N=1 taban çizgisi (pencereden bağımsız)
	base := filter(rows, string(modeDedup), "", 1)
	if len(base) > 0 {
		t.Logf("taban çizgisi N=1 (tek olay, birleştirme yok): C90 %.5f km² · kaps@90 %.3f · hata %.0f m · grup %d",
			medianOf(base, func(r fusionRow) float64 { return r.C90KM2 }),
			meanOf(base, func(r fusionRow) float64 { return r.Cover90 }),
			medianOf(base, func(r fusionRow) float64 { return r.ErrorM }), len(base))
	}
	t.Log("")

	t.Logf("süre: %s · toplam satır: %d", elapsed.Round(time.Second), len(rows))
}

func writeFusionOutputs(t testing.TB, rows []fusionRow, seeds []int64, agents, days int) {
	t.Helper()

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("çıktı dizini: %v", err)
	}
	f, err := os.Create(filepath.Join(outDir, "fusion.csv"))
	if err != nil {
		t.Fatalf("CSV: %v", err)
	}
	defer func() { _ = f.Close() }()

	cw := csv.NewWriter(f)
	_ = cw.Write([]string{
		"seed", "scenario", "subscriber", "agent_id", "mode", "window", "n", "distinct", "alpha",
		"span_hours", "cells", "entropy", "eff_area_km2", "c50_km2", "c90_km2", "c95_km2",
		"cover50", "cover90", "cover95", "center_in50", "center_in90", "center_in95",
		"truth_spread_m", "error_m", "injected", "event_ids",
	})
	for _, r := range rows {
		_ = cw.Write([]string{
			strconv.FormatInt(r.Seed, 10), r.Scenario, r.Subscriber, strconv.Itoa(r.AgentID),
			r.Mode, r.Window, strconv.Itoa(r.N), strconv.Itoa(r.Distinct), ff(r.Alpha),
			ff(r.SpanHours), strconv.Itoa(r.Cells), ff(r.Entropy), ff(r.EffAreaKM2),
			ff(r.C50KM2), ff(r.C90KM2), ff(r.C95KM2),
			ff(r.Cover50), ff(r.Cover90), ff(r.Cover95),
			strconv.Itoa(r.CenterIn50), strconv.Itoa(r.CenterIn90), strconv.Itoa(r.CenterIn95),
			ff(r.TruthSpreadM), ff(r.ErrorM), strconv.Itoa(r.Injected), r.EventIDs,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		t.Fatalf("CSV yazımı: %v", err)
	}

	// Özet JSON — Wilson aralıklarıyla
	type cell struct {
		Mode         string  `json:"mode"`
		Window       string  `json:"window"`
		N            int     `json:"n"`
		Groups       int     `json:"groups"`
		MeanDistinct float64 `json:"mean_distinct"`
		MedC90       float64 `json:"median_c90_km2"`
		MedC95       float64 `json:"median_c95_km2"`
		Cover50      float64 `json:"coverage_50"`
		Cover90      float64 `json:"coverage_90"`
		Cover95      float64 `json:"coverage_95"`
		Cover90Lo    float64 `json:"coverage_90_wilson_lo"`
		Cover90Hi    float64 `json:"coverage_90_wilson_hi"`
		MedError     float64 `json:"median_error_m"`
		MedEntropy   float64 `json:"median_entropy"`
		MedEffArea   float64 `json:"median_eff_area_km2"`
		MedSpread    float64 `json:"median_truth_spread_m"`
	}
	var cells []cell
	for _, mode := range fusionModes {
		for _, wd := range fusionWindows {
			for _, n := range nValues {
				sel := filter(rows, string(mode), wd.String(), n)
				if len(sel) == 0 {
					continue
				}
				cov := meanOf(sel, func(r fusionRow) float64 { return r.Cover90 })
				lo, hi := wilson(cov, len(sel)*n)
				cells = append(cells, cell{
					Mode: string(mode), Window: wd.String(), N: n, Groups: len(sel),
					MeanDistinct: meanOf(sel, func(r fusionRow) float64 { return float64(r.Distinct) }),
					MedC90:       medianOf(sel, func(r fusionRow) float64 { return r.C90KM2 }),
					MedC95:       medianOf(sel, func(r fusionRow) float64 { return r.C95KM2 }),
					Cover50:      meanOf(sel, func(r fusionRow) float64 { return r.Cover50 }),
					Cover90:      cov,
					Cover95:      meanOf(sel, func(r fusionRow) float64 { return r.Cover95 }),
					Cover90Lo:    lo, Cover90Hi: hi,
					MedError:   medianOf(sel, func(r fusionRow) float64 { return r.ErrorM }),
					MedEntropy: medianOf(sel, func(r fusionRow) float64 { return r.Entropy }),
					MedEffArea: medianOf(sel, func(r fusionRow) float64 { return r.EffAreaKM2 }),
					MedSpread:  medianOf(sel, func(r fusionRow) float64 { return r.TruthSpreadM }),
				})
			}
		}
	}

	jf, err := os.Create(filepath.Join(outDir, "fusion.json"))
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	defer func() { _ = jf.Close() }()
	enc := json.NewEncoder(jf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{
		"experiment": "0-B fusion", "config": "configs/urban_ta.yaml",
		"seeds": seeds, "agents": agents, "days": days,
		"lambda": 1.0, "levels": contourLevels,
		"generated_at": time.Now().UTC(), "results": cells,
	}); err != nil {
		t.Fatalf("JSON yazımı: %v", err)
	}
	t.Logf("çıktı: %s/fusion.csv · %s/fusion.json", outDir, outDir)
}

// ─── Yardımcılar ──────────────────────────────────────────────────────────────

func filter(rows []fusionRow, mode, window string, n int) []fusionRow {
	var out []fusionRow
	for _, r := range rows {
		if r.Mode == mode && r.N == n && (window == "" || r.Window == window) {
			out = append(out, r)
		}
	}
	return out
}

func meanOf(rows []fusionRow, f func(fusionRow) float64) float64 {
	if len(rows) == 0 {
		return 0
	}
	var s float64
	for _, r := range rows {
		s += f(r)
	}
	return s / float64(len(rows))
}

func medianOf(rows []fusionRow, f func(fusionRow) float64) float64 {
	v := make([]float64, len(rows))
	for i, r := range rows {
		v[i] = f(r)
	}
	return quantile(v, 0.50)
}

func centroidOf(pts []geo.Point) geo.Point {
	if len(pts) == 0 {
		return geo.Point{}
	}
	var sx, sy float64
	for _, p := range pts {
		sx += p.X
		sy += p.Y
	}
	return geo.Point{X: sx / float64(len(pts)), Y: sy / float64(len(pts))}
}

// spreadOf, noktaların merkeze RMS uzaklığıdır.
func spreadOf(pts []geo.Point, center geo.Point) float64 {
	if len(pts) == 0 {
		return 0
	}
	var s float64
	for _, p := range pts {
		d := geo.Distance(p, center)
		s += d * d
	}
	return math.Sqrt(s / float64(len(pts)))
}

// entropyOf, kütlenin Shannon entropisidir (nats).
func entropyOf(mass map[geo.Axial]float64) float64 {
	var h float64
	for _, p := range mass {
		if p > 0 {
			h -= p * math.Log(p)
		}
	}
	return h
}

// wilson, Wilson %95 güven aralığıdır (validation/integrity ile aynı formül).
func wilson(p float64, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 0
	}
	const z = 1.959963984540054
	nf := float64(n)
	denom := 1 + z*z/nf
	center := (p + z*z/(2*nf)) / denom
	margin := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / denom
	return math.Max(0, center-margin), math.Min(1, center+margin)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
