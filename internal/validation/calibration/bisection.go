// T-E04-06 / Faz 1.3 — Korumalı Kaba-Parantez + Sabit Hassasiyetli İkili Arama
// (`Guarded Coarse-Bracket + Fixed-Precision Bisection`, ADR-02, ADR-25, ADR-39, ADR-42).
//
//	coverage_m@90%(λ) >= 0.90 sağlayan en küçük λ* değerini λ ∈ [λ_min, λ_max]
//	aralığında sabit ε_λ hassasiyetiyle bul (m ∈ {M2, M3}).
//
// # Bilimsel İlkeler (Faz 1.3 Bölüm 3)
//
//  1. Kaba Tarama + Adaptif Ara Noktalar: `[λ_min, λ_max]` aralığı önce `K=7`
//     noktada taranır. Monotonluk ihlali veya birden fazla hedef geçişi görülürse
//     şüpheli alt aralıklar adaptif orta noktalarla incelenir ve tüm hedef
//     geçişleri (`TargetCrossings`) kaydedilir.
//  2. Parantezleme ve Yerel Monotonluk Zorunluluğu: Yalnızca yerel monotonluğu
//     doğrulanmış ve `cov(lo) < target <= cov(hi)` (veya `Lo` üzerinde tam eşitlik)
//     koşulunu sağlayan aralıkta bisection çalıştırılır. Hedef parantezlenemezse
//     başarılı kalibrasyon üretilmez (`Bracketed=false`, `Converged=false`).
//  3. Önceden Kilitlenmiş Seçim Kuralı (`SelectionRuleSmallestAtLeastTarget`):
//     Birden fazla geçiş veya ayrık basamak sıçraması varsa, arama alanında
//     hedef kapsamayı (`>= target`) karşılayan **en küçük λ** seçilir; hedefin
//     altında kalan bir uç (`cov < target`) hedefe yakın olsa bile ASLA seçilmez.
//  4. Erken Durdurma Yoktur: Kapsama tolerans bandına erken girilse bile arama
//     `hi - lo <= ε_λ` hassasiyetine (veya `MaxIterations` sınırına) kadar sürer.
//     `Bracketed`, `SearchConverged`, `TargetMet`, `DiscreteStraddle` ve
//     `MonotonicityWarning` durumları birbirinden bağımsız kaydedilir.
package calibration

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/runmeta"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/event"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

const (
	// SelectionRuleSmallestAtLeastTarget, doğrulama ('V') sonuçları görülmeden
	// önce kilitlenmiş deterministik λ* seçim kuralıdır.
	SelectionRuleSmallestAtLeastTarget = runmeta.SelectionRuleSmallestAtLeastTarget

	// DefaultCoarseGridPoints, başlangıç kaba taramasındaki nokta sayısıdır (K=7).
	DefaultCoarseGridPoints = 7

	monoEps = 1e-12
)

// Point, tek bir λ değerlendirmesinin izleme kaydıdır.
type Point struct {
	Iteration int     `json:"iteration"`
	Phase     string  `json:"phase,omitempty"` // "coarse" | "adaptive" | "bisect"
	Lambda    float64 `json:"lambda"`
	Coverage  float64 `json:"coverage"`
}

// Bounds, arama aralığının alt ve üst sınırlarını tutar.
type Bounds struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// Crossing, tarama sırasında saptanan tek bir hedef kapsama geçişidir.
type Crossing struct {
	Lo            float64 `json:"lo"`
	Hi            float64 `json:"hi"`
	CoverageLo    float64 `json:"coverage_lo"`
	CoverageHi    float64 `json:"coverage_hi"`
	Direction     string  `json:"direction"` // "upward" | "downward"
	LocalMonotone bool    `json:"local_monotone"`
}

// Result, kalibrasyon koşusunun tam izlenebilir çıktısıdır.
type Result struct {
	// CalibrationRunID, kalibrasyon ('C') veri kümesinin ait olduğu koşu kimliğidir.
	CalibrationRunID uuid.UUID `json:"calibration_run_id"`
	// RunID, geriye dönük JSON/API uyumluluğu için CalibrationRunID ile eş tutulur.
	RunID uuid.UUID `json:"run_id,omitempty"`
	// CalibrationSeed, kalibrasyon veri kümesinin üretildiği koşu tohumudur.
	CalibrationSeed int64 `json:"calibration_seed"`
	// Seed, geriye dönük uyumluluk için CalibrationSeed ile eş tutulur.
	Seed int64 `json:"seed"`

	Model      core.ModelVariant `json:"model"`
	Scenario   string            `json:"scenario"`
	Morphology string            `json:"morphology"`
	RadioModel string            `json:"radio_model"`

	// SelectedLambda ve Lambda, önceden kilitli kurala göre seçilen λ* değeridir.
	SelectedLambda float64 `json:"selected_lambda"`
	Lambda         float64 `json:"lambda"`

	Target                   float64 `json:"target_coverage"`
	Tolerance                float64 `json:"coverage_tolerance"`
	EpsilonLambda            float64 `json:"epsilon_lambda"`
	SelectionRule            string  `json:"selection_rule"`
	CoverageLo               float64 `json:"coverage_lo"`
	CoverageAtSelectedLambda float64 `json:"coverage_at_selected_lambda"`
	Coverage                 float64 `json:"actual_calibration_coverage"`
	CoverageOvershoot        float64 `json:"coverage_overshoot"`
	BracketJump              float64 `json:"bracket_jump"`

	// CAL olay-mikro, abone-makro ve abone-kümeli bootstrap istatistikleri (Faz 2.1 §6)
	CalEventMicroCoverage      float64                  `json:"cal_event_micro_coverage"`
	CalSubscriberMacroCoverage float64                  `json:"cal_subscriber_macro_coverage"`
	CalSubscriberMacro         *CalSubscriberMacroStats `json:"cal_subscriber_macro,omitempty"`
	CalBootstrap               *CalBootstrapSummary     `json:"cal_bootstrap,omitempty"`

	InitialRange Bounds `json:"initial_range"`
	BracketRange Bounds `json:"bracket_range"`
	FinalRange   Bounds `json:"final_range"`

	Iterations  int `json:"bisection_iterations"`
	Evaluations int `json:"total_evaluations"`

	// Ayrıştırılmış yakınsama ve kabul bayrakları (Faz 1.3 §3.2 & Faz 2.1 §6):
	// `DiscreteStraddle` otomatik olarak başarılı sayılmaz; `AcceptableForExperiment`
	// önceden tanımlı CAL abone-kümeli kabul kuralıyla ayrıca belirlenir.
	Bracketed               bool   `json:"bracketed"`
	LocalMonotone           bool   `json:"local_monotone"`
	SearchConverged         bool   `json:"search_converged"`
	TargetMet               bool   `json:"target_met"`
	DiscreteStraddle        bool   `json:"discrete_straddle"`
	AcceptableForExperiment bool   `json:"acceptable_for_experiment"`
	AcceptanceReason        string `json:"acceptance_reason,omitempty"`
	MonotonicityWarning     bool   `json:"monotonicity_warning"`
	// Converged, geriye dönük API/veritabanı uyumu için `AcceptableForExperiment` ile eş tutulur.
	Converged bool `json:"converged"`

	TargetCrossings []Crossing `json:"target_crossings,omitempty"`

	SubscriberCount       int             `json:"subscriber_count"`
	SampleSize            int             `json:"sample_size"`
	SplitVersion          string          `json:"split_version"`
	SplitMode             string          `json:"split_mode"`
	HMACKeyVersion        string          `json:"hmac_key_version,omitempty"`
	ModelValidityStandard string          `json:"model_validity_standard"`
	StrictModelValidity   bool            `json:"strict_model_validity"`
	MaxSupportKM          float64         `json:"max_support_km"`
	DMaxLOSKM             float64         `json:"d_max_los_km"`
	DMaxNLOSKM            float64         `json:"d_max_nlos_km"`
	TAEnabled             bool            `json:"ta_enabled"`
	TATechnology          string          `json:"ta_technology,omitempty"`
	TAResolutionM         float64         `json:"ta_resolution_m,omitempty"`
	SearchWidthDeg        float64         `json:"search_width_deg"`
	IncludeAngular        bool            `json:"include_angular"`
	ConfigHash            string          `json:"config_hash"`
	GitSHA                string          `json:"git_sha"`
	CodeIdentity          codeid.Identity `json:"code_identity"`
	GeneratedAt           time.Time       `json:"generated_at"`
	Trace                 []Point         `json:"trace"`
	Duration              time.Duration   `json:"duration_ns"`
}

// EffectiveRunID, kanonik `CalibrationRunID` alanını (boşsa eski `RunID` alanını) döndürür.
func (r Result) EffectiveRunID() uuid.UUID {
	if r.CalibrationRunID != uuid.Nil {
		return r.CalibrationRunID
	}
	return r.RunID
}

// EffectiveSeed, kanonik `CalibrationSeed` alanını (sıfırsa `Seed` alanını) döndürür.
func (r Result) EffectiveSeed() int64 {
	if r.CalibrationSeed != 0 {
		return r.CalibrationSeed
	}
	return r.Seed
}

// Summary, sonucun okunabilir özetidir.
func (r Result) Summary() string {
	status := "KABUL EDİLDİ (" + r.AcceptanceReason + ")"
	if !r.AcceptableForExperiment {
		status = "REDDEDİLDİ (" + r.AcceptanceReason + ")"
	}
	out := fmt.Sprintf(
		"kalibrasyon [%s · senaryo=%s · %s/%s · cal_run=%s · tohum=%d · split=%s]: "+
			"λ* = %.6f (ε_λ=%.4f · başlangıç [%.2f, %.2f] → bitiş [%.6f, %.6f]) · "+
			"micro=%.4f macro=%.4f (hedef=%.2f, aşım=%+.4f, sıçrama=%.4f) · "+
			"bracketed=%t search_conv=%t target_met=%t straddle=%t acceptable=%t mono_warn=%t · %s · "+
			"%d bisection (%d değerlendirme) · %d olay (%d bağımsız abone) · %s\n",
		r.Model, r.Scenario, r.Morphology, r.RadioModel, r.EffectiveRunID(), r.EffectiveSeed(), r.SplitVersion,
		r.SelectedLambda, r.EpsilonLambda, r.InitialRange.Min, r.InitialRange.Max, r.FinalRange.Min, r.FinalRange.Max,
		r.CoverageAtSelectedLambda, r.CalSubscriberMacroCoverage, r.Target, r.CoverageOvershoot, r.BracketJump,
		r.Bracketed, r.SearchConverged, r.TargetMet, r.DiscreteStraddle, r.AcceptableForExperiment, r.MonotonicityWarning, status,
		r.Iterations, r.Evaluations, r.SampleSize, r.SubscriberCount,
		r.Duration.Round(time.Millisecond))
	for _, p := range r.Trace {
		out += fmt.Sprintf("    #%02d [%-8s] λ=%.6f → kapsama %.4f\n", p.Iteration, p.Phase, p.Lambda, p.Coverage)
	}
	return out
}

// scenarioValidityAndTAMeta, geçerlilik/TA meta verisini `internal/runmeta`'ya
// devreder. Sarmalayıcı korunur: bu paketin içindeki onlarca çağrı noktası ve
// testi bu adı kullanıyor.
func scenarioValidityAndTAMeta(scn *config.Scenario) (
	std string, strict bool, maxSupKM, dMaxLOSKM, dMaxNLOSKM float64,
	taEnabled bool, taTech string, taResM float64, err error,
) {
	return runmeta.ScenarioValidityAndTAMeta(scn)
}

// ConfigHashOf, aktif senaryonun deterministik SHA-256 parmak izini döndürür.
//
// Gerçek hesap `internal/runmeta`'dadır (Faz 2.3): parmak izi config'in bir
// özelliğidir ve koşu başında onu yazması gereken simülatör, bu paketin
// analiz-motoru bağımlılık kapanışını ikilisine çekmek zorunda kalmamalıdır.
// Kanonik dize değişmedi; mevcut manifestlerin hash'leri geçerliliğini korur.
func ConfigHashOf(scn *config.Scenario, includeAngularOverride ...bool) string {
	return runmeta.ConfigHashOf(scn, includeAngularOverride...)
}

// Config, PostgreSQL + Redis destekli kalibrasyon koşusunun parametreleridir.
type Config struct {
	Pool               *postgres.Pool
	Inventory          params.CellSource
	Scenario           *config.Scenario
	RunID              uuid.UUID
	Model              core.ModelVariant
	IncludeAngular     *bool
	EpsilonLambda      float64
	PersistToRunConfig *bool
	GitSHA             string
	CodeIdentity       *codeid.Identity
	HMACKeyVersion     string
	Logger             *slog.Logger
}

// InMemoryConfig, veritabanı bağlantısı gerektirmeden doğrudan yüklenmiş 'C'
// örneklemi ve analiz envanteri üzerinde çalışan kalibrasyon yapılandırmasıdır.
type InMemoryConfig struct {
	RunID                     uuid.UUID
	Scenario                  *config.Scenario
	Inventory                 *params.Inventory
	Samples                   []Sample
	Model                     core.ModelVariant
	IncludeAngular            *bool
	EpsilonLambda             float64
	ApplySampleLimit          bool
	BootstrapReplicates       int
	MinCalibrationSubscribers int
	GitSHA                    string
	CodeIdentity              *codeid.Identity
	HMACKeyVersion            string
	Logger                    *slog.Logger
}

// Runner, varyant ve morfoloji duyarlı kalibrasyon döngüsünü yürütür.
type Runner struct {
	pool              *postgres.Pool
	persistLambda     bool
	scenario          *config.Scenario
	runID             uuid.UUID
	gitSHA            string
	codeID            codeid.Identity
	hmacKeyVersion    string
	model             core.ModelVariant
	includeAngular    bool
	epsilonLambda     float64
	searchWidthDeg    float64
	bootReplicates    int
	minCalSubscribers int
	log               *slog.Logger
	inventory         *params.Inventory
	grid              *density.Grid
	dominance         *density.Dominance
	projector         *geo.Projector
	samples           []Sample
	subscriberCount   int
	baseConfig        density.Config
	technology        ta.Technology
	taEnabled         bool
	targetConfidence  float64
}

func resolveModelVariant(m core.ModelVariant) (core.ModelVariant, error) {
	if m == "" {
		return core.ModelM3, nil
	}
	if !m.Valid() {
		return "", fmt.Errorf("kalibrasyon: tanımsız model varyantı (%q)", m)
	}
	if !NeedsRadioCalibration(m) {
		return "", fmt.Errorf(
			"kalibrasyon: %s modeli radyo yayılımı (λ) parametresi kullanmaz; yalnızca M2 ve M3 kalibre edilebilir", m)
	}
	return m, nil
}

// New, PostgreSQL 'C' kümesini ve envanteri yükleyerek kalibrasyon koşusunu hazırlar.
func New(cfg Config) (*Runner, error) {
	switch {
	case cfg.Pool == nil:
		return nil, fmt.Errorf("kalibrasyon: veritabanı bağlantısı zorunlu")
	case cfg.Inventory == nil:
		return nil, fmt.Errorf("kalibrasyon: envanter kaynağı zorunlu")
	case cfg.Scenario == nil:
		return nil, fmt.Errorf("kalibrasyon: senaryo zorunlu")
	case cfg.RunID == uuid.Nil:
		return nil, fmt.Errorf("kalibrasyon: run_id zorunlu (ADR-05)")
	}

	model, err := resolveModelVariant(cfg.Model)
	if err != nil {
		return nil, err
	}

	scn := cfg.Scenario
	ctx := context.Background()

	inventory, err := params.Load(ctx, cfg.Inventory, cfg.RunID,
		scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		return nil, fmt.Errorf("kalibrasyon: envanter yüklenemedi: %w", err)
	}

	all, err := LoadCalibrationSet(ctx, cfg.Pool.Querier(), cfg.RunID)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("kalibrasyon: 'C' kümesinde kapsanan olay yok (%s) — "+
			"koşu tamamlandı mı?", cfg.RunID)
	}

	r, err := NewFromSamples(InMemoryConfig{
		RunID:            cfg.RunID,
		Scenario:         scn,
		Inventory:        inventory,
		Samples:          all,
		Model:            model,
		IncludeAngular:   cfg.IncludeAngular,
		EpsilonLambda:    cfg.EpsilonLambda,
		ApplySampleLimit: true,
		GitSHA:           cfg.GitSHA,
		CodeIdentity:     cfg.CodeIdentity,
		HMACKeyVersion:   cfg.HMACKeyVersion,
		Logger:           cfg.Logger,
	})
	if err != nil {
		return nil, err
	}

	r.pool = cfg.Pool
	if cfg.PersistToRunConfig != nil {
		r.persistLambda = *cfg.PersistToRunConfig
	} else {
		r.persistLambda = (model == core.ModelM3)
	}
	return r, nil
}

// NewFromSamples, bellekteki 'C' kümesi örnekleriyle kalibrasyon yürütücüsü kurar.
func NewFromSamples(cfg InMemoryConfig) (*Runner, error) {
	switch {
	case cfg.Scenario == nil:
		return nil, fmt.Errorf("kalibrasyon: senaryo zorunlu")
	case cfg.Inventory == nil:
		return nil, fmt.Errorf("kalibrasyon: analiz envanteri zorunlu")
	case len(cfg.Samples) == 0:
		return nil, fmt.Errorf("kalibrasyon: 'C' kümesi örneklemi boş olamaz")
	}

	model, err := resolveModelVariant(cfg.Model)
	if err != nil {
		return nil, err
	}

	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	scn := cfg.Scenario

	grid, err := density.NewGrid(scn.Analysis.GridResolutionM)
	if err != nil {
		return nil, fmt.Errorf("kalibrasyon: ızgara: %w", err)
	}

	var dominance *density.Dominance
	if scn.Radio.StrictModelValidity {
		dominance, err = density.NewStrictDominance(cfg.Inventory, grid, rf.UTHeightM,
			scn.Analysis.NeighborMaxCount)
	} else {
		dominance, err = density.NewDominance(cfg.Inventory, grid, rf.UTHeightM,
			scn.Analysis.NeighborMaxCount)
	}
	if err != nil {
		return nil, fmt.Errorf("kalibrasyon: baskınlık haritası: %w", err)
	}

	tech, err := technologyOf(scn.TimingAdvance.Enabled, scn.TimingAdvance.Technology)
	if err != nil {
		return nil, err
	}

	samples := cfg.Samples
	if cfg.ApplySampleLimit {
		samples = selectSample(cfg.Samples, scn.Analysis.Sample.CalibrationEvents, scn.Run.Seed)
	}

	// Tek doğruluk kaynağı: Scenario.Analysis.EffectiveIncludeAngular() (ADR-39)
	includeAngular := scn.Analysis.EffectiveIncludeAngular()
	if cfg.IncludeAngular != nil {
		includeAngular = *cfg.IncludeAngular
	}

	epsLambda := cfg.EpsilonLambda
	if epsLambda <= 0 {
		epsLambda = scn.Calibration.EpsilonLambda
	}
	if epsLambda <= 0 {
		epsLambda = config.DefaultEpsilonLambda
	}

	searchWidthDeg := scn.Analysis.SearchWidthDeg
	if searchWidthDeg <= 0 {
		searchWidthDeg = config.DefaultSearchWidthDeg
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
		if resolvedKV, kvErr := event.ResolveKeyVersionFromEnv(nil); kvErr == nil {
			hmacKV = resolvedKV
		} else {
			hmacKV = event.DefaultKeyVersion
		}
	}

	bootRep := cfg.BootstrapReplicates
	if bootRep <= 0 {
		bootRep = DefaultCalBootstrapReplicates
	}
	minCalSubs := cfg.MinCalibrationSubscribers
	if minCalSubs <= 0 {
		minCalSubs = DefaultMinCalibrationSubscribers
	}

	return &Runner{
		scenario:          scn,
		runID:             cfg.RunID,
		gitSHA:            gitSHA,
		codeID:            cid,
		hmacKeyVersion:    hmacKV,
		model:             model,
		includeAngular:    includeAngular,
		epsilonLambda:     epsLambda,
		searchWidthDeg:    searchWidthDeg,
		bootReplicates:    bootRep,
		minCalSubscribers: minCalSubs,
		log:               log,
		inventory:         cfg.Inventory,
		grid:              grid,
		dominance:         dominance,
		projector:         cfg.Inventory.Projector(),
		samples:           samples,
		subscriberCount:   countDistinctSubscribers(samples),
		baseConfig: density.Config{
			RxSensitivityDBm:    scn.Network.EffectiveRxThresholdDBm(),
			SigmaNominalDB:      scn.Radio.ShadowingSigmaDB,
			Lambda:              1,
			UTHeightM:           rf.UTHeightM,
			StrictModelValidity: scn.Radio.StrictModelValidity,
		},
		technology:       tech,
		taEnabled:        scn.TimingAdvance.Enabled,
		targetConfidence: modelConfidence,
	}, nil
}

// modelConfidence, kalibrasyonun hedeflediği güven seviyesidir (ADR-02).
const modelConfidence = 0.90

// selectSample, tam N olay seçer (ADR-14, T-E04-07).
func selectSample(all []Sample, target int, seed int64) []Sample {
	if target <= 0 || target >= len(all) {
		return all
	}

	ids := make([]uuid.UUID, len(all))
	for i, s := range all {
		ids[i] = s.EventID
	}

	chosen := sampling.ExactSample(ids, target, seed)
	keep := make(map[uuid.UUID]struct{}, len(chosen))
	for _, id := range chosen {
		keep[id] = struct{}{}
	}

	out := make([]Sample, 0, len(chosen))
	for _, s := range all {
		if _, ok := keep[s.EventID]; ok {
			out = append(out, s)
		}
	}
	return out
}

// Model, kalibre edilen varyantı döndürür.
func (r *Runner) Model() core.ModelVariant { return r.model }

// SampleSize, kalibrasyon örnekleminin olay sayısını döndürür.
func (r *Runner) SampleSize() int { return len(r.samples) }

// SubscriberCount, kalibrasyon örnekleminin tekil abone sayısını döndürür.
func (r *Runner) SubscriberCount() int { return r.subscriberCount }

// Sweep, verilen λ değerlerinde kapsamayı ölçer.
func (r *Runner) Sweep(ctx context.Context, lambdas []float64) ([]Point, error) {
	out := make([]Point, 0, len(lambdas))
	for i, lambda := range lambdas {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		c, err := r.coverageAt(lambda)
		if err != nil {
			return out, err
		}
		r.log.Info("λ taraması", "model", r.model, "lambda", lambda, "kapsama", c)
		out = append(out, Point{Iteration: i + 1, Phase: "sweep", Lambda: lambda, Coverage: c})
	}
	return out, nil
}

// Run, korumalı kaba-parantez + sabit hassasiyetli bisection döngüsünü yürütür,
// tam kalibrasyon kaydını doldurur ve yapılandırılmışsa `run_config.lambda`'ya yazar.
func (r *Runner) Run(ctx context.Context) (Result, error) {
	started := time.Now()
	cal := r.scenario.Calibration

	r.log.Info("kalibrasyon başlıyor (Faz 1.3 Guarded Coarse-Bracket Bisection)",
		"calibration_run_id", r.runID,
		"model", r.model,
		"senaryo", r.scenario.Run.Scenario,
		"morfoloji", r.scenario.Morphology,
		"radyo_modeli", r.scenario.Profile.PropagationModel,
		"örneklem", len(r.samples),
		"abone_sayısı", r.subscriberCount,
		"λ_aralığı", fmt.Sprintf("[%.2f, %.2f]", cal.LambdaMin, cal.LambdaMax),
		"ε_λ", r.epsilonLambda,
		"hedef", cal.TargetCoverage, "tolerans", cal.Tolerance,
		"maks_iterasyon", cal.MaxIterations)

	result, err := bisect(ctx, r.coverageAt, bisectOptions{
		Lo:            cal.LambdaMin,
		Hi:            cal.LambdaMax,
		Target:        cal.TargetCoverage,
		Tolerance:     cal.Tolerance,
		EpsilonLambda: r.epsilonLambda,
		CoarsePoints:  DefaultCoarseGridPoints,
		MaxIterations: cal.MaxIterations,
		OnIteration: func(i int, lambda, coverage float64) {
			r.log.Info("kalibrasyon değerlendirmesi",
				"model", r.model, "adım", i, "lambda", lambda,
				"kapsama", coverage, "fark", coverage-cal.TargetCoverage)
		},
	})

	scnCopy := *r.scenario
	scnCopy.Calibration.EpsilonLambda = r.epsilonLambda

	std, strict, maxSupKM, dMaxLOSKM, dMaxNLOSKM, taEnabled, taTech, taResM, metaErr := scenarioValidityAndTAMeta(&scnCopy)
	if metaErr != nil {
		return result, metaErr
	}

	result.CalibrationRunID = r.runID
	result.RunID = r.runID
	result.CalibrationSeed = r.scenario.Run.Seed
	result.Seed = r.scenario.Run.Seed
	result.Model = r.model
	result.Scenario = r.scenario.Run.Scenario
	result.Morphology = string(r.scenario.Morphology)
	result.RadioModel = string(r.scenario.Profile.PropagationModel)
	result.SubscriberCount = r.subscriberCount
	result.SampleSize = len(r.samples)
	result.SplitVersion = split.Version
	result.SplitMode = split.ModeSubscriber
	result.HMACKeyVersion = r.hmacKeyVersion
	result.ModelValidityStandard = std
	result.StrictModelValidity = strict
	result.MaxSupportKM = maxSupKM
	result.DMaxLOSKM = dMaxLOSKM
	result.DMaxNLOSKM = dMaxNLOSKM
	result.TAEnabled = taEnabled
	result.TATechnology = taTech
	result.TAResolutionM = taResM
	result.SearchWidthDeg = r.searchWidthDeg
	result.IncludeAngular = r.includeAngular
	result.ConfigHash = ConfigHashOf(&scnCopy, r.includeAngular)
	result.GitSHA = r.gitSHA
	result.CodeIdentity = r.codeID
	result.GeneratedAt = time.Now().UTC()

	if err != nil {
		return result, err
	}

	// Faz 2.1 Bölüm 6: Seçilen λ* noktasında olay sayısı ve bağımsız abone sayısını
	// birbirinden ayırarak CAL olay-mikro, abone-makro ve abone-kümeli bootstrap
	// belirsizliğini hesapla ve önceden tanımlı kabul protokolünü işlet.
	if result.SelectedLambda > 0 {
		bootSeed := DeriveCalBootstrapSeed(r.scenario.Run.Seed)
		calMicro, calMacro, calBoot, detErr := r.evaluateAtDetailed(
			result.SelectedLambda, r.bootReplicates, bootSeed)
		if detErr != nil {
			return result, detErr
		}
		result.CalEventMicroCoverage = calMicro
		result.CalSubscriberMacroCoverage = calMacro.Mean
		result.CalSubscriberMacro = &calMacro
		result.CalBootstrap = calBoot
	}
	EvaluateAcceptance(&result, r.minCalSubscribers)

	if !result.AcceptableForExperiment {
		r.log.Warn("kalibrasyon deney kabul koşullarını sağlayamadı (Faz 2.1 §6)",
			"model", r.model,
			"bracketed", result.Bracketed,
			"search_converged", result.SearchConverged,
			"target_met", result.TargetMet,
			"discrete_straddle", result.DiscreteStraddle,
			"acceptable_for_experiment", result.AcceptableForExperiment,
			"acceptance_reason", result.AcceptanceReason,
			"lambda", result.SelectedLambda,
			"cal_micro", result.CalEventMicroCoverage,
			"cal_macro", result.CalSubscriberMacroCoverage,
			"overshoot", result.CoverageOvershoot,
			"bracket_jump", result.BracketJump,
			"hedef", result.Target)
	}

	if r.pool != nil && r.persistLambda && result.AcceptableForExperiment {
		if err := r.pool.SetLambda(ctx, r.runID, result.SelectedLambda); err != nil {
			return result, err
		}
	}

	result.Duration = time.Since(started)
	return result, nil
}

// bisectOptions, korumalı kaba-parantez + sabit ε_λ hassasiyetli ikili aramanın ayarlarıdır.
type bisectOptions struct {
	Lo, Hi        float64
	Target        float64
	Tolerance     float64
	EpsilonLambda float64
	CoarsePoints  int
	MaxIterations int
	OnIteration   func(iteration int, lambda, coverage float64)
}

type gridSample struct {
	lambda   float64
	coverage float64
}

// bisect, `[Lo, Hi]` aralığını önce kaba ızgarada (`CoarsePoints`) tarar,
// monotonluk ihlali veya çoklu hedef geçişi varsa adaptif ara noktalarla
// inceler, tüm geçişleri kaydeder ve `cov >= Target` sağlayan en küçük yerel
// monoton aralıkta erken durdurma olmaksızın `hi - lo <= EpsilonLambda`
// sağlanana dek ikili arama yürütür.
func bisect(ctx context.Context, eval func(float64) (float64, error),
	opts bisectOptions) (Result, error) {

	epsLambda := opts.EpsilonLambda
	if epsLambda <= 0 {
		epsLambda = config.DefaultEpsilonLambda
	}
	coarseK := opts.CoarsePoints
	if coarseK < 2 {
		coarseK = DefaultCoarseGridPoints
	}

	result := Result{
		Target:        opts.Target,
		Tolerance:     opts.Tolerance,
		EpsilonLambda: epsLambda,
		SelectionRule: SelectionRuleSmallestAtLeastTarget,
		InitialRange:  Bounds{Min: opts.Lo, Max: opts.Hi},
		FinalRange:    Bounds{Min: opts.Lo, Max: opts.Hi},
	}

	switch {
	case !(opts.Lo < opts.Hi):
		return result, fmt.Errorf("kalibrasyon: λ aralığı geçersiz [%g, %g]", opts.Lo, opts.Hi)
	case !(opts.Target > 0 && opts.Target < 1):
		return result, fmt.Errorf("kalibrasyon: hedef kapsama (0,1) olmalı (%g)", opts.Target)
	case !(opts.Tolerance > 0):
		return result, fmt.Errorf("kalibrasyon: tolerans pozitif olmalı (%g)", opts.Tolerance)
	case !(epsLambda > 0 && epsLambda < (opts.Hi-opts.Lo)):
		return result, fmt.Errorf("kalibrasyon: epsilon_lambda (0, Hi-Lo) aralığında olmalı (%g)", epsLambda)
	case opts.MaxIterations <= 0:
		return result, fmt.Errorf("kalibrasyon: iterasyon sınırı pozitif olmalı (%d)", opts.MaxIterations)
	}

	cache := make(map[float64]float64, coarseK+opts.MaxIterations+8)
	var grid []gridSample

	evalTracked := func(lam float64, phase string) (float64, error) {
		if cov, ok := cache[lam]; ok {
			return cov, nil
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		cov, err := eval(lam)
		if err != nil {
			return 0, err
		}
		cache[lam] = cov
		result.Evaluations++
		stepIdx := len(result.Trace) + 1
		result.Trace = append(result.Trace, Point{
			Iteration: stepIdx,
			Phase:     phase,
			Lambda:    lam,
			Coverage:  cov,
		})
		if opts.OnIteration != nil {
			opts.OnIteration(stepIdx, lam, cov)
		}
		grid = append(grid, gridSample{lambda: lam, coverage: cov})
		return cov, nil
	}

	// ─── Aşama 1: Kaba Tarama (K = 7 nokta) ──────────────────────────────────
	for k := 0; k < coarseK; k++ {
		lam := opts.Lo + (float64(k)/float64(coarseK-1))*(opts.Hi-opts.Lo)
		if k == coarseK-1 {
			lam = opts.Hi
		}
		if _, err := evalTracked(lam, "coarse"); err != nil {
			return result, err
		}
	}
	sortGrid(grid)

	// ─── Aşama 1b: Monotonluk İhlali / Çoklu Geçişte Adaptif Ara Noktalar ────
	for pass := 0; pass < 2; pass++ {
		hasMonoDrop, crossingCount := inspectGridAnomalies(grid, opts.Target)
		if hasMonoDrop {
			result.MonotonicityWarning = true
		}
		if !hasMonoDrop && crossingCount <= 1 {
			break
		}
		var mids []float64
		for i := 0; i+1 < len(grid); i++ {
			a, b := grid[i], grid[i+1]
			if b.lambda-a.lambda <= epsLambda {
				continue
			}
			monoDrop := b.coverage < a.coverage-monoEps
			upCross := a.coverage < opts.Target && b.coverage >= opts.Target
			downCross := a.coverage >= opts.Target && b.coverage < opts.Target
			neighborDrop := (i > 0 && a.coverage < grid[i-1].coverage-monoEps) ||
				(i+2 < len(grid) && grid[i+2].coverage < b.coverage-monoEps)
			if monoDrop || upCross || downCross || (crossingCount > 1 && neighborDrop) {
				mids = append(mids, 0.5*(a.lambda+b.lambda))
			}
		}
		if len(mids) == 0 {
			break
		}
		for _, m := range mids {
			if _, err := evalTracked(m, "adaptive"); err != nil {
				return result, err
			}
		}
		sortGrid(grid)
	}

	// Sol sınırda tam hedef eşitliği (`cov(Lo) == Target`) özel durumu
	if math.Abs(grid[0].coverage-opts.Target) <= monoEps {
		localMono := len(grid) < 2 || grid[1].coverage >= grid[0].coverage-monoEps
		if !localMono {
			result.MonotonicityWarning = true
		}
		result.TargetCrossings = collectCrossings(grid, opts.Target)
		result.Bracketed = true
		result.LocalMonotone = localMono
		result.SearchConverged = true
		result.TargetMet = true
		result.DiscreteStraddle = false
		result.AcceptableForExperiment = localMono
		if localMono {
			result.AcceptanceReason = "target_met_within_tolerance"
		} else {
			result.AcceptanceReason = "local_monotonicity_failed"
		}
		result.Converged = result.AcceptableForExperiment
		result.BracketRange = Bounds{Min: opts.Lo, Max: opts.Lo}
		result.FinalRange = Bounds{Min: opts.Lo, Max: opts.Lo}
		result.SelectedLambda = opts.Lo
		result.Lambda = opts.Lo
		result.CoverageLo = grid[0].coverage
		result.CoverageAtSelectedLambda = grid[0].coverage
		result.Coverage = grid[0].coverage
		result.CalEventMicroCoverage = grid[0].coverage
		result.CoverageOvershoot = grid[0].coverage - opts.Target
		result.BracketJump = 0
		return result, nil
	}

	if hasMonoDrop, _ := inspectGridAnomalies(grid, opts.Target); hasMonoDrop {
		result.MonotonicityWarning = true
	}

	crossings := collectCrossings(grid, opts.Target)
	result.TargetCrossings = crossings

	// Önceden kilitli seçim kuralı: hedefi aşağıdan yukarı parantezleyen ve yerel
	// monoton olan EN KÜÇÜK λ aralığını seç.
	chosenIdx := -1
	for idx, c := range crossings {
		if c.Direction == "upward" && c.LocalMonotone {
			chosenIdx = idx
			break
		}
	}

	if chosenIdx < 0 {
		// Hedefi parantezleyen yerel monoton aralık yok → başarılı kalibrasyon üretilmez!
		result.Bracketed = false
		result.LocalMonotone = false
		result.SearchConverged = false
		result.TargetMet = false
		result.Converged = false

		// Tanı amaçlı sınır kaydı (Converged=false olduğundan manifest doğrulaması reddeder)
		if grid[0].coverage > opts.Target {
			result.SelectedLambda = opts.Lo
			result.Lambda = opts.Lo
			result.CoverageLo = grid[0].coverage
			result.CoverageAtSelectedLambda = grid[0].coverage
			result.Coverage = grid[0].coverage
			result.CoverageOvershoot = grid[0].coverage - opts.Target
			result.FinalRange = Bounds{Min: opts.Lo, Max: opts.Lo}
		} else {
			last := grid[len(grid)-1]
			result.SelectedLambda = opts.Hi
			result.Lambda = opts.Hi
			result.CoverageLo = last.coverage
			result.CoverageAtSelectedLambda = last.coverage
			result.Coverage = last.coverage
			result.CoverageOvershoot = last.coverage - opts.Target
			result.FinalRange = Bounds{Min: opts.Hi, Max: opts.Hi}
		}
		return result, nil
	}

	chosen := crossings[chosenIdx]
	lo, hi := chosen.Lo, chosen.Hi
	covLo, covHi := chosen.CoverageLo, chosen.CoverageHi

	result.Bracketed = true
	result.LocalMonotone = true
	result.BracketRange = Bounds{Min: lo, Max: hi}

	// ─── Aşama 2: Sabit ε_λ Hassasiyetli Bisection (Erken Çıkış Yoktur!) ─────
	for iter := 1; iter <= opts.MaxIterations && (hi-lo) > epsLambda+monoEps; iter++ {
		mid := 0.5 * (lo + hi)
		covMid, err := evalTracked(mid, "bisect")
		if err != nil {
			return result, err
		}
		result.Iterations = iter

		if covMid < covLo-monoEps || covMid > covHi+monoEps {
			result.MonotonicityWarning = true
			// Ciddi yerel tersine dönüş kontrolü (> Tolerance düşüşü)
			if covMid < covLo-opts.Tolerance || covMid > covHi+opts.Tolerance {
				result.LocalMonotone = false
			}
		}

		// Değişmez: daima `covLo < Target <= covHi` korunur!
		if covMid < opts.Target {
			lo = mid
			covLo = covMid
		} else {
			hi = mid
			covHi = covMid
		}
	}

	result.FinalRange = Bounds{Min: lo, Max: hi}
	result.SearchConverged = (hi - lo) <= epsLambda+1e-9

	// Seçim kuralı: `coverage >= Target` sağlayan en küçük λ (üst uç `hi`).
	// `lo` ucu `covLo < Target` olduğundan hedefe yakın olsa bile ASLA seçilmez!
	result.SelectedLambda = hi
	result.Lambda = hi
	result.CoverageLo = covLo
	result.CoverageAtSelectedLambda = covHi
	result.Coverage = covHi
	result.CalEventMicroCoverage = covHi
	result.CoverageOvershoot = covHi - opts.Target
	result.BracketJump = covHi - covLo

	result.TargetMet = covHi >= opts.Target-monoEps && (covHi-opts.Target) <= opts.Tolerance+monoEps
	result.DiscreteStraddle = result.SearchConverged &&
		covLo < opts.Target &&
		covHi >= opts.Target-monoEps &&
		(covHi-opts.Target) > opts.Tolerance+monoEps

	// Faz 2.1 Bölüm 6: `DiscreteStraddle` otomatik olarak başarılı kalibrasyon
	// etiketlenmez! Saf fonksiyon düzeyinde yalnızca `TargetMet == true` kabul edilir;
	// `DiscreteStraddle` için CAL abone-kümeli belirsizlik değerlendirmesi
	// `Runner.Run` -> `EvaluateAcceptance` aşamasında yapılır.
	if result.Bracketed && result.LocalMonotone && result.SearchConverged && result.TargetMet {
		result.AcceptableForExperiment = true
		result.AcceptanceReason = "target_met_within_tolerance"
	} else if result.DiscreteStraddle {
		result.AcceptableForExperiment = false
		result.AcceptanceReason = "discrete_straddle_pending_cal_subscriber_cluster_check"
	} else {
		result.AcceptableForExperiment = false
		result.AcceptanceReason = "search_or_bracket_failed"
	}
	result.Converged = result.AcceptableForExperiment

	return result, nil
}

func sortGrid(g []gridSample) {
	sort.Slice(g, func(i, j int) bool {
		return g[i].lambda < g[j].lambda
	})
}

func inspectGridAnomalies(grid []gridSample, target float64) (hasMonoDrop bool, crossings int) {
	for i := 0; i+1 < len(grid); i++ {
		a, b := grid[i], grid[i+1]
		if b.coverage < a.coverage-monoEps {
			hasMonoDrop = true
		}
		if (a.coverage < target && b.coverage >= target) || (a.coverage >= target && b.coverage < target) {
			crossings++
		}
	}
	return hasMonoDrop, crossings
}

func collectCrossings(grid []gridSample, target float64) []Crossing {
	var out []Crossing
	for i := 0; i+1 < len(grid); i++ {
		a, b := grid[i], grid[i+1]
		switch {
		case a.coverage < target && b.coverage >= target:
			localMono := b.coverage >= a.coverage-monoEps
			if i > 0 && a.coverage < grid[i-1].coverage-0.01 {
				// Önceki komşudan sert düşüş sonrası sıçrama değil, kendi içinde monoton
				_ = localMono
			}
			out = append(out, Crossing{
				Lo:            a.lambda,
				Hi:            b.lambda,
				CoverageLo:    a.coverage,
				CoverageHi:    b.coverage,
				Direction:     "upward",
				LocalMonotone: localMono,
			})
		case a.coverage >= target && b.coverage < target:
			out = append(out, Crossing{
				Lo:            a.lambda,
				Hi:            b.lambda,
				CoverageLo:    a.coverage,
				CoverageHi:    b.coverage,
				Direction:     "downward",
				LocalMonotone: false,
			})
		}
	}
	return out
}

// PartitionOf, bir abonenin (`pseudo_msisdn`) bölümünü döndürür (tanı amaçlı).
func (r *Runner) PartitionOf(subscriberKey string) (split.Partition, error) {
	splitter, err := split.New(r.scenario.Run.Seed, r.scenario.Calibration.SplitRatio)
	if err != nil {
		return 0, err
	}
	return splitter.AssignSubscriber(subscriberKey)
}
