// Package sweep, arama bölgesi genişliğinin (ADR-36) kapsama ve alan üzerindeki
// etkisini ölçer — T-E09-04.
//
// # Neden tek bir değer değil, bir eğri
//
// Arama bölgesini 65°'den 180°'ye genişletmek K1'i kurtarır ama K3'ü zayıflatır:
// kütle daha geniş bir alana yayılır, kontur büyür, "B1'e göre daralma" oranı
// düşer. İkisi aynı parametrenin iki ucudur.
//
// Bir kriteri kurtarmak için diğerini feda etmek — ve bunu tek bir sayıyla
// raporlamak — metrik kovalamaktır. Doğrusu takas eğrisini **ölçmek**: beş
// genişlik × dört senaryo, her nokta için (kapsama, medyan alan) çifti.
// Başarısız bir kriter böylece karakterize edilmiş bir tasarım uzayına dönüşür.
//
// # Neden `estimates` tablosuna yazmıyor
//
// Tam yol olay başına 5 satır yazar; beş genişlik × dört senaryo × 5.000 olay
// = 500.000 satır ve saatlerce PostGIS işi demektir. Süpürme bunun yerine
// kalibrasyonun ölçülmüş eşdeğerini kullanır (ADR-24):
//
//	ST_Covers(∪ hücreler, p)  ⟺  hücre(p) ∈ seçilen hücreler
//
// Alan ise `core.Shapes`'ten gelir — üretimde `estimates.area_km2`'ye yazılan
// **aynı** sayı, aynı izdüşümden. Yani süpürme ayrı bir hesap yolu değil,
// yazma adımı atlanmış aynı yoldur.
//
// # Taban çizgilerinin kapsaması analitik
//
// B0 bir dairedir, B1 bir dilim. Bir noktanın içlerinde olup olmadığı poligon
// üretmeden kesin olarak bilinir (mesafe ve açı testi). `core.Shapes`'in
// ürettiği poligonla aynı tanımdır; yalnızca ayrıklaştırma hatası yoktur.
package sweep

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/geometry"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// DefaultWidthsDeg, ölçülen arama genişlikleridir.
//
// 65° eski davranıştır (fiziksel hüzme genişliği), 120° site içi best-server
// diliminin tam karşılığı, 180° ADR-36 varsayılanı, 360° üst sınır.
var DefaultWidthsDeg = []float64{65, 90, 120, 180, 360}

// Sample, süpürmede kullanılan tek bir doğrulama olayıdır.
type Sample struct {
	EventID uuid.UUID
	CellID  uuid.UUID
	TAValue *int
	Truth   geo.WGS84
}

// loadSetSQL, doğrulama ('V') kümesini okur.
//
// Kalibrasyon kümesi ('C') **kasten** dışarıdadır (K4): süpürme bir ölçümdür,
// λ'nın ayarlandığı küme üzerinde ölçüm yapmak sonucu geçersiz kılardı.
// Sıra `(time, event_id)`'dir — kayan nokta toplamları sıraya duyarlıdır (K10).
const loadSetSQL = `
SELECT h.event_id, h.cell_id, h.ta_value,
       ST_Y(g.true_location::geometry) AS lat,
       ST_X(g.true_location::geometry) AS lon
  FROM hts_records h
  JOIN ground_truth g ON g.run_id = h.run_id AND g.event_id = h.event_id
 WHERE h.run_id = $1::uuid
   AND g.partition_key = 'V'
   AND g.covered = TRUE
 ORDER BY h.time, h.event_id`

// LoadValidationSet, koşunun 'V' kümesini okur ve istenirse seyreltir.
//
// limit > 0 ise `sampling.ExactSample` ile tam olarak o kadar olay seçilir:
// seçim karma sırasına göredir, tohuma bağlıdır ve girdi sırasından
// bağımsızdır. Özgün sıra korunur (K10).
func LoadValidationSet(ctx context.Context, db *pgxpool.Pool, runID uuid.UUID,
	limit int, seed int64) ([]Sample, error) {

	rows, err := db.Query(ctx, loadSetSQL, runID.String())
	if err != nil {
		return nil, fmt.Errorf("süpürme: 'V' kümesi okunamadı (%s): %w", runID, err)
	}
	defer rows.Close()

	var all []Sample
	for rows.Next() {
		var s Sample
		var taValue *int32
		if err := rows.Scan(&s.EventID, &s.CellID, &taValue, &s.Truth.Lat, &s.Truth.Lon); err != nil {
			return nil, fmt.Errorf("süpürme: satır okunamadı: %w", err)
		}
		if taValue != nil {
			v := int(*taValue)
			s.TAValue = &v
		}
		all = append(all, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("süpürme: 'V' kümesinde kapsanan olay yok (%s) — koşu tamamlandı mı?", runID)
	}
	if limit <= 0 || limit >= len(all) {
		return all, nil
	}

	ids := make([]uuid.UUID, len(all))
	for i, s := range all {
		ids[i] = s.EventID
	}
	keep := make(map[uuid.UUID]struct{}, limit)
	for _, id := range sampling.ExactSample(ids, limit, seed) {
		keep[id] = struct{}{}
	}

	out := make([]Sample, 0, limit)
	for _, s := range all {
		if _, ok := keep[s.EventID]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// Config, tek bir süpürme koşusunun parametreleridir.
type Config struct {
	// Inventory, koşunun şebeke envanteridir.
	Inventory *params.Inventory
	// Samples, ölçülecek doğrulama olaylarıdır.
	Samples []Sample
	// WidthsDeg, denenecek arama genişlikleridir.
	WidthsDeg []float64
	// GridResolutionM, ızgara adımıdır (senaryo config'i).
	GridResolutionM float64
	// Levels, güven seviyeleridir (senaryo config'i).
	Levels []float64
	// Density, kütle parametreleridir (λ dâhil).
	Density density.Config
	// NeighbourMaxCount, baskınlık haritasının derinliğidir.
	NeighbourMaxCount int
	// Technology, TA teknolojisidir; TAEnabled false ise yok sayılır.
	Technology ta.Technology
	// TAEnabled, senaryoda TA olup olmadığıdır.
	TAEnabled bool
	// IncludeAngular, w_ang'ın çarpıma katılıp katılmayacağıdır (ADR-18).
	IncludeAngular bool
}

// Row, tek bir (genişlik, yöntem, güven) üçlüsünün ölçüm satırıdır.
//
// Alan adları CSV başlıklarıyla birebir eşleşir; sütun sırası Columns()'tadır.
type Row struct {
	SearchWidthDeg  float64
	Method          string
	Confidence      float64
	NEvents         int
	CoverageRate    float64
	MedianAreaKM2   float64
	P90AreaKM2      float64
	P95AreaKM2      float64
	MedianPartCount float64
	P95PartCount    float64
	MedianCells     float64
	Lambda          float64
	GridResolutionM float64
	ElapsedMS       int64
}

// Result, bir süpürmenin tüm satırları ve türetilmiş K metrikleridir.
type Result struct {
	Rows []Row
	// Reductions, genişlik başına K2/K3 daralma oranlarıdır.
	Reductions []Reduction
}

// Reduction, M@90'ın taban çizgilerine göre medyan alan daralmasıdır.
//
// K2 ve K3'ün tanımıdır: 1 − alan(M@90) / alan(taban). Süpürmenin asıl
// çıktısı bu iki sayının kapsama ile birlikte nasıl hareket ettiğidir.
type Reduction struct {
	SearchWidthDeg float64
	// CoverageM90, M@90'ın ampirik kapsamasıdır (K1'in ölçütü).
	CoverageM90 float64
	MedianM90   float64
	MedianB0    float64
	MedianB1    float64
	// K2, B0'a göre daralma; K3, B1'e göre daralma.
	K2 float64
	K3 float64
}

// Run, tüm genişliklerde ölçümü yürütür.
//
// Genişlikler girdi sırasında işlenir ve her genişlik için **yeni** bir
// baskınlık haritası kurulur: harita ızgaraya bağlıdır ve ızgara genişlikten
// bağımsız olsa da, ısınma maliyetinin genişlik başına ayrı ölçülmesi
// süreyi doğru raporlar.
func Run(ctx context.Context, cfg Config) (Result, error) {
	if err := validate(cfg); err != nil {
		return Result{}, err
	}

	grid, err := density.NewGrid(cfg.GridResolutionM)
	if err != nil {
		return Result{}, fmt.Errorf("süpürme: ızgara: %w", err)
	}
	projector := cfg.Inventory.Projector()
	if projector == nil {
		return Result{}, fmt.Errorf("süpürme: envanterin izdüşümü yok")
	}

	levels := append([]float64(nil), cfg.Levels...)
	sort.Float64s(levels)

	var out Result
	for _, width := range cfg.WidthsDeg {
		started := time.Now()

		dominance, err := density.NewDominance(cfg.Inventory, grid, cfg.Density.UTHeightM,
			cfg.NeighbourMaxCount)
		if err != nil {
			return Result{}, fmt.Errorf("süpürme (%.0f°): baskınlık haritası: %w", width, err)
		}

		opts := core.Options{
			Config:            cfg.Density,
			NeighbourMaxCount: cfg.NeighbourMaxCount,
			IncludeAngular:    cfg.IncludeAngular,
			SearchWidthDeg:    width,
			Dominance:         dominance,
		}

		acc := newAccumulator(levels)
		for _, s := range cfg.Samples {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			if err := acc.observe(cfg, s, opts, grid, projector, levels); err != nil {
				return out, fmt.Errorf("süpürme (%.0f°, olay %s): %w", width, s.EventID, err)
			}
		}
		if acc.evaluated == 0 {
			return out, fmt.Errorf("süpürme (%.0f°): hiçbir olay değerlendirilemedi", width)
		}

		elapsed := time.Since(started).Milliseconds()
		rows := acc.rows(width, cfg.Density.Lambda, cfg.GridResolutionM, elapsed)
		out.Rows = append(out.Rows, rows...)
		out.Reductions = append(out.Reductions, reductionOf(rows))
	}
	return out, nil
}

func validate(cfg Config) error {
	switch {
	case cfg.Inventory == nil:
		return fmt.Errorf("süpürme: envanter zorunlu")
	case len(cfg.Samples) == 0:
		return fmt.Errorf("süpürme: örneklem boş")
	case len(cfg.WidthsDeg) == 0:
		return fmt.Errorf("süpürme: genişlik listesi boş")
	case len(cfg.Levels) == 0:
		return fmt.Errorf("süpürme: güven seviyesi listesi boş")
	case cfg.TAEnabled && !cfg.Technology.Valid():
		return fmt.Errorf("süpürme: TA açık ama teknoloji geçersiz")
	}
	for _, w := range cfg.WidthsDeg {
		if !(w > 0 && w <= 360) {
			return fmt.Errorf("süpürme: arama genişliği (0,360] olmalı (%g)", w)
		}
	}
	return cfg.Density.Validate()
}

// ─── Biriktirici ──────────────────────────────────────────────────────────────

// seriesKey, ölçüm serilerinin kimliğidir.
type seriesKey struct {
	method     string
	confidence float64
}

// series, tek bir (yöntem, güven) serisinin ham gözlemleridir.
type series struct {
	areas   []float64
	parts   []float64
	covered int
	total   int
}

type accumulator struct {
	byKey     map[seriesKey]*series
	order     []seriesKey
	cellCount []float64
	evaluated int
}

func newAccumulator(levels []float64) *accumulator {
	a := &accumulator{byKey: make(map[seriesKey]*series)}
	// Sıra sabittir: B0, B1, sonra artan güven seviyeleri.
	a.touch(seriesKey{string(core.MethodB0), core.SentinelConfidence})
	a.touch(seriesKey{string(core.MethodB1), core.SentinelConfidence})
	for _, l := range levels {
		a.touch(seriesKey{string(core.MethodM), l})
	}
	return a
}

func (a *accumulator) touch(k seriesKey) *series {
	s, ok := a.byKey[k]
	if !ok {
		s = &series{}
		a.byKey[k] = s
		a.order = append(a.order, k)
	}
	return s
}

// observe, tek bir olayı tüm yöntem/seviye serilerine işler.
func (a *accumulator) observe(cfg Config, s Sample, opts core.Options,
	grid *density.Grid, projector *geo.Projector, levels []float64) error {

	rec := core.Record{EventID: s.EventID, CellID: s.CellID, Technology: cfg.Technology}
	if cfg.TAEnabled {
		rec.TAValue = s.TAValue
	}

	res, err := core.Estimate(rec, cfg.Inventory, grid, opts)
	if err != nil {
		// Bölge boş kalabilir (enjeksiyon kural 1: envanterde olmayan hücre).
		// Olay atlanır; sayaç farkı satırlarda görünür.
		return nil //nolint:nilerr // atlama bilinçli, bkz. yorum
	}
	shapes, err := core.Shapes(rec, res, cfg.Inventory, grid, levels)
	if err != nil {
		return err
	}
	contours, err := core.Contours(res.Mass, grid, levels)
	if err != nil {
		return err
	}

	a.evaluated++
	a.cellCount = append(a.cellCount, float64(res.CellCount))

	cell, ok := cfg.Inventory.Cell(s.CellID)
	if !ok {
		return fmt.Errorf("hücre %s envanterde yok", s.CellID)
	}
	truth := projector.Forward(s.Truth)

	// Alan ve parça sayıları core.Shapes'ten (üretimle aynı sayı).
	for _, sh := range shapes {
		k := seriesKey{string(sh.Method), sh.Confidence}
		ser := a.touch(k)
		ser.areas = append(ser.areas, sh.AreaKM2)
		ser.parts = append(ser.parts, float64(sh.PartCount))
		ser.total++
	}

	// Kapsama: taban çizgilerinde analitik, M'de kontur üyeliği.
	if geo.Distance(cell.Site, truth) <= cell.RMaxM {
		a.touch(seriesKey{string(core.MethodB0), core.SentinelConfidence}).covered++
	}
	sector, err := geometry.NewSector(cell.Site, cell.AzimuthDeg, cell.BeamWidthDeg, cell.RMaxM)
	if err != nil {
		return err
	}
	if sector.Contains(truth) {
		a.touch(seriesKey{string(core.MethodB1), core.SentinelConfidence}).covered++
	}

	target := grid.At(truth)
	for _, c := range contours {
		for _, cellID := range c.Cells {
			if cellID == target {
				a.touch(seriesKey{string(core.MethodM), c.Level}).covered++
				break
			}
		}
	}
	return nil
}

// rows, biriken gözlemleri ölçüm satırlarına çevirir.
func (a *accumulator) rows(width, lambda, gridRes float64, elapsedMS int64) []Row {
	medianCells := percentile(a.cellCount, 0.50)

	out := make([]Row, 0, len(a.order))
	for _, k := range a.order {
		s := a.byKey[k]
		if s.total == 0 {
			continue
		}
		rate := 0.0
		if s.total > 0 {
			rate = float64(s.covered) / float64(s.total)
		}
		out = append(out, Row{
			SearchWidthDeg:  width,
			Method:          k.method,
			Confidence:      k.confidence,
			NEvents:         s.total,
			CoverageRate:    rate,
			MedianAreaKM2:   percentile(s.areas, 0.50),
			P90AreaKM2:      percentile(s.areas, 0.90),
			P95AreaKM2:      percentile(s.areas, 0.95),
			MedianPartCount: percentile(s.parts, 0.50),
			P95PartCount:    percentile(s.parts, 0.95),
			MedianCells:     medianCells,
			Lambda:          lambda,
			GridResolutionM: gridRes,
			ElapsedMS:       elapsedMS,
		})
	}
	return out
}

// reductionOf, bir genişliğin K2/K3 daralma oranlarını çıkarır.
//
// M@90 bulunamazsa (senaryo 0,90 seviyesini istemiyorsa) sıfır döner ve
// satır raporda "ölçülmedi" olarak görünür — uydurma bir sayı üretilmez.
func reductionOf(rows []Row) Reduction {
	r := Reduction{}
	var m90, b0, b1 *Row
	for i := range rows {
		switch {
		case rows[i].Method == string(core.MethodB0):
			b0 = &rows[i]
		case rows[i].Method == string(core.MethodB1):
			b1 = &rows[i]
		case rows[i].Method == string(core.MethodM) && rows[i].Confidence == 0.90:
			m90 = &rows[i]
		}
	}
	if len(rows) > 0 {
		r.SearchWidthDeg = rows[0].SearchWidthDeg
	}
	if m90 == nil {
		return r
	}
	r.CoverageM90, r.MedianM90 = m90.CoverageRate, m90.MedianAreaKM2
	if b0 != nil && b0.MedianAreaKM2 > 0 {
		r.MedianB0 = b0.MedianAreaKM2
		r.K2 = 1 - m90.MedianAreaKM2/b0.MedianAreaKM2
	}
	if b1 != nil && b1.MedianAreaKM2 > 0 {
		r.MedianB1 = b1.MedianAreaKM2
		r.K3 = 1 - m90.MedianAreaKM2/b1.MedianAreaKM2
	}
	return r
}

// percentile, doğrusal aradeğerlemeli yüzdelik döndürür.
//
// PostgreSQL'in `percentile_cont` tanımıyla aynıdır: metrik tablosundaki
// sayılarla süpürme sayıları karşılaştırılabilir olmalıdır.
func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if len(sorted) == 1 {
		return sorted[0]
	}

	pos := p * float64(len(sorted)-1)
	lo := int(pos)
	if lo >= len(sorted)-1 {
		return sorted[len(sorted)-1]
	}
	frac := pos - float64(lo)
	return sorted[lo] + frac*(sorted[lo+1]-sorted[lo])
}
