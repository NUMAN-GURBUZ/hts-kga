package driver

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Gruplama tamponu ────────────────────────────────────────────────────────

func wireRec(sub string, at time.Time) htswire.Record {
	return htswire.Record{
		EventID: uuid.New(), CellID: uuid.New(),
		PseudoMSISDN: sub, Time: at,
	}
}

// TestFusionBuffer_WindowBoundary, W dışındaki kaydın aynı gruba GİRMEDİĞİNİ
// sınar (teslim gereği 16).
func TestFusionBuffer_WindowBoundary(t *testing.T) {
	buf, err := NewFusionBuffer(time.Hour)
	if err != nil {
		t.Fatalf("NewFusionBuffer: %v", err)
	}
	t0 := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	if closed := buf.Add(wireRec("A", t0)); closed != nil {
		t.Fatal("ilk kayıt grup kapatmamalı")
	}
	// 59 dk 59 sn — pencere içinde
	if closed := buf.Add(wireRec("A", t0.Add(59*time.Minute+59*time.Second))); closed != nil {
		t.Fatalf("pencere içindeki kayıt grubu kapattı (%d kayıt)", len(closed))
	}
	// Tam 1 saat — pencere YARI AÇIK [t₀, t₀+W), dolayısıyla DIŞARIDA
	closed := buf.Add(wireRec("A", t0.Add(time.Hour)))
	if len(closed) != 2 {
		t.Fatalf("sınırdaki kayıt yeni grup başlatmalıydı; kapanan grup %d kayıt", len(closed))
	}

	// Kapanan gruptaki kayıtların tamamı pencere içinde olmalı
	for _, r := range closed {
		if d := r.Time.Sub(closed[0].Time); d >= time.Hour {
			t.Errorf("kapanan grupta pencere dışı kayıt: Δt = %s", d)
		}
	}

	rest := buf.Flush()
	if len(rest) != 1 || len(rest[0]) != 1 {
		t.Fatalf("Flush: %d grup bekleniyordu 1", len(rest))
	}
}

// TestFusionBuffer_GroupsBySubscriber, farklı abonelerin karışmadığını sınar
// (teslim gereği 17: event_id kimlik DEĞİLDİR).
func TestFusionBuffer_GroupsBySubscriber(t *testing.T) {
	buf, err := NewFusionBuffer(time.Hour)
	if err != nil {
		t.Fatalf("NewFusionBuffer: %v", err)
	}
	t0 := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

	buf.Add(wireRec("A", t0))
	buf.Add(wireRec("B", t0.Add(time.Minute)))
	buf.Add(wireRec("A", t0.Add(2*time.Minute)))
	buf.Add(wireRec("B", t0.Add(3*time.Minute)))

	if buf.Open() != 2 {
		t.Fatalf("%d açık grup, 2 bekleniyordu", buf.Open())
	}
	groups := buf.Flush()
	if len(groups) != 2 {
		t.Fatalf("%d grup, 2 bekleniyordu", len(groups))
	}
	for _, g := range groups {
		sub := g[0].PseudoMSISDN
		for _, r := range g {
			if r.PseudoMSISDN != sub {
				t.Errorf("grup karıştı: %q ile %q aynı grupta", sub, r.PseudoMSISDN)
			}
		}
		if len(g) != 2 {
			t.Errorf("abone %q: %d kayıt, 2 bekleniyordu", sub, len(g))
		}
	}
}

// TestFusionBuffer_IgnoresEmptySubscriber, abone kimliği olmayan kaydın
// gruplanmadığını sınar.
func TestFusionBuffer_IgnoresEmptySubscriber(t *testing.T) {
	buf, _ := NewFusionBuffer(time.Hour)
	if closed := buf.Add(wireRec("", time.Now())); closed != nil {
		t.Error("abonesiz kayıt grup kapattı")
	}
	if buf.Open() != 0 {
		t.Errorf("abonesiz kayıt tampona girdi (%d açık grup)", buf.Open())
	}
}

// TestFusionBuffer_RejectsBadWindow, geçersiz pencereyi reddeder.
func TestFusionBuffer_RejectsBadWindow(t *testing.T) {
	for _, w := range []time.Duration{0, -time.Hour} {
		if _, err := NewFusionBuffer(w); err == nil {
			t.Errorf("pencere %s kabul edildi", w)
		}
	}
}

// ─── Motor tarafı ────────────────────────────────────────────────────────────

// TestEngine_FusionDisabledByDefault, birleştirmenin varsayılan olarak KAPALI
// olduğunu sınar: mevcut tek-olay çağrı yerleri davranış değiştirmez.
func TestEngine_FusionDisabledByDefault(t *testing.T) {
	e := testEngine(t, core.FuseOptions{})
	if e.FusionEnabled() {
		t.Error("birleştirme yapılandırılmadan açık")
	}
	if e.FusionWindow() != 0 {
		t.Errorf("pencere %s, 0 bekleniyordu", e.FusionWindow())
	}
	if _, err := e.FuseGroup([]htswire.Record{wireRec("A", time.Now())}); err == nil {
		t.Error("kapalıyken FuseGroup hata vermedi")
	}
}

// TestEngine_FusionInheritsSingleEventOptions, birleştirmenin tek-olay
// motoruyla AYNI seçenekleri kullandığını sınar (teslim gereği 13).
func TestEngine_FusionInheritsSingleEventOptions(t *testing.T) {
	e := testEngine(t, core.FuseOptions{
		Alpha:       core.AlphaModel{ByDistinct: map[int]float64{2: 0.265}},
		MaxDistinct: 2,
		DMaxPolicy:  core.DMaxError,
		Window:      time.Hour,
	})
	if !e.FusionEnabled() {
		t.Fatal("birleştirme açılmadı")
	}
	if e.fusion.Options.Config.Lambda != e.options.Config.Lambda {
		t.Errorf("λ ayrıştı: birleştirme %g, tek-olay %g",
			e.fusion.Options.Config.Lambda, e.options.Config.Lambda)
	}
	if e.fusion.Options.IncludeAngular != e.options.IncludeAngular {
		t.Error("IncludeAngular ayrıştı")
	}
	if e.fusion.Options.SearchWidthDeg != e.options.SearchWidthDeg {
		t.Error("SearchWidthDeg ayrıştı")
	}
	if e.fusion.MaxDistinct != 2 || e.fusion.DMaxPolicy != core.DMaxError {
		t.Errorf("d_max/politika taşınmadı: %d/%v", e.fusion.MaxDistinct, e.fusion.DMaxPolicy)
	}
	if e.fusion.Alpha.At(2) != 0.265 {
		t.Errorf("α(2) = %g, 0,265 bekleniyordu", e.fusion.Alpha.At(2))
	}
	if e.fusion.Window != time.Hour {
		t.Errorf("pencere %s, 1 sa bekleniyordu", e.fusion.Window)
	}
}

// TestEngine_FusionRejectsInvalidAlpha, geçersiz α tablosunu reddeder.
func TestEngine_FusionRejectsInvalidAlpha(t *testing.T) {
	_, err := NewEngine(EngineConfig{
		Inventory: testInventory(t), Grid: testGrid(t),
		Options: testOptions(),
		Fusion: core.FuseOptions{
			Alpha:  core.AlphaModel{ByDistinct: map[int]float64{1: 0.5}}, // d < 2
			Window: time.Hour,
		},
	})
	if err == nil {
		t.Error("α(1) tablosu kabul edildi — α(1) tanım gereği 1'dir")
	}
}

// ─── Tüketici zinciri (ağsız) ────────────────────────────────────────────────

// recordingSink, hem tek-olay hem birleşik sonucu toplar.
type recordingSink struct {
	single int
	fused  []core.FuseResult
	groups [][]htswire.Record
}

func (s *recordingSink) Handle(context.Context, htswire.Record, core.Result) error {
	s.single++
	return nil
}

func (s *recordingSink) HandleFusion(_ context.Context, g []htswire.Record,
	r core.FuseResult) error {
	s.fused = append(s.fused, r)
	s.groups = append(s.groups, g)
	return nil
}

// TestConsumer_EmitFusionSkipsSingletons, tek kayıtlık grubun birleştirmeye
// gönderilmediğini sınar: N=1'de Fuse ≡ Estimate'tir (ADR-40 kimliği).
func TestConsumer_EmitFusionSkipsSingletons(t *testing.T) {
	sink := &recordingSink{}
	c := &Consumer{engine: testEngine(t, prodFusionOpts()), fuseSink: sink, log: testLogger()}

	c.emitFusion(context.Background(), []htswire.Record{wireRec("A", time.Now())})
	if len(sink.fused) != 0 {
		t.Error("tek kayıtlık grup birleştirildi")
	}
	fused, skipped := c.FusionStats()
	if fused != 0 || skipped != 0 {
		t.Errorf("sayaçlar %d/%d, 0/0 bekleniyordu", fused, skipped)
	}
}

// TestConsumer_FusionFailureDoesNotStopStream, dejenere bir grubun akışı
// durdurmadığını sınar.
func TestConsumer_FusionFailureDoesNotStopStream(t *testing.T) {
	sink := &recordingSink{}
	c := &Consumer{engine: testEngine(t, prodFusionOpts()), fuseSink: sink, log: testLogger()}

	// Envanterde olmayan hücreler → kütle üretilemez → birleştirme hata verir
	group := []htswire.Record{wireRec("A", time.Now()), wireRec("A", time.Now())}
	c.emitFusion(context.Background(), group)

	if len(sink.fused) != 0 {
		t.Error("üretilemeyen grup teslim edildi")
	}
	if _, skipped := c.FusionStats(); skipped != 1 {
		t.Errorf("atlanan sayacı %d, 1 bekleniyordu", skipped)
	}
}

// ─── Test yardımcıları ───────────────────────────────────────────────────────

func testGrid(t testing.TB) *density.Grid {
	t.Helper()
	g, err := density.NewGrid(testResM)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	return g
}

func testOptions() core.Options {
	return core.DefaultOptions(density.Config{
		RxSensitivityDBm: -110,
		SigmaNominalDB:   7,
		Lambda:           1.046875,
		UTHeightM:        rf.UTHeightM,
	}, 8)
}

func testEngine(t testing.TB, fusion core.FuseOptions) *Engine {
	t.Helper()
	opts := testOptions()
	opts.SearchWidthDeg = config.DefaultSearchWidthDeg
	e, err := NewEngine(EngineConfig{
		Inventory: testInventory(t), Grid: testGrid(t),
		Options: opts, Technology: ta.LTE, TAEnabled: true,
		Fusion: fusion,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return e
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func prodFusionOpts() core.FuseOptions {
	return core.FuseOptions{
		Alpha:       core.AlphaModel{ByDistinct: map[int]float64{2: 0.265}},
		MaxDistinct: 2,
		DMaxPolicy:  core.DMaxError,
		Window:      time.Hour,
	}
}
