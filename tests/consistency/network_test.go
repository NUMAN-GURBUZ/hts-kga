// Package consistency, **üretici model ile çıkarım modelini** aynı şebeke
// üzerinde karşılaştırır.
//
// # Neden burada, internal/analysis altında değil
//
// ADR-20 gereği analiz ağacı `internal/simulator`'a bağımlı olamaz ve bu kısıt
// `tests/isolation` tarafından derleme zamanında zorlanır. Ama K1 hatasının
// kök nedeni tam olarak iki tarafın **birbirini görmemesiydi**: simülatörün
// best-server'ı tüm yönlerde çalışırken analiz bölgeyi 3 dB hüzmesiyle
// sınırlıyordu ve hiçbir test bu ayrışmayı yakalayamıyordu.
//
// Çözüm kısıtı gevşetmek değil, karşılaştırmayı **üçüncü bir yere** koymaktır.
// Bu paket üretim kodu içermez; yalnızca iki tarafı aynı parametrelerle kurup
// aralarındaki sözleşmeyi sınar. Analiz motoru hâlâ simülatörü import edemez.
package consistency

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/radio"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

const (
	originLat = 38.6748
	originLon = 39.2225
	utHeightM = rf.UTHeightM
)

// profileSpec, bir morfoloji profilinin her iki tarafta da gereken alanlarıdır.
//
// Değerler ADR-17 profillerinden ve Sprint 1'in ölçülmüş efektif ISD'sinden
// alınmıştır; iki taraf **aynı** yapıdan kurulur, bu yüzden bir tarafın
// parametresini değiştirmek diğerini de değiştirir ve testin sessizce
// anlamsızlaşması mümkün değildir.
type profileSpec struct {
	name         string
	model        config.PropagationModel
	isdM         float64
	areaRadiusM  float64
	antHeightM   float64
	tiltDeg      float64
	beamWidthDeg float64
	eirpDBm      float64
	rMaxM        float64
	bands        []int
	rxSensDBm    float64
	sigmaNominal float64
	// perSectorBands true ise bandlar sektör başına döner (üretimdeki
	// BuildSectors davranışı); false ise site başına sabittir.
	perSectorBands bool
}

func urbanSpec() profileSpec {
	return profileSpec{
		name: "kentsel", model: config.ModelUMa,
		isdM: 912, areaRadiusM: 4000,
		antHeightM: 25, tiltDeg: 6, beamWidthDeg: 65, eirpDBm: 58,
		rMaxM: 6125.5, bands: []int{1800, 2100, 2600},
		rxSensDBm: -110, sigmaNominal: 7, perSectorBands: true,
	}
}

func ruralSpec() profileSpec {
	return profileSpec{
		name: "kırsal", model: config.ModelRMa,
		isdM: 3649, areaRadiusM: 12000,
		antHeightM: 45, tiltDeg: 3, beamWidthDeg: 65, eirpDBm: 62,
		rMaxM: 29097.5, bands: []int{800, 900, 1800},
		rxSensDBm: -110, sigmaNominal: 7, perSectorBands: true,
	}
}

// uniformBandSpec, üç sektörü aynı banda koyar.
//
// Bu, site içi baskınlık diliminin **tam 180°/1,5 = 120°** olduğu ideal
// hâldir: sektörler yalnızca anten deseniyle ayrışır. K1 tavanının kapalı
// formu (3·65/360) bu yapılandırmada birebir ölçülebilir.
func uniformBandSpec() profileSpec {
	s := urbanSpec()
	s.name = "kentsel-tekband"
	s.bands = []int{2100}
	s.perSectorBands = false
	return s
}

// cellSpec, tek bir sektörün iki taraftaki ortak tanımıdır.
type cellSpec struct {
	cellID  uuid.UUID
	siteID  uuid.UUID
	axial   geo.Axial
	enu     geo.Point
	wgs     geo.WGS84
	azimuth float64
	freqMHz int
}

// fixture, aynı şebekenin iki görünümünü taşır.
type fixture struct {
	spec      profileSpec
	specs     []cellSpec
	inventory *params.Inventory
	selector  *radio.Selector
	grid      *density.Grid
	projector *geo.Projector
	// dominance, ADR-37 baskınlık haritasıdır.
	//
	// Testlerde iki nedenle kullanılır. Birincisi doğruluk: üretim yolu budur
	// (cmd/analysis-engine ve calibration onu bağlar), dolayısıyla tutarlılık
	// ve monotonluk ölçümleri de aynı motorla yapılmalıdır. İkincisi süre:
	// harita w_nbr'ı bir map aramasına indirdiği için bu paketin `-race`
	// altındaki koşum süresi ~3× kısalır.
	//
	// Harita ızgaraya ve envantere bağlıdır, arama genişliğine ve λ'ya
	// bağlı DEĞİLDİR — bu yüzden tüm alt testler onu paylaşabilir.
	dominance *density.Dominance
}

// build, verilen profil için üretici ve çıkarım taraflarını birlikte kurar.
//
// Tek bir hücre listesinden iki görünüm türetilir:
//
//	radio.Network      → best-server (gerçeği üreten taraf)
//	params.Inventory   → core.Estimate (çıkarım tarafı)
//
// Gölgeleme ve LOS **site** düzeyindedir ve anahtar `radio.AxialKey`'dir
// (ADR-35): üretimdeki `run.buildNetwork` ile birebir aynı eşleme.
func build(t testing.TB, spec profileSpec, gridResolutionM float64, seed int64) *fixture {
	t.Helper()

	projector, err := geo.NewProjector(originLat, originLon)
	if err != nil {
		t.Fatalf("NewProjector: %v", err)
	}
	lattice, err := geo.NewHexGrid(spec.isdM)
	if err != nil {
		t.Fatalf("NewHexGrid: %v", err)
	}
	model, err := rf.ModelFor(spec.model)
	if err != nil {
		t.Fatalf("rf.ModelFor: %v", err)
	}

	var (
		specs []cellSpec
		sites []radio.Site
		raw   []redis.CellParams
		n     int
	)

	for _, a := range lattice.Cover(geo.Point{}, spec.areaRadiusM) {
		siteENU := lattice.Center(a)
		siteWGS := projector.Inverse(siteENU)
		siteID := uuid.NewSHA1(uuid.NameSpaceOID,
			[]byte(fmt.Sprintf("consistency-site:%d:%d", a.Q, a.R)))

		site := radio.Site{
			Source: radio.Source{
				Key:   radio.AxialKey(a.Q, a.R), // ADR-35
				ENU:   siteENU,
				Model: model,
			},
			AntHeightM: spec.antHeightM,
		}

		for sector := 0; sector < 3; sector++ {
			band := spec.bands[0]
			if spec.perSectorBands {
				band = spec.bands[n%len(spec.bands)]
			}
			cellID := uuid.NewSHA1(uuid.NameSpaceOID,
				[]byte(fmt.Sprintf("%s:%d", siteID, sector)))
			azimuth := float64(sector) * 120

			site.Cells = append(site.Cells, radio.Cell{
				ID:           cellID,
				AzimuthDeg:   azimuth,
				BeamWidthDeg: spec.beamWidthDeg,
				TiltDeg:      spec.tiltDeg,
				EIRPdBm:      spec.eirpDBm,
				FreqMHz:      band,
				RMaxM:        spec.rMaxM,
			})
			raw = append(raw, redis.CellParams{
				CellID: cellID, SiteID: siteID,
				Azimuth: azimuth, BeamWidth: spec.beamWidthDeg, FreqMHz: band,
				EIRPdBm: spec.eirpDBm, AntHeightM: spec.antHeightM, TiltDeg: spec.tiltDeg,
				RMaxM: spec.rMaxM, Morphology: spec.name, ModelType: string(spec.model),
				Lat: siteWGS.Lat, Lon: siteWGS.Lon,
			})
			specs = append(specs, cellSpec{
				cellID: cellID, siteID: siteID, axial: a,
				enu: siteENU, wgs: siteWGS, azimuth: azimuth, freqMHz: band,
			})
			n++
		}
		sites = append(sites, site)
	}

	net, err := radio.NewNetwork(sites)
	if err != nil {
		t.Fatalf("radio.NewNetwork: %v", err)
	}
	field, err := radio.NewShadowingField(seed, utHeightM)
	if err != nil {
		t.Fatalf("NewShadowingField: %v", err)
	}
	selector, err := radio.NewSelector(net, field, spec.rxSensDBm, utHeightM)
	if err != nil {
		t.Fatalf("radio.NewSelector: %v", err)
	}

	inv, err := params.Load(context.Background(), staticSource{raw}, uuid.New(), originLat, originLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	grid, err := density.NewGrid(gridResolutionM)
	if err != nil {
		t.Fatalf("density.NewGrid: %v", err)
	}

	dominance, err := density.NewDominance(inv, grid, utHeightM, 8)
	if err != nil {
		t.Fatalf("density.NewDominance: %v", err)
	}

	return &fixture{
		spec: spec, specs: specs,
		inventory: inv, selector: selector, grid: grid, projector: projector,
		dominance: dominance,
	}
}

// options, üretimle aynı motor seçeneklerini kurar.
func (f *fixture) options(lambda, searchWidthDeg float64) core.Options {
	opts := core.DefaultOptions(f.densityConfig(lambda), 8)
	opts.SearchWidthDeg = searchWidthDeg
	opts.Dominance = f.dominance
	return opts
}

// staticSource, sabit hücre listesi döndüren envanter kaynağıdır.
type staticSource struct{ cells []redis.CellParams }

func (s staticSource) ScanCells(context.Context, uuid.UUID) ([]redis.CellParams, error) {
	return s.cells, nil
}

// densityConfig, kütle parametrelerini verilen λ ile kurar.
func (f *fixture) densityConfig(lambda float64) density.Config {
	return density.Config{
		RxSensitivityDBm: f.spec.rxSensDBm,
		SigmaNominalDB:   f.spec.sigmaNominal,
		Lambda:           lambda,
		UTHeightM:        utHeightM,
	}
}

// cellByID, envanterdeki hücreyi kimliğinden bulur.
func (f *fixture) cellByID(id [16]byte) (params.Cell, bool) {
	return f.inventory.Cell(uuid.UUID(id))
}

// offAxisDeg, noktanın hücrenin hüzme ekseninden sapmasıdır (−180, 180].
func offAxisDeg(cell params.Cell, p geo.Point) float64 {
	d := p.Sub(cell.Site)
	if d.X == 0 && d.Y == 0 {
		return 0
	}
	return rf.WrapAngleDeg(rf.BearingDeg(d.X, d.Y) - cell.AzimuthDeg)
}

// samplePoints, alan içinde deterministik olarak dağılmış noktalar üretir.
//
// Altın oran açısıyla ilerleyen bir Fermat (ayçiçeği) spirali kullanılır:
// rastgele sayı üreteci gerektirmez, alanı düzgün örnekler ve
// tekrarlanabilirliği tanım gereğidir.
func samplePoints(radiusM float64, n int) []geo.Point {
	const golden = 2.399963229728653 // π·(3−√5) radyan
	out := make([]geo.Point, n)
	for i := range out {
		r := radiusM * math.Sqrt(float64(i)+0.5) / math.Sqrt(float64(n))
		th := golden * float64(i)
		out[i] = geo.Point{X: r * math.Cos(th), Y: r * math.Sin(th)}
	}
	return out
}
