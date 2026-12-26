package ablation

import (
	"math"
	"testing"

	"github.com/google/uuid"
)

// TestEventMicroVsSubscriberMacro_AndHeavyCallerSkew, olay-mikro ve abone-makro
// kapsamalarının matematiksel olarak ayrıştığını, abone bazlı medyan/IQR
// hesaplarını ve |micro - macro| > 0.02 olduğunda heavy_caller_skew_warning
// uyarısının üretildiğini doğrular (Faz 1.3 Bölüm 4).
func TestEventMicroVsSubscriberMacro_AndHeavyCallerSkew(t *testing.T) {
	// 1 yoğun abone: 100 olayın 100'ü kapsanıyor (%100)
	// 4 seyrek abone: her birinin 2 olayından 1'i kapsanıyor (%50)
	// Toplam olay = 108, kapsanan = 104 -> EventMicro = 104/108 ≈ 0.962963
	// Abone kapsamaları = [0.50, 0.50, 0.50, 0.50, 1.00]
	// SubscriberMacro Mean = (4*0.50 + 1.00)/5 = 0.600000
	// Medyan = 0.50, Q25 = 0.50, Q75 = 0.50, IQR = 0.00
	// Fark = +0.362963 > 0.02 -> HeavyCallerSkewWarning = true!
	perSub := map[string]*SubscriberCoverage{
		"sub-heavy": {SubscriberKey: "sub-heavy", TotalEvents: 100, EvaluatedEvents: 100, Covered90: 100},
		"sub-low-1": {SubscriberKey: "sub-low-1", TotalEvents: 2, EvaluatedEvents: 2, Covered90: 1},
		"sub-low-2": {SubscriberKey: "sub-low-2", TotalEvents: 2, EvaluatedEvents: 2, Covered90: 1},
		"sub-low-3": {SubscriberKey: "sub-low-3", TotalEvents: 2, EvaluatedEvents: 2, Covered90: 1},
		"sub-low-4": {SubscriberKey: "sub-low-4", TotalEvents: 2, EvaluatedEvents: 2, Covered90: 1},
	}

	micro, macro, diff, skewWarn, boot, ordered := ComputeSubscriberAndBootstrapStats(perSub, 2000, 12345)

	wantMicro := 104.0 / 108.0
	wantMacro := 0.60
	if math.Abs(micro-wantMicro) > 1e-12 {
		t.Fatalf("EventMicro = %.8f, beklenen %.8f", micro, wantMicro)
	}
	if math.Abs(macro.Mean-wantMacro) > 1e-12 {
		t.Fatalf("SubscriberMacro.Mean = %.8f, beklenen %.8f", macro.Mean, wantMacro)
	}
	if math.Abs(macro.Median-0.50) > 1e-12 {
		t.Fatalf("SubscriberMacro.Median = %.8f, beklenen 0.50", macro.Median)
	}
	if macro.SubscriberCount != 5 || len(ordered) != 5 {
		t.Fatalf("SubscriberCount = %d / len=%d, beklenen 5", macro.SubscriberCount, len(ordered))
	}
	if math.Abs(diff-(wantMicro-wantMacro)) > 1e-12 {
		t.Fatalf("MicroMacroDiff = %.8f, beklenen %.8f", diff, wantMicro-wantMacro)
	}
	if !skewWarn {
		t.Fatal("|micro - macro| = 0.363 > 0.02 iken HeavyCallerSkewWarning=true olmalıydı")
	}
	if boot.RequestedReplicates != 2000 || boot.ValidReplicates != 2000 || boot.FailedReplicates != 0 {
		t.Fatalf("beklenmeyen bootstrap sayaçları: %+v", boot)
	}

	// Dengeli veri kümesinde (fark <= 0.02) skew uyarısı OLMAMALI
	balanced := map[string]*SubscriberCoverage{
		"s1": {SubscriberKey: "s1", TotalEvents: 10, EvaluatedEvents: 10, Covered90: 9},  // 0.90
		"s2": {SubscriberKey: "s2", TotalEvents: 12, EvaluatedEvents: 12, Covered90: 11}, // 0.9167
		"s3": {SubscriberKey: "s3", TotalEvents: 10, EvaluatedEvents: 10, Covered90: 8},  // 0.80
		"s4": {SubscriberKey: "s4", TotalEvents: 10, EvaluatedEvents: 10, Covered90: 10}, // 1.00
	}
	// Abone kapsamaları sıralı: [0.80, 0.90, 0.916667, 1.00]
	bMicro, bMacro, bDiff, bSkew, _, _ := ComputeSubscriberAndBootstrapStats(balanced, 2000, 12345)
	if math.Abs(bDiff) > HeavyCallerSkewThreshold {
		t.Fatalf("dengeli kümede fark 0.02 altında olmalıydı: %.5f", bDiff)
	}
	if bSkew {
		t.Fatalf("dengeli kümede (|fark|=%.5f <= 0.02) skew uyarısı üretilmemeliydi", math.Abs(bDiff))
	}
	if bMacro.IQR <= 0 {
		t.Fatalf("farklı abone kapsamalarında IQR pozitif olmalıydı: %.5f (micro=%.4f)", bMacro.IQR, bMicro)
	}
}

// TestSubscriberClusterBootstrap_DeterminismB5000AndClusterVariance, abone-kümeli
// bootstrap'in:
//  1. Aynı tohumla bit-düzeyinde deterministik sonuç ürettiğini,
//  2. B=2000 ve B=5000 yapılandırmasını desteklediğini,
//  3. Abone-içi tam korelasyonu koruduğunu (naif olay-binom aralığından anlamlı
//     biçimde daha geniş güven aralığı ürettiğini),
//  4. Geçersiz/sıfır değerlendirmeli tekrarları FailedReplicates içinde saydığını,
//  5. En az 100 VAL abonesi kabul kontrolünü uyguladığını doğrular (Faz 1.3 Bölüm 5).
func TestSubscriberClusterBootstrap_DeterminismB5000AndClusterVariance(t *testing.T) {
	// 120 bağımsız abone, her birinin 20 olayı tamamen korele (ya 20/20 ya 0/20):
	// 108 abone 20/20 (%100), 12 abone 0/20 (%0) -> toplam 2400 olayda 2160 isabet (%90).
	// Naif i.i.d. olay binom SE = sqrt(0.9*0.1/2400) ≈ 0.0061 -> %95 CI genişliği ≈ 0.024.
	// Gerçek abone-kümesi SE = sqrt(0.9*0.1/120) ≈ 0.0274 -> %95 CI genişliği ≈ 0.107!
	perSub := make(map[string]*SubscriberCoverage, 120)
	for i := 0; i < 120; i++ {
		key := uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i)}).String()
		hits := 20
		if i < 12 {
			hits = 0
		}
		perSub[key] = &SubscriberCoverage{
			SubscriberKey:   key,
			TotalEvents:     20,
			EvaluatedEvents: 20,
			Covered90:       hits,
		}
	}

	seed := DeriveBootstrapSeed(42)
	_, _, _, _, boot1, _ := ComputeSubscriberAndBootstrapStats(perSub, DefaultBootstrapReplicates, seed)
	_, _, _, _, boot2, _ := ComputeSubscriberAndBootstrapStats(perSub, DefaultBootstrapReplicates, seed)

	if boot1 != boot2 {
		t.Fatalf("bootstrap deterministik değil!\n1: %+v\n2: %+v", boot1, boot2)
	}
	if boot1.IndependentSubscribers != 120 || boot1.ValidReplicates != 2000 || boot1.FailedReplicates != 0 {
		t.Fatalf("beklenmeyen B=2000 raporu: %+v", boot1)
	}

	ciWidth := boot1.EventMicroCI95.Upper - boot1.EventMicroCI95.Lower
	naiveEventWidth := 2 * 1.96 * math.Sqrt(0.90*0.10/2400.0) // ≈ 0.024
	if ciWidth < 3.0*naiveEventWidth {
		t.Fatalf("küme-bootstrap abone-içi korelasyonu yakalayamadı! CI genişliği=%.4f, naif olay genişliği=%.4f",
			ciWidth, naiveEventWidth)
	}

	// Nihai deney yapılandırması: B = 5000
	_, _, _, _, boot5000, _ := ComputeSubscriberAndBootstrapStats(perSub, FinalExperimentBootstrapReplicates, seed)
	if boot5000.RequestedReplicates != 5000 || boot5000.ValidReplicates != 5000 {
		t.Fatalf("B=5000 yapılandırması çalışmadı: %+v", boot5000)
	}
	if boot5000.EventMicroCI95.Lower > 0.90 || boot5000.EventMicroCI95.Upper < 0.90 {
		t.Fatalf("B=5000 %%95 güven aralığı gerçek 0.90 değerini kapsamıyor: %+v", boot5000.EventMicroCI95)
	}

	// Dejenere durum: hiçbir abonenin değerlendirilebilir olayı yoksa FailedReplicates sayılmalı
	degen := map[string]*SubscriberCoverage{
		"s0": {SubscriberKey: "s0", TotalEvents: 3, EvaluatedEvents: 0},
	}
	_, _, _, _, bootFail, _ := ComputeSubscriberAndBootstrapStats(degen, 50, seed)
	if bootFail.ValidReplicates != 0 || bootFail.FailedReplicates != 50 {
		t.Fatalf("dejenere kümede tüm tekrarlar FailedReplicates olmalıydı: %+v", bootFail)
	}

	// En az 100 VAL abonesi kabul kapısı testi
	smallVal := make([]Sample, 40)
	for i := range smallVal {
		smallVal[i] = Sample{EventID: uuid.New(), PseudoMSISDN: uuid.NewString(), AgentID: i}
	}
	if n, err := VerifyMinimumValidationSubscribers(smallVal, 100); err == nil || n != 40 {
		t.Fatalf("40 VAL abonesi < 100 kabul kontrolünden geçmemeliydi (n=%d, err=%v)", n, err)
	}

	largeVal := make([]Sample, 105)
	for i := range largeVal {
		largeVal[i] = Sample{EventID: uuid.New(), PseudoMSISDN: uuid.NewString(), AgentID: i}
	}
	if n, err := VerifyMinimumValidationSubscribers(largeVal, 100); err != nil || n != 105 {
		t.Fatalf("105 VAL abonesi kabul edilmeliydi (n=%d, err=%v)", n, err)
	}
}

