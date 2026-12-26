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
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Faz 3A-2 · λ kalibrasyonu ───────────────────────────────────────────────
//
// # λ tam olarak neyi etkiliyor (koddan)
//
// `density.Config.SigmaEffDB() = Lambda · SigmaNominalDB` ([radial.go:57]).
// Bu tek değer iki yerde kullanılır:
//
//	w_rad = Φ( (P_s(p) − RxSens) / σ_eff )        radial.go:91
//	w_nbr = Φ( Δ(p) / (σ_eff · √2) )              dominance/neighbor
//
// Ve **başka hiçbir yerde**. Özellikle TA penceresi (w_TA) geometrik bir
// örtüşme oranıdır ve λ'yı görmez — ADR-25'in "λ kaldıraç sınırı" bulgusu
// tam olarak budur.
//
// İstatistiksel anlamı: λ, analizin gölgeleme belirsizliğine **ne kadar
// güvendiğini** ölçekler. λ büyükse model "gölgeleme çok değişken olabilir"
// der, Φ'ler 0,5'e yaklaşır, kütle düzleşir ve güven bölgesi büyür.
// Fiziksel anlamı: analizin varsaydığı σ, simülatörün gerçekten kullandığı
// (LOS/NLOS'a bağlı, TR 38.901) σ'dan farklıdır ve λ bu bilgi asimetrisini
// tek bir skalerle kapatır (ADR-02, ADR-19).
//
// # Kalibrasyon / doğrulama ayrımı — İKİ KATMANLI
//
//	tohum düzeyi   λ* calibSeeds üzerinde aranır, valSeeds'te doğrulanır
//	olay düzeyi    pkg/split'in ürettiği partition_key kullanılır:
//	               arama 'C' kümesinde, doğrulama 'V' kümesinde
//
// İkisi birden uygulanır. Üretimdeki ayrım yalnızca olay düzeyindedir
// (ADR-14); tohum düzeyindeki ikinci katman, λ*'ın tek bir şebeke
// gerçekleşmesine aşırı uymadığını göstermek için eklenmiştir.

const (
	calibConfig = "../../configs/urban_ta.yaml"
	calibAgents = 40
	calibDays   = 10
)

// calibSeeds, λ*'ın ARANDIĞI tohumlardır.
var calibSeeds = []int64{201, 202, 203, 204, 205, 206, 207, 208, 209, 210, 211, 212, 213, 214, 215}

// valSeeds, λ*'ın DOĞRULANDIĞI tohumlardır — calibSeeds ile kesişmez.
var valSeeds = []int64{
	301, 302, 303, 304, 305, 306, 307, 308, 309, 310,
	311, 312, 313, 314, 315, 316, 317, 318, 319, 320,
	321, 322, 323, 324, 325, 326, 327, 328, 329, 330,
}

// eventsPerSeed, tohum başına ölçülen olay sayısıdır.
//
// 15 tohum × 200 olay = 3.000 gözlem → kapsama standart hatası
// √(0,9·0,1/3000) ≈ 0,0055. Config toleransı 0,005 ile aynı mertebe;
// daha küçük bir örneklem bisection'ı gürültüye kalibre ederdi.
const eventsPerSeed = 200

// ─── Değerlendirici ───────────────────────────────────────────────────────────

// evalWorld, tek bir tohumun λ'dan bağımsız hazırlığıdır.
//
// Izgara ve baskınlık haritası λ'ya bağlı DEĞİLDİR (ADR-37), bu yüzden
// bisection'ın 12 iterasyonu boyunca yeniden kurulmaz.
type evalWorld struct {
	w    *world
	grid *density.Grid
	dom  *density.Dominance
	tech ta.Technology
	// events, bu tohumdan seçilmiş ölçüm olaylarıdır.
	events []eventRow
}

// prepare, bir tohumu ölçüme hazırlar ve istenen bölümün olaylarını seçer.
func prepare(t testing.TB, seed int64, part split.Partition) *evalWorld {
	t.Helper()

	w := buildWorld(t, calibConfig, seed, calibAgents, calibDays)

	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	dom, err := density.NewDominance(w.Analysis, grid, rf.UTHeightM,
		w.Scenario.Analysis.NeighborMaxCount)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}

	var tech ta.Technology
	if w.Scenario.TimingAdvance.Enabled {
		if tech, err = ta.Parse(w.Scenario.TimingAdvance.Technology); err != nil {
			t.Fatalf("ta.Parse: %v", err)
		}
	}

	// Olay düzeyinde bölüm süzgeci — üretimin kendi mekanizması (pkg/split).
	var pool []eventRow
	for _, e := range w.Events {
		if e.PartitionKey == part.String() {
			pool = append(pool, e)
		}
	}

	// Deterministik seyreltme (ADR-14, sampling.ExactSample).
	ids := make([]uuid.UUID, len(pool))
	for i, e := range pool {
		ids[i] = e.EventID
	}
	keep := map[uuid.UUID]struct{}{}
	for _, id := range sampling.ExactSample(ids, eventsPerSeed, seed) {
		keep[id] = struct{}{}
	}
	var chosen []eventRow
	for _, e := range pool {
		if _, ok := keep[e.EventID]; ok {
			chosen = append(chosen, e)
		}
	}

	return &evalWorld{w: w, grid: grid, dom: dom, tech: tech, events: chosen}
}

// optionsAt, verilen λ için üretimle birebir aynı motor seçeneklerini kurar.
func (e *evalWorld) optionsAt(lambda float64, angular bool) core.Options {
	opts := core.DefaultOptions(density.Config{
		RxSensitivityDBm: e.w.Scenario.Network.RxSensitivityDBm,
		SigmaNominalDB:   e.w.Scenario.Radio.ShadowingSigmaDB,
		Lambda:           lambda,
		UTHeightM:        rf.UTHeightM,
	}, e.w.Scenario.Analysis.NeighborMaxCount)
	opts.SearchWidthDeg = e.w.Scenario.Analysis.SearchWidthDeg
	opts.Dominance = e.dom
	opts.IncludeAngular = angular
	return opts
}

// levelStat, tek bir güven seviyesinin toplulaştırılmış ölçümüdür.
type levelStat struct {
	Level    float64
	Covered  int
	Total    int
	Areas    []float64
	Errors   []float64
	Entropy  []float64
	EffAreas []float64
}

func (s levelStat) coverage() float64 {
	if s.Total == 0 {
		return 0
	}
	return float64(s.Covered) / float64(s.Total)
}

// measureLevels, verilen λ'da tüm seviyeleri tek geçişte ölçer.
//
// `core.Contours` birden çok seviyeyi tek sıralamayla üretir; 11 seviye
// ölçmek 1 seviye ölçmekten belirgin biçimde pahalı değildir.
func measureLevels(worlds []*evalWorld, lambda float64, levels []float64,
	angular bool) map[float64]*levelStat {
	out := map[float64]*levelStat{}
	for _, l := range levels {
		out[l] = &levelStat{Level: l}
	}

	for _, ew := range worlds {
		opts := ew.optionsAt(lambda, angular)
		cellArea := ew.grid.CellAreaM2() / 1e6

		for _, e := range ew.events {
			rec := core.Record{EventID: e.EventID, CellID: e.CellID,
				TAValue: e.TAValue, Technology: ew.tech}

			res, err := core.Estimate(rec, ew.w.Analysis, ew.grid, opts)
			if err != nil {
				continue // enjeksiyon kural 1: envanterde olmayan hücre
			}
			contours, err := core.Contours(res.Mass, ew.grid, levels)
			if err != nil {
				continue
			}
			target := ew.grid.At(e.TruthENU)
			h := entropyOf(res.Mass)

			for _, c := range contours {
				s := out[c.Level]
				s.Total++
				s.Areas = append(s.Areas, float64(len(c.Cells))*cellArea)
				s.Errors = append(s.Errors, geo.Distance(c.Centroid, e.TruthENU))
				s.Entropy = append(s.Entropy, h)
				s.EffAreas = append(s.EffAreas, math.Exp(h)*cellArea)
				for _, cell := range c.Cells {
					if cell == target {
						s.Covered++
						break
					}
				}
			}
		}
	}
	return out
}

// ─── bisect aynası ────────────────────────────────────────────────────────────

// bisectResult, aynalanmış bisection'ın çıktısıdır.
type bisectResult struct {
	Param      float64
	Coverage   float64
	Target     float64
	Converged  bool
	Iterations int
	Trace      []struct{ Param, Coverage float64 }
}

// bisectMirror, `internal/validation/calibration.bisect`'in BİREBİR aynasıdır.
//
// # Neden ayna
//
// Üretimdeki `bisect` dışa açılmamıştır (küçük harfle başlar) ve
// `calibration.Runner` bir PostgreSQL bağlantısı ister. Deney altyapısız
// koşmak zorunda olduğu için algoritma buraya kopyalanmıştır — **yeni bir
// kalibrasyon algoritması yazılmamıştır**.
//
// Aynanın üretimle özdeş olan yanları:
//   - orta nokta kuralı  lambda = (lo + hi) / 2
//   - yakınsama testi    |coverage − target| < tolerance
//   - daraltma yönü      coverage < target → lo = lambda
//   - yakınsamama davranışı: hata DÖNMEZ, son aralık ortası alınır,
//     Converged=false işaretlenir ve izleme korunur (ADR-25)
//
// Tek fark `increasing` bayrağıdır: α kalibrasyonunda kapsama **azalan**
// bir fonksiyondur ve daraltma yönü ters çevrilmelidir. λ için increasing
// = true'dur ve o hâlde ayna üretimle birebir aynı kodu koşturur.
//
// TestBisectMirror_MatchesKnownRoots, aynayı analitik kökleri bilinen
// eğrilerle sınar.
func bisectMirror(eval func(float64) (float64, error),
	lo, hi, target, tolerance float64, maxIterations int, increasing bool,
	onIter func(int, float64, float64)) (bisectResult, error) {

	res := bisectResult{Target: target}
	switch {
	case !(lo < hi):
		return res, fmt.Errorf("kalibrasyon: aralık geçersiz [%g, %g]", lo, hi)
	case !(target > 0 && target < 1):
		return res, fmt.Errorf("kalibrasyon: hedef (0,1) olmalı (%g)", target)
	case !(tolerance > 0):
		return res, fmt.Errorf("kalibrasyon: tolerans pozitif olmalı (%g)", tolerance)
	case maxIterations <= 0:
		return res, fmt.Errorf("kalibrasyon: iterasyon sınırı pozitif olmalı (%d)", maxIterations)
	}

	for i := 0; i < maxIterations; i++ {
		mid := (lo + hi) / 2
		cov, err := eval(mid)
		if err != nil {
			return res, err
		}
		res.Iterations = i + 1
		res.Trace = append(res.Trace, struct{ Param, Coverage float64 }{mid, cov})
		if onIter != nil {
			onIter(i+1, mid, cov)
		}

		if math.Abs(cov-target) < tolerance {
			res.Param, res.Coverage, res.Converged = mid, cov, true
			return res, nil
		}
		below := cov < target
		if !increasing {
			below = !below
		}
		if below {
			lo = mid
		} else {
			hi = mid
		}
	}

	res.Param = (lo + hi) / 2
	cov, err := eval(res.Param)
	if err != nil {
		return res, err
	}
	res.Coverage = cov
	res.Trace = append(res.Trace, struct{ Param, Coverage float64 }{res.Param, cov})
	return res, nil
}

// TestBisectMirror_MatchesKnownRoots, aynanın doğruluğunu analitik köklerle
// sınar — üretimdeki `TestPBT_BisectionOnMonotoneCurves` ile aynı fikir.
func TestBisectMirror_MatchesKnownRoots(t *testing.T) {
	cases := []struct {
		name       string
		f          func(float64) float64
		lo, hi     float64
		target     float64
		want       float64
		increasing bool
	}{
		{"artan doğrusal", func(x float64) float64 { return x / 4 }, 0.5, 3.0, 0.5, 2.0, true},
		{"artan karekök", math.Sqrt, 0.5, 3.0, 0.9, 0.81, true},
		{"azalan doğrusal", func(x float64) float64 { return 1 - x }, 0.0, 1.0, 0.9, 0.1, false},
		{"azalan üstel", func(x float64) float64 { return math.Exp(-x) }, 0.0, 1.0, 0.9,
			-math.Log(0.9), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bisectMirror(func(x float64) (float64, error) { return tc.f(x), nil },
				tc.lo, tc.hi, tc.target, 1e-9, 60, tc.increasing, nil)
			if err != nil {
				t.Fatalf("bisectMirror: %v", err)
			}
			if !got.Converged {
				t.Fatalf("yakınsamadı: param=%g kapsama=%g", got.Param, got.Coverage)
			}
			if math.Abs(got.Param-tc.want) > 1e-6 {
				t.Errorf("kök %.9f, beklenen %.9f", got.Param, tc.want)
			}
		})
	}
}

// ─── λ taraması (KAPI) ────────────────────────────────────────────────────────

// lambdaSweep, config'in λ aralığında kapsamayı tarar.
//
// Bisection'dan ÖNCE koşar ve tek bir soruyu yanıtlar: hedef (%90) aralığın
// içinde kuşatılıyor mu? Kuşatılmıyorsa λ* bulunamaz ve α kalibrasyonuna
// geçilmemelidir (prompt §8).
var sweepLambdas = []float64{0.5, 1.0, 1.5, 2.0, 2.5, 3.0}

func TestPhase3A2_LambdaSweep(t *testing.T) {
	seeds := calibSeeds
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

	t.Logf("λ TARAMASI · %d tohum ('C' kümesi) · %d olay · ızgara %.0f m · arama %.0f°",
		len(seeds), events, worlds[0].w.Scenario.Analysis.GridResolutionM,
		worlds[0].w.Scenario.Analysis.SearchWidthDeg)
	t.Log("")
	t.Log("      λ   σ_eff dB   kapsama@50  kapsama@90  kapsama@95   C90 medyan km²")

	type sweepPoint struct {
		Lambda float64 `json:"lambda"`
		Sigma  float64 `json:"sigma_eff_db"`
		Cov50  float64 `json:"coverage_50"`
		Cov90  float64 `json:"coverage_90"`
		Cov95  float64 `json:"coverage_95"`
		C90    float64 `json:"median_c90_km2"`
	}
	var points []sweepPoint

	for _, lambda := range sweepLambdas {
		stats := measureLevels(worlds, lambda, contourLevels, true)
		p := sweepPoint{
			Lambda: lambda, Sigma: lambda * worlds[0].w.Scenario.Radio.ShadowingSigmaDB,
			Cov50: stats[0.50].coverage(), Cov90: stats[0.90].coverage(),
			Cov95: stats[0.95].coverage(), C90: quantile(stats[0.90].Areas, 0.50),
		}
		points = append(points, p)
		t.Logf("  %5.2f     %6.1f      %6.4f      %6.4f      %6.4f       %10.5f",
			p.Lambda, p.Sigma, p.Cov50, p.Cov90, p.Cov95, p.C90)
	}

	lo, hi := points[0].Cov90, points[len(points)-1].Cov90
	bracketed := lo <= targetCoverage && targetCoverage <= hi
	t.Log("")
	t.Logf("  hedef %.2f · coverage(λ=%.1f)=%.4f · coverage(λ=%.1f)=%.4f · KUŞATILDI: %v",
		targetCoverage, sweepLambdas[0], lo, sweepLambdas[len(sweepLambdas)-1], hi, bracketed)
	if !bracketed {
		side := "üstünde"
		if targetCoverage < lo {
			side = "altında"
		}
		t.Logf("  ⚠ hedef λ aralığının %s — λ* uç değere dayanır (ADR-25). "+
			"α kalibrasyonuna GEÇİLMEMELİDİR.", side)
	}
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))

	writeJSON(t, "lambda_sweep.json", map[string]any{
		"experiment": "3A-2 lambda sweep", "config": calibConfig,
		"seeds": seeds, "agents": calibAgents, "days": calibDays,
		"events_per_seed": eventsPerSeed, "partition": "C",
		"target": targetCoverage, "bracketed": bracketed,
		"points": points, "generated_at": time.Now().UTC(),
	})
}

// targetCoverage ve λ sınırları senaryo config'inden gelir; burada sabit
// tutulmalarının nedeni deneyin config'i değiştirmemesidir.
const (
	targetCoverage = 0.90
	lambdaMin      = 0.5
	lambdaMax      = 3.0
	lambdaTol      = 0.005
	lambdaMaxIter  = 12
)

// ─── Yardımcı ─────────────────────────────────────────────────────────────────

// skipEvidence, -short modunda kanıt dosyası yazılmasını engeller.
//
// # Neden gerekli
//
// `go test ./... -short` bu paketi az tohumla koşturur. Koruma olmadan
// docs/results/experiment0/ altındaki dosyalar SESSİZCE 2–3 tohumluk
// sürümlerle değiştirilir; sonra ADR'ler ve rapor 15/30 tohumluk sayıları
// gösterirken dosyalar başka bir şey söyler. Bu, tekrarlanabilirliği
// (K10 disiplini) doğrudan bozar.
//
// Kanıt dosyaları yalnızca tam koşuda üretilir.
func skipEvidence(t testing.TB, name string) bool {
	t.Helper()
	if testing.Short() {
		t.Logf("  çıktı ATLANDI (-short): %s — kanıt dosyaları yalnızca tam koşuda yazılır", name)
		return true
	}
	return false
}

func writeJSON(t testing.TB, name string, v any) {
	t.Helper()
	if skipEvidence(t, name) {
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("çıktı dizini: %v", err)
	}
	f, err := os.Create(filepath.Join(outDir, name))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	defer func() { _ = f.Close() }()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		t.Fatalf("%s yazımı: %v", name, err)
	}
	t.Logf("  çıktı: %s/%s", outDir, name)
}

func writeCSV(t testing.TB, name string, header []string, rows [][]string) {
	t.Helper()
	if skipEvidence(t, name) {
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("çıktı dizini: %v", err)
	}
	f, err := os.Create(filepath.Join(outDir, name))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	defer func() { _ = f.Close() }()
	cw := csv.NewWriter(f)
	_ = cw.Write(header)
	for _, r := range rows {
		_ = cw.Write(r)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		t.Fatalf("%s yazımı: %v", name, err)
	}
	t.Logf("  çıktı: %s/%s", outDir, name)
}

var _ = context.Background
var _ = strconv.Itoa
