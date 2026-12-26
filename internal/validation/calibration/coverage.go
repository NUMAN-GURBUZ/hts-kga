// T-E04-06 — Kalibrasyon kümesi ve varyant-duyarlı kapsama hesabı (ADR-02, ADR-42).
//
// # Kapsama neden poligonsuz ölçülür
//
// F.1 kapsamayı `ST_Covers(geometry, true_location)` ile ölçer. Kalibrasyon
// döngüsü ise aynı soruyu 12 kez, binlerce olayda sorar; her seferinde
// MULTIPOLYGON üretip veritabanına yazmak (ve okumak) gerekseydi tek bir λ
// denemesi dakikalar sürerdi.
//
// Kısayol matematiksel olarak **eşdeğerdir**: kontur, seçilen hex hücrelerin
// birleşimidir; bir nokta o birleşimin içindeyse, noktayı içeren hücre
// seçilmiş hücreler kümesindedir:
//
//	ST_Covers(∪ hücreler, p)  ⟺  hücre(p) ∈ seçilen hücreler
//
// # Varyant ve morfoloji ayrımı (Faz 1 Bilimsel Düzeltme)
//
//   - M0 ve M1 varyantları radyo yayılım modeli (dolayısıyla σ_eff = λ · σ_nominal)
//     kullanmaz; bu varyantlara gereksiz λ kalibrasyonu uygulanmaz.
//   - M2 (TA'sız radyo) ve M3 (TA + radyo) farklı olabilirlik yüzeylerine sahip
//     olduğundan ve UMa ile RMa farklı yayılım/gölgeleme rejimlerinde çalıştığından
//     (M2/UMa, M3/UMa, M2/RMa, M3/RMa) birbirinden bağımsız kalibre edilir.
//   - Kalibrasyon yalnızca 'C' abone kümesini okur; doğrulama ('V') aboneleri
//     kalibrasyona asla dahil edilmez (C_agents ∩ V_agents = ∅).

package calibration

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

const (
	// DefaultCalBootstrapReplicates, CAL kümesinde abone-kümeli belirsizlik
	// hesabı için kullanılan deterministik bootstrap tekrar sayısıdır.
	DefaultCalBootstrapReplicates = 2000

	// DefaultMinCalibrationSubscribers, `DiscreteStraddle` (ayrık kapsama sıçraması)
	// durumunda abone-kümeli güven aralığının anlamlı olabilmesi için gereken
	// asgari bağımsız CAL abonesi sayısıdır. Küçük oyuncak kümelerde geniş GA'nın
	// büyük sıçramaları yapay olarak aklaması bu alt sınırla engellenir.
	DefaultMinCalibrationSubscribers = 25

	// ProductionMinCalibrationSubscribers, tam ölçekli ana deney protokolünde
	// önerilen bağımsız CAL abone alt sınırıdır (80/20 bölmede >=100 VAL abonesine karşılık).
	ProductionMinCalibrationSubscribers = 100

	// MaxCalMicroMacroSkewForStraddle, ayrık sıçrama kabulünde olay-mikro ve
	// abone-makro kapsamalar arasındaki azami izin verilen yoğun-abone sapmasıdır.
	MaxCalMicroMacroSkewForStraddle = 0.05

	calBootstrapPCGStream = uint64(0x4854535f43414c42) // "HTS_CALB"
)

// CalSubscriberMacroStats, CAL kümesindeki bağımsız abonelerin kapsama dağılım özetidir.
type CalSubscriberMacroStats struct {
	Mean            float64 `json:"mean"`
	Median          float64 `json:"median"`
	Q25             float64 `json:"q25"`
	Q75             float64 `json:"q75"`
	IQR             float64 `json:"iqr"`
	SubscriberCount int     `json:"subscriber_count"`
}

// CalConfidenceInterval, CAL abone-kümeli %95 güven aralığı sınırlarıdır.
type CalConfidenceInterval struct {
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// Width, güven aralığı genişliğini (`Upper - Lower`) döndürür.
func (ci CalConfidenceInterval) Width() float64 {
	if ci.Upper <= ci.Lower {
		return 0
	}
	return ci.Upper - ci.Lower
}

// CalBootstrapSummary, seçilen λ* noktasında CAL aboneleri üzerinden hesaplanan
// abone-kümeli bootstrap belirsizlik özetidir (Faz 2.1 Bölüm 6).
type CalBootstrapSummary struct {
	ConfidenceLevel        float64               `json:"confidence_level"`
	EventMicroCI95         CalConfidenceInterval `json:"event_micro_ci95"`
	SubscriberMacroCI95    CalConfidenceInterval `json:"subscriber_macro_ci95"`
	EventMicroSE           float64               `json:"event_micro_se"`
	RequestedReplicates    int                   `json:"requested_replicates"`
	ValidReplicates        int                   `json:"valid_replicates"`
	IndependentSubscribers int                   `json:"independent_subscribers"`
	EvaluatedEvents        int                   `json:"evaluated_events"`
	BootstrapSeed          int64                 `json:"bootstrap_seed"`
}

// Sample, kalibrasyon ('C') kümesindeki tek bir olaydır.
//
// Analiz çekirdeğine yalnızca (EventID, CellID, TAValue, Technology) verilir;
// gerçek konum (Truth) yalnızca kapsama skorlamasında, abone alanları
// (PseudoMSISDN, AgentID) ise abone sayısı ve C/V sızıntı denetiminde kullanılır.
type Sample struct {
	EventID      uuid.UUID
	PseudoMSISDN string
	AgentID      int
	CellID       uuid.UUID
	TAValue      *int
	Truth        geo.WGS84
}

// NeedsRadioCalibration, verilen model varyantının radyo belirsizlik ölçeği λ
// gerektirip gerektirmediğini bildirir.
//
// Yalnızca M2 ve M3 radyo yayılım bileşenini kullanır; M0 ve M1 geometrik/TA
// tabanlıdır ve λ'dan bağımsızdır.
func NeedsRadioCalibration(m core.ModelVariant) bool {
	return m == core.ModelM2 || m == core.ModelM3
}

// loadSetSQL, yalnızca 'C' (kalibrasyon) kümesindeki kapsanan olayları okur.
const loadSetSQL = `
SELECT h.event_id, h.pseudo_msisdn, g.agent_id, h.cell_id, h.ta_value,
       ST_Y(g.true_location::geometry) AS lat,
       ST_X(g.true_location::geometry) AS lon
  FROM hts_records h
  JOIN ground_truth g ON g.run_id = h.run_id AND g.event_id = h.event_id
 WHERE h.run_id = $1::uuid
   AND g.partition_key = 'C'
   AND g.covered = TRUE
 ORDER BY h.time, h.event_id`

// LoadCalibrationSet, koşunun 'C' kümesini deterministik `(time, event_id)`
// sırasında okur.
func LoadCalibrationSet(ctx context.Context, db *pgxpool.Pool, runID uuid.UUID) ([]Sample, error) {
	rows, err := db.Query(ctx, loadSetSQL, runID.String())
	if err != nil {
		return nil, fmt.Errorf("kalibrasyon kümesi okunamadı (%s): %w", runID, err)
	}
	defer rows.Close()

	var out []Sample
	for rows.Next() {
		var s Sample
		var taValue *int32
		if err := rows.Scan(&s.EventID, &s.PseudoMSISDN, &s.AgentID, &s.CellID, &taValue,
			&s.Truth.Lat, &s.Truth.Lon); err != nil {
			return nil, fmt.Errorf("kalibrasyon satırı okunamadı: %w", err)
		}
		if taValue != nil {
			v := int(*taValue)
			s.TAValue = &v
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// countDistinctSubscribers, örneklemdeki tekil abone sayısını hesaplar.
func countDistinctSubscribers(samples []Sample) int {
	subs := make(map[string]struct{}, len(samples))
	agents := make(map[int]struct{}, len(samples))
	for _, s := range samples {
		if s.PseudoMSISDN != "" {
			subs[s.PseudoMSISDN] = struct{}{}
		} else {
			agents[s.AgentID] = struct{}{}
		}
	}
	if len(subs) > 0 {
		return len(subs)
	}
	return len(agents)
}

func calSubscriberKey(s Sample) string {
	if s.PseudoMSISDN != "" {
		return s.PseudoMSISDN
	}
	return fmt.Sprintf("agent:%d", s.AgentID)
}

// DeriveCalBootstrapSeed, kalibrasyon tohumundan deterministik küme-bootstrap tohumu türetir.
func DeriveCalBootstrapSeed(calibSeed int64) int64 {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(calibSeed))
	h := sha256.New()
	h.Write([]byte("hts-cal-subscriber-cluster-bootstrap-v1:"))
	h.Write(buf[:])
	sum := h.Sum(nil)
	v := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	if v == 0 {
		return 1
	}
	return v
}

type calSubCounter struct {
	key       string
	evaluated int
	covered   int
	covRate   float64
}

// coverageAt, verilen λ için seçili model varyantının (M2 veya M3) olay-mikro kapsama
// oranını hesaplar. Strict model-validity etkinse out-of-domain hatasını yutmaz,
// doğrudan yukarı iletir (Faz 2.1 Bölüm 2).
func (r *Runner) coverageAt(lambda float64) (float64, error) {
	micro, _, _, err := r.evaluateAtDetailed(lambda, 0, 0)
	return micro, err
}

// evaluateAtDetailed, verilen λ noktasında olay sayısını ve bağımsız abone sayısını
// birbirinden ayırarak CAL `event_micro_coverage`, `subscriber_macro_coverage` ve
// abone-kümeli bootstrap belirsizliğini hesaplar (Faz 2.1 Bölüm 6).
func (r *Runner) evaluateAtDetailed(lambda float64, bootReplicates int, bootSeed int64) (
	eventMicro float64,
	macroStats CalSubscriberMacroStats,
	boot *CalBootstrapSummary,
	err error,
) {
	cfg := r.baseConfig
	cfg.Lambda = lambda
	if err := cfg.Validate(); err != nil {
		return 0, CalSubscriberMacroStats{}, nil, fmt.Errorf("λ=%g: %w", lambda, err)
	}

	opts := core.DefaultOptions(cfg, r.scenario.Analysis.NeighborMaxCount)
	opts.SearchWidthDeg = r.searchWidthDeg
	opts.Dominance = r.dominance
	opts.IncludeAngular = r.includeAngular
	opts.Model = r.model

	covered, evaluated := 0, 0
	perSub := make(map[string]*calSubCounter, r.subscriberCount)
	for _, s := range r.samples {
		k := calSubscriberKey(s)
		if _, ok := perSub[k]; !ok {
			perSub[k] = &calSubCounter{key: k}
		}
	}

	for _, s := range r.samples {
		rec := core.Record{
			EventID:    s.EventID,
			CellID:     s.CellID,
			Technology: r.technology,
		}
		if r.taEnabled {
			rec.TAValue = s.TAValue
		}

		res, estErr := core.EstimateVariant(rec, r.inventory, r.grid, opts, r.model)
		if estErr != nil {
			if errors.Is(estErr, density.ErrOutOfDomain) {
				return 0, CalSubscriberMacroStats{}, nil, estErr
			}
			continue
		}

		contours, cErr := core.Contours(res.Mass, r.grid, []float64{r.targetConfidence})
		if cErr != nil {
			continue
		}

		evaluated++
		sub := perSub[calSubscriberKey(s)]
		sub.evaluated++
		if containsTruth(contours[0].Cells, r.grid, r.projector.Forward(s.Truth)) {
			covered++
			sub.covered++
		}
	}

	if evaluated == 0 {
		return 0, CalSubscriberMacroStats{}, nil, fmt.Errorf("λ=%g (%s): hiçbir olay değerlendirilemedi", lambda, r.model)
	}
	eventMicro = float64(covered) / float64(evaluated)

	if bootReplicates <= 0 {
		return eventMicro, CalSubscriberMacroStats{}, nil, nil
	}

	macroStats, bootSummary := ComputeCalSubscriberClusterStats(perSub, evaluated, bootReplicates, bootSeed)
	return eventMicro, macroStats, &bootSummary, nil
}

// ComputeCalSubscriberClusterStats, CAL abone sayaçlarından abone-makro özetini ve
// abone-kümeli bootstrap %95 güven aralığını deterministik olarak üretir.
func ComputeCalSubscriberClusterStats(
	perSub map[string]*calSubCounter,
	evaluatedEvents int,
	replicates int,
	bootstrapSeed int64,
) (CalSubscriberMacroStats, CalBootstrapSummary) {
	if replicates <= 0 {
		replicates = DefaultCalBootstrapReplicates
	}
	if bootstrapSeed == 0 {
		bootstrapSeed = DeriveCalBootstrapSeed(42)
	}

	keys := make([]string, 0, len(perSub))
	for k := range perSub {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	ordered := make([]calSubCounter, 0, len(keys))
	covs := make([]float64, 0, len(keys))
	for _, k := range keys {
		sc := *perSub[k]
		if sc.evaluated > 0 {
			sc.covRate = float64(sc.covered) / float64(sc.evaluated)
			covs = append(covs, sc.covRate)
			ordered = append(ordered, sc)
		}
	}

	var macro CalSubscriberMacroStats
	if len(covs) > 0 {
		sum := 0.0
		for _, v := range covs {
			sum += v
		}
		q25 := calPercentile(covs, 0.25)
		q75 := calPercentile(covs, 0.75)
		macro = CalSubscriberMacroStats{
			Mean:            sum / float64(len(covs)),
			Median:          calPercentile(covs, 0.50),
			Q25:             q25,
			Q75:             q75,
			IQR:             q75 - q25,
			SubscriberCount: len(covs),
		}
	}

	nClusters := len(ordered)
	boot := CalBootstrapSummary{
		ConfidenceLevel:        0.95,
		RequestedReplicates:    replicates,
		IndependentSubscribers: nClusters,
		EvaluatedEvents:        evaluatedEvents,
		BootstrapSeed:          bootstrapSeed,
	}
	if nClusters == 0 {
		return macro, boot
	}

	rng := rand.New(rand.NewPCG(uint64(bootstrapSeed), calBootstrapPCGStream))
	microDist := make([]float64, 0, replicates)
	macroDist := make([]float64, 0, replicates)

	for b := 0; b < replicates; b++ {
		var evalSum, hitSum, validSubs int
		var macroSum float64
		for k := 0; k < nClusters; k++ {
			sub := ordered[rng.IntN(nClusters)]
			evalSum += sub.evaluated
			hitSum += sub.covered
			macroSum += sub.covRate
			validSubs++
		}
		if evalSum == 0 || validSubs == 0 {
			continue
		}
		boot.ValidReplicates++
		microDist = append(microDist, float64(hitSum)/float64(evalSum))
		macroDist = append(macroDist, macroSum/float64(validSubs))
	}

	if len(microDist) > 0 {
		boot.EventMicroCI95 = CalConfidenceInterval{
			Lower: calPercentile(microDist, 0.025),
			Upper: calPercentile(microDist, 0.975),
		}
		boot.SubscriberMacroCI95 = CalConfidenceInterval{
			Lower: calPercentile(macroDist, 0.025),
			Upper: calPercentile(macroDist, 0.975),
		}
		mean := 0.0
		for _, x := range microDist {
			mean += x
		}
		mean /= float64(len(microDist))
		var sq float64
		for _, x := range microDist {
			d := x - mean
			sq += d * d
		}
		if len(microDist) > 1 {
			boot.EventMicroSE = math.Sqrt(sq / float64(len(microDist)-1))
		}
	}
	return macro, boot
}

// EvaluateAcceptance, önceden tanımlı ve yalnızca CAL kümesine dayanan kabul
// protokolünü uygular (Faz 2.1 Bölüm 6 — keyfî sabit `tau_jump_max` YOKTUR, VAL
// verisine kesinlikle bakılmaz).
//
// Kurallar:
//  1. Ön koşullar: `Bracketed && LocalMonotone && SearchConverged && CoverageAtSelectedLambda >= Target`.
//     Hedefin altında kalan alt uç (`cov < Target`) hiçbir koşulda kabul edilmez.
//  2. `TargetMet == true` (`0 <= CoverageOvershoot <= Tolerance`):
//     `AcceptableForExperiment = true`, `AcceptanceReason = "target_met_within_tolerance"`.
//  3. `DiscreteStraddle == true` (`CoverageOvershoot > Tolerance`):
//     Otomatik olarak başarılı sayılmaz! Yalnızca şu dört CAL koşulu birlikte sağlanırsa kabul edilir:
//     (a) Bağımsız CAL abone sayısı `>= minCalSubscribers` (küçük örneklemde yapay geniş GA engeli),
//     (b) Geçerli abone-kümeli bootstrap dağılımı mevcut (`ValidReplicates == RequestedReplicates > 0`),
//     (c) Hedef kapsama (`Target`), seçilen λ*'daki CAL abone-kümeli %95 güven aralığı içinde yer alır
//         (`EventMicroCI95.Lower <= Target`, yani aşım sonlu abone kümelemesi belirsizliğiyle istatistiksel olarak uyumlu),
//     (d) Ayrık sıçrama (`BracketJump = cov(hi) - cov(lo)`), CAL abone-kümeli %95 GA genişliğini aşmaz
//         (`BracketJump <= EventMicroCI95.Width()`) ve yoğun-abone çarpıklığı (`|micro - macro| <= 0.05`) sınırlıdır.
func EvaluateAcceptance(r *Result, minCalSubscribers int) {
	if r == nil {
		return
	}
	if minCalSubscribers <= 0 {
		minCalSubscribers = DefaultMinCalibrationSubscribers
	}

	if !r.Bracketed || !r.LocalMonotone || !r.SearchConverged || r.CoverageAtSelectedLambda < r.Target-monoEps {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = "search_or_bracket_failed"
		r.Converged = false
		return
	}

	if r.TargetMet {
		r.AcceptableForExperiment = true
		r.AcceptanceReason = "target_met_within_tolerance"
		r.Converged = true
		return
	}

	if !r.DiscreteStraddle {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = "target_not_met"
		r.Converged = false
		return
	}

	if r.CalBootstrap == nil || r.CalBootstrap.RequestedReplicates <= 0 ||
		r.CalBootstrap.ValidReplicates != r.CalBootstrap.RequestedReplicates {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = "discrete_straddle_missing_cal_cluster_bootstrap"
		r.Converged = false
		return
	}
	if r.SubscriberCount < minCalSubscribers || r.CalBootstrap.IndependentSubscribers < minCalSubscribers {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = fmt.Sprintf("discrete_straddle_insufficient_cal_subscribers(%d<%d)",
			r.SubscriberCount, minCalSubscribers)
		r.Converged = false
		return
	}
	if r.CalBootstrap.EventMicroCI95.Lower > r.Target+monoEps {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = fmt.Sprintf("discrete_straddle_overshoot_exceeds_cal_cluster_ci(ci_lo=%.4f>target=%.4f)",
			r.CalBootstrap.EventMicroCI95.Lower, r.Target)
		r.Converged = false
		return
	}
	ciWidth := r.CalBootstrap.EventMicroCI95.Width()
	if r.BracketJump > ciWidth+monoEps {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = fmt.Sprintf("discrete_straddle_jump_exceeds_cal_cluster_ci_width(jump=%.4f>width=%.4f)",
			r.BracketJump, ciWidth)
		r.Converged = false
		return
	}
	if math.Abs(r.CalEventMicroCoverage-r.CalSubscriberMacroCoverage) > MaxCalMicroMacroSkewForStraddle+monoEps {
		r.AcceptableForExperiment = false
		r.AcceptanceReason = fmt.Sprintf("discrete_straddle_excessive_micro_macro_skew(diff=%+.4f)",
			r.CalEventMicroCoverage-r.CalSubscriberMacroCoverage)
		r.Converged = false
		return
	}

	r.AcceptableForExperiment = true
	r.AcceptanceReason = "discrete_straddle_within_cal_subscriber_cluster_ci"
	r.Converged = true
}

func calPercentile(values []float64, p float64) float64 {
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

// containsTruth, gerçek konumun konturda olup olmadığını bildirir.
func containsTruth(cells []geo.Axial, grid *density.Grid, truth geo.Point) bool {
	target := grid.At(truth)
	for _, c := range cells {
		if c == target {
			return true
		}
	}
	return false
}

// technologyOf, senaryonun TA teknolojisini çözer.
func technologyOf(enabled bool, name string) (ta.Technology, error) {
	if !enabled {
		return 0, nil
	}
	tech, err := ta.Parse(name)
	if err != nil {
		return 0, fmt.Errorf("kalibrasyon: TA teknolojisi: %w", err)
	}
	return tech, nil
}
