package sampling

import (
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
)

const (
	testSeed  = 42
	testRatio = 0.80
)

type sampleEvent struct {
	subscriber string
	id         uuid.UUID
}

func eventIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("event:%d", i)))
	}
	return ids
}

func sampleEvents(nEvents, nSubs int) []sampleEvent {
	out := make([]sampleEvent, nEvents)
	for i := 0; i < nEvents; i++ {
		out[i] = sampleEvent{
			subscriber: fmt.Sprintf("pseudo-sub-%06d", i%nSubs),
			id:         uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("event:%d", i))),
		}
	}
	return out
}

func subscriberList(n int) []string {
	subs := make([]string, n)
	for i := range subs {
		subs[i] = fmt.Sprintf("pseudo-sub-%06d", i)
	}
	return subs
}

func mustPolicy(t testing.TB, cfg Config) Policy {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("sampling.New: %v", err)
	}
	return p
}

type testFataler interface {
	Helper()
	Fatalf(string, ...any)
}

func mustIncludes(t testFataler, p Policy, sub string, id uuid.UUID) bool {
	t.Helper()
	ok, err := p.Includes(sub, id)
	if err != nil {
		t.Fatalf("Includes(%q, %s) beklenmeyen hata: %v", sub, id, err)
	}
	return ok
}

// TestPolicy_RejectsEmptySubscriber_AllThreeModes, üç örnekleme modunun tamamında
// (`ModeFull`, `ModeValidation`, `ModeCalibration`) ve `FilterPartition` üzerinde
// boş veya geçersiz abone kimliklerinin fail-closed hata ürettiğini doğrular.
func TestPolicy_RejectsEmptySubscriber_AllThreeModes(t *testing.T) {
	modes := []Config{
		{Mode: ModeFull, Seed: testSeed, SplitRatio: testRatio},
		{Mode: ModeValidation, Seed: testSeed, SplitRatio: testRatio},
		{Mode: ModeCalibration, Seed: testSeed, SplitRatio: testRatio, TargetEvents: 100, ExpectedTotalEvents: 1000},
	}
	badKeys := []string{"", "   ", "\t\n", "abone bosluklu", "abone\x00null"}
	evtID := uuid.MustParse("6e89a177-fb74-5d45-aa75-cd6d47b2a41f")

	for _, cfg := range modes {
		p := mustPolicy(t, cfg)
		for _, bad := range badKeys {
			inc, err := p.Includes(bad, evtID)
			if err == nil {
				t.Fatalf("mod %s: geçersiz abone kimliği (%q) hata döndürmedi (inc=%v)", cfg.Mode, bad, inc)
			}
			if inc {
				t.Fatalf("mod %s: geçersiz abone kimliği (%q) true döndürdü", cfg.Mode, bad)
			}
		}

		for _, bad := range badKeys {
			if _, err := p.FilterPartition([]string{"valid-sub-001", bad}, byte(split.Validation)); err == nil {
				t.Fatalf("mod %s FilterPartition: geçersiz abone kimliği (%q) kabul edildi", cfg.Mode, bad)
			}
		}
	}
}

func TestPolicy_ValidationSelectsOnlyV(t *testing.T) {
	p := mustPolicy(t, Config{Mode: ModeValidation, Seed: testSeed, SplitRatio: testRatio})
	splitter, err := split.New(testSeed, testRatio)
	if err != nil {
		t.Fatalf("split.New: %v", err)
	}

	evts := sampleEvents(20000, 4000)
	selected := 0
	for _, ev := range evts {
		included := mustIncludes(t, p, ev.subscriber, ev.id)
		isV := splitter.OfSubscriber(ev.subscriber) == split.Validation
		if included != isV {
			t.Fatalf("olay %s (abone %s): seçildi=%v, 'V' üyeliği=%v",
				ev.id, ev.subscriber, included, isV)
		}
		if included {
			selected++
		}
	}

	ratio := float64(selected) / float64(len(evts))
	if math.Abs(ratio-(1-testRatio)) > 0.025 {
		t.Errorf("'V' oranı %.4f, %.2f ± 0,025 beklenir", ratio, 1-testRatio)
	}
}

func TestPolicy_CalibrationHitsTarget(t *testing.T) {
	const total, target = 100000, 5000

	p := mustPolicy(t, Config{
		Mode:                ModeCalibration,
		Seed:                testSeed,
		SplitRatio:          testRatio,
		TargetEvents:        target,
		ExpectedTotalEvents: total,
	})

	selected := 0
	for _, ev := range sampleEvents(total, 5000) {
		if mustIncludes(t, p, ev.subscriber, ev.id) {
			selected++
		}
	}

	rel := float64(selected-target) / float64(target)
	if math.Abs(rel) > 0.10 {
		t.Errorf("örneklem %d, %d ± %%10 beklenir", selected, target)
	}
}

func TestPolicy_CalibrationAndValidationDisjoint(t *testing.T) {
	const total = 50000

	calib := mustPolicy(t, Config{
		Mode: ModeCalibration, Seed: testSeed, SplitRatio: testRatio,
		TargetEvents: 5000, ExpectedTotalEvents: total,
	})
	valid := mustPolicy(t, Config{Mode: ModeValidation, Seed: testSeed, SplitRatio: testRatio})

	cSubs := make(map[string]struct{})
	vSubs := make(map[string]struct{})

	for _, ev := range sampleEvents(total, 1000) {
		inC := mustIncludes(t, calib, ev.subscriber, ev.id)
		inV := mustIncludes(t, valid, ev.subscriber, ev.id)
		if inC && inV {
			t.Fatalf("olay %s hem kalibrasyon hem doğrulama kümesinde — K4 ihlali", ev.id)
		}
		if inC {
			cSubs[ev.subscriber] = struct{}{}
		}
		if inV {
			vSubs[ev.subscriber] = struct{}{}
		}
	}

	for sub := range cSubs {
		if _, overlap := vSubs[sub]; overlap {
			t.Fatalf("abone %s hem kalibrasyon hem doğrulama kümesinde — abone sızıntısı!", sub)
		}
	}
}

func TestPolicy_FullIncludesEverythingValid(t *testing.T) {
	p := mustPolicy(t, Config{Mode: ModeFull, Seed: testSeed, SplitRatio: testRatio})

	for _, ev := range sampleEvents(1000, 100) {
		if !mustIncludes(t, p, ev.subscriber, ev.id) {
			t.Fatalf("tam modda geçerli olay %s elendi", ev.id)
		}
	}
}

func TestPolicy_Deterministic(t *testing.T) {
	cfg := Config{
		Mode: ModeCalibration, Seed: testSeed, SplitRatio: testRatio,
		TargetEvents: 1000, ExpectedTotalEvents: 20000,
	}
	evts := sampleEvents(20000, 1000)

	first := mustPolicy(t, cfg)
	want := make([]bool, len(evts))
	for i, ev := range evts {
		want[i] = mustIncludes(t, first, ev.subscriber, ev.id)
	}

	for iter := 0; iter < 5; iter++ {
		p := mustPolicy(t, cfg)
		for i, ev := range evts {
			if mustIncludes(t, p, ev.subscriber, ev.id) != want[i] {
				t.Fatalf("iter %d: olay %s kararı değişti", iter, ev.id)
			}
		}
	}
}

func TestPolicy_SeedChangesSample(t *testing.T) {
	base := Config{
		Mode: ModeCalibration, SplitRatio: testRatio,
		TargetEvents: 2000, ExpectedTotalEvents: 20000,
	}
	evts := sampleEvents(20000, 1000)

	a := base
	a.Seed = 42
	b := base
	b.Seed = 43

	pa, pb := mustPolicy(t, a), mustPolicy(t, b)

	same, both := 0, 0
	for _, ev := range evts {
		ia, ib := mustIncludes(t, pa, ev.subscriber, ev.id), mustIncludes(t, pb, ev.subscriber, ev.id)
		if ia && ib {
			both++
		}
		if ia == ib {
			same++
		}
	}
	if both == 0 {
		t.Error("iki tohum hiç ortak olay seçmedi — bağımsızlık şüpheli")
	}
	if same == len(evts) {
		t.Error("tohum değişince örneklem hiç değişmedi")
	}
}

func TestPolicy_Rejects(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"mod yok", Config{Seed: 1, SplitRatio: 0.8}},
		{"mod geçersiz", Config{Mode: "yok", Seed: 1, SplitRatio: 0.8}},
		{"oran geçersiz", Config{Mode: ModeValidation, Seed: 1, SplitRatio: 1.5}},
		{"kalibrasyon hedefi yok", Config{
			Mode: ModeCalibration, Seed: 1, SplitRatio: 0.8, ExpectedTotalEvents: 100,
		}},
		{"beklenen hacim yok", Config{
			Mode: ModeCalibration, Seed: 1, SplitRatio: 0.8, TargetEvents: 10,
		}},
	}
	for _, tc := range cases {
		if _, err := New(tc.cfg); err == nil {
			t.Errorf("%s: hata beklenirdi", tc.name)
		}
	}
}

func TestParseMode(t *testing.T) {
	for _, s := range []string{"validation", "calibration", "full"} {
		if _, err := ParseMode(s); err != nil {
			t.Errorf("%q reddedildi: %v", s, err)
		}
	}
	if _, err := ParseMode("hepsi"); err == nil {
		t.Error("geçersiz mod kabul edildi")
	}
}

func TestExactSample_ExactCount(t *testing.T) {
	ids := eventIDs(10000)

	for _, target := range []int{1, 100, 5000, 10000, 20000} {
		got := ExactSample(ids, target, testSeed)
		want := target
		if want > len(ids) {
			want = len(ids)
		}
		if len(got) != want {
			t.Errorf("hedef %d: %d olay seçildi, %d beklenir", target, len(got), want)
		}

		seen := make(map[uuid.UUID]struct{}, len(got))
		for _, id := range got {
			if _, dup := seen[id]; dup {
				t.Fatalf("hedef %d: yinelenen olay %s", target, id)
			}
			seen[id] = struct{}{}
		}
	}
}

func TestExactSample_OrderIndependent(t *testing.T) {
	ids := eventIDs(5000)
	want := ExactSample(ids, 500, testSeed)

	reversed := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		reversed[len(ids)-1-i] = id
	}
	got := ExactSample(reversed, 500, testSeed)

	if len(got) != len(want) {
		t.Fatalf("uzunluk %d ≠ %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d. olay ayrıştı: %s ≠ %s", i, got[i], want[i])
		}
	}
}

func TestExactSample_Deterministic(t *testing.T) {
	ids := eventIDs(5000)

	first := ExactSample(ids, 400, testSeed)
	for i := 0; i < 3; i++ {
		got := ExactSample(ids, 400, testSeed)
		for j := range first {
			if got[j] != first[j] {
				t.Fatalf("iter %d: %d. olay ayrıştı", i, j)
			}
		}
	}

	other := ExactSample(ids, 400, testSeed+1)
	identical := true
	for j := range first {
		if other[j] != first[j] {
			identical = false
			break
		}
	}
	if identical {
		t.Error("farklı tohum aynı örneklemi verdi")
	}
}

func TestExactSample_Empty(t *testing.T) {
	if got := ExactSample(nil, 10, testSeed); got != nil {
		t.Errorf("boş girdide %d olay döndü", len(got))
	}
	if got := ExactSample(eventIDs(10), 0, testSeed); got != nil {
		t.Errorf("hedef 0 iken %d olay döndü", len(got))
	}
}

func TestFilterPartition(t *testing.T) {
	p := mustPolicy(t, Config{Mode: ModeValidation, Seed: testSeed, SplitRatio: testRatio})
	splitter, err := split.New(testSeed, testRatio)
	if err != nil {
		t.Fatalf("split.New: %v", err)
	}

	subs := subscriberList(5000)
	calib, err := p.FilterPartition(subs, byte(split.Calibration))
	if err != nil {
		t.Fatalf("FilterPartition(C): %v", err)
	}
	valid, err := p.FilterPartition(subs, byte(split.Validation))
	if err != nil {
		t.Fatalf("FilterPartition(V): %v", err)
	}

	if len(calib)+len(valid) != len(subs) {
		t.Errorf("bölümler toplamı %d, %d beklenir", len(calib)+len(valid), len(subs))
	}
	for _, sub := range calib {
		if splitter.OfSubscriber(sub) != split.Calibration {
			t.Fatalf("abone %s 'C' kümesinde değil", sub)
		}
	}
	for _, sub := range valid {
		if splitter.OfSubscriber(sub) != split.Validation {
			t.Fatalf("abone %s 'V' kümesinde değil", sub)
		}
	}
}

func TestPBT_SamplingInvariants(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		seed := rapid.Int64Range(-1000, 1000).Draw(t, "seed")
		ratio := rapid.Float64Range(0.5, 0.95).Draw(t, "oran")
		total := rapid.IntRange(100, 2000).Draw(t, "hacim")
		target := rapid.IntRange(1, total).Draw(t, "hedef")

		base := Config{Seed: seed, SplitRatio: ratio}

		calibCfg := base
		calibCfg.Mode = ModeCalibration
		calibCfg.TargetEvents = target
		calibCfg.ExpectedTotalEvents = total

		validCfg := base
		validCfg.Mode = ModeValidation

		fullCfg := base
		fullCfg.Mode = ModeFull

		calib, err := New(calibCfg)
		if err != nil {
			t.Fatalf("kalibrasyon politikası: %v", err)
		}
		valid, err := New(validCfg)
		if err != nil {
			t.Fatalf("doğrulama politikası: %v", err)
		}
		full, err := New(fullCfg)
		if err != nil {
			t.Fatalf("tam politika: %v", err)
		}

		splitter, err := split.New(seed, ratio)
		if err != nil {
			t.Fatalf("split.New: %v", err)
		}

		cSubs := make(map[string]struct{})
		vSubs := make(map[string]struct{})

		for _, ev := range sampleEvents(total, 150) {
			inC := mustIncludes(t, calib, ev.subscriber, ev.id)
			inV := mustIncludes(t, valid, ev.subscriber, ev.id)
			inFull := mustIncludes(t, full, ev.subscriber, ev.id)

			if inC && inV {
				t.Fatalf("#1 ihlal: olay %s iki kümede de var", ev.id)
			}
			if !inFull {
				t.Fatalf("#2 ihlal: tam modda olay %s elendi", ev.id)
			}
			if inC {
				cSubs[ev.subscriber] = struct{}{}
				if splitter.OfSubscriber(ev.subscriber) != split.Calibration {
					t.Fatalf("#3 ihlal: örneklem abonesi %s 'C' kümesinde değil", ev.subscriber)
				}
			}
			if inV {
				vSubs[ev.subscriber] = struct{}{}
			}
			inC2 := mustIncludes(t, calib, ev.subscriber, ev.id)
			inV2 := mustIncludes(t, valid, ev.subscriber, ev.id)
			if inC2 != inC || inV2 != inV {
				t.Fatalf("#4 ihlal: olay %s kararı ikinci çağrıda değişti", ev.id)
			}
		}

		for sub := range cSubs {
			if _, leaked := vSubs[sub]; leaked {
				t.Fatalf("#5 ihlal: abone %s hem C hem V kümesine sızdı", sub)
			}
		}
	})
}
