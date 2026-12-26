package sweep

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

const (
	testOriginLat = 38.6748
	testOriginLon = 39.2225
)

type staticSource struct{ cells []redis.CellParams }

func (s staticSource) ScanCells(context.Context, uuid.UUID) ([]redis.CellParams, error) {
	return s.cells, nil
}

// testInventory, kentsel profile benzer küçük bir şebeke kurar.
func testInventory(t testing.TB) *params.Inventory {
	t.Helper()

	projector, err := geo.NewProjector(testOriginLat, testOriginLon)
	if err != nil {
		t.Fatalf("NewProjector: %v", err)
	}
	lattice, err := geo.NewHexGrid(912)
	if err != nil {
		t.Fatalf("NewHexGrid: %v", err)
	}
	bands := []int{1800, 2100, 2600}

	var cells []redis.CellParams
	n := 0
	for _, a := range lattice.Cover(geo.Point{}, 3000) {
		siteENU := lattice.Center(a)
		siteWGS := projector.Inverse(siteENU)
		siteID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("sweepsite:%d:%d", a.Q, a.R)))
		for sector := 0; sector < 3; sector++ {
			cells = append(cells, redis.CellParams{
				CellID:     uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s:%d", siteID, sector))),
				SiteID:     siteID,
				Azimuth:    float64(sector) * 120,
				BeamWidth:  65,
				FreqMHz:    bands[n%len(bands)],
				EIRPdBm:    58,
				AntHeightM: 25,
				TiltDeg:    6,
				RMaxM:      6125.5,
				Morphology: "urban",
				ModelType:  "UMa",
				Lat:        siteWGS.Lat,
				Lon:        siteWGS.Lon,
			})
			n++
		}
	}

	inv, err := params.Load(context.Background(), staticSource{cells}, uuid.New(),
		testOriginLat, testOriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	return inv
}

// testSamples, envanterin hücreleri etrafında sentetik doğrulama olayları üretir.
//
// Gerçek konum, serving hücrenin ekseninden sapmalı olarak yerleştirilir:
// böylece dar arama bölgesinin bazı noktaları dışlaması **kaçınılmaz** olur ve
// süpürmenin ölçmesi gereken etki gerçekten oluşur.
//
// DİKKAT: Bu örneklem best-server tutarlı DEĞİLDİR — hücre keyfî seçilir ve
// noktanın gerçekten o hücreye bağlanacağı doğrulanmaz. Buradaki mutlak
// kapsama sayıları bu yüzden bilimsel bir ölçüm değildir; testin sınadığı şey
// aracın **eğilimleri** (kapsama ↑, alan ↑, K3 ↓) doğru üretmesidir.
// Best-server tutarlı ölçüm tests/consistency ve cmd/sweep'tedir.
func testSamples(t testing.TB, inv *params.Inventory, n int) []Sample {
	t.Helper()

	cells := inv.Cells()
	out := make([]Sample, 0, n)
	for i := 0; i < n; i++ {
		c := cells[(i*7)%len(cells)]
		// Eksenden −80°…+80° arası sapma, 300–2500 m mesafe.
		off := -80 + 160*float64(i%17)/16
		dist := 300 + 2200*float64(i%11)/10
		rad := (c.AzimuthDeg + off) * math.Pi / 180
		p := geo.Point{X: c.Site.X + dist*math.Sin(rad), Y: c.Site.Y + dist*math.Cos(rad)}

		taValue, err := ta.FromDistance(geo.Distance(c.Site, p), ta.LTE)
		if err != nil {
			t.Fatalf("ta.FromDistance: %v", err)
		}
		out = append(out, Sample{
			EventID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("sweepevent:%d", i))),
			CellID:  c.ID,
			TAValue: &taValue,
			Truth:   inv.Projector().Inverse(p),
		})
	}
	return out
}

func testConfig(inv *params.Inventory, samples []Sample, widths []float64) Config {
	return Config{
		Inventory:       inv,
		Samples:         samples,
		WidthsDeg:       widths,
		GridResolutionM: 200,
		Levels:          []float64{0.50, 0.90, 0.95},
		Density: density.Config{
			RxSensitivityDBm: -110,
			SigmaNominalDB:   7,
			Lambda:           1,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: 8,
		Technology:        ta.LTE,
		TAEnabled:         false,
		IncludeAngular:    true,
	}
}

// ─── Ölçümün anlamı ───────────────────────────────────────────────────────────

// TestRun_CoverageAndAreaGrowWithWidth, süpürmenin ölçmesi gereken takası
// doğrular: arama bölgesi genişledikçe kapsama **artar**, alan **büyür**.
//
// Bu, testin kendisinden çok ölçüm aracının doğruluğunun kanıtıdır: eğer araç
// bu iki eğilimi gösteremiyorsa, ürettiği takas eğrisi de anlamsızdır.
func TestRun_CoverageAndAreaGrowWithWidth(t *testing.T) {
	inv := testInventory(t)
	samples := testSamples(t, inv, 60)

	res, err := Run(context.Background(), testConfig(inv, samples, []float64{65, 120, 180, 360}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Reductions) != 4 {
		t.Fatalf("%d daralma satırı, 4 bekleniyordu", len(res.Reductions))
	}

	for _, r := range res.Reductions {
		t.Logf("genişlik %3.0f° → kapsama@90 %.4f · M@90 %.5f km² · B1 %.5f km² · K2 %.2f%% · K3 %.2f%%",
			r.SearchWidthDeg, r.CoverageM90, r.MedianM90, r.MedianB1, r.K2*100, r.K3*100)
	}

	for i := 1; i < len(res.Reductions); i++ {
		prev, cur := res.Reductions[i-1], res.Reductions[i]
		if cur.CoverageM90 < prev.CoverageM90 {
			t.Errorf("kapsama %.0f°→%.0f° arasında düştü: %.4f → %.4f",
				prev.SearchWidthDeg, cur.SearchWidthDeg, prev.CoverageM90, cur.CoverageM90)
		}
		if cur.MedianM90 < prev.MedianM90 {
			t.Errorf("M@90 medyan alanı %.0f°→%.0f° arasında küçüldü: %.6f → %.6f",
				prev.SearchWidthDeg, cur.SearchWidthDeg, prev.MedianM90, cur.MedianM90)
		}
	}

	// Takasın kendisi: kapsama yükselirken K3 düşmeli. Bu, raporun ana tezidir.
	first, last := res.Reductions[0], res.Reductions[len(res.Reductions)-1]
	if last.CoverageM90 <= first.CoverageM90 {
		t.Errorf("360°'de kapsama 65°'dekinden yüksek olmalıydı (%.4f ≤ %.4f)",
			last.CoverageM90, first.CoverageM90)
	}
	if last.K3 >= first.K3 {
		t.Errorf("K3, genişlikle birlikte düşmeliydi (%.4f ≥ %.4f) — takas gözlenmiyor",
			last.K3, first.K3)
	}
	t.Logf("TAKAS: kapsama %.4f→%.4f · K3 %.2f%%→%.2f%%",
		first.CoverageM90, last.CoverageM90, first.K3*100, last.K3*100)
}

// TestRun_BaselinesAreWidthInvariant, taban çizgilerinin arama genişliğinden
// etkilenmediğini sınar (ADR-36'nın kavramsal ayrımı).
//
// B0 ve B1 fiziksel tanımlardır: daire (r_max) ve dilim (3 dB hüzmesi). Arama
// genişliği bir hesap parametresidir. İkisi karışırsa K2/K3 karşılaştırması
// modelin değil parametrenin eseri olur.
func TestRun_BaselinesAreWidthInvariant(t *testing.T) {
	inv := testInventory(t)
	samples := testSamples(t, inv, 40)

	res, err := Run(context.Background(), testConfig(inv, samples, []float64{65, 180, 360}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	type base struct{ area, coverage float64 }
	seen := map[string]base{}
	for _, row := range res.Rows {
		if row.Method != string(core.MethodB0) && row.Method != string(core.MethodB1) {
			continue
		}
		key := row.Method
		got := base{row.MedianAreaKM2, row.CoverageRate}
		if want, ok := seen[key]; ok {
			if got != want {
				t.Errorf("%s, arama genişliği %.0f°'de değişti: alan %.9f/%.9f · kapsama %.6f/%.6f",
					key, row.SearchWidthDeg, got.area, want.area, got.coverage, want.coverage)
			}
			continue
		}
		seen[key] = got
		t.Logf("%s (genişlikten bağımsız): medyan alan %.5f km² · kapsama %.4f",
			key, got.area, got.coverage)
	}
	if len(seen) != 2 {
		t.Fatalf("%d taban çizgisi bulundu, 2 bekleniyordu", len(seen))
	}
}

// TestRun_Deterministic, aynı girdinin aynı satırları verdiğini sınar (K10).
func TestRun_Deterministic(t *testing.T) {
	inv := testInventory(t)
	samples := testSamples(t, inv, 30)
	cfg := testConfig(inv, samples, []float64{90, 180})

	first, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for i := 0; i < 3; i++ {
		got, err := Run(context.Background(), cfg)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(got.Rows) != len(first.Rows) {
			t.Fatalf("%d. koşu %d satır, ilk koşu %d", i, len(got.Rows), len(first.Rows))
		}
		for j := range first.Rows {
			a, b := first.Rows[j], got.Rows[j]
			// Süre doğal olarak değişir; karşılaştırmadan çıkarılır.
			a.ElapsedMS, b.ElapsedMS = 0, 0
			if a != b {
				t.Fatalf("%d. koşu satır %d ayrıştı:\n%+v\n%+v", i, j, a, b)
			}
		}
	}
}

// TestRun_TAAffectsArea, TA'nın alanı gerçekten daralttığını sınar — süpürme
// TA'lı ve TA'sız senaryolarda da doğru çalışmalıdır.
func TestRun_TAAffectsArea(t *testing.T) {
	inv := testInventory(t)
	samples := testSamples(t, inv, 40)

	noTA := testConfig(inv, samples, []float64{180})
	withTA := testConfig(inv, samples, []float64{180})
	withTA.TAEnabled = true

	a, err := Run(context.Background(), noTA)
	if err != nil {
		t.Fatalf("Run (TA yok): %v", err)
	}
	b, err := Run(context.Background(), withTA)
	if err != nil {
		t.Fatalf("Run (TA var): %v", err)
	}

	t.Logf("M@90 medyan alan · TA yok %.6f km² · TA var %.6f km² (%.1f× daralma)",
		a.Reductions[0].MedianM90, b.Reductions[0].MedianM90,
		a.Reductions[0].MedianM90/b.Reductions[0].MedianM90)

	if b.Reductions[0].MedianM90 >= a.Reductions[0].MedianM90 {
		t.Errorf("TA açıkken alan daralmadı: %.6f ≥ %.6f",
			b.Reductions[0].MedianM90, a.Reductions[0].MedianM90)
	}
}

// ─── Yapılandırma denetimi ────────────────────────────────────────────────────

func TestRun_Validation(t *testing.T) {
	inv := testInventory(t)
	samples := testSamples(t, inv, 5)

	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"envantersiz", func(c *Config) { c.Inventory = nil }},
		{"örneklemsiz", func(c *Config) { c.Samples = nil }},
		{"genişliksiz", func(c *Config) { c.WidthsDeg = nil }},
		{"seviyesiz", func(c *Config) { c.Levels = nil }},
		{"geçersiz genişlik", func(c *Config) { c.WidthsDeg = []float64{0} }},
		{"361 derece", func(c *Config) { c.WidthsDeg = []float64{361} }},
		{"TA açık ama teknoloji yok", func(c *Config) { c.TAEnabled = true; c.Technology = ta.Unknown }},
		{"negatif λ", func(c *Config) { c.Density.Lambda = -1 }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(inv, samples, []float64{180})
			tc.mutate(&cfg)
			if _, err := Run(context.Background(), cfg); err == nil {
				t.Error("geçersiz yapılandırma kabul edildi")
			}
		})
	}
}

// ─── Yüzdelik ─────────────────────────────────────────────────────────────────

// TestPercentile_MatchesLinearInterpolation, yüzdelik hesabının
// PostgreSQL'in `percentile_cont` tanımıyla aynı olduğunu sınar.
//
// Metrik tablosundaki sayılarla süpürme sayıları karşılaştırılabilir
// olmalıdır; iki farklı yüzdelik tanımı sessiz bir tutarsızlık yaratırdı.
func TestPercentile_MatchesLinearInterpolation(t *testing.T) {
	values := []float64{1, 2, 3, 4}
	cases := []struct{ p, want float64 }{
		{0.00, 1.0},
		{0.25, 1.75},
		{0.50, 2.5},
		{0.75, 3.25},
		{0.90, 3.7},
		{1.00, 4.0},
	}
	for _, tc := range cases {
		if got := percentile(values, tc.p); math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("percentile(%.2f) = %.6f, %.6f bekleniyordu", tc.p, got, tc.want)
		}
	}

	// Girdi sırası sonucu etkilememeli.
	shuffled := []float64{4, 1, 3, 2}
	if got, want := percentile(shuffled, 0.50), percentile(values, 0.50); got != want {
		t.Errorf("sıra sonucu etkiledi: %.6f ≠ %.6f", got, want)
	}
	// Kenar durumlar.
	if got := percentile(nil, 0.5); got != 0 {
		t.Errorf("boş dilim %.6f döndürdü, 0 bekleniyordu", got)
	}
	if got := percentile([]float64{7}, 0.9); got != 7 {
		t.Errorf("tek eleman %.6f döndürdü, 7 bekleniyordu", got)
	}
}

// ─── Rapor yazımı ─────────────────────────────────────────────────────────────

// TestReport_CSVRoundTrip, CSV'nin başlıkla eşleştiğini ve sayıların tur
// dönüşlü yazıldığını sınar.
func TestReport_CSVRoundTrip(t *testing.T) {
	inv := testInventory(t)
	samples := testSamples(t, inv, 20)
	res, err := Run(context.Background(), testConfig(inv, samples, []float64{180}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	report := Report{
		Meta: Meta{RunID: uuid.New(), Scenario: "A", Morphology: "urban", Seed: 42, Lambda: 1.5},
		Rows: res.Rows, Reductions: res.Reductions,
	}

	var buf bytes.Buffer
	if err := report.WriteCSV(&buf); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatalf("CSV çözümlenemedi: %v", err)
	}

	if len(records) != len(res.Rows)+1 {
		t.Fatalf("%d CSV satırı, %d bekleniyordu (başlık dâhil)", len(records), len(res.Rows)+1)
	}
	if len(records[0]) != len(csvHeader) {
		t.Fatalf("başlık %d sütun, %d bekleniyordu", len(records[0]), len(csvHeader))
	}
	for _, row := range records[1:] {
		if len(row) != len(csvHeader) {
			t.Fatalf("veri satırı %d sütun, başlık %d sütun — sıra kaymış",
				len(row), len(csvHeader))
		}
	}
	// Meta veri her satırda: dosyalar birleştirilebilmelidir.
	if records[1][0] != report.Meta.RunID.String() {
		t.Errorf("run_id satıra yazılmamış: %q", records[1][0])
	}
}

// TestReport_JSONIncludesMeta, JSON'un tekrar üretim için gereken meta veriyi
// taşıdığını sınar. Seed ve λ olmadan bir sayı bilimsel sonuç değildir.
func TestReport_JSONIncludesMeta(t *testing.T) {
	report := Report{
		Meta: Meta{RunID: uuid.New(), Scenario: "C", Seed: 42, Lambda: 2.5,
			WidthsDeg: []float64{65, 180}},
	}
	var buf bytes.Buffer
	if err := report.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	for _, want := range []string{`"seed": 42`, `"lambda": 2.5`, `"scenario": "C"`, `"widths_deg"`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("JSON %q içermiyor:\n%s", want, buf.String())
		}
	}
}
