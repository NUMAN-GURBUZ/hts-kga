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
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ─── Experiment 0 · A · Olaylar arası bağımlılık ─────────────────────────────
//
// Ölçülen soru: aynı aboneye ait iki HTS kaydı ne kadar bağımsız bilgi taşır?
//
// Ölçüm üç düzeyde yapılır ve üçü de MEVCUT alanlardan türetilir — yeni bir
// bilimsel değişken uydurulmaz:
//
//	gözlem düzeyi   (cell_id, ta_value) demeti aynı mı — core.Estimate'in
//	                gerçekten baktığı tek şey budur
//	fiziksel düzey  gölgeleme S ve LOS aynı mı — radio.ShadowingField'dan
//	                DOĞRUDAN hesaplanır, çıkarım yapılmaz
//	uzamsal düzey   iki gerçek konum arasındaki mesafe (ground truth)
//
// Sonuçlar Δt kovalarına ayrılır; pencere genişliği W'nin serbest bir
// parametre olduğu ve sonucu ne kadar etkilediği böyle görünür olur.

// windowBuckets, Δt kovalarıdır.
//
// Değerler keyfi değil, mevcut olay yoğunluğundan türetilmiştir:
// λ = 10 olay/ajan/gün → olaylar arası ortalama ~2,4 saat. Kovalar bu ölçeğin
// altını, çevresini ve üstünü tarar.
var windowBuckets = []time.Duration{
	15 * time.Minute, // tek tick grubu — ajan kesinlikle aynı evrede
	1 * time.Hour,    // ortalama olaylar arası sürenin altı
	6 * time.Hour,    // bir gece ya da bir iş günü
	24 * time.Hour,   // tam gün — en az bir yolculuk içerir
	72 * time.Hour,   // çok gün — N=32'ye ulaşmak için gereken ölçek
}

// pairStat, tek bir Δt kovasının toplulaştırılmış çift istatistiğidir.
type pairStat struct {
	WindowLabel  string  `json:"window"`
	WindowS      float64 `json:"window_s"`
	Pairs        int     `json:"pairs"`
	SameCell     int     `json:"same_cell"`
	SameSite     int     `json:"same_site"`
	SameObs      int     `json:"same_observation"`
	SameShadow   int     `json:"same_shadowing"`
	SameLOS      int     `json:"same_los"`
	TADeltaZero  int     `json:"ta_delta_zero"`
	SumDistM     float64 `json:"-"`
	SumAbsTA     float64 `json:"-"`
	SumAbsShadow float64 `json:"-"`
	DistSamples  []float64
}

func (p pairStat) rate(n int) float64 {
	if p.Pairs == 0 {
		return 0
	}
	return float64(n) / float64(p.Pairs)
}

// depRow, CSV satırıdır.
type depRow struct {
	Seed         int64
	Scenario     string
	Window       string
	Pairs        int
	SameCellRate float64
	SameSiteRate float64
	SameObsRate  float64
	SameShadow   float64
	SameLOSRate  float64
	TAZeroRate   float64
	MedianDistM  float64
	P90DistM     float64
	MeanAbsTA    float64
	MeanAbsShDB  float64
}

// measureDependency, bir koşuda abone içi çiftleri Δt kovalarına dağıtır.
//
// Her abone için ardışık olay çiftleri (i, j>i) taranır; çift, Δt'yi aşmayan
// en küçük kovaya yazılır. Böylece kovalar iç içedir ve "W ≤ X" anlamına gelir.
func measureDependency(t testing.TB, w *world) map[string]*pairStat {
	t.Helper()

	stats := make(map[string]*pairStat, len(windowBuckets))
	for _, d := range windowBuckets {
		stats[d.String()] = &pairStat{WindowLabel: d.String(), WindowS: d.Seconds()}
	}

	for _, sub := range w.subscribers() {
		events := w.bySubscriber()[sub]
		for i := 0; i < len(events); i++ {
			for j := i + 1; j < len(events); j++ {
				dt := events[j].Time.Sub(events[i].Time)
				if dt > windowBuckets[len(windowBuckets)-1] {
					break // sıralı; sonraki çiftler daha da uzak
				}
				a, b := events[i], events[j]

				for _, bucket := range windowBuckets {
					if dt > bucket {
						continue
					}
					s := stats[bucket.String()]
					s.Pairs++

					if a.CellID == b.CellID {
						s.SameCell++
					}
					if srcA, okA := w.siteOf[a.CellID]; okA {
						if srcB, okB := w.siteOf[b.CellID]; okB && srcA.Key == srcB.Key {
							s.SameSite++
						}
					}
					if a.observation() == b.observation() {
						s.SameObs++
					}
					if a.TAOrMinusOne() == b.TAOrMinusOne() {
						s.TADeltaZero++
					}
					s.SumAbsTA += math.Abs(float64(a.TAOrMinusOne() - b.TAOrMinusOne()))

					dist := geo.Distance(a.TruthENU, b.TruthENU)
					s.SumDistM += dist
					s.DistSamples = append(s.DistSamples, dist)

					// Gölgeleme karşılaştırması: iki gerçek konumun, A'nın
					// serving SİTESİNE göre gördüğü ortam. Aynı site referans
					// alınır, yoksa iki farklı site karşılaştırılmış olurdu.
					if src, ok := w.siteOf[a.CellID]; ok {
						envA := w.Field.EnvironmentAt(src, a.TruthENU)
						envB := w.Field.EnvironmentAt(src, b.TruthENU)
						if envA.ShadowingDB == envB.ShadowingDB {
							s.SameShadow++
						}
						if envA.LOS == envB.LOS {
							s.SameLOS++
						}
						s.SumAbsShadow += math.Abs(envA.ShadowingDB - envB.ShadowingDB)
					}
				}
			}
		}
	}
	return stats
}

// distinctProfile, N olayda kaç ayrık gözlem bulunduğunu ölçer.
//
// Bu, deneyin **en kritik tek sayısıdır**: naif çarpımın üsteli N iken,
// bilgi taşıyan gerçek üs d'dir. d ≈ 1 ise N kayıt bir kayıt kadar bilgi
// taşıyor demektir.
type distinctProfile struct {
	N            int     `json:"n"`
	Subscribers  int     `json:"subscribers"`
	MeanDistinct float64 `json:"mean_distinct"`
	MedDistinct  float64 `json:"median_distinct"`
	P90Distinct  float64 `json:"p90_distinct"`
	MinDistinct  int     `json:"min_distinct"`
	MaxDistinct  int     `json:"max_distinct"`
	MeanSpanH    float64 `json:"mean_span_hours"`
	// FractionOne, d = 1 olan abone oranıdır — "hiç yeni bilgi yok" payı.
	FractionOne float64 `json:"fraction_d_equals_1"`
}

// nValues, taranan olay sayılarıdır.
var nValues = []int{1, 2, 4, 8, 16, 32}

// measureDistinct, abone başına ilk N olayda ayrık gözlem sayısını ölçer.
//
// Pencere sabitlenmez: N değişken, kapsanan süre **ölçülür**. Böylece W'nin
// serbest parametre olduğu gizlenmez — hangi N'in hangi süreye karşılık
// geldiği raporlanır.
func measureDistinct(w *world) []distinctProfile {
	out := make([]distinctProfile, 0, len(nValues))

	for _, n := range nValues {
		var counts []float64
		var spans []float64
		ones := 0

		for _, sub := range w.subscribers() {
			events := w.bySubscriber()[sub]
			if len(events) < n {
				continue
			}
			head := events[:n]
			seen := make(map[observation]struct{}, n)
			for _, e := range head {
				seen[e.observation()] = struct{}{}
			}
			counts = append(counts, float64(len(seen)))
			spans = append(spans, head[n-1].Time.Sub(head[0].Time).Hours())
			if len(seen) == 1 {
				ones++
			}
		}
		if len(counts) == 0 {
			continue
		}

		p := distinctProfile{
			N: n, Subscribers: len(counts),
			MeanDistinct: mean(counts), MedDistinct: quantile(counts, 0.50),
			P90Distinct: quantile(counts, 0.90),
			MinDistinct: int(minOf(counts)), MaxDistinct: int(maxOf(counts)),
			MeanSpanH:   mean(spans),
			FractionOne: float64(ones) / float64(len(counts)),
		}
		out = append(out, p)
	}
	return out
}

// ─── Deney koşumu ─────────────────────────────────────────────────────────────

// depSeeds, bağımlılık ölçümünün tohumlarıdır.
var depSeeds = []int64{
	11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
	21, 22, 23, 24, 25, 26, 27, 28, 29, 30,
	31, 32, 33, 34, 35, 36, 37, 38, 39, 40,
}

// TestExperiment0_Dependency, Experiment 0'ın A bölümüdür.
//
// Hiçbir eşik dayatmaz: ölçer ve raporlar. Tek "başarısızlık" koşulu, ölçümün
// yapılamamasıdır (yetersiz veri).
func TestExperiment0_Dependency(t *testing.T) {
	const (
		configPath = "../../configs/urban_ta.yaml"
		agents     = 40
		days       = 7
	)

	seeds := depSeeds
	if testing.Short() {
		seeds = depSeeds[:3]
	}

	var (
		rows      []depRow
		distinct  = map[int][]distinctProfile{}
		aggregate = map[string]*pairStat{}
	)
	for _, d := range windowBuckets {
		aggregate[d.String()] = &pairStat{WindowLabel: d.String(), WindowS: d.Seconds()}
	}

	started := time.Now()
	for _, seed := range seeds {
		w := buildWorld(t, configPath, seed, agents, days)

		stats := measureDependency(t, w)
		for _, d := range windowBuckets {
			s := stats[d.String()]
			if s.Pairs == 0 {
				continue
			}
			rows = append(rows, depRow{
				Seed: seed, Scenario: w.Scenario.Run.Scenario, Window: s.WindowLabel,
				Pairs:        s.Pairs,
				SameCellRate: s.rate(s.SameCell),
				SameSiteRate: s.rate(s.SameSite),
				SameObsRate:  s.rate(s.SameObs),
				SameShadow:   s.rate(s.SameShadow),
				SameLOSRate:  s.rate(s.SameLOS),
				TAZeroRate:   s.rate(s.TADeltaZero),
				MedianDistM:  quantile(s.DistSamples, 0.50),
				P90DistM:     quantile(s.DistSamples, 0.90),
				MeanAbsTA:    s.SumAbsTA / float64(s.Pairs),
				MeanAbsShDB:  s.SumAbsShadow / float64(s.Pairs),
			})

			a := aggregate[d.String()]
			a.Pairs += s.Pairs
			a.SameCell += s.SameCell
			a.SameSite += s.SameSite
			a.SameObs += s.SameObs
			a.SameShadow += s.SameShadow
			a.SameLOS += s.SameLOS
			a.TADeltaZero += s.TADeltaZero
			a.SumAbsTA += s.SumAbsTA
			a.SumAbsShadow += s.SumAbsShadow
			a.DistSamples = append(a.DistSamples, s.DistSamples...)
		}

		for _, p := range measureDistinct(w) {
			distinct[p.N] = append(distinct[p.N], p)
		}
	}

	// ── Rapor: Δt kovalarına göre bağımlılık ──
	t.Log("")
	t.Logf("EXPERIMENT 0-A · olaylar arası bağımlılık · %d tohum × %d ajan × %d gün · senaryo A (kentsel + TA)",
		len(seeds), agents, days)
	t.Log("")
	t.Log("  Δt ≤        çift    aynı hücre  aynı site   AYNI GÖZLEM  aynı S    aynı LOS  medyan mesafe  ort |ΔTA|")
	for _, d := range windowBuckets {
		a := aggregate[d.String()]
		if a.Pairs == 0 {
			continue
		}
		t.Logf("  %-10s %7d      %6.2f%%     %6.2f%%      %6.2f%%   %6.2f%%    %6.2f%%     %8.1f m     %6.3f",
			d, a.Pairs,
			100*a.rate(a.SameCell), 100*a.rate(a.SameSite), 100*a.rate(a.SameObs),
			100*a.rate(a.SameShadow), 100*a.rate(a.SameLOS),
			quantile(a.DistSamples, 0.50), a.SumAbsTA/float64(a.Pairs))
	}

	// ── Rapor: N vs ayrık gözlem ──
	t.Log("")
	t.Log("  N olay → ayrık gözlem d (etkin örneklem)")
	t.Log("      N   abone   ort d   medyan   p90    min  max   d=1 oranı   ort süre")
	var distRows []distinctProfile
	for _, n := range nValues {
		ps := distinct[n]
		if len(ps) == 0 {
			continue
		}
		agg := distinctProfile{N: n}
		var md, sp, fo, p90 []float64
		for _, p := range ps {
			agg.Subscribers += p.Subscribers
			md = append(md, p.MeanDistinct)
			sp = append(sp, p.MeanSpanH)
			fo = append(fo, p.FractionOne)
			p90 = append(p90, p.P90Distinct)
			if agg.MaxDistinct < p.MaxDistinct {
				agg.MaxDistinct = p.MaxDistinct
			}
			if agg.MinDistinct == 0 || p.MinDistinct < agg.MinDistinct {
				agg.MinDistinct = p.MinDistinct
			}
		}
		agg.MeanDistinct = mean(md)
		agg.MedDistinct = quantile(md, 0.50)
		agg.P90Distinct = mean(p90)
		agg.MeanSpanH = mean(sp)
		agg.FractionOne = mean(fo)
		distRows = append(distRows, agg)

		t.Logf("  %5d  %6d  %6.2f   %6.2f  %5.2f  %3d  %3d     %6.2f%%   %7.1f sa",
			agg.N, agg.Subscribers, agg.MeanDistinct, agg.MedDistinct, agg.P90Distinct,
			agg.MinDistinct, agg.MaxDistinct, 100*agg.FractionOne, agg.MeanSpanH)
	}
	t.Log("")
	t.Logf("  süre: %s", time.Since(started).Round(time.Second))

	if len(rows) == 0 {
		t.Fatal("hiç çift ölçülemedi — deney anlamsız")
	}
	writeDependencyOutputs(t, rows, distRows, aggregate, seeds, agents, days)
}

// ─── Çıktı ────────────────────────────────────────────────────────────────────

// outDir, deney CSV/JSON çıktılarının yazıldığı dizindir.
//
// # Neden sabit değil (Faz 2.3)
//
// Bu paket çıktılarını `os.Create` ile yazar, yani **mevcut dosyaların
// üzerine**. Varsayılan hedef `docs/results/experiment0/` olduğu için düz bir
// `go test ./...` gerçek deney çıktılarını sessizce yeniden üretiyordu. Faz
// 2.3 devir denetiminde `adr39_scenarios.csv`'nin 2 Eylül 2026 tarihli
// sürümünün bu yolla ezildiği tespit edildi; dizin git tarafından
// izlenmediğinden geri alınamadı.
//
// Hedef `HTS_EXPERIMENT_OUT_DIR` ile verilir.
//
// # Varsayılan artık kanıt dizini DEĞİL (Faz 2.4)
//
// Faz 2.3'te varsayılan `docs/results/experiment0/` olarak bırakılmıştı:
// "o koşunun amacı kanıt üretmek" gerekçesiyle. Faz 2.4 bunu geri aldı,
// çünkü gerekçe tek bir durumu (`make test-long`'u bilinçli çalıştırmak)
// kapsıyor ve geri kalan her durumu — elle `go test -tags=experiment`,
// bir IDE'nin test koşumu, bir CI adımı — kanıt dosyalarının üzerine
// yazma riskine açık bırakıyordu. `adr39_scenarios.csv` tam olarak böyle
// kaybedildi.
//
// Artık varsayılan ayrı bir dizindir. Kanıt dizinine yazmak, `OUT_DIR`'ı
// açıkça oraya göstermeyi gerektirir — ve Makefile bunu ek bir onay bayrağı
// olmadan reddeder (`make test-long` hedefine bakın). Yani kanıtın üzerine
// yazmak mümkündür ama **kazara** mümkün değildir.
var outDir = func() string {
	if v := strings.TrimSpace(os.Getenv("HTS_EXPERIMENT_OUT_DIR")); v != "" {
		return v
	}
	return "../../docs/results/experiment0-latest"
}()

func writeDependencyOutputs(t testing.TB, rows []depRow, distinct []distinctProfile,
	aggregate map[string]*pairStat, seeds []int64, agents, days int) {
	t.Helper()

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("çıktı dizini: %v", err)
	}

	// CSV — tohum başına satır
	f, err := os.Create(filepath.Join(outDir, "dependency.csv"))
	if err != nil {
		t.Fatalf("CSV: %v", err)
	}
	defer func() { _ = f.Close() }()

	cw := csv.NewWriter(f)
	_ = cw.Write([]string{
		"seed", "scenario", "window", "pairs",
		"same_cell_rate", "same_site_rate", "same_observation_rate",
		"same_shadowing_rate", "same_los_rate", "ta_delta_zero_rate",
		"median_distance_m", "p90_distance_m", "mean_abs_ta_delta", "mean_abs_shadowing_db",
	})
	for _, r := range rows {
		_ = cw.Write([]string{
			strconv.FormatInt(r.Seed, 10), r.Scenario, r.Window, strconv.Itoa(r.Pairs),
			ff(r.SameCellRate), ff(r.SameSiteRate), ff(r.SameObsRate),
			ff(r.SameShadow), ff(r.SameLOSRate), ff(r.TAZeroRate),
			ff(r.MedianDistM), ff(r.P90DistM), ff(r.MeanAbsTA), ff(r.MeanAbsShDB),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		t.Fatalf("CSV yazımı: %v", err)
	}

	// JSON — özet
	type summary struct {
		Experiment  string            `json:"experiment"`
		Config      string            `json:"config"`
		Seeds       []int64           `json:"seeds"`
		Agents      int               `json:"agents"`
		Days        int               `json:"days"`
		GeneratedAt time.Time         `json:"generated_at"`
		Windows     []pairStat        `json:"windows"`
		Distinct    []distinctProfile `json:"distinct_profile"`
	}
	s := summary{
		Experiment: "0-A dependency", Config: "configs/urban_ta.yaml",
		Seeds: seeds, Agents: agents, Days: days, GeneratedAt: time.Now().UTC(),
		Distinct: distinct,
	}
	for _, d := range windowBuckets {
		a := aggregate[d.String()]
		if a.Pairs == 0 {
			continue
		}
		a.SumDistM = quantile(a.DistSamples, 0.50)
		a.DistSamples = nil // JSON'a ham örnekler girmez
		s.Windows = append(s.Windows, *a)
	}

	jf, err := os.Create(filepath.Join(outDir, "dependency.json"))
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	defer func() { _ = jf.Close() }()
	enc := json.NewEncoder(jf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		t.Fatalf("JSON yazımı: %v", err)
	}

	t.Logf("  çıktı: %s/dependency.csv · %s/dependency.json", outDir, outDir)
}

// ─── Yardımcılar ──────────────────────────────────────────────────────────────

func ff(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func minOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	m := v[0]
	for _, x := range v {
		if x < m {
			m = x
		}
	}
	return m
}

func maxOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	m := v[0]
	for _, x := range v {
		if x > m {
			m = x
		}
	}
	return m
}

// quantile, doğrusal aradeğerlemeli yüzdelik (percentile_cont ile aynı tanım).
func quantile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if len(s) == 1 {
		return s[0]
	}
	pos := p * float64(len(s)-1)
	lo := int(pos)
	if lo >= len(s)-1 {
		return s[len(s)-1]
	}
	return s[lo] + (pos-float64(lo))*(s[lo+1]-s[lo])
}

var _ = fmt.Sprintf
