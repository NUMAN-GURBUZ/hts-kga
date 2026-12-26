// Package ablation, M0–M3 konum tahmin varyantlarının kontrollü bileşen çıkarma
// (ablation) deneyini ve karşılaştırmalı başarım ölçümünü yürütür (ADR-42, Faz 1.3).
//
// # Karşılaştırılan Modeller:
//
//	M0: Sektör geometrisi                   (w_geo)              — λ kullanmaz
//	M1: Sektör geometrisi + TA              (w_geo · w_TA)       — λ kullanmaz
//	M2: Sektör geometrisi + Radyo modeli    (w_geo · w_rad)      — λ_M2 kullanır
//	M3: Sektör geometrisi + TA + Radyo      (w_geo · w_TA · w_rad) — λ_M3 kullanır
//
// # İzolasyon ve İstatistiksel Doğruluk (K6, ADR-41, Faz 1.3):
//
//   - Hesaplama çekirdeği (`internal/analysis/core`) Ground Truth verisini göremez.
//   - Deney yalnızca bağımsız 'V' abone kümesini ölçer; 'C' kalibrasyon aboneleriyle
//     kesişim sıfırdır (`VerifyDisjointSubscribers`).
//   - Birincil metrik `event_micro_coverage`, ikincil metrik `subscriber_macro_coverage`
//     olup güven aralıkları olay bağımsızlığı varsaymadan abone-kümeli bootstrap ile üretilir.
//   - Deney çıktıları üretim `estimates` tablosuna yazılmaz.
package ablation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/baseline"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/geometry"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/event"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/calibration"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// Sample, deneyde kullanılan tek bir bağımsız doğrulama ('V') olayıdır.
type Sample struct {
	EventID      uuid.UUID
	PseudoMSISDN string
	AgentID      int
	CellID       uuid.UUID
	TAValue      *int
	Truth        geo.WGS84
}

const loadSetSQL = `
SELECT h.event_id, h.pseudo_msisdn, g.agent_id, h.cell_id, h.ta_value,
       ST_Y(g.true_location::geometry) AS lat,
       ST_X(g.true_location::geometry) AS lon
  FROM hts_records h
  JOIN ground_truth g ON g.run_id = h.run_id AND g.event_id = h.event_id
 WHERE h.run_id = $1::uuid
   AND g.partition_key = 'V'
   AND g.covered = TRUE
 ORDER BY h.time, h.event_id`

// LoadValidationSet, koşunun 'V' kümesini okur ve limit verilmişse tohumla seyreltir.
func LoadValidationSet(ctx context.Context, db *pgxpool.Pool, runID uuid.UUID,
	limit int, seed int64) ([]Sample, error) {

	rows, err := db.Query(ctx, loadSetSQL, runID.String())
	if err != nil {
		return nil, fmt.Errorf("ablation: 'V' kümesi okunamadı (%s): %w", runID, err)
	}
	defer rows.Close()

	var all []Sample
	for rows.Next() {
		var s Sample
		var taValue *int32
		if err := rows.Scan(&s.EventID, &s.PseudoMSISDN, &s.AgentID, &s.CellID, &taValue,
			&s.Truth.Lat, &s.Truth.Lon); err != nil {
			return nil, fmt.Errorf("ablation: satır okunamadı: %w", err)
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
		return nil, fmt.Errorf("ablation: 'V' kümesinde kapsanan olay yok (%s) — koşu tamamlandı mı?", runID)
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

// VerifyDisjointSubscribers, kalibrasyon ('C') ve doğrulama ('V') kümeleri
// arasında hem kanonik `pseudo_msisdn` hem de `agent_id` üzerinden abone
// kesişiminin sıfır olduğunu (`C_agents ∩ V_agents = ∅`) ve kimliklerin
// boş/geçersiz olmadığını denetler (fail-closed).
func VerifyDisjointSubscribers(calib []calibration.Sample, val []Sample) error {
	if len(calib) == 0 {
		return fmt.Errorf("ablation: kalibrasyon ('C') kümesi boş olamaz")
	}
	if len(val) == 0 {
		return fmt.Errorf("ablation: doğrulama ('V') kümesi boş olamaz")
	}

	cSubs := make(map[string]int, len(calib))
	cAgents := make(map[int]string, len(calib))

	for i, c := range calib {
		if err := split.ValidateSubscriberKey(c.PseudoMSISDN); err != nil {
			return fmt.Errorf("kalibrasyon örneği [%d] (olay %s): %w", i, c.EventID, err)
		}
		if c.AgentID < 0 {
			return fmt.Errorf("kalibrasyon örneği [%d] (olay %s): agent_id negatif olamaz (%d)",
				i, c.EventID, c.AgentID)
		}
		if prevAgent, ok := cSubs[c.PseudoMSISDN]; ok && prevAgent != c.AgentID {
			return fmt.Errorf("kalibrasyon kümesi kimlik tutarsızlığı: pseudo_msisdn %q birden fazla agent_id (%d, %d) ile eşleşiyor",
				c.PseudoMSISDN, prevAgent, c.AgentID)
		}
		if prevSub, ok := cAgents[c.AgentID]; ok && prevSub != c.PseudoMSISDN {
			return fmt.Errorf("kalibrasyon kümesi kimlik tutarsızlığı: agent_id %d birden fazla pseudo_msisdn ile eşleşiyor",
				c.AgentID)
		}
		cSubs[c.PseudoMSISDN] = c.AgentID
		cAgents[c.AgentID] = c.PseudoMSISDN
	}

	vSubs := make(map[string]int, len(val))
	vAgents := make(map[int]string, len(val))
	leakedSubs := make(map[string]struct{})
	leakedAgents := make(map[int]struct{})

	for i, v := range val {
		if err := split.ValidateSubscriberKey(v.PseudoMSISDN); err != nil {
			return fmt.Errorf("doğrulama örneği [%d] (olay %s): %w", i, v.EventID, err)
		}
		if v.AgentID < 0 {
			return fmt.Errorf("doğrulama örneği [%d] (olay %s): agent_id negatif olamaz (%d)",
				i, v.EventID, v.AgentID)
		}
		if prevAgent, ok := vSubs[v.PseudoMSISDN]; ok && prevAgent != v.AgentID {
			return fmt.Errorf("doğrulama kümesi kimlik tutarsızlığı: pseudo_msisdn %q birden fazla agent_id (%d, %d) ile eşleşiyor",
				v.PseudoMSISDN, prevAgent, v.AgentID)
		}
		if prevSub, ok := vAgents[v.AgentID]; ok && prevSub != v.PseudoMSISDN {
			return fmt.Errorf("doğrulama kümesi kimlik tutarsızlığı: agent_id %d birden fazla pseudo_msisdn ile eşleşiyor",
				v.AgentID)
		}
		vSubs[v.PseudoMSISDN] = v.AgentID
		vAgents[v.AgentID] = v.PseudoMSISDN

		if _, ok := cSubs[v.PseudoMSISDN]; ok {
			leakedSubs[v.PseudoMSISDN] = struct{}{}
		}
		if _, ok := cAgents[v.AgentID]; ok {
			leakedAgents[v.AgentID] = struct{}{}
		}
	}

	if len(leakedSubs) > 0 || len(leakedAgents) > 0 {
		return fmt.Errorf(
			"bilimsel veri sızıntısı (C_agents ∩ V_agents ≠ ∅): %d abone takma adı / %d agent_id "+
				"hem 'C' hem 'V' kümesinde bulundu",
			len(leakedSubs), len(leakedAgents))
	}
	return nil
}

// VerifyMinimumValidationSubscribers, deney kabul kontrolü olarak doğrulama ('V')
// kümesinde en az `minSubscribers` (varsayılan 100) bağımsız abone bulunduğunu denetler.
func VerifyMinimumValidationSubscribers(samples []Sample, minSubscribers int) (int, error) {
	if minSubscribers <= 0 {
		minSubscribers = DefaultMinValidationSubscribers
	}
	n := countValidationSubscribers(samples)
	if n < minSubscribers {
		return n, fmt.Errorf(
			"ablation kabul kontrolü reddedildi: doğrulama ('V') kümesinde %d bağımsız abone var, "+
				"güvenilir abone-kümeli bootstrap için en az %d VAL abonesi gereklidir "+
				"(80/20 bölme için başlangıç hedefi >= %d toplam abone)",
			n, minSubscribers, InitialTotalSubscribersHeuristic80_20)
	}
	return n, nil
}

// Config, ablation deneyinin parametreleridir.
type Config struct {
	// ExperimentRunID (veya geriye dönük RunID), değerlendirilen ('V') koşunun kimliğidir.
	ExperimentRunID uuid.UUID
	RunID           uuid.UUID
	ExperimentSeed  int64
	Seed            int64

	// Kalibrasyon veri kümesi ve manifest izlenebilirlik alanları (Faz 1.3 §2)
	CalibrationRunID          uuid.UUID
	CalibrationSeed           int64
	CalibrationManifestFile   string
	CalibrationManifestSHA256 string

	Scenario       string
	Morphology     string
	RadioModel     string
	GitSHA         string
	CodeIdentity   *codeid.Identity
	HMACKeyVersion string
	SplitMode      string
	SplitVersion   string
	ConfigHash     string
	LambdaSource   string

	Inventory         *params.Inventory
	GridResolutionM   float64
	SearchWidthDeg    float64
	Levels            []float64
	Density           density.Config
	ModelLambdas      map[core.ModelVariant]float64
	Calibrations      map[core.ModelVariant]calibration.Result
	NeighbourMaxCount int
	Technology        ta.Technology
	TAEnabled         bool
	IncludeAngular    bool
	Samples           []Sample

	// İstatistik ve Abone-Kümeli Bootstrap ayarları (Faz 1.3 §4 & §5)
	BootstrapReplicates      int   // 0 ise DefaultBootstrapReplicates (2000); nihai deneyde 5000
	BootstrapSeed            int64 // 0 ise ExperimentSeed'den deterministik türetilir
	MinValidationSubscribers int   // 0 ise DefaultMinValidationSubscribers (100)
	EnforceMinSubscribers    bool  // true ise < MinValidationSubscribers durumunda hata döner
}

// ExpectedRandomizedAreas, tekbiçimli (M0) tam destek dağılımında rastgeleleştirilmiş
// α-seviye kuralının analitik beklenen alanlarıdır (`α · full_support_area`).
//
// UYARI (Faz 2.1 Bölüm 1): Bu değerler yalnızca skaler analitik beklentilerdir;
// gerçek bir poligon, hücre kümesi veya gerçek bir centroid üretmez ve öyle sunulmamalıdır.
type ExpectedRandomizedAreas struct {
	Alpha50              float64 `json:"alpha_50"`
	Alpha90              float64 `json:"alpha_90"`
	Alpha95              float64 `json:"alpha_95"`
	AnalyticalScalarOnly bool    `json:"analytical_scalar_only"`
	Note                 string  `json:"note"`
}

// BaselineStats, M0–M3 olasılıksal modellerinden AYRI raporlanan deterministik
// operatör taban çizgisi (B0: 360° daire, B1: 65° fiziksel hüzme dilimi) referanslarıdır.
type BaselineStats struct {
	Method             core.Method `json:"method"`
	Definition         string      `json:"definition"`
	EvaluatedEvents    int         `json:"evaluated_events"`
	EmpiricalCoverage  float64     `json:"empirical_coverage"`
	SubscriberMacroCov float64     `json:"subscriber_macro_coverage"`
	MedianAreaKM2      float64     `json:"median_area_km2"`
	MeanAreaKM2        float64     `json:"mean_area_km2"`
	MedianErrorM       float64     `json:"median_error_m"`
	MeanErrorM         float64     `json:"mean_error_m"`
}

// ModelStats, bir model varyantının özet başarım, mikro/makro kapsama ve
// abone-kümeli bootstrap güven aralığı göstergeleridir.
type ModelStats struct {
	Model                  core.ModelVariant        `json:"model"`
	Scenario               string                   `json:"scenario,omitempty"`
	Lambda                 *float64                 `json:"lambda,omitempty"`
	TotalEvents            int                      `json:"total_events"`
	SuccessfulEvents       int                      `json:"successful_events"`
	SuccessRate            float64                  `json:"success_rate"`
	Coverage50             float64                  `json:"coverage_50"`
	Coverage90             float64                  `json:"coverage_90"`
	Coverage95             float64                  `json:"coverage_95"`
	MeanContourMass90      float64                  `json:"mean_contour_mass_90"`
	EventMicroCoverage     float64                  `json:"event_micro_coverage"`
	SubscriberMacroCov     float64                  `json:"subscriber_macro_coverage"`
	SubscriberMacro        SubscriberMacroStats     `json:"subscriber_macro"`
	MicroMacroDiff         float64                  `json:"micro_macro_diff"`
	HeavyCallerSkewWarn    bool                     `json:"heavy_caller_skew_warning"`
	Bootstrap              BootstrapReport          `json:"bootstrap"`
	PerSubscriber          []SubscriberCoverage     `json:"per_subscriber,omitempty"`
	MedianAreaKM2_50       float64                  `json:"median_area_km2_50"`
	MedianAreaKM2_90       float64                  `json:"median_area_km2_90"`
	MedianAreaKM2_95       float64                  `json:"median_area_km2_95"`
	MeanAreaKM2_90         float64                  `json:"mean_area_km2_90"`
	FullSupportAreaKM2     *float64                 `json:"full_support_area_km2,omitempty"`
	FullSupportMeanAreaKM2 *float64                 `json:"full_support_mean_area_km2,omitempty"`
	FullSupportCoverage    *float64                 `json:"full_support_coverage,omitempty"`
	ExpectedRandomizedArea *ExpectedRandomizedAreas `json:"expected_randomized_area,omitempty"`
	CentroidSemantics      string                   `json:"centroid_semantics,omitempty"`
	MedianErrorM           float64                  `json:"median_error_m"`
	MeanErrorM             float64                  `json:"mean_error_m"`
	P90ErrorM              float64                  `json:"p90_error_m"`
	TotalDurationMS        int64                    `json:"total_duration_ms"`
	AvgDurationPerEvtMS    float64                  `json:"avg_duration_per_event_ms"`
}

// EventMetric, tek bir olayın ve modelin detay çıktısıdır.
type EventMetric struct {
	EventID       uuid.UUID         `json:"event_id"`
	SubscriberKey string            `json:"subscriber_key,omitempty"`
	Model         core.ModelVariant `json:"model"`
	Covered50     bool              `json:"covered_50"`
	Covered90     bool              `json:"covered_90"`
	Covered95     bool              `json:"covered_95"`
	AreaKM2_90    float64           `json:"area_km2_90"`
	ErrorM        float64           `json:"error_m"`
	CellCount     int               `json:"cell_count"`
}

// Result, deneyin tüm modeller için ürettiği karşılaştırma sonucudur (`meta.json`).
type Result struct {
	ExperimentRunID           uuid.UUID                                `json:"experiment_run_id"`
	RunID                     uuid.UUID                                `json:"run_id"`
	ExperimentSeed            int64                                    `json:"experiment_seed"`
	Seed                      int64                                    `json:"seed"`
	CalibrationRunID          uuid.UUID                                `json:"calibration_run_id,omitempty"`
	CalibrationSeed           int64                                    `json:"calibration_seed,omitempty"`
	CalibrationManifestFile   string                                   `json:"calibration_manifest_file,omitempty"`
	CalibrationManifestSHA256 string                                   `json:"calibration_manifest_sha256,omitempty"`
	CrossSeedEvaluation       bool                                     `json:"cross_seed_evaluation"`
	Scenario                  string                                   `json:"scenario"`
	Morphology                string                                   `json:"morphology,omitempty"`
	RadioModel                string                                   `json:"radio_model,omitempty"`
	GitSHA                    string                                   `json:"git_sha"`
	CodeIdentity              codeid.Identity                          `json:"code_identity"`
	HMACKeyVersion            string                                   `json:"hmac_key_version,omitempty"`
	SplitMode                 string                                   `json:"split_mode"`
	SplitVersion              string                                   `json:"split_version"`
	ConfigHash                string                                   `json:"config_hash,omitempty"`
	SearchWidthDeg            float64                                  `json:"search_width_deg"`
	IncludeAngular            bool                                     `json:"include_angular"`
	StrictModelValidity       bool                                     `json:"strict_model_validity"`
	EqualEvaluatedEventSets   bool                                     `json:"equal_evaluated_event_sets"`
	EvaluatedEventCount       int                                      `json:"evaluated_event_count"`
	SubscriberCount           int                                      `json:"subscriber_count"`
	MinSubscribersTarget      int                                      `json:"min_validation_subscribers_target"`
	SubscribersSufficient     bool                                     `json:"validation_subscribers_sufficient"`
	BootstrapReplicates       int                                      `json:"bootstrap_replicates"`
	BootstrapSeed             int64                                    `json:"bootstrap_seed"`
	LambdaSource              string                                   `json:"lambda_source,omitempty"`
	ModelLambdas              map[core.ModelVariant]float64            `json:"model_lambdas"`
	Calibrations              map[core.ModelVariant]calibration.Result `json:"calibrations,omitempty"`
	Timestamp                 time.Time                                `json:"timestamp"`
	Models                    map[core.ModelVariant]ModelStats         `json:"models"`
	Baselines                 map[core.Method]BaselineStats            `json:"baselines"`
	EventRows                 []EventMetric                            `json:"event_rows"`
}

// VerifyEqualEvaluatedEventSets, M0, M1, M2 ve M3 modellerinin tam olarak aynı
// sayıda ve birebir aynı sıralı `EventID` kümesi üzerinde değerlendirildiğini
// doğrular (Faz 2.1 Bölüm 5 karşılaştırma adaleti kontrolü).
func VerifyEqualEvaluatedEventSets(byModel map[core.ModelVariant][]uuid.UUID) error {
	required := []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3}
	ref, ok := byModel[core.ModelM0]
	if !ok {
		return fmt.Errorf("ablation adillik denetimi: M0 değerlendirilen olay listesi eksik")
	}
	if len(ref) == 0 {
		return fmt.Errorf("ablation adillik denetimi: M0 hiçbir olayı değerlendiremedi")
	}
	for _, m := range required[1:] {
		cur, exists := byModel[m]
		if !exists {
			return fmt.Errorf("ablation adillik denetimi: %s değerlendirilen olay listesi eksik", m)
		}
		if len(cur) != len(ref) {
			return fmt.Errorf(
				"ablation adillik ihlali (EqualEvaluatedEventSets=false): %s modeli %d olay değerlendirdi, M0 ise %d olay değerlendirdi",
				m, len(cur), len(ref))
		}
		for i := range ref {
			if cur[i] != ref[i] {
				return fmt.Errorf(
					"ablation adillik ihlali (EqualEvaluatedEventSets=false): %d. olayda %s (%s) != M0 (%s)",
					i, m, cur[i], ref[i])
			}
		}
	}
	return nil
}

func resolveModelLambdas(cfg Config) (map[core.ModelVariant]float64, error) {
	if len(cfg.ModelLambdas) == 0 {
		if err := cfg.Density.Validate(); err != nil {
			return nil, fmt.Errorf("ablation: %w", err)
		}
		return map[core.ModelVariant]float64{
			core.ModelM2: cfg.Density.Lambda,
			core.ModelM3: cfg.Density.Lambda,
		}, nil
	}

	for m := range cfg.ModelLambdas {
		if !calibration.NeedsRadioCalibration(m) {
			return nil, fmt.Errorf("ablation: %s modeli radyo λ parametresi kullanmaz; ModelLambdas içinde yer alamaz", m)
		}
	}

	resolved := make(map[core.ModelVariant]float64, 2)
	for _, m := range []core.ModelVariant{core.ModelM2, core.ModelM3} {
		v, ok := cfg.ModelLambdas[m]
		if !ok {
			return nil, fmt.Errorf("ablation: %s modeli için açık λ değeri eksik", m)
		}
		d := cfg.Density
		d.Lambda = v
		if err := d.Validate(); err != nil {
			return nil, fmt.Errorf("ablation (%s): %w", m, err)
		}
		resolved[m] = v
	}
	if !cfg.TAEnabled && math.Abs(resolved[core.ModelM2]-resolved[core.ModelM3]) > 1e-9 {
		return nil, fmt.Errorf("ablation: TA kapalıyken M2 ve M3 λ değerleri ayrışamaz (%.6f != %.6f)",
			resolved[core.ModelM2], resolved[core.ModelM3])
	}
	return resolved, nil
}

func countValidationSubscribers(samples []Sample) int {
	subs := make(map[string]struct{}, len(samples))
	for _, s := range samples {
		subs[canonicalSubscriberKey(s.PseudoMSISDN, s.AgentID)] = struct{}{}
	}
	return len(subs)
}

// Run, M0, M1, M2 ve M3 modellerini aynı 'V' olay kohortunda kendi kalibrasyon
// parametreleriyle çalıştırır, mikro/makro kapsamaları ve abone-kümeli bootstrap
// %95 güven aralıklarını hesaplar.
func Run(ctx context.Context, cfg Config) (Result, error) {
	if cfg.Inventory == nil {
		return Result{}, fmt.Errorf("ablation: envanter zorunlu")
	}
	if len(cfg.Samples) == 0 {
		return Result{}, fmt.Errorf("ablation: örneklem boş")
	}

	minSubs := cfg.MinValidationSubscribers
	if minSubs <= 0 {
		minSubs = DefaultMinValidationSubscribers
	}
	subCount := countValidationSubscribers(cfg.Samples)
	if cfg.EnforceMinSubscribers && subCount < minSubs {
		_, err := VerifyMinimumValidationSubscribers(cfg.Samples, minSubs)
		return Result{}, err
	}

	resolvedLambdas, err := resolveModelLambdas(cfg)
	if err != nil {
		return Result{}, err
	}

	grid, err := density.NewGrid(cfg.GridResolutionM)
	if err != nil {
		return Result{}, fmt.Errorf("ablation: ızgara: %w", err)
	}
	projector := cfg.Inventory.Projector()
	if projector == nil {
		return Result{}, fmt.Errorf("ablation: izdüşüm yok")
	}

	levels := cfg.Levels
	if len(levels) == 0 {
		levels = []float64{0.50, 0.90, 0.95}
	}
	sort.Float64s(levels)

	var dominance *density.Dominance
	if cfg.Density.StrictModelValidity {
		dominance, err = density.NewStrictDominance(cfg.Inventory, grid, rf.UTHeightM, cfg.NeighbourMaxCount)
	} else {
		dominance, err = density.NewDominance(cfg.Inventory, grid, rf.UTHeightM, cfg.NeighbourMaxCount)
	}
	if err != nil {
		return Result{}, fmt.Errorf("ablation: baskınlık haritası: %w", err)
	}

	models := []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3}
	optsByModel := make(map[core.ModelVariant]core.Options, len(models))
	for _, m := range models {
		d := cfg.Density
		if lam, ok := resolvedLambdas[m]; ok {
			d.Lambda = lam
		} else {
			d.Lambda = 1.0
		}
		optsByModel[m] = core.Options{
			Config:            d,
			NeighbourMaxCount: cfg.NeighbourMaxCount,
			IncludeAngular:    cfg.IncludeAngular,
			SearchWidthDeg:    cfg.SearchWidthDeg,
			Dominance:         dominance,
			Model:             m,
		}
	}

	type modelAccumulator struct {
		covered50        int
		covered90        int
		covered95        int
		fullSupportHits  int
		areas50          []float64
		areas90          []float64
		areas95          []float64
		fullSupportAreas []float64
		contourMasses90  []float64
		errors           []float64
		successful       int
		durationNS       int64
		perSub           map[string]*SubscriberCoverage
		evaluatedIDs     []uuid.UUID
	}

	type baselineAccumulator struct {
		evaluated int
		covered   int
		areasKM2  []float64
		errorsM   []float64
		subHits   map[string][2]int // [covered, total]
	}

	// Her model için tüm VAL abonelerini önceden kaydet (0 geçerli olayı kalan
	// aboneler bile küme-bootstrap paydasında dürüstçe izlenir).
	allSubKeys := make(map[string]int, subCount)
	for _, s := range cfg.Samples {
		k := canonicalSubscriberKey(s.PseudoMSISDN, s.AgentID)
		allSubKeys[k]++
	}

	accs := make(map[core.ModelVariant]*modelAccumulator, len(models))
	for _, m := range models {
		ps := make(map[string]*SubscriberCoverage, len(allSubKeys))
		for k, tot := range allSubKeys {
			ps[k] = &SubscriberCoverage{
				SubscriberKey: k,
				TotalEvents:   tot,
			}
		}
		accs[m] = &modelAccumulator{
			areas50:          make([]float64, 0, len(cfg.Samples)),
			areas90:          make([]float64, 0, len(cfg.Samples)),
			areas95:          make([]float64, 0, len(cfg.Samples)),
			fullSupportAreas: make([]float64, 0, len(cfg.Samples)),
			contourMasses90:  make([]float64, 0, len(cfg.Samples)),
			errors:           make([]float64, 0, len(cfg.Samples)),
			perSub:           ps,
			evaluatedIDs:     make([]uuid.UUID, 0, len(cfg.Samples)),
		}
	}

	baseAccs := map[core.Method]*baselineAccumulator{
		core.MethodB0: {
			areasKM2: make([]float64, 0, len(cfg.Samples)),
			errorsM:  make([]float64, 0, len(cfg.Samples)),
			subHits:  make(map[string][2]int, len(allSubKeys)),
		},
		core.MethodB1: {
			areasKM2: make([]float64, 0, len(cfg.Samples)),
			errorsM:  make([]float64, 0, len(cfg.Samples)),
			subHits:  make(map[string][2]int, len(allSubKeys)),
		},
	}

	eventRows := make([]EventMetric, 0, len(cfg.Samples)*len(models))
	hexAreaKM2 := grid.CellAreaM2() / 1e6

	for _, s := range cfg.Samples {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		default:
		}

		subKey := canonicalSubscriberKey(s.PseudoMSISDN, s.AgentID)
		truthENU := projector.Forward(s.Truth)
		truthTarget := grid.At(truthENU)

		rec := core.Record{
			EventID:    s.EventID,
			CellID:     s.CellID,
			Technology: cfg.Technology,
		}
		if cfg.TAEnabled {
			rec.TAValue = s.TAValue
		}

		allModelsEvaluated := true
		for _, m := range models {
			t0 := time.Now()
			res, estErr := core.EstimateVariant(rec, cfg.Inventory, grid, optsByModel[m], m)
			elapsed := time.Since(t0)

			acc := accs[m]
			acc.durationNS += elapsed.Nanoseconds()

			if estErr != nil {
				if errors.Is(estErr, density.ErrOutOfDomain) {
					return Result{}, fmt.Errorf("ablation strict model-validity hatası: %w", estErr)
				}
				allModelsEvaluated = false
				continue
			}

			contours, cErr := core.Contours(res.Mass, grid, levels)
			if cErr != nil {
				allModelsEvaluated = false
				continue
			}

			acc.successful++
			acc.evaluatedIDs = append(acc.evaluatedIDs, s.EventID)
			subStat := acc.perSub[subKey]
			subStat.EvaluatedEvents++

			fullAreaKM2 := float64(res.CellCount) * hexAreaKM2
			acc.fullSupportAreas = append(acc.fullSupportAreas, fullAreaKM2)
			if _, inSupport := res.Mass[truthTarget]; inSupport {
				acc.fullSupportHits++
			}

			var (
				c50Covered, c90Covered, c95Covered bool
				area50, area90, area95             float64
				mass90                             float64
				centroid90                         geo.Point
			)

			for _, c := range contours {
				covered := false
				for _, cellID := range c.Cells {
					if cellID == truthTarget {
						covered = true
						break
					}
				}
				area := float64(len(c.Cells)) * hexAreaKM2

				switch {
				case math.Abs(c.Level-0.50) < 0.01:
					c50Covered = covered
					area50 = area
				case math.Abs(c.Level-0.90) < 0.01:
					c90Covered = covered
					area90 = area
					mass90 = c.Mass
					centroid90 = c.Centroid
				case math.Abs(c.Level-0.95) < 0.01:
					c95Covered = covered
					area95 = area
				}
			}
			// Yalnızca tek seviye (örn. [0.90]) verilmişse mass90 doldurulmuş olur.
			if mass90 == 0 && len(contours) > 0 {
				mass90 = contours[len(contours)-1].Mass
			}
			acc.contourMasses90 = append(acc.contourMasses90, mass90)

			if c50Covered {
				acc.covered50++
				subStat.Covered50++
			}
			if c90Covered {
				acc.covered90++
				subStat.Covered90++
			}
			if c95Covered {
				acc.covered95++
				subStat.Covered95++
			}

			acc.areas50 = append(acc.areas50, area50)
			acc.areas90 = append(acc.areas90, area90)
			acc.areas95 = append(acc.areas95, area95)

			posErrorM := geo.Distance(centroid90, truthENU)
			acc.errors = append(acc.errors, posErrorM)

			eventRows = append(eventRows, EventMetric{
				EventID:       s.EventID,
				SubscriberKey: subKey,
				Model:         m,
				Covered50:     c50Covered,
				Covered90:     c90Covered,
				Covered95:     c95Covered,
				AreaKM2_90:    area90,
				ErrorM:        posErrorM,
				CellCount:     res.CellCount,
			})
		}

		// B0 ve B1 operatör taban çizgileri M0–M3 modellerinden ayrı olarak aynı
		// değerlendirilen olaylar üzerinde hesaplanır (Faz 2.1 Bölüm 5).
		if allModelsEvaluated {
			if serving, ok := cfg.Inventory.Cell(s.CellID); ok {
				if b0MP, b0Err := baseline.B0(serving.Site, serving.RMaxM); b0Err == nil {
					ba := baseAccs[core.MethodB0]
					ba.evaluated++
					pair := ba.subHits[subKey]
					pair[1]++
					if b0MP.Contains(truthENU) {
						ba.covered++
						pair[0]++
					}
					ba.subHits[subKey] = pair
					ba.areasKM2 = append(ba.areasKM2, b0MP.Project(projector).AreaKM2())
					ba.errorsM = append(ba.errorsM, geo.Distance(b0MP.Centroid(), truthENU))
				}
				if physSec, sErr := geometry.NewSector(serving.Site, serving.AzimuthDeg, serving.BeamWidthDeg, serving.RMaxM); sErr == nil {
					if b1MP, b1Err := baseline.B1(physSec); b1Err == nil {
						ba := baseAccs[core.MethodB1]
						ba.evaluated++
						pair := ba.subHits[subKey]
						pair[1]++
						if b1MP.Contains(truthENU) {
							ba.covered++
							pair[0]++
						}
						ba.subHits[subKey] = pair
						ba.areasKM2 = append(ba.areasKM2, b1MP.Project(projector).AreaKM2())
						ba.errorsM = append(ba.errorsM, geo.Distance(b1MP.Centroid(), truthENU))
					}
				}
			}
		}
	}

	evalByModel := make(map[core.ModelVariant][]uuid.UUID, len(models))
	for _, m := range models {
		evalByModel[m] = accs[m].evaluatedIDs
	}
	if err := VerifyEqualEvaluatedEventSets(evalByModel); err != nil {
		return Result{}, err
	}
	evaluatedEventCount := len(evalByModel[core.ModelM0])

	expRunID := cfg.ExperimentRunID
	if expRunID == uuid.Nil {
		expRunID = cfg.RunID
	}
	expSeed := cfg.ExperimentSeed
	if expSeed == 0 {
		expSeed = cfg.Seed
	}
	bootReplicates := cfg.BootstrapReplicates
	if bootReplicates <= 0 {
		bootReplicates = DefaultBootstrapReplicates
	}
	bootSeed := cfg.BootstrapSeed
	if bootSeed == 0 {
		bootSeed = DeriveBootstrapSeed(expSeed)
	}

	modelStats := make(map[core.ModelVariant]ModelStats, len(models))
	total := len(cfg.Samples)

	for _, m := range models {
		acc := accs[m]
		succ := acc.successful
		succRate := 0.0
		cov50, cov90, cov95 := 0.0, 0.0, 0.0
		meanArea90, meanError, meanMass90 := 0.0, 0.0, 0.0

		if succ > 0 {
			succRate = float64(succ) / float64(total)
			cov50 = float64(acc.covered50) / float64(succ)
			cov90 = float64(acc.covered90) / float64(succ)
			cov95 = float64(acc.covered95) / float64(succ)

			areaSum := 0.0
			for _, a := range acc.areas90 {
				areaSum += a
			}
			meanArea90 = areaSum / float64(succ)

			massSum := 0.0
			for _, cm := range acc.contourMasses90 {
				massSum += cm
			}
			meanMass90 = massSum / float64(succ)

			errSum := 0.0
			for _, e := range acc.errors {
				errSum += e
			}
			meanError = errSum / float64(succ)
		}

		evtMicro, macroStats, microMacroDiff, skewWarn, bootReport, orderedSubs :=
			ComputeSubscriberAndBootstrapStats(acc.perSub, bootReplicates, bootSeed)

		avgEvtMS := 0.0
		if total > 0 {
			avgEvtMS = float64(acc.durationNS) / (1e6 * float64(total))
		}

		var lambdaPtr *float64
		if lam, ok := resolvedLambdas[m]; ok {
			v := lam
			lambdaPtr = &v
		}

		ms := ModelStats{
			Model:               m,
			Scenario:            cfg.Scenario,
			Lambda:              lambdaPtr,
			TotalEvents:         total,
			SuccessfulEvents:    succ,
			SuccessRate:         succRate,
			Coverage50:          cov50,
			Coverage90:          cov90,
			Coverage95:          cov95,
			MeanContourMass90:   meanMass90,
			EventMicroCoverage:  evtMicro,
			SubscriberMacroCov:  macroStats.Mean,
			SubscriberMacro:     macroStats,
			MicroMacroDiff:      microMacroDiff,
			HeavyCallerSkewWarn: skewWarn,
			Bootstrap:           bootReport,
			PerSubscriber:       orderedSubs,
			MedianAreaKM2_50:    percentile(acc.areas50, 0.50),
			MedianAreaKM2_90:    percentile(acc.areas90, 0.50),
			MedianAreaKM2_95:    percentile(acc.areas95, 0.50),
			MeanAreaKM2_90:      meanArea90,
			MedianErrorM:        percentile(acc.errors, 0.50),
			MeanErrorM:          meanError,
			P90ErrorM:           percentile(acc.errors, 0.90),
			TotalDurationMS:     acc.durationNS / 1e6,
			AvgDurationPerEvtMS: avgEvtMS,
		}

		if m == core.ModelM0 && succ > 0 {
			medFull := percentile(acc.fullSupportAreas, 0.50)
			fullSum := 0.0
			for _, fa := range acc.fullSupportAreas {
				fullSum += fa
			}
			meanFull := fullSum / float64(succ)
			fullCov := float64(acc.fullSupportHits) / float64(succ)
			ms.FullSupportAreaKM2 = &medFull
			ms.FullSupportMeanAreaKM2 = &meanFull
			ms.FullSupportCoverage = &fullCov
			ms.ExpectedRandomizedArea = &ExpectedRandomizedAreas{
				Alpha50:              0.50 * medFull,
				Alpha90:              0.90 * medFull,
				Alpha95:              0.95 * medFull,
				AnalyticalScalarOnly: true,
				Note:                 "Analitik beklenen alan (alpha * full_support_area); gerçek poligon veya centroid üretmez.",
			}
			ms.CentroidSemantics = "posterior_mean_over_full_support_not_MAP"
		} else {
			ms.CentroidSemantics = "posterior_mean_over_hpd_contour"
		}

		modelStats[m] = ms
	}

	baselineStats := make(map[core.Method]BaselineStats, 2)
	baseDefs := map[core.Method]string{
		core.MethodB0: "360° daire (r_max yarıçaplı naif hücre diski, TA ve radyo kullanmaz)",
		core.MethodB1: "65° fiziksel 3 dB sektör dilimi (r_max yarıçaplı, TA ve radyo kullanmaz)",
	}
	for _, bm := range []core.Method{core.MethodB0, core.MethodB1} {
		ba := baseAccs[bm]
		bs := BaselineStats{
			Method:          bm,
			Definition:      baseDefs[bm],
			EvaluatedEvents: ba.evaluated,
		}
		if ba.evaluated > 0 {
			bs.EmpiricalCoverage = float64(ba.covered) / float64(ba.evaluated)
			aSum, eSum := 0.0, 0.0
			for _, a := range ba.areasKM2 {
				aSum += a
			}
			for _, e := range ba.errorsM {
				eSum += e
			}
			bs.MeanAreaKM2 = aSum / float64(ba.evaluated)
			bs.MedianAreaKM2 = percentile(ba.areasKM2, 0.50)
			bs.MeanErrorM = eSum / float64(ba.evaluated)
			bs.MedianErrorM = percentile(ba.errorsM, 0.50)
			if len(ba.subHits) > 0 {
				subKeys := make([]string, 0, len(ba.subHits))
				for k := range ba.subHits {
					subKeys = append(subKeys, k)
				}
				sort.Strings(subKeys)
				macroSum := 0.0
				macroCnt := 0
				for _, k := range subKeys {
					pair := ba.subHits[k]
					if pair[1] > 0 {
						macroSum += float64(pair[0]) / float64(pair[1])
						macroCnt++
					}
				}
				if macroCnt > 0 {
					bs.SubscriberMacroCov = macroSum / float64(macroCnt)
				}
			}
		}
		baselineStats[bm] = bs
	}

	splitMode := cfg.SplitMode
	if splitMode == "" {
		splitMode = split.ModeSubscriber
	}
	splitVer := cfg.SplitVersion
	if splitVer == "" {
		splitVer = split.Version
	}

	var cid codeid.Identity
	if cfg.CodeIdentity != nil {
		cid = *cfg.CodeIdentity
	} else if captured, capErr := codeid.CaptureAuto(); capErr == nil {
		cid = captured
	}

	gitSHA := cfg.GitSHA
	if gitSHA == "" {
		if cid.GitHead != "" && cid.GitHead != "unknown" {
			gitSHA = cid.GitHead
		} else {
			gitSHA = postgres.GitSHA()
		}
	}
	if cid.GitHead == "" {
		cid.GitHead = gitSHA
	}

	hmacKV := cfg.HMACKeyVersion
	if hmacKV == "" {
		if kv, kvErr := event.ResolveKeyVersionFromEnv(nil); kvErr == nil {
			hmacKV = kv
		} else {
			hmacKV = event.DefaultKeyVersion
		}
	}

	calibRunID := cfg.CalibrationRunID
	calibSeed := cfg.CalibrationSeed
	if calibRunID == uuid.Nil && len(cfg.Calibrations) > 0 {
		if m3, ok := cfg.Calibrations[core.ModelM3]; ok {
			calibRunID = m3.EffectiveRunID()
			calibSeed = m3.EffectiveSeed()
		}
	}
	crossSeed := calibSeed != 0 && expSeed != 0 && calibSeed != expSeed

	return Result{
		ExperimentRunID:           expRunID,
		RunID:                     expRunID,
		ExperimentSeed:            expSeed,
		Seed:                      expSeed,
		CalibrationRunID:          calibRunID,
		CalibrationSeed:           calibSeed,
		CalibrationManifestFile:   cfg.CalibrationManifestFile,
		CalibrationManifestSHA256: cfg.CalibrationManifestSHA256,
		CrossSeedEvaluation:       crossSeed,
		Scenario:                  cfg.Scenario,
		Morphology:                cfg.Morphology,
		RadioModel:                cfg.RadioModel,
		GitSHA:                    gitSHA,
		CodeIdentity:              cid,
		HMACKeyVersion:            hmacKV,
		SplitMode:                 splitMode,
		SplitVersion:              splitVer,
		ConfigHash:                cfg.ConfigHash,
		SearchWidthDeg:            cfg.SearchWidthDeg,
		IncludeAngular:            cfg.IncludeAngular,
		StrictModelValidity:       cfg.Density.StrictModelValidity,
		EqualEvaluatedEventSets:   true,
		EvaluatedEventCount:       evaluatedEventCount,
		SubscriberCount:           subCount,
		MinSubscribersTarget:      minSubs,
		SubscribersSufficient:     subCount >= minSubs,
		BootstrapReplicates:       bootReplicates,
		BootstrapSeed:             bootSeed,
		LambdaSource:              cfg.LambdaSource,
		ModelLambdas:              resolvedLambdas,
		Calibrations:              cfg.Calibrations,
		Timestamp:                 time.Now().UTC(),
		Models:                    modelStats,
		Baselines:                 baselineStats,
		EventRows:                 eventRows,
	}, nil
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	s := append([]float64(nil), values...)
	sort.Float64s(s)
	if p <= 0 {
		return s[0]
	}
	if p >= 1 {
		return s[len(s)-1]
	}
	k := float64(len(s)-1) * p
	i := int(k)
	f := k - float64(i)
	if i+1 < len(s) {
		return s[i]*(1-f) + s[i+1]*f
	}
	return s[i]
}
