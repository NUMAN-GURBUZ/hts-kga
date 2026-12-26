package ablation

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
)

// ExportSummaryCSV, M0–M3 modellerinin olay-mikro, abone-makro ve abone-kümeli
// bootstrap güven aralıklarını içeren özet karşılaştırma tablosunu CSV formatında kaydeder.
func ExportSummaryCSV(res Result, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"scenario",
		"model",
		"lambda",
		"total_events",
		"successful_events",
		"success_rate",
		"coverage_50",
		"coverage_90",
		"coverage_95",
		"event_micro_coverage",
		"event_micro_ci95_lo",
		"event_micro_ci95_hi",
		"subscriber_macro_coverage",
		"subscriber_macro_median",
		"subscriber_macro_iqr",
		"subscriber_macro_ci95_lo",
		"subscriber_macro_ci95_hi",
		"subscriber_count",
		"micro_macro_diff",
		"heavy_caller_skew_warning",
		"bootstrap_replicates",
		"bootstrap_valid_replicates",
		"bootstrap_failed_replicates",
		"bootstrap_seed",
		"median_area_km2_50",
		"median_area_km2_90",
		"median_area_km2_95",
		"mean_area_km2_90",
		"mean_contour_mass_90",
		"full_support_area_km2",
		"full_support_coverage",
		"expected_randomized_area_50",
		"expected_randomized_area_90",
		"expected_randomized_area_95",
		"centroid_semantics",
		"median_error_m",
		"mean_error_m",
		"p90_error_m",
		"total_duration_ms",
		"avg_duration_ms_per_event",
	}
	if err := w.Write(header); err != nil {
		return err
	}

	modelOrder := []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3}
	for _, m := range modelOrder {
		stats, ok := res.Models[m]
		if !ok {
			continue
		}
		lambdaCell := "N/A"
		if stats.Lambda != nil {
			lambdaCell = fmt.Sprintf("%.6f", *stats.Lambda)
		}
		scnCell := stats.Scenario
		if scnCell == "" {
			scnCell = res.Scenario
		}
		fullAreaStr := "N/A"
		if stats.FullSupportAreaKM2 != nil {
			fullAreaStr = fmt.Sprintf("%.4f", *stats.FullSupportAreaKM2)
		}
		fullCovStr := "N/A"
		if stats.FullSupportCoverage != nil {
			fullCovStr = fmt.Sprintf("%.4f", *stats.FullSupportCoverage)
		}
		expRand50, expRand90, expRand95 := "N/A", "N/A", "N/A"
		if stats.ExpectedRandomizedArea != nil {
			expRand50 = fmt.Sprintf("%.4f", stats.ExpectedRandomizedArea.Alpha50)
			expRand90 = fmt.Sprintf("%.4f", stats.ExpectedRandomizedArea.Alpha90)
			expRand95 = fmt.Sprintf("%.4f", stats.ExpectedRandomizedArea.Alpha95)
		}
		row := []string{
			scnCell,
			string(stats.Model),
			lambdaCell,
			strconv.Itoa(stats.TotalEvents),
			strconv.Itoa(stats.SuccessfulEvents),
			fmt.Sprintf("%.4f", stats.SuccessRate),
			fmt.Sprintf("%.4f", stats.Coverage50),
			fmt.Sprintf("%.4f", stats.Coverage90),
			fmt.Sprintf("%.4f", stats.Coverage95),
			fmt.Sprintf("%.4f", stats.EventMicroCoverage),
			fmt.Sprintf("%.4f", stats.Bootstrap.EventMicroCI95.Lower),
			fmt.Sprintf("%.4f", stats.Bootstrap.EventMicroCI95.Upper),
			fmt.Sprintf("%.4f", stats.SubscriberMacroCov),
			fmt.Sprintf("%.4f", stats.SubscriberMacro.Median),
			fmt.Sprintf("%.4f", stats.SubscriberMacro.IQR),
			fmt.Sprintf("%.4f", stats.Bootstrap.SubscriberMacroCI95.Lower),
			fmt.Sprintf("%.4f", stats.Bootstrap.SubscriberMacroCI95.Upper),
			strconv.Itoa(stats.SubscriberMacro.SubscriberCount),
			fmt.Sprintf("%+.4f", stats.MicroMacroDiff),
			strconv.FormatBool(stats.HeavyCallerSkewWarn),
			strconv.Itoa(stats.Bootstrap.RequestedReplicates),
			strconv.Itoa(stats.Bootstrap.ValidReplicates),
			strconv.Itoa(stats.Bootstrap.FailedReplicates),
			strconv.FormatInt(stats.Bootstrap.BootstrapSeed, 10),
			fmt.Sprintf("%.4f", stats.MedianAreaKM2_50),
			fmt.Sprintf("%.4f", stats.MedianAreaKM2_90),
			fmt.Sprintf("%.4f", stats.MedianAreaKM2_95),
			fmt.Sprintf("%.4f", stats.MeanAreaKM2_90),
			fmt.Sprintf("%.4f", stats.MeanContourMass90),
			fullAreaStr,
			fullCovStr,
			expRand50,
			expRand90,
			expRand95,
			stats.CentroidSemantics,
			fmt.Sprintf("%.2f", stats.MedianErrorM),
			fmt.Sprintf("%.2f", stats.MeanErrorM),
			fmt.Sprintf("%.2f", stats.P90ErrorM),
			strconv.FormatInt(stats.TotalDurationMS, 10),
			fmt.Sprintf("%.3f", stats.AvgDurationPerEvtMS),
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// ExportEventsCSV, olay bazlı ayrıntılı sonuçları CSV formatında kaydeder.
func ExportEventsCSV(res Result, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"event_id",
		"subscriber_key",
		"model",
		"covered_50",
		"covered_90",
		"covered_95",
		"area_km2_90",
		"error_m",
		"cell_count",
	}
	if err := w.Write(header); err != nil {
		return err
	}

	for _, r := range res.EventRows {
		row := []string{
			r.EventID.String(),
			r.SubscriberKey,
			string(r.Model),
			strconv.FormatBool(r.Covered50),
			strconv.FormatBool(r.Covered90),
			strconv.FormatBool(r.Covered95),
			fmt.Sprintf("%.4f", r.AreaKM2_90),
			fmt.Sprintf("%.2f", r.ErrorM),
			strconv.Itoa(r.CellCount),
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// ExportBaselinesCSV, B0 ve B1 deterministik operatör taban çizgilerini M0–M3
// olasılıksal modellerinden AYRI bir referans dosyasına kaydeder (Faz 2.1 Bölüm 5).
func ExportBaselinesCSV(res Result, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"scenario",
		"baseline",
		"definition",
		"evaluated_events",
		"empirical_coverage",
		"subscriber_macro_coverage",
		"median_area_km2",
		"mean_area_km2",
		"median_error_m",
		"mean_error_m",
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, bm := range []core.Method{core.MethodB0, core.MethodB1} {
		b, ok := res.Baselines[bm]
		if !ok {
			continue
		}
		if err := w.Write([]string{
			res.Scenario,
			string(b.Method),
			b.Definition,
			strconv.Itoa(b.EvaluatedEvents),
			fmt.Sprintf("%.4f", b.EmpiricalCoverage),
			fmt.Sprintf("%.4f", b.SubscriberMacroCov),
			fmt.Sprintf("%.4f", b.MedianAreaKM2),
			fmt.Sprintf("%.4f", b.MeanAreaKM2),
			fmt.Sprintf("%.2f", b.MedianErrorM),
			fmt.Sprintf("%.2f", b.MeanErrorM),
		}); err != nil {
			return err
		}
	}
	return nil
}

// ExportJSON, deney meta verilerini ve özet istatistikleri JSON formatında kaydeder.
func ExportJSON(res Result, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	bytes, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, bytes, 0o644)
}
