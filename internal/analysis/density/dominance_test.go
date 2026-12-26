package density

import (
	"context"
	"fmt"
	"math"
	"sync"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ─── Test şebekesi ────────────────────────────────────────────────────────────

const (
	domOriginLat = 38.6748
	domOriginLon = 39.2225
)

// domSource, sabit hücre listesi döndüren envanter kaynağıdır.
type domSource struct{ cells []redis.CellParams }

func (s domSource) ScanCells(context.Context, uuid.UUID) ([]redis.CellParams, error) {
	return s.cells, nil
}

// domNetwork, hex kafeste çok siteli bir envanter kurar.
//
// Bandlar **sektör başına** döngüsel atanır (üretimdeki BuildSectors gibi):
// aynı sitenin üç sektörü farklı frekans alabilir, dolayısıyla site içi
// baskınlık dilimleri eşit 120° değildir. Bu, testin gerçek yapılandırmayı
// yansıtması için önemlidir — eşit bandlı bir şebekede en güçlü rakip her
// zaman aynı sitedeki komşu sektör olurdu ve test kolaylaşırdı.
func domNetwork(t testing.TB, isdM, areaRadiusM float64) *params.Inventory {
	t.Helper()

	projector, err := geo.NewProjector(domOriginLat, domOriginLon)
	if err != nil {
		t.Fatalf("NewProjector: %v", err)
	}
	lattice, err := geo.NewHexGrid(isdM)
	if err != nil {
		t.Fatalf("NewHexGrid: %v", err)
	}
	bands := []int{1800, 2100, 2600}

	var cells []redis.CellParams
	n := 0
	for _, a := range lattice.Cover(geo.Point{}, areaRadiusM) {
		siteENU := lattice.Center(a)
		siteWGS := projector.Inverse(siteENU)
		siteID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("domsite:%d:%d", a.Q, a.R)))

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

	inv, err := params.Load(context.Background(), domSource{cells: cells},
		uuid.New(), domOriginLat, domOriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	return inv
}

func domFixture(t testing.TB) (*params.Inventory, *Grid, *Dominance) {
	t.Helper()
	inv := domNetwork(t, 912, 4000)
	grid, err := NewGrid(250)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	dom, err := NewDominance(inv, grid, testUTHeightM, 8)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}
	return inv, grid, dom
}

// referenceTopK, tüm envanteri sıralayarak en güçlü K hücreyi bulur.
//
// Bu, haritanın **bağımsız** referansıdır: kısmi sıralama, ön filtre ve
// önbellek içermez. Kasten en aptal ve en yavaş yoldur — hızlı yolun ondan
// sapmadığını göstermek testin bütün amacıdır.
func referenceTopK(inv *params.Inventory, grid *Grid, a geo.Axial, k int, utHeightM float64) []Ranked {
	p := grid.Center(a)
	all := make([]Ranked, 0, inv.Len())
	for _, c := range inv.Cells() {
		all = append(all, Ranked{ID: c.ID, PowerDBm: ReceivedPowerDBm(c, p, utHeightM)})
	}
	// Kabarcık sıralaması: küçük N, sıfır kütüphane bağımlılığı, kesin sıra.
	for i := 0; i < len(all); i++ {
		for j := i + 1; j < len(all); j++ {
			if strongerThan(all[j], all[i]) {
				all[i], all[j] = all[j], all[i]
			}
		}
	}
	if len(all) > k {
		all = all[:k]
	}
	return all
}

// ─── Doğruluk ─────────────────────────────────────────────────────────────────

// TestDominance_MatchesBruteForce, haritanın kısmi sıralamasının tam
// sıralamayla birebir aynı sonucu verdiğini sınar.
//
// Bölge **kenarı ve köşesi** özellikle taranır: P0-2'nin kök nedeni, komşu
// kümesinin bölge merkezinde seçilip kenarda da kullanılmasıydı. Kenarda doğru
// olan bir harita, merkezde de doğrudur.
func TestDominance_MatchesBruteForce(t *testing.T) {
	inv, grid, dom := domFixture(t)

	// Merkez, kenar, köşe ve alan dışı: dört rejim.
	probes := []geo.Point{
		{X: 0, Y: 0},
		{X: 3800, Y: 0}, {X: -3800, Y: 0},
		{X: 0, Y: 3800}, {X: 0, Y: -3800},
		{X: 2700, Y: 2700}, {X: -2700, Y: -2700},
		{X: 5500, Y: 5500}, // alanın tamamen dışı
		{X: 137, Y: -911},
	}

	for _, p := range probes {
		a := grid.At(p)
		got := dom.TopAt(a)
		want := referenceTopK(inv, grid, a, dom.TopK(), testUTHeightM)

		if len(got) != len(want) {
			t.Fatalf("hücre %v: %d giriş, beklenen %d", a, len(got), len(want))
		}
		for i := range want {
			if got[i].ID != want[i].ID || got[i].PowerDBm != want[i].PowerDBm {
				t.Errorf("hücre %v sıra %d: %s/%.17g ≠ %s/%.17g",
					a, i, got[i].ID, got[i].PowerDBm, want[i].ID, want[i].PowerDBm)
			}
		}
	}
}

// TestPBT_DominanceMatchesBruteForce, rastgele ızgara hücrelerinde aynı
// eşitliği sınar (property-based).
func TestPBT_DominanceMatchesBruteForce(t *testing.T) {
	inv, grid, dom := domFixture(t)

	rapid.Check(t, func(rt *rapid.T) {
		a := geo.Axial{
			Q: rapid.IntRange(-30, 30).Draw(rt, "q"),
			R: rapid.IntRange(-30, 30).Draw(rt, "r"),
		}
		got := dom.TopAt(a)
		want := referenceTopK(inv, grid, a, dom.TopK(), testUTHeightM)

		if len(got) != len(want) {
			rt.Fatalf("hücre %v: %d ≠ %d giriş", a, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				rt.Fatalf("hücre %v sıra %d: %+v ≠ %+v", a, i, got[i], want[i])
			}
		}
	})
}

// TestDominance_MarginExcludesServing, Δ(p)'nin serving hücreyi rakip olarak
// saymadığını ve gerçek en güçlü rakibi kullandığını sınar.
func TestDominance_MarginExcludesServing(t *testing.T) {
	inv, grid, dom := domFixture(t)
	a := grid.At(geo.Point{X: 1500, Y: 900})
	ref := referenceTopK(inv, grid, a, inv.Len(), testUTHeightM)

	// En güçlü hücre serving iken rakip ikinci sıradaki olmalı.
	serving := ref[0]
	if got, want := dom.MarginDB(serving.ID, serving.PowerDBm, a),
		serving.PowerDBm-ref[1].PowerDBm; math.Abs(got-want) > 1e-12 {
		t.Errorf("en güçlü serving: Δ = %.6f, beklenen %.6f", got, want)
	}

	// Zayıf bir hücre serving iken rakip birinci sıradaki olmalı.
	weak := ref[len(ref)-1]
	if got, want := dom.MarginDB(weak.ID, weak.PowerDBm, a),
		weak.PowerDBm-ref[0].PowerDBm; math.Abs(got-want) > 1e-12 {
		t.Errorf("zayıf serving: Δ = %.6f, beklenen %.6f", got, want)
	}
	if dom.MarginDB(weak.ID, weak.PowerDBm, a) >= 0 {
		t.Error("zayıf serving için Δ negatif olmalı (başka hücre daha güçlü)")
	}
}

// TestDominance_SingleCellHasNoRival, envanterde tek hücre varsa kısıtın
// uygulanmadığını sınar (eski yolun "|N| = 0 ise w_nbr = 1" kuralı).
func TestDominance_SingleCellHasNoRival(t *testing.T) {
	cell := goldenCell(t)
	inv, err := params.Load(context.Background(), domSource{cells: []redis.CellParams{{
		CellID: cell.ID, SiteID: cell.SiteID,
		Azimuth: cell.AzimuthDeg, BeamWidth: cell.BeamWidthDeg, FreqMHz: cell.FreqMHz,
		EIRPdBm: cell.EIRPdBm, AntHeightM: cell.AntHeightM, TiltDeg: cell.TiltDeg,
		RMaxM: cell.RMaxM, Morphology: "urban", ModelType: "UMa",
		Lat: domOriginLat, Lon: domOriginLon,
	}}}, uuid.New(), domOriginLat, domOriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}

	grid, err := NewGrid(250)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	dom, err := NewDominance(inv, grid, testUTHeightM, 8)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}

	a := grid.At(geo.Point{X: 500, Y: 500})
	margin := dom.MarginDB(cell.ID, 0, a)
	if !math.IsInf(margin, 1) {
		t.Fatalf("tek hücrede Δ = %g, +Inf bekleniyordu", margin)
	}
	if w := NeighbourFrom(margin, goldenConfig()); w != 1 {
		t.Fatalf("rakip yokken w_nbr = %g, 1 bekleniyordu", w)
	}
}

// ─── Determinizm (K10) ────────────────────────────────────────────────────────

// TestDominance_Deterministic, aynı hücrenin her çağrıda bit düzeyinde aynı
// listeyi verdiğini ve iki ayrı haritanın aynı sonucu ürettiğini sınar.
//
// İkincisi önemlidir: harita bir önbellektir, ısınma sırası sonucu
// etkilememelidir. Farklı sırayla ısıtılan iki harita ayrışırsa K10 düşer.
func TestDominance_Deterministic(t *testing.T) {
	inv, grid, first := domFixture(t)

	second, err := NewDominance(inv, grid, testUTHeightM, 8)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}

	cells := []geo.Axial{{Q: 0, R: 0}, {Q: 7, R: -3}, {Q: -11, R: 4}, {Q: 2, R: 9}}

	// İkinci haritayı **ters** sırada ısıt.
	for i := len(cells) - 1; i >= 0; i-- {
		second.TopAt(cells[i])
	}
	for _, a := range cells {
		first.TopAt(a)
	}

	for _, a := range cells {
		x, y := first.TopAt(a), second.TopAt(a)
		if len(x) != len(y) {
			t.Fatalf("hücre %v: %d ≠ %d", a, len(x), len(y))
		}
		for i := range x {
			if x[i] != y[i] {
				t.Fatalf("hücre %v sıra %d: %+v ≠ %+v (ısınma sırası sonucu etkiledi)", a, i, x[i], y[i])
			}
		}
	}
}

// TestDominance_ConcurrentReadsAreConsistent, eşzamanlı erişimde aynı sonucun
// döndüğünü sınar. `go test -race` ile birlikte anlamlıdır.
func TestDominance_ConcurrentReadsAreConsistent(t *testing.T) {
	_, grid, dom := domFixture(t)
	target := grid.At(geo.Point{X: 800, Y: -1200})
	want := dom.BruteForceTopAt(target)

	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				// Farklı goroutine'ler farklı hücreleri de ısıtsın.
				dom.TopAt(geo.Axial{Q: g, R: i})
				got := dom.TopAt(target)
				if len(got) != len(want) {
					errs <- fmt.Sprintf("goroutine %d: %d ≠ %d giriş", g, len(got), len(want))
					return
				}
				for k := range want {
					if got[k] != want[k] {
						errs <- fmt.Sprintf("goroutine %d sıra %d: %+v ≠ %+v", g, k, got[k], want[k])
						return
					}
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
}

// TestDominance_CacheIsHitOnRepeat, aynı hücrenin ikinci çağrısının yeniden
// hesaplanmadığını sınar — haritanın başarım iddiası budur.
func TestDominance_CacheIsHitOnRepeat(t *testing.T) {
	_, grid, dom := domFixture(t)
	a := grid.At(geo.Point{X: 100, Y: 100})

	dom.TopAt(a)
	after := dom.Computed()
	for i := 0; i < 500; i++ {
		dom.TopAt(a)
	}
	if dom.Computed() != after {
		t.Fatalf("aynı hücre %d kez yeniden hesaplandı", dom.Computed()-after)
	}
}

// ─── Yapılandırma denetimi ────────────────────────────────────────────────────

func TestNewDominance_Validation(t *testing.T) {
	inv, grid, _ := domFixture(t)

	if _, err := NewDominance(nil, grid, testUTHeightM, 8); err == nil {
		t.Error("nil envanter kabul edildi")
	}
	if _, err := NewDominance(inv, nil, testUTHeightM, 8); err == nil {
		t.Error("nil ızgara kabul edildi")
	}
	if _, err := NewDominance(inv, grid, 0, 8); err == nil {
		t.Error("sıfır alıcı yüksekliği kabul edildi")
	}

	// topK, MinTopK'nın altına düşürülmemeli: serving listenin başındaysa
	// ikinci giriş olmadan rakip bulunamaz.
	dom, err := NewDominance(inv, grid, testUTHeightM, 1)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}
	if dom.TopK() != MinTopK {
		t.Fatalf("topK = %d, en az %d olmalıydı", dom.TopK(), MinTopK)
	}
}

// ─── Benchmark: eski yol ↔ yeni yol ───────────────────────────────────────────

// benchProbes, bölge üzerinde gerçekçi bir hücre dizisi üretir.
func benchProbes(grid *Grid, n int) []geo.Axial {
	out := make([]geo.Axial, n)
	for i := range out {
		// Spiral: aynı hücreyi tekrar tekrar sormaz, gerçek bir bölge taraması gibi.
		out[i] = geo.Axial{Q: (i % 61) - 30, R: (i / 61) - 30}
	}
	return out
}

// BenchmarkNeighbour_Legacy, eski yolu ölçer: hücre başına 8 komşu üzerinde
// alınan güç hesabı (her biri LOS + NLOS yayılım modeli çağrısı).
func BenchmarkNeighbour_Legacy(b *testing.B) {
	inv := domNetwork(b, 912, 4000)
	grid, err := NewGrid(250)
	if err != nil {
		b.Fatalf("NewGrid: %v", err)
	}
	cfg := goldenConfig()
	serving := inv.Cells()[0]
	neighbours := SelectNeighbours(inv, serving, geo.Point{X: 1000, Y: 1000}, 8, testUTHeightM)
	probes := benchProbes(grid, b.N)

	b.ResetTimer()
	var sink float64
	for i := 0; i < b.N; i++ {
		sink += Neighbour(serving, neighbours, grid.Center(probes[i]), cfg)
	}
	_ = sink
}

// BenchmarkNeighbour_DominanceWarm, ısınmış haritada aynı işi ölçer.
//
// Isınma maliyeti kasten dışarıdadır: koşu başına bir kez ödenir ve on
// binlerce olaya bölünür. Sıcak yolun maliyeti budur.
func BenchmarkNeighbour_DominanceWarm(b *testing.B) {
	inv := domNetwork(b, 912, 4000)
	grid, err := NewGrid(250)
	if err != nil {
		b.Fatalf("NewGrid: %v", err)
	}
	cfg := goldenConfig()
	serving := inv.Cells()[0]
	dom, err := NewDominance(inv, grid, testUTHeightM, 8)
	if err != nil {
		b.Fatalf("NewDominance: %v", err)
	}

	probes := benchProbes(grid, b.N)
	for _, a := range probes {
		dom.TopAt(a) // ısıtma
	}

	b.ResetTimer()
	var sink float64
	for i := 0; i < b.N; i++ {
		a := probes[i]
		power := ReceivedPowerDBm(serving, grid.Center(a), testUTHeightM)
		sink += NeighbourFrom(dom.MarginDB(serving.ID, power, a), cfg)
	}
	_ = sink
}

// BenchmarkDominance_ColdCompute, tek bir hücrenin ilk hesabını ölçer
// (ısınma maliyeti).
func BenchmarkDominance_ColdCompute(b *testing.B) {
	inv := domNetwork(b, 912, 4000)
	grid, err := NewGrid(250)
	if err != nil {
		b.Fatalf("NewGrid: %v", err)
	}
	dom, err := NewDominance(inv, grid, testUTHeightM, 8)
	if err != nil {
		b.Fatalf("NewDominance: %v", err)
	}
	probes := benchProbes(grid, b.N)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dom.BruteForceTopAt(probes[i])
	}
}

// ─── Bellek sınırı ────────────────────────────────────────────────────────────

// TestDominance_BoundedCacheStaysCorrect, önbellek sınırına ulaşıldığında
// sonucun **değişmediğini** sınar.
//
// Sınır bir başarım önlemidir, doğruluk önlemi değil: doymuş bir haritanın
// verdiği cevap, sınırsız bir haritanınkiyle bit düzeyinde aynı olmalıdır.
// Aksi hâlde bellek sınırı sessizce bilimsel sonucu değiştirirdi.
func TestDominance_BoundedCacheStaysCorrect(t *testing.T) {
	inv := domNetwork(t, 912, 4000)
	grid, err := NewGrid(250)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}

	unbounded, err := NewBoundedDominance(inv, grid, testUTHeightM, 8, 0)
	if err != nil {
		t.Fatalf("NewBoundedDominance: %v", err)
	}
	// Yalnızca 5 giriş sığdıran bir harita: 40 hücrede 35'i sınırın ötesinde.
	bounded, err := NewBoundedDominance(inv, grid, testUTHeightM, 8, 5)
	if err != nil {
		t.Fatalf("NewBoundedDominance: %v", err)
	}

	var cells []geo.Axial
	for q := -4; q <= 4; q++ {
		for r := -4; r <= 4; r++ {
			cells = append(cells, geo.Axial{Q: q, R: r})
		}
	}

	for _, a := range cells {
		want := unbounded.TopAt(a)
		got := bounded.TopAt(a)
		if len(got) != len(want) {
			t.Fatalf("hücre %v: %d ≠ %d giriş", a, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("hücre %v sıra %d: %+v ≠ %+v — bellek sınırı sonucu değiştirdi",
					a, i, got[i], want[i])
			}
		}
	}

	if bounded.Cached() > 5 {
		t.Errorf("önbellek %d girişe çıktı, sınır 5", bounded.Cached())
	}
	if bounded.Uncached() == 0 {
		t.Error("sınır aşıldı ama Uncached sayacı sıfır — doyma görünmüyor")
	}
	t.Logf("sınırlı harita: %d önbellekli · %d önbelleksiz hesap (sınır %d)",
		bounded.Cached(), bounded.Uncached(), bounded.MaxEntries())
}

// TestDominance_DefaultBoundIsApplied, varsayılan kurucunun sınırı
// uyguladığını sınar — sınırsız bir varsayılan, kırsal koşuda ~400 MB demektir.
func TestDominance_DefaultBoundIsApplied(t *testing.T) {
	_, _, dom := domFixture(t)
	if dom.MaxEntries() != DefaultMaxCacheEntries {
		t.Fatalf("varsayılan sınır %d, %d bekleniyordu", dom.MaxEntries(), DefaultMaxCacheEntries)
	}
}
