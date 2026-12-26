// T-E09-04 — Süpürme çıktısının yazımı.
//
// İki biçim üretilir ve ikisi de **kanıt izi** amaçlıdır:
//
//	CSV   satır başına bir (genişlik, yöntem, güven) ölçümü — grafiklenebilir
//	JSON  koşu meta verisi + tüm satırlar + türetilmiş K metrikleri
//
// Meta veri zorunludur: seed, run_id, λ, git SHA ve senaryo olmadan bir sayı
// tekrar üretilemez ve dolayısıyla bilimsel bir sonuç değildir.

package sweep

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// Meta, süpürmenin tekrar üretilebilmesi için gereken her şeydir.
type Meta struct {
	RunID           uuid.UUID `json:"run_id"`
	Scenario        string    `json:"scenario"`
	Morphology      string    `json:"morphology"`
	Seed            int64     `json:"seed"`
	GitSHA          string    `json:"git_sha"`
	Lambda          float64   `json:"lambda"`
	GridResolutionM float64   `json:"grid_resolution_m"`
	TAEnabled       bool      `json:"ta_enabled"`
	Technology      string    `json:"technology"`
	SampleSize      int       `json:"sample_size"`
	SampleLimit     int       `json:"sample_limit"`
	PartitionKey    string    `json:"partition_key"`
	IncludeAngular  bool      `json:"include_angular"`
	WidthsDeg       []float64 `json:"widths_deg"`
	StartedAt       time.Time `json:"started_at"`
	DurationS       float64   `json:"duration_s"`
}

// Report, tam süpürme çıktısıdır.
type Report struct {
	Meta       Meta        `json:"meta"`
	Rows       []Row       `json:"rows"`
	Reductions []Reduction `json:"reductions"`
}

// csvHeader, CSV sütun adlarıdır. Sıra WriteCSV ile birebir eşleşmelidir.
var csvHeader = []string{
	"run_id", "scenario", "morphology", "seed", "lambda",
	"search_width_deg", "method", "confidence",
	"n_events", "coverage_rate",
	"median_area_km2", "p90_area_km2", "p95_area_km2",
	"median_part_count", "p95_part_count",
	"median_region_cells", "grid_resolution_m", "elapsed_ms",
}

// WriteCSV, satırları CSV olarak yazar.
//
// Koşu kimliği her satırda yinelenir: dosyalar birleştirilip tek bir tabloda
// analiz edilebilmelidir (dört senaryo × beş genişlik).
func (r Report) WriteCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvHeader); err != nil {
		return fmt.Errorf("süpürme CSV başlığı: %w", err)
	}

	for _, row := range r.Rows {
		rec := []string{
			r.Meta.RunID.String(),
			r.Meta.Scenario,
			r.Meta.Morphology,
			strconv.FormatInt(r.Meta.Seed, 10),
			f(r.Meta.Lambda),
			f(row.SearchWidthDeg),
			row.Method,
			f(row.Confidence),
			strconv.Itoa(row.NEvents),
			f(row.CoverageRate),
			f(row.MedianAreaKM2),
			f(row.P90AreaKM2),
			f(row.P95AreaKM2),
			f(row.MedianPartCount),
			f(row.P95PartCount),
			f(row.MedianCells),
			f(row.GridResolutionM),
			strconv.FormatInt(row.ElapsedMS, 10),
		}
		if err := cw.Write(rec); err != nil {
			return fmt.Errorf("süpürme CSV satırı: %w", err)
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteJSON, tam raporu (meta + satırlar + K metrikleri) yazar.
func (r Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return fmt.Errorf("süpürme JSON: %w", err)
	}
	return nil
}

// Summary, terminalde okunabilir takas tablosudur.
//
// Sunulan asıl sonuç budur: genişlik arttıkça kapsama yükselir ve alan büyür.
// İki sütunun birlikte hareketi, K1 ile K3'ün aynı parametrenin iki ucu
// olduğunu tek bakışta gösterir.
func (r Report) Summary() string {
	out := fmt.Sprintf("arama bölgesi süpürmesi · senaryo %s (%s) · seed %d · λ=%.4f · %d olay\n",
		r.Meta.Scenario, r.Meta.Morphology, r.Meta.Seed, r.Meta.Lambda, r.Meta.SampleSize)
	out += "  genişlik  kapsama@90   M@90 alan     B1 alan       K2       K3   süre\n"
	for _, red := range r.Reductions {
		var elapsed int64
		for _, row := range r.Rows {
			if row.SearchWidthDeg == red.SearchWidthDeg {
				elapsed = row.ElapsedMS
				break
			}
		}
		out += fmt.Sprintf("  %6.0f°  %10.4f  %11.5f  %11.5f  %6.2f%%  %6.2f%%  %5.1fs\n",
			red.SearchWidthDeg, red.CoverageM90, red.MedianM90, red.MedianB1,
			red.K2*100, red.K3*100, float64(elapsed)/1000)
	}
	return out
}

// f, kayan noktayı tam duyarlıkta ve yerelden bağımsız biçimde yazar.
//
// %g yerine 'g'/-1 kullanılır: sayı en kısa tur-dönüşlü gösterimini alır,
// yani CSV'den geri okunduğunda bit düzeyinde aynı float64 elde edilir.
func f(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
