// Faz 1.3 Bölüm 4 & 5 — Olay-Mikro / Abone-Makro Kapsama Metrikleri ve
// Abone-Kümeli Bootstrap (Subscriber-Cluster Bootstrap) Güven Aralıkları.
//
// # Bilimsel Gerekçe
//
// Aynı aboneye ait HTS olayları mekansal ve zamansal olarak koreledir (ρ > 0).
// Olayları bağımsız (i.i.d.) varsayan binom/Wilson güven aralıkları efektif
// örneklem büyüklüğünü olduğundan büyük göstererek yapay biçimde dar aralıklar
// üretir. Bu modül:
//  1. Birincil metrik olarak olay ağırlıklı nokta tahminini (`event_micro_coverage`),
//  2. İkincil tanı metriği olarak abone-eşit ağırlıklı ortalamayı (`subscriber_macro_coverage`),
//     medyanı, IQR'ı ve `|micro - macro| > 0.02` olduğunda `heavy_caller_skew_warning`
//     uyarısını,
//  3. Güven aralıkları için ise aboneleri yerine koyarak örnekleyen ve seçilen
//     her abonenin BÜTÜN olaylarını birlikte alan deterministik abone-kümeli
//     bootstrap'i (`B=2000` varsayılan, nihai deneylerde `B=5000` yapılandırılabilir)
//     hesaplar.
package ablation

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
)

const (
	// DefaultBootstrapReplicates, ilk uygulama ve standart doğrulama için varsayılan
	// küme-bootstrap tekrar sayısıdır (Faz 1.3 §5).
	DefaultBootstrapReplicates = 2000

	// FinalExperimentBootstrapReplicates, nihai tez/yayın deneyleri için önerilen
	// yapılandırılabilir tekrar sayısıdır (`B=5000`).
	FinalExperimentBootstrapReplicates = 5000

	// DefaultMinValidationSubscribers, güvenilir abone-kümeli bootstrap için
	// doğrulama ('V') kümesinde aranan asgari bağımsız abone hedefidir.
	//
	// Not: 80/20 abone bölmesinde 500 toplam sentetik abone yalnızca yaklaşık bir
	// başlangıç örneklem hedefidir (E[|V|]=100, binom dalgalanmasıyla <100 düşebilir);
	// evrensel istatistiksel garanti değildir, bu yüzden doğrudan gerçekleşen
	// |V_subscribers| >= 100 koşulu denetlenir.
	DefaultMinValidationSubscribers = 100

	// InitialTotalSubscribersHeuristic80_20, 80/20 C/V bölmesinde E[|V|]=100 için
	// başlangıç planlama referansıdır (garanti değil, planlama rehberi).
	InitialTotalSubscribersHeuristic80_20 = 500

	// HeavyCallerSkewThreshold, olay-mikro ve abone-makro kapsamalar arasındaki
	// farkın yoğun-abone yanlılığı uyarısı üreteceği eşiktir (0.02).
	HeavyCallerSkewThreshold = 0.02

	bootstrapConfidenceLevel = 0.95
	bootstrapPCGStream       = uint64(0x4854535f434c5553) // "HTS_CLUS"
)

// SubscriberCoverage, tek bir abonenin kendi olayları üzerindeki kapsama özetidir.
type SubscriberCoverage struct {
	SubscriberKey   string  `json:"subscriber_key"`
	TotalEvents     int     `json:"total_events"`
	EvaluatedEvents int     `json:"evaluated_events"`
	Covered50       int     `json:"covered_50"`
	Covered90       int     `json:"covered_90"`
	Covered95       int     `json:"covered_95"`
	Coverage50      float64 `json:"coverage_50"`
	Coverage90      float64 `json:"coverage_90"`
	Coverage95      float64 `json:"coverage_95"`
}

// SubscriberMacroStats, aboneler arası kapsama dağılımının özet istatistikleridir.
type SubscriberMacroStats struct {
	Mean            float64 `json:"mean"`
	Median          float64 `json:"median"`
	Q25             float64 `json:"q25"`
	Q75             float64 `json:"q75"`
	IQR             float64 `json:"iqr"`
	SubscriberCount int     `json:"subscriber_count"`
}

// ConfidenceInterval, alt ve üst güven sınırlarını tutar.
type ConfidenceInterval struct {
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// BootstrapReport, abone-kümeli bootstrap çalışmasının tam çıktısıdır.
type BootstrapReport struct {
	ConfidenceLevel        float64            `json:"confidence_level"`
	EventMicroCI95         ConfidenceInterval `json:"event_micro_ci95"`
	SubscriberMacroCI95    ConfidenceInterval `json:"subscriber_macro_ci95"`
	RequestedReplicates    int                `json:"requested_replicates"`
	ValidReplicates        int                `json:"valid_replicates"`
	FailedReplicates       int                `json:"failed_replicates"`
	IndependentSubscribers int                `json:"independent_subscribers"`
	BootstrapSeed          int64              `json:"bootstrap_seed"`
}

// DeriveBootstrapSeed, deney tohumundan deterministik ve sıfır olmayan bir
// bootstrap tohumu türetir.
func DeriveBootstrapSeed(experimentSeed int64) int64 {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(experimentSeed))
	h := sha256.New()
	h.Write([]byte("hts-subscriber-cluster-bootstrap-v1:"))
	h.Write(buf[:])
	sum := h.Sum(nil)
	v := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	if v == 0 {
		return 1
	}
	return v
}

func canonicalSubscriberKey(pseudoMSISDN string, agentID int) string {
	if pseudoMSISDN != "" {
		return pseudoMSISDN
	}
	return fmt.Sprintf("agent:%d", agentID)
}

// ComputeSubscriberAndBootstrapStats, abone bazlı kapsamaları, olay-mikro ve
// abone-makro özetlerini, heavy-caller skew uyarısını ve deterministik abone-kümeli
// bootstrap %95 güven aralıklarını hesaplar.
func ComputeSubscriberAndBootstrapStats(
	perSubMap map[string]*SubscriberCoverage,
	replicates int,
	bootstrapSeed int64,
) (
	eventMicro float64,
	macroStats SubscriberMacroStats,
	microMacroDiff float64,
	skewWarning bool,
	boot BootstrapReport,
	orderedSubs []SubscriberCoverage,
) {
	if replicates <= 0 {
		replicates = DefaultBootstrapReplicates
	}
	if bootstrapSeed == 0 {
		bootstrapSeed = DeriveBootstrapSeed(42)
	}

	keys := make([]string, 0, len(perSubMap))
	for k := range perSubMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	orderedSubs = make([]SubscriberCoverage, 0, len(keys))
	covs90 := make([]float64, 0, len(keys))
	var totalEval, totalHit90 int

	for _, k := range keys {
		sc := *perSubMap[k]
		if sc.EvaluatedEvents > 0 {
			sc.Coverage50 = float64(sc.Covered50) / float64(sc.EvaluatedEvents)
			sc.Coverage90 = float64(sc.Covered90) / float64(sc.EvaluatedEvents)
			sc.Coverage95 = float64(sc.Covered95) / float64(sc.EvaluatedEvents)
			covs90 = append(covs90, sc.Coverage90)
			totalEval += sc.EvaluatedEvents
			totalHit90 += sc.Covered90
		}
		orderedSubs = append(orderedSubs, sc)
	}

	if totalEval > 0 {
		eventMicro = float64(totalHit90) / float64(totalEval)
	}

	if len(covs90) > 0 {
		var sumMacro float64
		for _, c := range covs90 {
			sumMacro += c
		}
		q25 := percentile(covs90, 0.25)
		q75 := percentile(covs90, 0.75)
		macroStats = SubscriberMacroStats{
			Mean:            sumMacro / float64(len(covs90)),
			Median:          percentile(covs90, 0.50),
			Q25:             q25,
			Q75:             q75,
			IQR:             q75 - q25,
			SubscriberCount: len(covs90),
		}
	}

	microMacroDiff = eventMicro - macroStats.Mean
	skewWarning = math.Abs(microMacroDiff) > HeavyCallerSkewThreshold

	boot = runSubscriberClusterBootstrap(orderedSubs, replicates, bootstrapSeed)
	return eventMicro, macroStats, microMacroDiff, skewWarning, boot, orderedSubs
}

func runSubscriberClusterBootstrap(
	orderedSubs []SubscriberCoverage,
	replicates int,
	bootstrapSeed int64,
) BootstrapReport {
	nClusters := len(orderedSubs)
	report := BootstrapReport{
		ConfidenceLevel:        bootstrapConfidenceLevel,
		RequestedReplicates:    replicates,
		IndependentSubscribers: nClusters,
		BootstrapSeed:          bootstrapSeed,
	}
	if nClusters == 0 {
		report.FailedReplicates = replicates
		return report
	}

	rng := rand.New(rand.NewPCG(uint64(bootstrapSeed), bootstrapPCGStream))
	microDist := make([]float64, 0, replicates)
	macroDist := make([]float64, 0, replicates)

	for b := 0; b < replicates; b++ {
		var (
			evalSum   int
			hit90Sum  int
			macroSum  float64
			validSubs int
		)
		for k := 0; k < nClusters; k++ {
			idx := rng.IntN(nClusters)
			sub := orderedSubs[idx]
			if sub.EvaluatedEvents <= 0 {
				continue
			}
			evalSum += sub.EvaluatedEvents
			hit90Sum += sub.Covered90
			macroSum += sub.Coverage90
			validSubs++
		}
		if evalSum == 0 || validSubs == 0 {
			report.FailedReplicates++
			continue
		}
		report.ValidReplicates++
		microDist = append(microDist, float64(hit90Sum)/float64(evalSum))
		macroDist = append(macroDist, macroSum/float64(validSubs))
	}

	if len(microDist) > 0 {
		report.EventMicroCI95 = ConfidenceInterval{
			Lower: percentile(microDist, 0.025),
			Upper: percentile(microDist, 0.975),
		}
		report.SubscriberMacroCI95 = ConfidenceInterval{
			Lower: percentile(macroDist, 0.025),
			Upper: percentile(macroDist, 0.975),
		}
	}
	return report
}

