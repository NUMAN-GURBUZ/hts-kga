package split

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"testing"
)

const eps = 1e-12

func mustSplitter(t *testing.T, seed int64, ratio float64) Splitter {
	t.Helper()
	s, err := New(seed, ratio)
	if err != nil {
		t.Fatalf("New(%d, %g): %v", seed, ratio, err)
	}
	return s
}

func subscriberKeysWithSalt(n int, salt []byte) []string {
	keys := make([]string, n)
	for i := 0; i < n; i++ {
		mac := hmac.New(sha256.New, salt)
		_, _ = mac.Write([]byte(fmt.Sprintf("9050%08d", i)))
		keys[i] = hex.EncodeToString(mac.Sum(nil))
	}
	return keys
}

func subscriberKeys(n int) []string {
	return subscriberKeysWithSalt(n, []byte("split-unit-test-fixed-salt-32-bytes-minimum!"))
}

// TestContractFormula_IndependentSHA256, v2 kanonik pseudo_msisdn SHA-256
// sözleşmesinin bağımsız referans hesapla bit düzeyinde örtüştüğünü doğrular.
func TestContractFormula_IndependentSHA256(t *testing.T) {
	s := mustSplitter(t, 42, DefaultCalibrationRatio)

	var seedBE [8]byte
	binary.BigEndian.PutUint64(seedBE[:], uint64(42))

	for _, sub := range []string{
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
		"subscriber-alpha-0001",
	} {
		raw := append([]byte("hts-split-v2:sub:"+sub), seedBE[:]...)
		sum := sha256.Sum256(raw)
		wantU := float64(binary.BigEndian.Uint64(sum[:8])>>12) / float64(uint64(1)<<52)
		wantPart := Validation
		if wantU < DefaultCalibrationRatio {
			wantPart = Calibration
		}

		if got := s.UniformSubscriber(sub); math.Abs(got-wantU) > eps {
			t.Fatalf("%s: u = %.17f, beklenen %.17f", sub, got, wantU)
		}
		if got := s.OfSubscriber(sub); got != wantPart {
			t.Fatalf("%s: bölüm = %s, beklenen %s", sub, got, wantPart)
		}
	}
}

// TestSameSubscriber100EventsSamePartition, aynı abonenin 100 olayının
// tamamının istisnasız aynı kümeye ('C' veya 'V') düştüğünü kanıtlar.
func TestSameSubscriber100EventsSamePartition(t *testing.T) {
	s := mustSplitter(t, 42, DefaultCalibrationRatio)
	subs := subscriberKeys(500)

	for agentID, pseudoMSISDN := range subs {
		expected := s.OfSubscriber(pseudoMSISDN)
		if !expected.Valid() {
			t.Fatalf("ajan %d: geçersiz bölüm (%s)", agentID, expected)
		}

		for eventIdx := 0; eventIdx < 100; eventIdx++ {
			got, err := s.AssignSubscriber(pseudoMSISDN)
			if err != nil {
				t.Fatalf("ajan %d olay %d: AssignSubscriber hatası: %v", agentID, eventIdx, err)
			}
			if got != expected {
				t.Fatalf("İHLAL: abone %s olay %d küme değiştirdi: %s != %s",
					pseudoMSISDN, eventIdx, got, expected)
			}
		}
	}
}

// TestZeroAgentOverlap_CanonicalBijection, tek kanonik `pseudo_msisdn` kimliği
// üzerinden C_subscribers ∩ V_subscribers = ∅ ve bijektif eşlemeyle
// C_agents ∩ V_agents = ∅ değişmezini doğrular.
func TestZeroAgentOverlap_CanonicalBijection(t *testing.T) {
	s := mustSplitter(t, 42, DefaultCalibrationRatio)
	subs := subscriberKeys(2000)

	cSubs := make(map[string]struct{})
	vSubs := make(map[string]struct{})
	cAgents := make(map[int]struct{})
	vAgents := make(map[int]struct{})

	for eventSeq := 0; eventSeq < 25; eventSeq++ {
		for agentID, sub := range subs {
			part, err := s.AssignSubscriber(sub)
			if err != nil {
				t.Fatalf("AssignSubscriber: %v", err)
			}
			if part == Calibration {
				cSubs[sub] = struct{}{}
				cAgents[agentID] = struct{}{}
			} else {
				vSubs[sub] = struct{}{}
				vAgents[agentID] = struct{}{}
			}
		}
	}

	for sub := range cSubs {
		if _, leaked := vSubs[sub]; leaked {
			t.Fatalf("SIZINTI: pseudo_msisdn %s hem C hem V kümesinde!", sub)
		}
	}
	for agentID := range cAgents {
		if _, leaked := vAgents[agentID]; leaked {
			t.Fatalf("SIZINTI: agent_id %d hem C hem V kümesinde!", agentID)
		}
	}
	if len(cAgents)+len(vAgents) != len(subs) {
		t.Fatalf("ajan toplamı uyuşmuyor: %d + %d != %d", len(cAgents), len(vAgents), len(subs))
	}
}

// TestHMACSaltChangeAffectsAssignment, HMAC_SALT değiştiğinde takma adların ve
// dolayısıyla bölme atamasının beklenen şekilde yeniden dağıldığını doğrular.
func TestHMACSaltChangeAffectsAssignment(t *testing.T) {
	s := mustSplitter(t, 42, DefaultCalibrationRatio)
	subsSaltA := subscriberKeysWithSalt(5000, []byte("test-hmac-salt-version-A-32bytes!!"))
	subsSaltB := subscriberKeysWithSalt(5000, []byte("test-hmac-salt-version-B-32bytes!!"))

	changed := 0
	for i := range subsSaltA {
		if s.OfSubscriber(subsSaltA[i]) != s.OfSubscriber(subsSaltB[i]) {
			changed++
		}
	}
	rate := float64(changed) / float64(len(subsSaltA))
	if math.Abs(rate-0.32) > 0.03 {
		t.Errorf("tuz değişiminde beklenen geçiş ~0.32, gerçekleşen %.4f", rate)
	}
}

func TestDeterministic(t *testing.T) {
	s := mustSplitter(t, 42, DefaultCalibrationRatio)
	subs := subscriberKeys(1000)

	first := make([]Partition, len(subs))
	for i, sub := range subs {
		first[i] = s.OfSubscriber(sub)
	}
	for round := 0; round < 10; round++ {
		s2 := mustSplitter(t, 42, DefaultCalibrationRatio)
		for i, sub := range subs {
			if got := s2.OfSubscriber(sub); got != first[i] {
				t.Fatalf("%s: %d. turda %s, ilk turda %s", sub, round, got, first[i])
			}
		}
	}
}

func TestRatioIsHonoured(t *testing.T) {
	const n = 50000
	subs := subscriberKeys(n)

	for _, ratio := range []float64{0.50, 0.80, 0.95} {
		s := mustSplitter(t, 42, ratio)
		calib := 0
		for _, sub := range subs {
			if s.OfSubscriber(sub) == Calibration {
				calib++
			}
		}
		got := float64(calib) / float64(n)
		if math.Abs(got-ratio) > 0.01 {
			t.Errorf("oran %g için gerçekleşen %.4f (n = %d)", ratio, got, n)
		}
	}
}

func TestRatioMonotonicity(t *testing.T) {
	subs := subscriberKeys(20000)
	low := mustSplitter(t, 42, 0.60)
	high := mustSplitter(t, 42, 0.85)

	for _, sub := range subs {
		if low.OfSubscriber(sub) == Calibration && high.OfSubscriber(sub) != Calibration {
			t.Fatalf("%s: oran büyüdüğünde kalibrasyondan çıktı", sub)
		}
	}
}

func TestSeedSensitivity(t *testing.T) {
	subs := subscriberKeys(20000)
	a := mustSplitter(t, 42, DefaultCalibrationRatio)
	b := mustSplitter(t, 43, DefaultCalibrationRatio)

	diffSub := 0
	for _, sub := range subs {
		if a.OfSubscriber(sub) != b.OfSubscriber(sub) {
			diffSub++
		}
	}
	if diffSub == 0 {
		t.Fatal("iki bağımsız tohum aynı ayrımı üretti")
	}
	if rate := float64(diffSub) / float64(len(subs)); math.Abs(rate-0.32) > 0.02 {
		t.Errorf("pseudo_msisdn tohumlar arası fark oranı %.4f, ~0.32 beklenir", rate)
	}
}

func TestExtremeRatios(t *testing.T) {
	subs := subscriberKeys(1000)

	all := mustSplitter(t, 42, 1.0)
	none := mustSplitter(t, 42, 0.0)
	for _, sub := range subs {
		if got := all.OfSubscriber(sub); got != Calibration {
			t.Fatalf("oran 1.0'da %s bölümü %s", sub, got)
		}
		if got := none.OfSubscriber(sub); got != Validation {
			t.Fatalf("oran 0.0'da %s bölümü %s", sub, got)
		}
	}
}

func TestUniformRange(t *testing.T) {
	s := mustSplitter(t, 42, DefaultCalibrationRatio)
	for _, sub := range subscriberKeys(25000) {
		uSub := s.UniformSubscriber(sub)
		if !(uSub >= 0 && uSub < 1) {
			t.Fatalf("%s: u = %g, [0,1) dışında", sub, uSub)
		}
	}
}

// TestRejectsInvalidInputs, geçersiz oranları ve boş/boşluklu/kontrol karakterli
// abone kimliklerini reddettiğini doğrular (fail-closed).
func TestRejectsInvalidInputs(t *testing.T) {
	for _, r := range []float64{-0.01, 1.01, math.NaN()} {
		if _, err := New(42, r); err == nil {
			t.Errorf("geçersiz oran kabul edildi: %g", r)
		}
	}

	s := mustSplitter(t, 42, DefaultCalibrationRatio)
	for _, badSub := range []string{"", "   ", "\t\n", "sub with space", "sub\x00null", "sub\nline"} {
		if _, err := s.AssignSubscriber(badSub); err == nil {
			t.Errorf("geçersiz abone anahtarı (%q) kabul edildi", badSub)
		}
	}
}

func TestPartitionValues(t *testing.T) {
	if byte(Calibration) != 'C' || byte(Validation) != 'V' {
		t.Fatal("bölüm harfleri ground_truth.partition_key ile uyuşmuyor")
	}
	if Calibration.String() != "C" || Validation.String() != "V" {
		t.Error("String() tek harfli gösterim vermiyor")
	}
	if Partition('X').Valid() {
		t.Error("tanımsız bölüm geçerli sayıldı")
	}
}

func BenchmarkOfSubscriber(b *testing.B) {
	s, err := New(42, DefaultCalibrationRatio)
	if err != nil {
		b.Fatal(err)
	}
	sub := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = s.OfSubscriber(sub)
	}
}
