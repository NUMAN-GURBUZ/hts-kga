// Package core, analiz motorunun **saf çekirdeğidir** (G7).
//
// Tek bir HTS kaydını, şebeke envanterini ve kalibrasyon parametresini alır;
// olasılık kütlesi döndürür. Kafka, PostgreSQL, Redis, zaman damgası, günlük —
// hiçbirini tanımaz.
//
//	Estimate(kayıt, envanter, ızgara, seçenekler) → map[Axial]float64
//
// # Neden saf
//
// Motor iki ayrı sürücüden çağrılır:
//
//	(a) Kafka consumer (T-E03-01)  — canlı akış
//	(b) DB replay sürücüsü (S5)    — kalibrasyonun 12 iterasyonu, 5.000 olay
//
// Kalibrasyon döngüsü aynı olayları farklı λ ile tekrar tekrar koşar; bunu
// Kafka akışından yapmak mümkün değildir. İki sürücü aynı saf fonksiyonu
// çağırdığı için sonuçları bit düzeyinde aynıdır — K10'un S3 karşılığı budur.
//
// İmzada zaman damgası veya I/O tipi **yoktur** (İ-7): olsaydı iki sürücü
// arasında ince farklar oluşabilirdi.
//
// # Ground truth'a dokunulmaz
//
// Bu paket `ground_truth` tablosunu, `partition_key`'i ve `injected_rule`'u
// tanımaz. Kör test (K6) kod düzeyinde ADR-20 import kısıtıyla korunur.
package core

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/geometry"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// Record, motorun gördüğü HTS kaydıdır.
//
// `hts_records` satırının kütle üretimi için gereken alt kümesidir:
// takma ad, olay tipi ve zaman damgası kütleyi etkilemez, bu yüzden yoktur.
type Record struct {
	// EventID, kaydın kimliğidir (ADR-01). Yalnızca hata iletilerinde kullanılır.
	EventID uuid.UUID
	// CellID, serving hücredir.
	CellID uuid.UUID
	// TAValue, Timing Advance değeridir; nil ise kayıtta TA yoktur.
	TAValue *int
	// Technology, TA çözünürlüğünü belirler (senaryo config'inden).
	Technology ta.Technology
}

// Options, kütle üretiminin ayarlarıdır.
type Options struct {
	// Config, kalibrasyon ve radyo parametreleridir (λ dâhil — T-E03-14).
	Config density.Config
	// NeighbourMaxCount, ADR-03 komşu kümesinin üst sınırıdır
	// (analysis.neighbor_max_count). 0 ise komşu kısıtı uygulanmaz.
	NeighbourMaxCount int
	// IncludeAngular, açısal ağırlığın (w_ang) çarpıma katılıp katılmayacağıdır.
	//
	// Plan E.1 üç çarpanlı formu tanımlar. Ancak hüzme deseni w_rad'ın kapsama
	// çarpanındaki P_s ve w_nbr'ın Δ(p) marjı içinde de yer alır; w_ang'ı ayrıca
	// çarpmak deseni iki kez saymaktır (ADR-18, "Ölçülecek"). Bayrak, iki
	// varyantın aynı kod yoluyla ölçülebilmesi için vardır — karar ölçüme
	// bağlanmıştır, koda gömülü değildir.
	IncludeAngular bool

	// SearchWidthDeg, **arama bölgesinin** açıklığıdır (derece, ADR-36).
	//
	// Sektörün fiziksel hüzme genişliğinden ayrı bir kavramdır ve onunla
	// karıştırılmamalıdır:
	//
	//	BeamWidthDeg   fiziksel 3 dB hüzmesi — anten desenini (w_ang) ve
	//	               B1 taban çizgisini tanımlar. Radyo gerçeğidir.
	//	SearchWidthDeg hangi ızgara hücrelerinin aday olarak değerlendirileceği.
	//	               Bir hesap parametresidir, radyo gerçeği değil.
	//
	// İkisini eşitlemek (Sprint 3'ten Sprint 8'e kadar süren durum) kütlenin
	// üst sınırını 3·65/360 = %54,2'ye çiviler: site içi best-server dilimi tam
	// 120°'dir, arama bölgesi 65° ise gerçek konumun %46'sı bölgenin dışında
	// kalır ve kütle oraya **hiç** konmaz. Bu bir kalibrasyon açığı değil,
	// beyan edilmemiş bir sert öncüldür.
	//
	// 0 ise geriye dönük uyumluluk için serving hücrenin hüzme genişliği
	// kullanılır (eski davranış). Üretimde senaryo config'i
	// (analysis.search_width_deg, varsayılan 180) doldurur.
	SearchWidthDeg float64

	// Dominance, ızgara hücresi başına önhesaplanmış baskınlık haritasıdır
	// (ADR-37). nil ise ADR-03'ün eski yolu (bölge merkezinde tek seferlik
	// komşu seçimi) kullanılır.
	//
	// Harita verildiğinde w_nbr, bölgenin **her noktasında** gerçek en güçlü
	// rakibe karşı hesaplanır; eski yol bunu dilimin ağırlık merkezinde bir kez
	// seçilen 8 komşuyla yaklaşıklıyordu.
	Dominance *density.Dominance

	// Model, çalıştırılacak tahmin model varyantıdır (ADR-42).
	// Boş ("") ise geriye dönük tam uyumluluk için varsayılan olarak ModelM3 (tam model) kullanılır.
	Model ModelVariant
}

// ModelVariant, aday kanıt bileşenlerinin kontrollü ablation (bileşen çıkarma) varyantıdır (ADR-42).
//
//	M0: Sektör geometrisi (w_geo)
//	M1: Sektör geometrisi + TA (w_geo · w_TA)
//	M2: Sektör geometrisi + Radyo modeli (w_geo · w_rad)
//	M3: Sektör geometrisi + TA + Radyo modeli (w_geo · w_TA · w_rad)
type ModelVariant string

const (
	// ModelM0, yalnızca sektör geometrisi aday gridini kullanır.
	// TA ve radyo yayılımı kapalıdır (I_TA = 0, I_RF = 0).
	ModelM0 ModelVariant = "M0"

	// ModelM1, sektör geometrisi ve Timing Advance örtüşme ağırlığını kullanır.
	// Radyo yayılım modeli kapalıdır (I_TA = 1, I_RF = 0).
	ModelM1 ModelVariant = "M1"

	// ModelM2, sektör geometrisi ve radyo yayılım (link budget + best-server) modelini kullanır.
	// Timing Advance kısıtı kapalıdır (I_TA = 0, I_RF = 1).
	ModelM2 ModelVariant = "M2"

	// ModelM3, tüm kanıt bileşenlerini (sektör + TA + radyo) bir arada kullanan tam modeldir (I_TA = 1, I_RF = 1).
	// Mevcut üretim motorunun (core.Estimate) varsayılan davranışıdır.
	ModelM3 ModelVariant = "M3"
)

// Valid, model varyantının tanınan bir model olup olmadığını denetler.
func (m ModelVariant) Valid() bool {
	switch m {
	case "", ModelM0, ModelM1, ModelM2, ModelM3:
		return true
	default:
		return false
	}
}

// searchWidthDeg, arama bölgesinin açıklığını çözer.
//
// Alan boşsa fiziksel hüzme genişliğine düşülür: mevcut çağrı yerleri ve
// testler davranış değiştirmeden çalışmaya devam eder.
func (o Options) searchWidthDeg(servingBeamWidthDeg float64) float64 {
	if o.SearchWidthDeg > 0 {
		return o.SearchWidthDeg
	}
	return servingBeamWidthDeg
}

// DefaultOptions, üretim kütle formunu üretir: `w_rad · w_nbr` (ADR-39).
//
// # Neden w_ang varsayılan olarak KAPALI
//
// Plan E.1 üç çarpanlı formu (`w_ang · w_rad · w_nbr`) tanımlıyordu ve ADR-18
// bunu korumuştu. ADR-39 kararı bunu geçersiz kıldı: hüzme deseni kütleye iki
// kez giriyordu (doğrudan `w_ang` olarak, ve `w_rad`/`w_nbr`'ın içindeki
// `P_s = EIRP − PL − A_beam` üzerinden dolaylı olarak) ve çifte sayım kütleyi
// hüzme eksenine fiziksel gerekçeden fazla sıkıştırıyordu.
//
// Dört senaryoda ölçüldü (tests/experiment/adr39_test.go, λ = 1,0):
//
//	K1 kapsama@90 ∈ [0,85 · 0,95]     w_ang açık: 2/4     w_ang kapalı: 4/4
//	K2 (≥ %75)                        4/4                 4/4
//	K3 (TA ≥%50 · TA'sız ≥%20)        4/4                 4/4
//
// K1 tek ayırt edici kriterdi. Ayrıca `w_ang` λ'yı içermediği için açık
// yapılandırmada kapsama λ = 3,0'da 0,8127'de doyuyor — K1 config'in beyan
// ettiği [0,5 · 3,0] aralığında **hiçbir λ ile** erişilemiyordu.
//
// Bayrak API'de KALIR: çağıran açıkça `IncludeAngular = true` verebilir ve
// ADR-39'un karşılaştırma deneyi bunu kullanır.
func DefaultOptions(cfg density.Config, neighbourMaxCount int) Options {
	return Options{Config: cfg, NeighbourMaxCount: neighbourMaxCount, IncludeAngular: false}
}

// Result, tek bir kaydın kütle çıktısıdır.
type Result struct {
	// Mass, hücre başına olasılık kütlesidir; Σ = 1 ± 1e-9 (PBT #1).
	Mass map[geo.Axial]float64
	// TAUsed, TA bilgisinin gerçekten kullanılıp kullanılmadığıdır.
	// Boş kesişim geri düşüşünde false olur (T-E03-04) → estimates.ta_used.
	TAUsed bool
	// CellCount, bölgedeki ızgara hücresi sayısıdır (başarım izlemesi).
	CellCount int
	// NeighbourCount, komşu kısıtının aday havuzunun büyüklüğüdür (ADR-03 izlemesi).
	//
	// İki yolda farklı anlam taşır ve bu bilinçlidir:
	//
	//	eski yol (Dominance = nil)  dilim merkezinde seçilen komşu sayısı
	//	harita (Dominance ≠ nil)    haritanın derinliği (TopK)
	//
	// Harita yolunda Δ(p) hesabına **tek** bir rakip girer (listenin ilk
	// non-serving girişi); derinlik o rakibin doğru bulunabilmesi için gereken
	// havuz büyüklüğüdür. İki yol arasında karşılaştırılabilir bir sayı
	// istemek yanıltıcı olurdu — alan bir izleme göstergesidir, bir ölçüt değil.
	NeighbourCount int
}

// Estimate, tek bir kayıttan olasılık kütlesi üretir (opts.Model varsayılan: ModelM3).
func Estimate(rec Record, inv *params.Inventory, grid *density.Grid, opts Options) (Result, error) {
	model := opts.Model
	if model == "" {
		model = ModelM3
	}
	return EstimateVariant(rec, inv, grid, opts, model)
}

// EstimateVariant, belirtilen model varyantıyla (M0, M1, M2, M3) olasılık kütlesi üretir (ADR-42).
//
// Formülasyon:
//
//	score_M(p) = w_geo(p) · [w_TA(p)]^I_TA · [w_radio(p)]^I_RF
//
// Burada:
//   - w_geo(p) = 1.0 (sektör arama bölgesi Region(sector) içindeki aday hücreler)
//   - w_TA(p) = TA halkası örtüşme oranı (yokluğunda / I_TA=0 iken 1.0)
//   - w_radio(p) = kapsama olasılığı · best-server kısıtı (yokluğunda / I_RF=0 iken 1.0)
//   - I_TA = 1 if model ∈ {M1, M3} else 0
//   - I_RF = 1 if model ∈ {M2, M3} else 0
//
// Tüm varyantlar aynı aday arama bölgesi (Region) üzerinde hesaplanır ve
// kütleleri sum(P_M(p)) = 1 olacak şekilde normalize edilir.
func EstimateVariant(rec Record, inv *params.Inventory, grid *density.Grid, opts Options, model ModelVariant) (Result, error) {
	if inv == nil || grid == nil {
		return Result{}, fmt.Errorf("kütle üretimi: envanter ve ızgara zorunlu")
	}
	if !model.Valid() {
		return Result{}, fmt.Errorf("kütle üretimi: geçersiz model varyantı %q (ADR-42)", model)
	}
	if model == "" {
		model = ModelM3
	}
	if err := opts.Config.Validate(); err != nil {
		return Result{}, fmt.Errorf("kütle üretimi (olay %s): %w", rec.EventID, err)
	}

	serving, ok := inv.Cell(rec.CellID)
	if !ok {
		return Result{}, fmt.Errorf("kütle üretimi (olay %s): hücre %s envanterde yok",
			rec.EventID, rec.CellID)
	}

	// Faz 2.1 Bölüm 2: Strict model-validity etkinse M0–M3 varyantlarının tamamında
	// ortak aday destek yarıçapının (`serving.RMaxM`) ve komşu baskınlık haritasının
	// 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1 karma (LOS+NLOS) geçerlilik sınırlarına
	// uyduğu doğrulanır; out-of-domain hücrede sessizce ağırlık hesaplanmaz.
	if opts.Config.StrictModelValidity {
		if err := rf.CheckMixedValidity(serving.Model, rf.Link{
			D2DM:    serving.RMaxM,
			HBSm:    serving.AntHeightM,
			HUTm:    opts.Config.UTHeightM,
			FreqMHz: serving.FreqMHz,
		}); err != nil {
			return Result{}, fmt.Errorf("kütle üretimi reddedildi (olay %s, hücre %s, model %s): %w: %v",
				rec.EventID, serving.ID, model, density.ErrOutOfDomain, err)
		}
		if (model == ModelM2 || model == ModelM3) && opts.Dominance != nil && !opts.Dominance.StrictDomain() {
			return Result{}, fmt.Errorf(
				"kütle üretimi reddedildi (olay %s, model %s): %w: StrictModelValidity=true iken Dominance haritası NewStrictDominance ile kurulmalıdır",
				rec.EventID, model, density.ErrOutOfDomain)
		}
	}

	// Arama bölgesi, fiziksel hüzmeden ayrı bir açıklık kullanır (ADR-36).
	// serving.BeamWidthDeg burada KULLANILMAZ; o, w_ang ve B1'in parametresidir.
	sector, err := geometry.NewSector(serving.Site, serving.AzimuthDeg,
		opts.searchWidthDeg(serving.BeamWidthDeg), serving.RMaxM)
	if err != nil {
		return Result{}, fmt.Errorf("kütle üretimi (olay %s): %w", rec.EventID, err)
	}

	region := grid.Region(sector)
	if len(region) == 0 {
		return Result{}, fmt.Errorf("kütle üretimi (olay %s): dilim hiçbir ızgara hücresi kapsamıyor "+
			"(r_max=%.1f m, çözünürlük=%.1f m)", rec.EventID, serving.RMaxM, grid.ResolutionM())
	}

	useTA := (model == ModelM1 || model == ModelM3)
	useRadio := (model == ModelM2 || model == ModelM3)

	var (
		taWeights []float64
		taUsed    bool
	)

	if useTA {
		// 4. TA penceresi ve örtüşme ağırlıkları
		window, err := newWindow(rec)
		if err != nil {
			return Result{}, fmt.Errorf("kütle üretimi (olay %s): %w", rec.EventID, err)
		}
		if !window.Enabled() {
			taWeights = make([]float64, len(region))
			for i := range taWeights {
				taWeights[i] = 1.0
			}
			taUsed = false
		} else {
			polygons := make([][]geo.Point, len(region))
			for i, a := range region {
				polygons[i] = grid.Corners(a)
			}
			var effective geometry.Window
			taWeights, effective = window.Weights(polygons, serving.Site)
			taUsed = effective.Enabled()
		}
	}

	weights := make([]float64, len(region))
	neighbourCount := 0

	switch {
	case !useTA && !useRadio:
		// ─── M0: Sektör geometrisi (w_geo) ──────────────────────────────────
		// Arama bölgesi aday hücreleri üzerinde tekbiçimli (uniform) dağılım.
		for i := range weights {
			weights[i] = 1.0
		}

	case useTA && !useRadio:
		// ─── M1: Sektör geometrisi + Timing Advance (w_geo · w_TA) ─────────
		// Yalnızca TA penceresi örtüşme ağırlığı; radyo modeli kapalıdır.
		copy(weights, taWeights)

	case !useTA && useRadio:
		// ─── M2: Sektör geometrisi + Radyo modeli (w_geo · w_rad) ───────────
		// Timing Advance kısıtı kapalıdır (w_TA = 1.0).
		if opts.Dominance != nil {
			for i, a := range region {
				p := grid.Center(a)
				var power float64
				if opts.Config.StrictModelValidity {
					var pErr error
					power, pErr = density.ReceivedPowerDBmChecked(serving, p, opts.Config.UTHeightM)
					if pErr != nil {
						return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, pErr)
					}
				} else {
					power = density.ReceivedPowerDBm(serving, p, opts.Config.UTHeightM)
				}

				w := density.RadialFrom(power, 1.0, opts.Config)
				if w == 0 {
					continue
				}
				if opts.IncludeAngular {
					w *= density.Angular(serving, p, opts.Config.UTHeightM)
				}
				w *= density.NeighbourFrom(opts.Dominance.MarginDB(serving.ID, power, a), opts.Config)
				weights[i] = w
			}
			neighbourCount = opts.Dominance.TopK()
		} else {
			neighbours := density.SelectNeighbours(inv, serving, sector.Centroid(),
				opts.NeighbourMaxCount, opts.Config.UTHeightM)
			if opts.Config.StrictModelValidity {
				for _, nb := range neighbours {
					if err := rf.CheckMixedValidity(nb.Model, rf.Link{
						D2DM: nb.RMaxM, HBSm: nb.AntHeightM, HUTm: opts.Config.UTHeightM, FreqMHz: nb.FreqMHz,
					}); err != nil {
						return Result{}, fmt.Errorf("kütle üretimi komşu reddedildi (olay %s, komşu %s): %w: %v",
							rec.EventID, nb.ID, density.ErrOutOfDomain, err)
					}
				}
			}
			neighbourCount = len(neighbours)

			for i, a := range region {
				p := grid.Center(a)

				if opts.Config.StrictModelValidity {
					power, pErr := density.ReceivedPowerDBmChecked(serving, p, opts.Config.UTHeightM)
					if pErr != nil {
						return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, pErr)
					}
					w := density.RadialFrom(power, 1.0, opts.Config)
					if w == 0 {
						continue
					}
					if opts.IncludeAngular {
						w *= density.Angular(serving, p, opts.Config.UTHeightM)
					}
					nbrW, nErr := density.NeighbourChecked(serving, neighbours, p, opts.Config)
					if nErr != nil {
						return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, nErr)
					}
					weights[i] = w * nbrW
					continue
				}

				w := density.Radial(serving, p, 1.0, opts.Config)
				if w == 0 {
					continue
				}
				if opts.IncludeAngular {
					w *= density.Angular(serving, p, opts.Config.UTHeightM)
				}
				w *= density.Neighbour(serving, neighbours, p, opts.Config)
				weights[i] = w
			}
		}

	case useTA && useRadio:
		// ─── M3: Sektör + TA + Radyo modeli (tam model) ────────────────────
		if opts.Dominance != nil {
			for i, a := range region {
				if taWeights[i] <= 0 {
					continue // halka bu hücreye değmiyor; güç hesabına hiç girme
				}
				p := grid.Center(a)

				var power float64
				if opts.Config.StrictModelValidity {
					var pErr error
					power, pErr = density.ReceivedPowerDBmChecked(serving, p, opts.Config.UTHeightM)
					if pErr != nil {
						return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, pErr)
					}
				} else {
					power = density.ReceivedPowerDBm(serving, p, opts.Config.UTHeightM)
				}

				w := density.RadialFrom(power, taWeights[i], opts.Config)
				if w == 0 {
					continue
				}
				if opts.IncludeAngular {
					w *= density.Angular(serving, p, opts.Config.UTHeightM)
				}
				w *= density.NeighbourFrom(opts.Dominance.MarginDB(serving.ID, power, a), opts.Config)
				weights[i] = w
			}
			neighbourCount = opts.Dominance.TopK()
		} else {
			neighbours := density.SelectNeighbours(inv, serving, sector.Centroid(),
				opts.NeighbourMaxCount, opts.Config.UTHeightM)
			if opts.Config.StrictModelValidity {
				for _, nb := range neighbours {
					if err := rf.CheckMixedValidity(nb.Model, rf.Link{
						D2DM: nb.RMaxM, HBSm: nb.AntHeightM, HUTm: opts.Config.UTHeightM, FreqMHz: nb.FreqMHz,
					}); err != nil {
						return Result{}, fmt.Errorf("kütle üretimi komşu reddedildi (olay %s, komşu %s): %w: %v",
							rec.EventID, nb.ID, density.ErrOutOfDomain, err)
					}
				}
			}
			neighbourCount = len(neighbours)

			for i, a := range region {
				if taWeights[i] <= 0 {
					continue
				}
				p := grid.Center(a)

				if opts.Config.StrictModelValidity {
					power, pErr := density.ReceivedPowerDBmChecked(serving, p, opts.Config.UTHeightM)
					if pErr != nil {
						return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, pErr)
					}
					w := density.RadialFrom(power, taWeights[i], opts.Config)
					if w == 0 {
						continue
					}
					if opts.IncludeAngular {
						w *= density.Angular(serving, p, opts.Config.UTHeightM)
					}
					nbrW, nErr := density.NeighbourChecked(serving, neighbours, p, opts.Config)
					if nErr != nil {
						return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, nErr)
					}
					weights[i] = w * nbrW
					continue
				}

				w := density.Radial(serving, p, taWeights[i], opts.Config)
				if w == 0 {
					continue
				}
				if opts.IncludeAngular {
					w *= density.Angular(serving, p, opts.Config.UTHeightM)
				}
				w *= density.Neighbour(serving, neighbours, p, opts.Config)
				weights[i] = w
			}
		}
	}

	// 7. Normalizasyon
	mass, err := density.Normalize(region, weights)
	if err != nil {
		return Result{}, fmt.Errorf("kütle üretimi (olay %s, model %s): %w", rec.EventID, model, err)
	}

	return Result{
		Mass:           mass,
		TAUsed:         taUsed,
		CellCount:      len(region),
		NeighbourCount: neighbourCount,
	}, nil
}

// newWindow, kayıttaki TA bilgisinden pencere kurar.
func newWindow(rec Record) (geometry.Window, error) {
	if rec.TAValue == nil {
		return geometry.NoWindow(), nil
	}
	return geometry.NewWindow(*rec.TAValue, rec.Technology)
}
