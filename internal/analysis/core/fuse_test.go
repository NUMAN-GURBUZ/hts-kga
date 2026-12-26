package core

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Yardımcılar ──────────────────────────────────────────────────────────────

// fuseFixture, birleştirme testlerinin ortak şebekesi ve ızgarasıdır.
func fuseFixture(t testing.TB) (*params.Inventory, *density.Grid, FuseOptions) {
	t.Helper()
	p := urbanProfile()
	inv := buildNetwork(t, p)
	grid := mustGrid(t, 250)

	opts := FuseOptions{Options: DefaultOptions(testConfig(p), 8)}
	// Üretim arama genişliği (ADR-36). DefaultOptions bunu 0 bırakır ve o
	// durumda 3 dB hüzmesine (65°) düşülür — iki sektörün dilimleri o
	// genişlikte HİÇ kesişmez ve birleştirme yapısal olarak imkânsız olur.
	// Bu, ADR-36'nın birleştirme için de bir ön koşul olduğunun kanıtıdır.
	opts.SearchWidthDeg = config.DefaultSearchWidthDeg
	return inv, grid, opts
}

// obsRecord, envanterin n. hücresi için verilen TA ile kayıt üretir.
func obsRecord(inv *params.Inventory, n int, taValue *int) Record {
	cell := inv.Cells()[n%inv.Len()]
	return Record{
		EventID:    uuid.NewSHA1(uuid.NameSpaceOID, []byte(cell.ID.String()+itoa(taValue))),
		CellID:     cell.ID,
		TAValue:    taValue,
		Technology: ta.LTE,
	}
}

func itoa(v *int) string {
	if v == nil {
		return "nil"
	}
	return string(rune('0' + *v%10))
}

// sameMass, iki kütle haritasının bit düzeyinde aynı olduğunu bildirir.
func sameMass(a, b map[geo.Axial]float64) (geo.Axial, bool) {
	if len(a) != len(b) {
		return geo.Axial{}, false
	}
	for c, v := range a {
		if w, ok := b[c]; !ok || w != v {
			return c, false
		}
	}
	return geo.Axial{}, true
}

func totalOf(m map[geo.Axial]float64) float64 {
	vals := make([]float64, 0, len(m))
	for _, v := range m {
		vals = append(vals, v)
	}
	return density.KahanSum(vals)
}

// ─── AC1 · N = 1 özdeşliği ────────────────────────────────────────────────────

// TestFuse_SingleRecordIsIdentity, tek kayıtla birleştirmenin `Estimate` ile
// **bit düzeyinde** aynı kütleyi verdiğini sınar.
//
// Bu, üretim implementasyonunun en önemli regresyon değişmezidir (AC1).
// Tolerans YOKTUR: `combineLog`, d = 1 ve α = 1 olduğunda log/exp gidiş
// dönüşünü atlar, çünkü exp(log x) x'e bit düzeyinde eşit değildir.
func TestFuse_SingleRecordIsIdentity(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	for _, taValue := range []*int{nil, intPtr(12), intPtr(40)} {
		for n := 0; n < 6; n++ {
			rec := obsRecord(inv, n*5, taValue)

			want, err := Estimate(rec, inv, grid, opts.Options)
			if err != nil {
				t.Fatalf("Estimate: %v", err)
			}
			got, err := Fuse(Timed([]Record{rec}), inv, grid, opts)
			if err != nil {
				t.Fatalf("Fuse: %v", err)
			}

			if cell, ok := sameMass(want.Mass, got.Mass); !ok {
				t.Fatalf("N=1 özdeşliği bozuldu (hücre %d, TA %v): hücre %v — "+
					"Estimate %d hücre, Fuse %d hücre",
					n, taValue, cell, len(want.Mass), len(got.Mass))
			}
			if got.DistinctCount != 1 {
				t.Errorf("d = %d, 1 bekleniyordu", got.DistinctCount)
			}
			if got.Alpha != 1 {
				t.Errorf("α = %g, 1 bekleniyordu (α(1) tanım gereği 1)", got.Alpha)
			}
			if got.TAUsed != want.TAUsed {
				t.Errorf("ta_used %v, Estimate %v", got.TAUsed, want.TAUsed)
			}
		}
	}
}

// ─── AC6 · Dedup ──────────────────────────────────────────────────────────────

// TestFuse_IdenticalObservationsAreIdempotent, aynı gözlemin tekrarının
// sonucu **hiç değiştirmediğini** sınar.
//
// Bu, ayrık-gözlem modelinin tanımıdır: gölgeleme konumun deterministik
// fonksiyonu olduğu için P(o,o|p) = P(o|p)'dir, P(o|p)² değil.
func TestFuse_IdenticalObservationsAreIdempotent(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	rec := obsRecord(inv, 3, intPtr(20))

	base, err := Fuse(Timed([]Record{rec}), inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}

	for _, n := range []int{2, 3, 5, 17} {
		// Aynı gözlem, FARKLI event_id'lerle — olay kimliği ile gözlem
		// kimliğinin karışmadığının kanıtı.
		recs := make([]Record, n)
		for i := range recs {
			r := rec
			r.EventID = uuid.New()
			recs[i] = r
		}

		got, err := Fuse(Timed(recs), inv, grid, opts)
		if err != nil {
			t.Fatalf("Fuse (n=%d): %v", n, err)
		}
		if cell, ok := sameMass(base.Mass, got.Mass); !ok {
			t.Fatalf("n=%d yinelemede kütle değişti (hücre %v)", n, cell)
		}
		if got.DistinctCount != 1 {
			t.Errorf("n=%d: d = %d, 1 bekleniyordu", n, got.DistinctCount)
		}
		if got.EventCount != n {
			t.Errorf("n=%d: EventCount = %d", n, got.EventCount)
		}
		if len(got.UsedEventIDs) != n {
			t.Errorf("n=%d: %d event_id izlendi, %d bekleniyordu",
				n, len(got.UsedEventIDs), n)
		}
	}
}

// ─── N = 2 ve kesişim ─────────────────────────────────────────────────────────

// TestFuse_TwoObservationsIntersect, iki ayrık gözlemin desteğinin kesişim
// olduğunu ve kütlenin daraldığını sınar.
func TestFuse_TwoObservationsIntersect(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	// Aynı sitenin iki sektörü: bölgeleri geniş ölçüde örtüşür.
	a := obsRecord(inv, 0, nil)
	b := obsRecord(inv, 1, nil)

	ma, err := Estimate(a, inv, grid, opts.Options)
	if err != nil {
		t.Fatalf("Estimate(a): %v", err)
	}
	mb, err := Estimate(b, inv, grid, opts.Options)
	if err != nil {
		t.Fatalf("Estimate(b): %v", err)
	}

	got, err := Fuse(Timed([]Record{a, b}), inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}
	if got.DistinctCount != 2 {
		t.Fatalf("d = %d, 2 bekleniyordu", got.DistinctCount)
	}

	// Destek kesişimdir: her hücre iki bölgede de olmalı.
	for cell := range got.Mass {
		if _, ok := ma.Mass[cell]; !ok {
			t.Fatalf("hücre %v ilk gözlemin bölgesinde yok", cell)
		}
		if _, ok := mb.Mass[cell]; !ok {
			t.Fatalf("hücre %v ikinci gözlemin bölgesinde yok", cell)
		}
	}
	if got.CellCount > len(ma.Mass) || got.CellCount > len(mb.Mass) {
		t.Errorf("kesişim (%d) bileşenlerden büyük (%d, %d)",
			got.CellCount, len(ma.Mass), len(mb.Mass))
	}
	t.Logf("kesişim %d hücre (bileşenler %d ve %d)", got.CellCount, len(ma.Mass), len(mb.Mass))
}

// ─── AC2 · Normalizasyon ──────────────────────────────────────────────────────

func TestFuse_Normalized(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	cases := [][]Record{
		{obsRecord(inv, 0, nil)},
		{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil)},
		{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil), obsRecord(inv, 2, nil)},
		{obsRecord(inv, 0, intPtr(15)), obsRecord(inv, 0, intPtr(16))},
	}
	for i, recs := range cases {
		got, err := Fuse(Timed(recs), inv, grid, opts)
		if err != nil {
			t.Logf("durum %d dejenere: %v", i, err)
			continue
		}
		if total := totalOf(got.Mass); math.Abs(total-1) > density.MassTolerance {
			t.Errorf("durum %d: Σ mass = %.15f", i, total)
		}
	}
}

// ─── Dejenerasyon: sıfır olabilirlik ve boş kesişim ──────────────────────────

// TestFuse_DisjointTARingsError, kesişmeyen TA halkalarının **sessizce boş
// kütle** değil açık hata ürettiğini sınar.
//
// Bu, `density.Normalize`'ın disiplininin devamıdır: açıklanamayan bir
// gözlem kümesi görünür olmalıdır.
func TestFuse_DisjointTARingsError(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	// Aynı hücre, uzak iki TA halkası: yarıçap aralıkları kesişmez.
	near := obsRecord(inv, 0, intPtr(4))
	far := obsRecord(inv, 0, intPtr(60))

	_, err := Fuse(Timed([]Record{near, far}), inv, grid, opts)
	if err == nil {
		t.Fatal("kesişmeyen TA halkaları hata vermedi")
	}
	t.Logf("beklenen hata: %v", err)
}

// TestFuse_UnproducibleObservationsSkipped, envanterde olmayan hücrenin
// atlandığını ve sayıldığını sınar (enjeksiyon kural 1).
func TestFuse_UnproducibleObservationsSkipped(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	good := obsRecord(inv, 0, nil)
	ghost := Record{EventID: uuid.New(), CellID: uuid.New(), Technology: ta.LTE}

	got, err := Fuse(Timed([]Record{good, ghost}), inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}
	if got.SkippedCount != 1 {
		t.Errorf("SkippedCount = %d, 1 bekleniyordu", got.SkippedCount)
	}
	if got.DistinctCount != 1 {
		t.Errorf("d = %d, 1 bekleniyordu", got.DistinctCount)
	}

	// Sonuç, geçerli gözlemin tek başına verdiğiyle aynı olmalı.
	want, err := Estimate(good, inv, grid, opts.Options)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if cell, ok := sameMass(want.Mass, got.Mass); !ok {
		t.Fatalf("hayalet hücre sonucu etkiledi (hücre %v)", cell)
	}
}

func TestFuse_AllUnproducibleErrors(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	ghosts := []Record{
		{EventID: uuid.New(), CellID: uuid.New(), Technology: ta.LTE},
		{EventID: uuid.New(), CellID: uuid.New(), Technology: ta.LTE},
	}
	if _, err := Fuse(Timed(ghosts), inv, grid, opts); err == nil {
		t.Fatal("hiçbir gözlem üretilemezken hata dönmedi")
	}
}

// ─── AC7 · d_max ──────────────────────────────────────────────────────────────

func TestFuse_DMaxEnforced(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	recs := []Record{
		obsRecord(inv, 0, nil), obsRecord(inv, 1, nil), obsRecord(inv, 2, nil),
	}

	t.Run("hata politikası (varsayılan)", func(t *testing.T) {
		o := opts
		o.MaxDistinct = 2
		o.DMaxPolicy = DMaxError
		_, err := Fuse(Timed(recs), inv, grid, o)
		if err == nil {
			t.Fatal("d > d_max hata vermedi")
		}
		t.Logf("beklenen hata: %v", err)
	})

	t.Run("kırpma politikası", func(t *testing.T) {
		o := opts
		o.MaxDistinct = 2
		o.DMaxPolicy = DMaxTruncate
		got, err := Fuse(Timed(recs), inv, grid, o)
		if err != nil {
			t.Fatalf("Fuse: %v", err)
		}
		if !got.Truncated {
			t.Error("Truncated bayrağı kalkmadı")
		}
		if got.DistinctCount != 2 {
			t.Errorf("d = %d, 2 bekleniyordu", got.DistinctCount)
		}
	})

	t.Run("sınır altında etkisiz", func(t *testing.T) {
		o := opts
		o.MaxDistinct = 8
		// İki gözlem: üçü birden aynı sitede olduğunda dilimler üçlü
		// kesişemez (bkz. TestFuse_ThreeSectorsOfOneSiteCannotIntersect).
		got, err := Fuse(Timed(recs[:2]), inv, grid, o)
		if err != nil {
			t.Fatalf("Fuse: %v", err)
		}
		if got.Truncated {
			t.Error("sınır aşılmadığı hâlde kırpma bildirildi")
		}
	})
}

// ─── AC8 · Gözlem penceresi ───────────────────────────────────────────────────

func TestFuse_WindowFiltering(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	t0 := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)

	recs := []TimedRecord{
		{Record: obsRecord(inv, 0, nil), Time: t0},
		{Record: obsRecord(inv, 1, nil), Time: t0.Add(30 * time.Minute)},
		{Record: obsRecord(inv, 2, nil), Time: t0.Add(5 * time.Hour)},
	}

	o := opts
	o.Window = time.Hour
	got, err := Fuse(recs, inv, grid, o)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}
	if got.ExcludedByWindow != 1 {
		t.Errorf("ExcludedByWindow = %d, 1 bekleniyordu", got.ExcludedByWindow)
	}
	if got.DistinctCount != 2 {
		t.Errorf("d = %d, 2 bekleniyordu", got.DistinctCount)
	}
	if !got.FirstEventAt.Equal(t0) {
		t.Errorf("FirstEventAt = %s, %s bekleniyordu", got.FirstEventAt, t0)
	}
	if got.Window != time.Hour {
		t.Errorf("Window izi = %s", got.Window)
	}

	// Pencere girdi sırasından bağımsız olmalı: t₀ en erken kayıttır.
	shuffled := []TimedRecord{recs[2], recs[0], recs[1]}
	other, err := Fuse(shuffled, inv, grid, o)
	if err != nil {
		t.Fatalf("Fuse (karışık): %v", err)
	}
	if cell, ok := sameMass(got.Mass, other.Mass); !ok {
		t.Fatalf("pencere girdi sırasına bağlı çıktı (hücre %v)", cell)
	}
}

func TestFuse_WindowRequiresTimestamps(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	o := opts
	o.Window = time.Hour
	if _, err := Fuse(Timed([]Record{obsRecord(inv, 0, nil)}), inv, grid, o); err == nil {
		t.Fatal("zaman damgasız kayıtla pencere istendiğinde hata dönmedi")
	}
}

// ─── AC10 · α modeli ──────────────────────────────────────────────────────────

func TestFuse_AlphaApplied(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	recs := []Record{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil)}

	dedup, err := Fuse(Timed(recs), inv, grid, opts) // α ≡ 1
	if err != nil {
		t.Fatalf("Fuse (α=1): %v", err)
	}

	o := opts
	o.Alpha = AlphaModel{ByDistinct: map[int]float64{2: 0.25}}
	tempered, err := Fuse(Timed(recs), inv, grid, o)
	if err != nil {
		t.Fatalf("Fuse (α=0,25): %v", err)
	}

	if tempered.Alpha != 0.25 {
		t.Fatalf("α = %g, 0,25 bekleniyordu", tempered.Alpha)
	}
	// α < 1 kütleyi düzleştirir → entropi artar.
	if hd, ht := entropy(dedup.Mass), entropy(tempered.Mass); ht <= hd {
		t.Errorf("α = 0,25 entropiyi artırmadı: %.4f → %.4f", hd, ht)
	}
}

func TestAlphaModel_Rules(t *testing.T) {
	m := AlphaModel{ByDistinct: map[int]float64{2: 0.5, 4: 0.2}}

	if got := m.At(1); got != 1 {
		t.Errorf("α(1) = %g, tanım gereği 1 olmalı", got)
	}
	if got := m.At(0); got != 1 {
		t.Errorf("α(0) = %g, 1 olmalı", got)
	}
	if got := m.At(2); got != 0.5 {
		t.Errorf("α(2) = %g", got)
	}
	// Tabloda olmayan d: en büyük tanımlı küçük d'ye tutunulur (muhafazakâr).
	if got := m.At(3); got != 0.5 {
		t.Errorf("α(3) = %g, 0,5 bekleniyordu (α(2)'ye tutunma)", got)
	}
	if got := m.At(9); got != 0.2 {
		t.Errorf("α(9) = %g, 0,2 bekleniyordu (α(4)'e tutunma)", got)
	}
	// Boş model → düzeltme yok.
	if got := (AlphaModel{}).At(5); got != 1 {
		t.Errorf("boş model α(5) = %g, 1 olmalı", got)
	}

	for _, bad := range []AlphaModel{
		{ByDistinct: map[int]float64{1: 0.5}},
		{ByDistinct: map[int]float64{2: 0}},
		{ByDistinct: map[int]float64{2: 1.5}},
		{ByDistinct: map[int]float64{2: math.NaN()}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("geçersiz α modeli kabul edildi: %v", bad.ByDistinct)
		}
	}
}

// ─── Girdi denetimi ───────────────────────────────────────────────────────────

func TestFuse_Validation(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	rec := Timed([]Record{obsRecord(inv, 0, nil)})

	cases := []struct {
		name string
		run  func() error
	}{
		{"envantersiz", func() error { _, e := Fuse(rec, nil, grid, opts); return e }},
		{"ızgarasız", func() error { _, e := Fuse(rec, inv, nil, opts); return e }},
		{"boş kayıt", func() error { _, e := Fuse(nil, inv, grid, opts); return e }},
		{"negatif d_max", func() error {
			o := opts
			o.MaxDistinct = -1
			_, e := Fuse(rec, inv, grid, o)
			return e
		}},
		{"negatif pencere", func() error {
			o := opts
			o.Window = -time.Hour
			_, e := Fuse(rec, inv, grid, o)
			return e
		}},
		{"geçersiz λ", func() error {
			o := opts
			o.Config.Lambda = -1
			_, e := Fuse(rec, inv, grid, o)
			return e
		}},
		{"geçersiz α", func() error {
			o := opts
			o.Alpha = AlphaModel{ByDistinct: map[int]float64{2: 2}}
			_, e := Fuse(rec, inv, grid, o)
			return e
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err == nil {
				t.Error("geçersiz girdi kabul edildi")
			}
		})
	}
}

// ─── FusedShapes ──────────────────────────────────────────────────────────────

// TestFusedShapes_NoBaselines, birleşik çıktıda B0/B1 bulunmadığını sınar.
//
// Taban çizgileri tek bir serving hücrenin geometrisidir; birleşik posteriorda
// öyle bir hücre yoktur. Uydurma bir taban çizgisi K2/K3'ü anlamsız kılardı.
func TestFusedShapes_NoBaselines(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	res, err := Fuse(Timed([]Record{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil)}),
		inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}

	levels := []float64{0.50, 0.90, 0.95}
	shapes, err := FusedShapes(res, inv, grid, levels)
	if err != nil {
		t.Fatalf("FusedShapes: %v", err)
	}
	if len(shapes) != len(levels) {
		t.Fatalf("%d şekil, %d bekleniyordu", len(shapes), len(levels))
	}
	for _, s := range shapes {
		if s.Method != MethodM {
			t.Errorf("yöntem %q — birleşik çıktıda yalnızca M olmalı", s.Method)
		}
		if s.AreaKM2 <= 0 {
			t.Errorf("alan %g", s.AreaKM2)
		}
		if s.PartCount < 1 {
			t.Errorf("parça sayısı %d", s.PartCount)
		}
	}
	// İç içelik: seviye arttıkça alan büyümeli.
	for i := 1; i < len(shapes); i++ {
		if shapes[i].AreaKM2 < shapes[i-1].AreaKM2 {
			t.Errorf("alan %.2f → %.2f arasında küçüldü",
				shapes[i-1].Confidence, shapes[i].Confidence)
		}
	}
}

// entropy, kütlenin Shannon entropisidir (test yardımcısı).
func entropy(m map[geo.Axial]float64) float64 {
	var h float64
	for _, p := range m {
		if p > 0 {
			h -= p * math.Log(p)
		}
	}
	return h
}

// ─── Property-based ───────────────────────────────────────────────────────────

// TestPBT_FuseInvariants, birleştirmenin temel değişmezlerini sınar.
//
// Sınanmayan bir şey: "N arttıkça alan küçülür". O bir TEOREM DEĞİLDİR
// (Faz 3 tasarımı §5) ve invariant olarak yazmak yanlış olurdu. Destek
// daralması ise kesindir ve ayrıca sınanır.
func TestPBT_FuseInvariants(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 5).Draw(rt, "kayıt_sayısı")
		recs := make([]Record, n)
		for i := range recs {
			idx := rapid.IntRange(0, 5).Draw(rt, "hücre")
			var taValue *int
			if rapid.Bool().Draw(rt, "ta_var") {
				taValue = intPtr(rapid.IntRange(10, 30).Draw(rt, "ta"))
			}
			recs[i] = obsRecord(inv, idx, taValue)
		}
		if rapid.Bool().Draw(rt, "α_var") {
			o := opts
			o.Alpha = AlphaModel{ByDistinct: map[int]float64{
				2: rapid.Float64Range(0.05, 1.0).Draw(rt, "α2"),
			}}
			opts = o
		}

		got, err := Fuse(Timed(recs), inv, grid, opts)
		if err != nil {
			return // dejenere kesişim geçerli bir sonuçtur
		}

		total := 0.0
		for cell, v := range got.Mass {
			if v < 0 {
				rt.Fatalf("hücre %v negatif kütle: %g", cell, v)
			}
			if math.IsNaN(v) || math.IsInf(v, 0) {
				rt.Fatalf("hücre %v sonlu değil: %g", cell, v)
			}
			total += v
		}
		if math.Abs(total-1) > 1e-9 {
			rt.Fatalf("Σ mass = %.15f", total)
		}
		if got.DistinctCount < 1 || got.DistinctCount > n {
			rt.Fatalf("d = %d, [1, %d] aralığında olmalı", got.DistinctCount, n)
		}
		if got.Alpha <= 0 || got.Alpha > 1 {
			rt.Fatalf("α = %g", got.Alpha)
		}
	})
}

// TestPBT_FusePermutationInvariant, girdi sırasının sonucu etkilemediğini
// sınar (AC4).
//
// Değişmezlik kanonik sıralamayla **inşa edilmiştir**; bu test o inşanın
// gerçekten uygulandığının kanıtıdır. Kayan nokta toplaması birleşmeli
// olmadığı için sıralama olmasa bu test kırmızıya dönerdi.
func TestPBT_FusePermutationInvariant(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(2, 6).Draw(rt, "kayıt_sayısı")
		recs := make([]Record, n)
		for i := range recs {
			recs[i] = obsRecord(inv, rapid.IntRange(0, 4).Draw(rt, "hücre"),
				intPtr(rapid.IntRange(12, 24).Draw(rt, "ta")))
		}

		base, err := Fuse(Timed(recs), inv, grid, opts)
		if err != nil {
			return
		}

		perm := rapid.Permutation(recs).Draw(rt, "permütasyon")
		got, err := Fuse(Timed(perm), inv, grid, opts)
		if err != nil {
			rt.Fatalf("permütasyon hata verdi ama özgün sıra vermedi: %v", err)
		}
		if cell, ok := sameMass(base.Mass, got.Mass); !ok {
			rt.Fatalf("permütasyon sonucu değiştirdi (hücre %v)", cell)
		}
		if got.DistinctCount != base.DistinctCount {
			rt.Fatalf("permütasyonda d değişti: %d ≠ %d", got.DistinctCount, base.DistinctCount)
		}
	})
}

// TestPBT_FuseDeterministic, aynı girdinin bit düzeyinde aynı çıktıyı
// verdiğini sınar (AC5).
func TestPBT_FuseDeterministic(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(rt, "kayıt_sayısı")
		recs := make([]Record, n)
		for i := range recs {
			recs[i] = obsRecord(inv, rapid.IntRange(0, 5).Draw(rt, "hücre"), nil)
		}

		first, err := Fuse(Timed(recs), inv, grid, opts)
		if err != nil {
			return
		}
		for i := 0; i < 5; i++ {
			got, err := Fuse(Timed(recs), inv, grid, opts)
			if err != nil {
				rt.Fatalf("%d. çağrı hata verdi: %v", i, err)
			}
			if cell, ok := sameMass(first.Mass, got.Mass); !ok {
				rt.Fatalf("%d. çağrı ayrıştı (hücre %v)", i, cell)
			}
		}
	})
}

// TestPBT_FuseSupportShrinks, destek daralmasını sınar.
//
// Bu KESİN bir değişmezdir: supp(fused) = ∩ supp(L_o), dolayısıyla gözlem
// eklemek desteği büyütemez.
func TestPBT_FuseSupportShrinks(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	rapid.Check(t, func(rt *rapid.T) {
		a := obsRecord(inv, rapid.IntRange(0, 5).Draw(rt, "hücre_a"), nil)
		b := obsRecord(inv, rapid.IntRange(0, 5).Draw(rt, "hücre_b"), nil)

		single, err := Fuse(Timed([]Record{a}), inv, grid, opts)
		if err != nil {
			return
		}
		pair, err := Fuse(Timed([]Record{a, b}), inv, grid, opts)
		if err != nil {
			return // boş kesişim: destek en uç noktada daraldı
		}
		if pair.CellCount > single.CellCount {
			rt.Fatalf("destek büyüdü: %d → %d", single.CellCount, pair.CellCount)
		}
		for cell := range pair.Mass {
			if _, ok := single.Mass[cell]; !ok {
				rt.Fatalf("hücre %v tek gözlemin desteğinde yok", cell)
			}
		}
	})
}

// TestPBT_FuseSingleIsIdentity, N=1 özdeşliğini rastgele girdilerle sınar.
func TestPBT_FuseSingleIsIdentity(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	rapid.Check(t, func(rt *rapid.T) {
		var taValue *int
		if rapid.Bool().Draw(rt, "ta_var") {
			taValue = intPtr(rapid.IntRange(0, 60).Draw(rt, "ta"))
		}
		rec := obsRecord(inv, rapid.IntRange(0, 20).Draw(rt, "hücre"), taValue)

		want, err := Estimate(rec, inv, grid, opts.Options)
		if err != nil {
			return
		}
		got, err := Fuse(Timed([]Record{rec}), inv, grid, opts)
		if err != nil {
			rt.Fatalf("Estimate başarılıyken Fuse hata verdi: %v", err)
		}
		if cell, ok := sameMass(want.Mass, got.Mass); !ok {
			rt.Fatalf("N=1 özdeşliği bozuldu (hücre %v)", cell)
		}
	})
}

// TestFuse_NarrowSearchWidthPreventsFusion, 65°'lik eski arama bölgesinde
// farklı sektörlerin birleştirilemediğini **belgeler**.
//
// Aynı sitenin iki sektörünün 65°'lik dilimleri (azimut 0 ve 120) hiç
// kesişmez: [−32,5 , 32,5] ve [87,5 , 152,5]. Dolayısıyla ADR-36'nın arama
// bölgesi genişletmesi, K1 için olduğu kadar çok-olaylı birleştirme için de
// bir ÖN KOŞULDUR.
func TestFuse_NarrowSearchWidthPreventsFusion(t *testing.T) {
	inv, grid, opts := fuseFixture(t)
	recs := []Record{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil)}

	wide, err := Fuse(Timed(recs), inv, grid, opts)
	if err != nil {
		t.Fatalf("180°'de birleştirme başarısız: %v", err)
	}
	t.Logf("180° arama: kesişim %d hücre", wide.CellCount)

	narrow := opts
	narrow.SearchWidthDeg = 65 // eski davranış (Sprint 3–8)
	if _, err := Fuse(Timed(recs), inv, grid, narrow); err == nil {
		t.Fatal("65°'de iki sektör birleşti — dilimler kesişmemeliydi")
	} else {
		t.Logf("65° arama (beklenen): %v", err)
	}
}

// TestFuse_ThreeSectorsOfOneSiteCannotIntersect, aynı sitenin üç sektörünün
// **geometrik olarak** birleştirilemeyeceğini belgeler.
//
// 180°'lik arama dilimleri azimut 0/120/240'ta şunları kaplar:
//
//	[−90 , +90] ∩ [30 , 210] ∩ [150 , 330] = ∅
//
// Üçlü kesişim için arama genişliğinin > 240° olması gerekirdi. Bu, Faz 3A-2
// α deneyinde d = 3'te ölçülen %87,6 dejenerasyon oranının yapısal
// bileşenlerinden biridir ve bir hata değil, geometrinin sonucudur.
//
// Pratik sonucu: d = 3 birleştirmeleri ancak gözlemler FARKLI sitelerden
// geliyorsa mümkündür.
func TestFuse_ThreeSectorsOfOneSiteCannotIntersect(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	// Envanter (Site.X, Site.Y, azimut) sırasındadır: 0,1,2 aynı sitenin
	// üç sektörüdür (params/inventory.go:167).
	cells := inv.Cells()
	if cells[0].SiteID != cells[1].SiteID || cells[1].SiteID != cells[2].SiteID {
		t.Skip("envanter sıralaması değişmiş: ilk üç hücre aynı sitede değil")
	}

	pair := []Record{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil)}
	if _, err := Fuse(Timed(pair), inv, grid, opts); err != nil {
		t.Fatalf("iki sektör birleşmeliydi: %v", err)
	}

	triple := []Record{obsRecord(inv, 0, nil), obsRecord(inv, 1, nil), obsRecord(inv, 2, nil)}
	if _, err := Fuse(Timed(triple), inv, grid, opts); err == nil {
		t.Fatal("aynı sitenin üç sektörü birleşti — 180°'de üçlü kesişim boş olmalı")
	} else {
		t.Logf("beklenen (geometri): %v", err)
	}
}
