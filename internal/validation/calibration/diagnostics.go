// G0 tanı ölçümü — kapsamanın üst sınırı.
//
// # Neden gerekli
//
// Pilot taraması `coverage(λ)`'nın hem **düz** hem de hedefin (0,90) çok
// altında olduğunu gösterdi (~0,51). İki açıklama mümkündür ve ayırt
// edilmeleri şarttır:
//
//	(a) Model fazla dar   — kütle doğru yerde ama yayılımı yetersiz;
//	                        λ'yı büyütmek kapsamayı yükseltmeliydi.
//	(b) Arama bölgesi dar — gerçek konum, serving hücrenin **dilimi dışında**;
//	                        o zaman hiçbir λ değeri onu içeri alamaz, çünkü
//	                        kütle o bölgede hiç tanımlı değildir.
//
// (b)'nin nedeni tasarımsaldır: analiz, arama bölgesini azimut ± hüzme/2 ile
// sınırlar (T-E03-03), oysa simülatörün best-server seçimi **tüm yönlerde**
// çalışır — anten deseninin yan lobundan ya da gölgeleme sayesinde, dilimin
// dışındaki bir ajan da o hücreye bağlanabilir.
//
// Ölçülen kapsama bu sayıya yakınsa sorun λ'da değil, arama bölgesinin
// tanımındadır.
//
// # ADR-36 sonrası düzeltme (Faz 2.4)
//
// Yukarıdaki (b) maddesi yazıldığında analiz, aday arama bölgesini **fiziksel
// hüzme genişliğiyle** (65°) sınırlıyordu; o yüzden "dilim içinde mi?"
// sorusunu `cell.BeamWidthDeg` ile sormak doğruydu ve üst sınır gerçekten üst
// sınırdı.
//
// ADR-36 bu iki kavramı ayırdı:
//
//	BeamWidthDeg   = 65°   fiziksel antenin 3 dB hüzme genişliği.
//	                       `w_ang`ın ve B1 taban çizgisinin parametresidir.
//	SearchWidthDeg = 180°  analiz motorunun aday arama bölgesinin açıklığı.
//	                       Hangi ızgara hücrelerinin aday olacağını belirler.
//
// Tanı fonksiyonu güncellenmedi ve 65° ile ölçmeye devam etti. Sonuç:
// ölçülen kapsama (0,9385) "üst sınırı" (0,6231) aşıyordu — yani sayı artık
// bir üst sınır değildi. Bu, tam olarak ADR-36'nın karıştırılmaması gerektiğini
// söylediği iki açının karıştırılmasıydı.
//
// # Yeni tanım
//
// Üst sınır **arama bölgesi** üzerinden hesaplanır ve ızgara ayrıklaştırmasını
// hesaba katar: kütle yalnızca ızgara hücrelerinde tanımlıdır, dolayısıyla
// kapsamanın gerçek tavanı "gerçek konumun ızgara hücresi aday bölgede mi?"
// sorusunun yanıtıdır.
//
//	SearchRegionRatio   üst sınır — SearchWidthDeg + ızgara (UpperBound)
//	InBeamRatio         fiziksel hüzme tanısı — BeamWidthDeg, geometrik
//
// Eski `WedgeRatio` ve `RegionRatio` **anlamlarını koruyarak** kullanım dışı
// bırakıldı (deprecated): ikisi de hüzme tabanlıdır ve öyle kalır. Tarihî
// Sprint 5 ölçümleriyle karşılaştırılabilirlik ancak böyle korunur; aynı adı
// yeni bir anlamla kullanmak o karşılaştırmayı sessizce geçersiz kılardı.
//
// `SearchWidthDeg == BeamWidthDeg` olduğunda (ör. ADR-36 öncesi 65°/65°
// yapılandırması) `SearchRegionRatio` ile eski ızgara tabanlı hüzme oranı
// çakışır — yani yeni tanım eskisini özel durum olarak içerir.

package calibration

import (
	"fmt"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/geometry"
)

// UpperBoundBasisSearchRegionGrid, üst sınırın hangi tanıma göre
// hesaplandığını bildiren etikettir.
//
// Raporlara yazılır: bir tanı çıktısını okuyan kişi, sayının hüzmeye mi arama
// bölgesine mi dayandığını tahmin etmek zorunda kalmamalıdır.
const UpperBoundBasisSearchRegionGrid = "search_region_grid"

// UpperBoundBasisBeamGeom, ADR-36 öncesi (hüzme tabanlı, geometrik) tanımın
// etiketidir. Yalnızca tarihî çıktıları okurken anlam taşır.
const UpperBoundBasisBeamGeom = "beam_wedge_geometric_deprecated"

// Diagnostics, kapsamanın neden sınırlı olduğunu gösteren ölçümlerdir.
//
// Dört sayım iki sektör × iki temsil (geometrik / ızgara) üzerinden yapılır:
//
//	                  BeamWidthDeg (65°)   SearchWidthDeg (180°)
//	geometrik         InBeam               InSearchRegionGeom
//	ızgara hücresi    InBeamRegion         InSearchRegion  ← üst sınır
//
// Kapsamanın üst sınırı sağ-alt gözdür: kütle yalnızca ızgara hücrelerinde
// tanımlıdır ve aday bölge arama açıklığıyla belirlenir.
type Diagnostics struct {
	// Samples, incelenen olay sayısıdır (envanterde bulunmayan hücreler hariç).
	Samples int

	// SearchWidthDeg, analizin aday arama bölgesinin açıklığıdır (ADR-36).
	// Üst sınırın dayandığı açı budur.
	SearchWidthDeg float64
	// BeamWidthDeg, gözlenen fiziksel 3 dB hüzme genişliğidir.
	// Envanterde birden fazla değer varsa en büyüğü taşınır; bkz.
	// BeamWidthUniform.
	BeamWidthDeg float64
	// BeamWidthUniform, envanterdeki tüm hücrelerin aynı hüzme genişliğini
	// paylaşıp paylaşmadığını bildirir. false ise BeamWidthDeg tek bir
	// değeri temsil etmez ve InBeamRatio karma bir envanter üzerinden
	// okunmalıdır.
	BeamWidthUniform bool

	// InSearchRegion, gerçek konumun ızgara hücresi aday arama bölgesine düşen
	// olay sayısıdır.
	//
	// **Kapsamanın teorik üst sınırı budur.** Bu kümenin dışındaki bir konum
	// için kütle hiç tanımlı değildir; hiçbir λ onu kapsayamaz.
	InSearchRegion int
	// InSearchRegionGeom, gerçek konumun kendisinin (ızgaraya yuvarlanmadan)
	// arama bölgesine düştüğü olay sayısıdır.
	//
	// InSearchRegion'dan farkı ayrıklaştırma kaybını ölçer: dilimin kenarındaki
	// bir konum, hücre merkezi dışarıda kaldığı için ızgaraya girmemiş olabilir.
	InSearchRegionGeom int

	// InBeam, gerçek konumu fiziksel hüzme dilimi içinde olan olay sayısıdır.
	//
	// Bu bir üst sınır DEĞİLDİR (ADR-36): analiz hüzmeden daha geniş bir
	// bölgede aday arar. Yalnızca anten yönlülüğü tanısıdır.
	InBeam int
	// InBeamRegion, gerçek konumun ızgara hücresi fiziksel hüzme dilimine
	// düşen olay sayısıdır. ADR-36 öncesi `InRegion`'un karşılığıdır.
	InBeamRegion int

	// BeyondRMax, gerçek konumu r_max'ın ötesinde olan olay sayısıdır.
	BeyondRMax int
	// OffAxisMedianDeg, gerçek konumun hüzme ekseninden medyan sapmasıdır.
	OffAxisMedianDeg float64

	// UpperBoundBasis, UpperBound()'un hangi tanıma dayandığını bildirir.
	UpperBoundBasis string

	// InWedge, InBeam'in tarihî adıdır.
	//
	// Deprecated: ADR-36 öncesi adlandırma. Anlamı DEĞİŞMEDİ (hüzme tabanlı,
	// geometrik) ve değişmeyecek; yeni kod InBeam veya InSearchRegion
	// kullanmalıdır.
	InWedge int
	// InRegion, InBeamRegion'un tarihî adıdır.
	//
	// Deprecated: ADR-36 öncesi adlandırma. Anlamı DEĞİŞMEDİ (hüzme tabanlı,
	// ızgara). Yeni kod InSearchRegion kullanmalıdır.
	InRegion int
}

// UpperBound, kapsamanın teorik üst sınırıdır: arama bölgesine düşen gerçek
// konumların oranı (ızgara ayrıklaştırmasıyla).
//
// Ölçülen kapsama bu değeri aşamaz. Aşıyorsa ya tanı ya ölçüm tutarsızdır.
func (d Diagnostics) UpperBound() float64 { return d.SearchRegionRatio() }

// SearchRegionRatio, aday arama bölgesine düşen gerçek konumların oranıdır
// (SearchWidthDeg + ızgara). λ kalibrasyonunun teorik erişilebilirliği bu
// sayıyla değerlendirilir.
func (d Diagnostics) SearchRegionRatio() float64 { return ratio(d.InSearchRegion, d.Samples) }

// SearchRegionGeomRatio, arama bölgesinin ızgaraya yuvarlanmamış oranıdır.
func (d Diagnostics) SearchRegionGeomRatio() float64 {
	return ratio(d.InSearchRegionGeom, d.Samples)
}

// InBeamRatio, fiziksel 3 dB hüzme dilimi içinde kalan gerçek konumların
// oranıdır (BeamWidthDeg, geometrik).
//
// Bu bir üst sınır değildir; anten yönlülüğü tanısıdır (ADR-36).
func (d Diagnostics) InBeamRatio() float64 { return ratio(d.InBeam, d.Samples) }

// InBeamRegionRatio, fiziksel hüzme diliminin ızgara tabanlı oranıdır.
func (d Diagnostics) InBeamRegionRatio() float64 { return ratio(d.InBeamRegion, d.Samples) }

// WedgeRatio, fiziksel hüzme dilimi oranıdır.
//
// Deprecated: adı ADR-36 öncesinden kalmadır ve o dönemde kapsamanın üst
// sınırıydı — çünkü analiz de hüzme genişliğiyle arama yapıyordu. ADR-36'dan
// sonra arama bölgesi 180°'ye çıktı ve bu sayı **artık bir üst sınır
// değildir**. Anlamı korunmuştur (= InBeamRatio) ki tarihî Sprint 5
// ölçümleriyle karşılaştırılabilir kalsın. Üst sınır için UpperBound() veya
// SearchRegionRatio() kullanın.
func (d Diagnostics) WedgeRatio() float64 { return d.InBeamRatio() }

// RegionRatio, fiziksel hüzme diliminin ızgara tabanlı oranıdır.
//
// Deprecated: ADR-36 öncesi adlandırma; anlamı korunmuştur
// (= InBeamRegionRatio). Arama bölgesi için SearchRegionRatio() kullanın.
func (d Diagnostics) RegionRatio() float64 { return d.InBeamRegionRatio() }

func ratio(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total)
}

// Summary, tanının okunabilir özetidir.
//
// Her iki açıyı ve her iki oranı açıkça yazar: bir okuyucunun sayının hangi
// tanıma dayandığını tahmin etmesi gerekmez (Faz 2.4).
func (d Diagnostics) Summary() string {
	uniform := ""
	if !d.BeamWidthUniform {
		uniform = " (karma envanter)"
	}
	return fmt.Sprintf(
		"tanı: %d olay · arama bölgesi %.1f° → üst sınır %%%.1f (ızgara) / %%%.1f (geometrik) · "+
			"fiziksel hüzme %.1f°%s → hüzme içinde %%%.1f · r_max ötesinde %%%.1f · "+
			"eksenden medyan sapma %.1f° · üst sınır dayanağı: %s",
		d.Samples,
		d.SearchWidthDeg, d.SearchRegionRatio()*100, d.SearchRegionGeomRatio()*100,
		d.BeamWidthDeg, uniform, d.InBeamRatio()*100,
		100*ratio(d.BeyondRMax, d.Samples), d.OffAxisMedianDeg,
		d.UpperBoundBasis)
}

// Diagnose, kapsamanın üst sınırını ve sapma dağılımını ölçer.
//
// İki sektör kurar: biri fiziksel hüzme genişliğiyle (tanı), biri analizin
// gerçekten kullandığı arama açıklığıyla (üst sınır). Arama açıklığının
// çözümü `core.Options.searchWidthDeg` ile **birebir aynı** olmalıdır —
// alan 0 ise hüzme genişliğine düşülür; aksi hâlde tanı, kestiricinin
// aramadığı bir bölgeyi ölçmüş olurdu.
func (r *Runner) Diagnose() (Diagnostics, error) {
	d := Diagnostics{
		Samples:          len(r.samples),
		SearchWidthDeg:   r.searchWidthDeg,
		BeamWidthUniform: true,
		UpperBoundBasis:  UpperBoundBasisSearchRegionGrid,
	}
	offsets := make([]float64, 0, len(r.samples))
	beamSeen := false

	for _, s := range r.samples {
		cell, ok := r.inventory.Cell(s.CellID)
		if !ok {
			// Enjeksiyon kural 1 (sahte hücre): envanterde yok, analiz
			// edilemez. Örneklemde olması beklenir, tanıya girmez.
			d.Samples--
			continue
		}

		// Gözlenen fiziksel hüzme genişliği.
		if !beamSeen {
			d.BeamWidthDeg = cell.BeamWidthDeg
			beamSeen = true
		} else if cell.BeamWidthDeg != d.BeamWidthDeg {
			d.BeamWidthUniform = false
			if cell.BeamWidthDeg > d.BeamWidthDeg {
				d.BeamWidthDeg = cell.BeamWidthDeg
			}
		}

		// Fiziksel hüzme dilimi — tanı (ADR-36: üst sınır DEĞİL).
		beam, err := geometry.NewSector(cell.Site, cell.AzimuthDeg, cell.BeamWidthDeg, cell.RMaxM)
		if err != nil {
			return Diagnostics{}, fmt.Errorf("tanı: hüzme sektörü kurulamadı: %w", err)
		}

		// Aday arama bölgesi — üst sınırın dayanağı (ADR-36).
		searchWidth := r.searchWidthDeg
		if searchWidth <= 0 {
			searchWidth = cell.BeamWidthDeg
		}
		search, err := geometry.NewSector(cell.Site, cell.AzimuthDeg, searchWidth, cell.RMaxM)
		if err != nil {
			return Diagnostics{}, fmt.Errorf("tanı: arama sektörü kurulamadı: %w", err)
		}

		truth := r.projector.Forward(s.Truth)
		gridCenter := r.grid.Center(r.grid.At(truth))

		offsets = append(offsets, abs(beam.OffAxisDeg(truth)))

		if beam.DistanceM(truth) > cell.RMaxM {
			d.BeyondRMax++
		}
		if beam.Contains(truth) {
			d.InBeam++
		}
		if beam.Contains(gridCenter) {
			d.InBeamRegion++
		}
		if search.Contains(truth) {
			d.InSearchRegionGeom++
		}
		if search.Contains(gridCenter) {
			d.InSearchRegion++
		}
	}

	// Tarihî adlar, anlamları korunarak doldurulur (deprecated).
	d.InWedge = d.InBeam
	d.InRegion = d.InBeamRegion

	// SearchWidthDeg alanı 0 ise rapor hangi açının kullanıldığını yanlış
	// gösterirdi; gözlenen hüzme genişliğine düşüldüğünü açıkça yaz.
	if d.SearchWidthDeg <= 0 {
		d.SearchWidthDeg = d.BeamWidthDeg
		d.UpperBoundBasis = UpperBoundBasisSearchRegionGrid + " (search_width_deg tanımsız → hüzme genişliğine düşüldü)"
	}

	d.OffAxisMedianDeg = median(offsets)
	return d, nil
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// median, sıralanmamış dilimin medyanıdır (kopya üzerinde çalışır).
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	return sorted[len(sorted)/2]
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
