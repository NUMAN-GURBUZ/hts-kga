package consistency

import (
	"math"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/geometry"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ─── T-E09-01 · Üretici ⟷ çıkarım sözleşmesi ─────────────────────────────────
//
// # Sözleşme
//
//	radio.Selector.Select(p) = c   ⟹   grid.At(p) ∈ Region(c)
//
// Sözde: "simülatör bir noktada c hücresini serving seçtiyse, analiz motorunun
// o hücre için kurduğu arama bölgesi o noktayı **dışlayamaz**."
//
// # Neden bu invariant K1'in kendisidir
//
// Bölge normalizasyonu (density.Normalize) kütleyi yalnızca bölge üzerinde
// 1'e ölçekler; bölge dışında P(p) = 0'dır. Sözleşme ihlal edildiğinde model,
// gerçek konuma **sıfır** olasılık atar ve hiçbir λ bunu düzeltemez. Sprint
// 5'in ölçtüğü %52–58 kapsama tam olarak bu ihlalin toplamıdır.
//
// # İhlal sınıfları
//
//	MODEL           p, arama diliminin dışında. Gerçek hatadır.
//	AYRIKLAŞTIRMA   p dilimin içinde ama p'yi içeren ızgara hücresinin
//	                **merkezi** dışında (density.Grid.Region merkez tabanlıdır).
//	                Bir hücre çevrel yarıçapıyla sınırlı, bilinen bir etkidir.
//
// İkisi ayrı ayrı sayılır: ayrıklaştırmayı model hatasıyla aynı torbaya koymak,
// düzeltmenin gerçekten işe yarayıp yaramadığını gizlerdi.

// violation, tek bir ihlalin sınıflandırılmış kaydıdır.
type violation struct {
	point     geo.Point
	offAxis   float64
	distM     float64
	rMaxM     float64
	modelSide bool // true = arama bölgesi hatası, false = ayrıklaştırma
}

// regionAudit, tek bir yapılandırmanın sözleşme denetimidir.
type regionAudit struct {
	covered        int
	contained      int
	modelMisses    []violation
	discreteMisses []violation
}

func (a regionAudit) containmentRate() float64 {
	if a.covered == 0 {
		return 0
	}
	return float64(a.contained) / float64(a.covered)
}

// auditRegion, verilen arama genişliğinde sözleşmeyi tüm örnek noktalarda dener.
func auditRegion(t testing.TB, f *fixture, searchWidthDeg float64, points []geo.Point) regionAudit {
	t.Helper()

	opts := f.options(1.0, searchWidthDeg)

	var audit regionAudit
	for _, p := range points {
		sv := f.selector.Select(p)
		if !sv.Covered {
			continue // ADR-08/3: kapsama dışı, olay hiç üretilmez
		}
		audit.covered++

		cell, ok := f.cellByID(sv.CellID)
		if !ok {
			t.Fatalf("serving hücre %x envanterde yok", sv.CellID)
		}

		res, err := core.Estimate(core.Record{
			EventID: uuid.New(), CellID: cell.ID,
		}, f.inventory, f.grid, opts)
		if err != nil {
			t.Fatalf("Estimate (hücre %s): %v", cell.ID, err)
		}

		if _, in := res.Mass[f.grid.At(p)]; in {
			audit.contained++
			continue
		}

		// İhlali sınıflandır: p'nin kendisi dilimde mi?
		sector, err := geometry.NewSector(cell.Site, cell.AzimuthDeg, searchWidthDeg, cell.RMaxM)
		if err != nil {
			t.Fatalf("NewSector: %v", err)
		}
		v := violation{
			point:     p,
			offAxis:   offAxisDeg(cell, p),
			distM:     geo.Distance(cell.Site, p),
			rMaxM:     cell.RMaxM,
			modelSide: !sector.Contains(p),
		}
		if v.modelSide {
			audit.modelMisses = append(audit.modelMisses, v)
		} else {
			audit.discreteMisses = append(audit.discreteMisses, v)
		}
	}
	return audit
}

// TestRegionContainsBestServer, sözleşmeyi varsayılan arama genişliğinde
// (ADR-36, 180°) sınar.
//
// **Model tarafı ihlal sayısı sıfır olmalıdır.** Ayrıklaştırma ihlalleri
// hoşgörülür ama sayılır ve her biri hücre çevrel yarıçapı içinde olmalıdır —
// aksi hâlde "ayrıklaştırma" etiketi bir hatayı örtüyor demektir.
func TestRegionContainsBestServer(t *testing.T) {
	for _, spec := range []profileSpec{urbanSpec(), ruralSpec(), uniformBandSpec()} {
		t.Run(spec.name, func(t *testing.T) {
			res := 100.0
			if spec.areaRadiusM > 8000 {
				res = 250 // kırsalda test süresi için kaba ızgara
			}
			f := build(t, spec, res, 42)
			n := 400
			if spec.areaRadiusM > 8000 {
				n = 200 // kırsalda bölge 10× büyük; süre için örnek yarıya
			}
			points := samplePoints(spec.areaRadiusM*0.95, n)

			audit := auditRegion(t, f, config.DefaultSearchWidthDeg, points)
			t.Logf("kapsanan %d · bölgede %d (%.4f) · model ihlali %d · ayrıklaştırma %d",
				audit.covered, audit.contained, audit.containmentRate(),
				len(audit.modelMisses), len(audit.discreteMisses))

			if audit.covered < n/3 {
				t.Fatalf("yalnızca %d kapsanan nokta — örnek yetersiz", audit.covered)
			}

			for _, v := range audit.modelMisses {
				t.Errorf("MODEL İHLALİ: nokta (%.0f, %.0f) serving hücrenin arama bölgesi "+
					"dışında — eksenden sapma %.1f°, mesafe %.0f m (r_max %.0f m). "+
					"Arama genişliği %.0f° üretici modeli kapsamıyor.",
					v.point.X, v.point.Y, v.offAxis, v.distM, v.rMaxM, config.DefaultSearchWidthDeg)
			}

			// Ayrıklaştırma ihlalinin **tek** açıklaması ızgara çözünürlüğü
			// olmalıdır: p dilimin içindedir, dolayısıyla p'yi içeren hücrenin
			// merkezi dilimden en fazla bir çevrel yarıçap kadar uzakta
			// olabilir. Bu sınır aşılıyorsa "ayrıklaştırma" etiketi başka bir
			// hatayı örtüyor demektir.
			//
			// (density.Grid.Region bir hücreyi **merkezi** dilimdeyse alır —
			//  T-E03-05. Kenar hücrelerin kısmi katkısı TA örtüşme oranında
			//  ele alınır, bölge üyeliğinde değil.)
			circumradius := f.grid.ResolutionM() / math.Sqrt(3)
			for _, v := range audit.discreteMisses {
				center := f.grid.Center(f.grid.At(v.point))
				if d := geo.Distance(v.point, center); d > circumradius+1e-9 {
					t.Errorf("AYRIKLAŞTIRMA olarak sınıflanan ihlal ızgarayla açıklanamıyor: "+
						"nokta (%.0f, %.0f) hücre merkezine %.2f m uzakta, çevrel yarıçap %.2f m",
						v.point.X, v.point.Y, d, circumradius)
				}
			}

			// Ayrıklaştırma kaybı, ızgara çözünürlüğünün doğal bir sonucudur
			// ama küçük kalmalıdır; büyürse bölge üyeliği tanımı (merkez
			// tabanlı) yeniden değerlendirilmelidir.
			if rate := float64(len(audit.discreteMisses)) / float64(audit.covered); rate > 0.03 {
				t.Errorf("ayrıklaştırma kaybı %.4f — %.0f m ızgarada beklenenden yüksek",
					rate, f.grid.ResolutionM())
			}
		})
	}
}

// TestPBT_RegionContainsBestServer, sözleşmeyi rastgele üretilmiş
// yapılandırmalarda sınar: farklı ızgara çözünürlüğü, farklı arama genişliği
// (≥ 180°), farklı nokta konumları ve sınır noktaları.
func TestPBT_RegionContainsBestServer(t *testing.T) {
	urban := build(t, urbanSpec(), 100, 7)
	rural := build(t, ruralSpec(), 250, 7)

	rapid.Check(t, func(rt *rapid.T) {
		f := urban
		if rapid.Bool().Draw(rt, "kırsal") {
			f = rural
		}
		width := rapid.SampledFrom([]float64{180, 240, 300, 360}).Draw(rt, "arama_genişliği")

		// Nokta: alanın herhangi bir yerinde ya da bir direğin tam sınırında.
		var p geo.Point
		if rapid.Bool().Draw(rt, "sınırda") {
			s := f.specs[rapid.IntRange(0, len(f.specs)-1).Draw(rt, "sektör")]
			// Sektör sınırına (±60°) ve r_max'a yakın noktalar: en zor hâl.
			bearing := s.azimuth + rapid.SampledFrom([]float64{-60, -59, 59, 60, 90, 120}).Draw(rt, "yön")
			dist := f.spec.rMaxM * rapid.SampledFrom([]float64{0.02, 0.3, 0.7, 0.95}).Draw(rt, "mesafe_oranı")
			rad := bearing * math.Pi / 180
			p = geo.Point{X: s.enu.X + dist*math.Sin(rad), Y: s.enu.Y + dist*math.Cos(rad)}
		} else {
			r := f.spec.areaRadiusM * rapid.Float64Range(0, 0.98).Draw(rt, "r")
			th := rapid.Float64Range(0, 2*math.Pi).Draw(rt, "θ")
			p = geo.Point{X: r * math.Cos(th), Y: r * math.Sin(th)}
		}

		sv := f.selector.Select(p)
		if !sv.Covered {
			return
		}
		cell, ok := f.cellByID(sv.CellID)
		if !ok {
			rt.Fatalf("serving hücre envanterde yok")
		}

		opts := f.options(1.0, width)

		res, err := core.Estimate(core.Record{EventID: uuid.New(), CellID: cell.ID},
			f.inventory, f.grid, opts)
		if err != nil {
			rt.Fatalf("Estimate: %v", err)
		}
		if _, in := res.Mass[f.grid.At(p)]; in {
			return
		}

		sector, err := geometry.NewSector(cell.Site, cell.AzimuthDeg, width, cell.RMaxM)
		if err != nil {
			rt.Fatalf("NewSector: %v", err)
		}
		if !sector.Contains(p) {
			rt.Fatalf("MODEL İHLALİ: nokta (%.1f, %.1f) %0.f°'lik arama bölgesinin dışında "+
				"ama best-server o hücre — eksenden sapma %.2f°, mesafe %.1f m (r_max %.1f m)",
				p.X, p.Y, width, offAxisDeg(cell, p), geo.Distance(cell.Site, p), cell.RMaxM)
		}
		// p dilimde ama hücresinin merkezi değil: bilinen ayrıklaştırma etkisi.
	})
}

// TestSearchWidthCeiling, K1 tavanının kapalı formunu **ölçer**.
//
// Bu bir regresyon testi değil, bir **kanıt üreticisidir**: dar bir arama
// bölgesinin kapsamayı yapısal olarak sınırladığını ve genişletmenin bunu
// çözdüğünü sayılarla gösterir. Sprint 5 raporunun "arama bölgesi tavanı"
// açıklaması nitel; bu test onu niceliğe çevirir.
//
// Tek bandlı yapılandırmada beklenen tavan:
//
//	site içi best-server dilimi = 360° / 3 sektör = 120° (tam)
//	arama bölgesi 65° iken oran  = 3·65 / 360 = 0,5417
func TestSearchWidthCeiling(t *testing.T) {
	f := build(t, uniformBandSpec(), 100, 42)
	points := samplePoints(f.spec.areaRadiusM*0.95, 500)

	type row struct {
		width     float64
		rate      float64
		modelMiss int
	}
	var rows []row

	for _, width := range []float64{65, 90, 120, 180, 360} {
		a := auditRegion(t, f, width, points)
		rows = append(rows, row{width, a.containmentRate(), len(a.modelMisses)})
		t.Logf("arama %3.0f° → bölge içi oran %.4f (model ihlali %d, ayrıklaştırma %d, kapsanan %d)",
			width, a.containmentRate(), len(a.modelMisses), len(a.discreteMisses), a.covered)
	}

	// 1) Oran arama genişliğiyle monoton artmalı: daha geniş bölge daha çok
	//    noktayı içerir. Bu, tanım gereği kesindir (dilimler iç içedir).
	for i := 1; i < len(rows); i++ {
		if rows[i].rate < rows[i-1].rate {
			t.Errorf("oran %.0f°→%.0f° arasında düştü: %.4f → %.4f",
				rows[i-1].width, rows[i].width, rows[i-1].rate, rows[i].rate)
		}
	}

	// 2) 65°'de tavan gerçekten düşük olmalı. Kapalı form 0,5417 verir;
	//    siteler arası rekabet uzak-eksen noktalarını tercihen elediği için
	//    ölçülen değer bunun biraz üstünde çıkar (Sprint 5: 0,577–0,604).
	if got := rows[0].rate; got > 0.75 {
		t.Errorf("65°'de bölge içi oran %.4f — tavanın etkisi görülmüyor, "+
			"test artık K1 kök nedenini ölçmüyor", got)
	}
	if rows[0].modelMiss == 0 {
		t.Error("65°'de hiç model ihlali yok — K1 kök nedeni bu yapılandırmada üretilemiyor")
	}

	// 3) Varsayılan genişlikte (180°) model ihlali kalmamalı.
	for _, r := range rows {
		if r.width >= config.DefaultSearchWidthDeg && r.modelMiss != 0 {
			t.Errorf("%.0f°'de %d model ihlali kaldı — arama bölgesi hâlâ üretici modeli kapsamıyor",
				r.width, r.modelMiss)
		}
	}

	t.Logf("kapalı form tavanı (tek band, 3 sektör): 3·65/360 = %.4f", 3*65.0/360.0)
}

// TestBeamWidthStaysPhysical, arama genişliğinin fiziksel hüzme genişliğini
// **ezmediğini** sınar (ADR-36'nın kavramsal ayrımı).
//
// B1 taban çizgisi ve anten deseni radyo gerçeğidir; arama genişliği bir hesap
// parametresidir. İkisi karışırsa B1 alanı arama genişliğiyle şişer ve K3
// karşılaştırması anlamını yitirir — daralma oranı, modelin değil parametrenin
// eseri olur.
func TestBeamWidthStaysPhysical(t *testing.T) {
	f := build(t, urbanSpec(), 100, 42)
	cell := f.inventory.Cells()[0]
	rec := core.Record{EventID: uuid.New(), CellID: cell.ID}

	var b1Areas []float64
	for _, width := range []float64{65, 180, 360} {
		opts := f.options(1.0, width)

		res, err := core.Estimate(rec, f.inventory, f.grid, opts)
		if err != nil {
			t.Fatalf("Estimate (%.0f°): %v", width, err)
		}
		shapes, err := core.Shapes(rec, res, f.inventory, f.grid, []float64{0.90})
		if err != nil {
			t.Fatalf("Shapes (%.0f°): %v", width, err)
		}

		for _, s := range shapes {
			if s.Method == core.MethodB1 {
				b1Areas = append(b1Areas, s.AreaKM2)
				t.Logf("arama %3.0f° → B1 alanı %.6f km² · bölge %d hücre",
					width, s.AreaKM2, res.CellCount)
			}
		}
	}

	if len(b1Areas) != 3 {
		t.Fatalf("%d B1 satırı bulundu, 3 bekleniyordu", len(b1Areas))
	}
	for i := 1; i < len(b1Areas); i++ {
		if b1Areas[i] != b1Areas[0] {
			t.Fatalf("B1 alanı arama genişliğiyle değişti: %.9f ≠ %.9f — "+
				"fiziksel hüzme genişliği ile arama genişliği karışmış (ADR-36)",
				b1Areas[i], b1Areas[0])
		}
	}
}

// TestSearchWidthGrowsRegion, arama genişliğinin bölgeyi gerçekten
// büyüttüğünü ve kütle değişmezinin (Σ = 1) korunduğunu sınar.
func TestSearchWidthGrowsRegion(t *testing.T) {
	f := build(t, urbanSpec(), 100, 42)
	cell := f.inventory.Cells()[0]
	rec := core.Record{EventID: uuid.New(), CellID: cell.ID}

	prev := 0
	for _, width := range []float64{65, 90, 180, 360} {
		opts := f.options(1.0, width)

		res, err := core.Estimate(rec, f.inventory, f.grid, opts)
		if err != nil {
			t.Fatalf("Estimate (%.0f°): %v", width, err)
		}
		if res.CellCount <= prev {
			t.Errorf("%.0f°: bölge %d hücre, önceki genişlikte %d — büyümedi",
				width, res.CellCount, prev)
		}
		prev = res.CellCount

		var total float64
		for _, m := range res.Mass {
			total += m
		}
		if math.Abs(total-1) > 1e-9 {
			t.Errorf("%.0f°: Σ mass = %.15f", width, total)
		}
	}
}
