//go:build experiment

// Bu dosya `experiment` build tag'i ile korunur (Faz 2.3, Bölüm 6).
//
// NEDEN: bu paket uzun süren bilimsel λ/α taramalarıdır (tek koşum > 10 dk;
// TestADR39_LambdaSweep tek başına ~5,5 dk) VE sonuçlarını
// `docs/results/experiment0/` içine `os.Create` ile yazar. Tag olmadan düz
// bir `go test ./...` iki şeyi birlikte yapıyordu: varsayılan 10 dakikalık
// timeout'a takılıp kırmızı dönüyordu ve bu arada gerçek deney kanıtlarının
// üzerine yazıyordu. (Faz 2.3 denetiminde `adr39_scenarios.csv`'nin 2 Eylül
// 2026 tarihli sürümünün bu yolla kaybedildiği tespit edildi.)
//
// KOŞUM: `make test-long` — ya da elle
// `go test -tags=experiment -timeout 60m ./tests/experiment/`.
// Hiçbir test silinmedi, hiçbir kapsam daraltılmadı; yalnızca çalıştırma
// açık talebe bağlandı. Çıktı hedefi `HTS_EXPERIMENT_OUT_DIR` ile
// değiştirilebilir (keşif/profil koşuları için).
package experiment

import (
	"math"
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/driver"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Uçtan uca: HTS olayı → gruplama → Fuse → posterior → poligon ────────────
//
// Bu test üretim zincirinin TAMAMINI kullanır — `core` doğrudan çağrılmaz:
//
//	simülatör olayları  →  htswire.Record
//	                    →  driver.FusionBuffer  (pseudo_msisdn + W = 1 sa)
//	                    →  driver.Engine.FuseGroup
//	                    →  core.Fuse
//	                    →  core.Contours / core.FusedShapes
//	                    →  güven poligonu (alan, ağırlık merkezi)
//
// Ölçülen parametreler üretimin kendisidir (cmd/analysis-engine/main.go):
// λ* = 1,046875 · α(2) = 0,265 · d_max = 2 · W = 1 sa · DMaxError.

// e2eEngine, üretim yapılandırmasıyla bir sürücü motoru kurar.
func e2eEngine(t testing.TB, w *world) *driver.Engine {
	t.Helper()

	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	dom, err := density.NewDominance(w.Analysis, grid, rf.UTHeightM,
		w.Scenario.Analysis.NeighborMaxCount)
	if err != nil {
		t.Fatalf("NewDominance: %v", err)
	}

	opts := core.DefaultOptions(density.Config{
		RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
		SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
		Lambda:           1.046875,
		UTHeightM:        rf.UTHeightM,
	}, w.Scenario.Analysis.NeighborMaxCount)
	opts.SearchWidthDeg = w.Scenario.Analysis.SearchWidthDeg
	opts.Dominance = dom

	var tech ta.Technology
	if w.Scenario.TimingAdvance.Enabled {
		if tech, err = ta.Parse(w.Scenario.TimingAdvance.Technology); err != nil {
			t.Fatalf("ta.Parse: %v", err)
		}
	}

	e, err := driver.NewEngine(driver.EngineConfig{
		Inventory: w.Analysis, Grid: grid, Options: opts,
		Technology: tech, TAEnabled: w.Scenario.TimingAdvance.Enabled,
		Fusion: core.FuseOptions{
			Alpha:       core.AlphaModel{ByDistinct: map[int]float64{2: 0.265}},
			MaxDistinct: 2,
			DMaxPolicy:  core.DMaxError,
			Window:      time.Hour,
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return e
}

// wireOf, deney satırlarını tel biçimine çevirir (üreticinin yazdığı biçim).
func wireOf(rows []eventRow) []htswire.Record {
	out := make([]htswire.Record, len(rows))
	for i, e := range rows {
		out[i] = htswire.Record{
			EventID: e.EventID, CellID: e.CellID, Time: e.Time,
			PseudoMSISDN: e.PseudoMSISDN, TAValue: e.TAValue,
		}
	}
	return out
}

// TestE2E_FusionPipeline, uçtan uca zinciri koşturur (teslim gereği 18–21).
func TestE2E_FusionPipeline(t *testing.T) {
	w := buildWorld(t, calibConfig, 701, 30, 3)
	engine := e2eEngine(t, w)
	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("NewGrid: %v", err)
	}
	cellArea := grid.CellAreaM2() / 1e6

	if !engine.FusionEnabled() {
		t.Fatal("birleştirme açılmadı")
	}
	if engine.FusionWindow() != time.Hour {
		t.Fatalf("pencere %s, 1 sa bekleniyordu", engine.FusionWindow())
	}

	// ── Akış: kayıtlar tampona, kapanan gruplar birleştirmeye ──
	buf, err := driver.NewFusionBuffer(engine.FusionWindow())
	if err != nil {
		t.Fatalf("NewFusionBuffer: %v", err)
	}

	var groups [][]htswire.Record
	for _, e := range w.Events {
		if closed := buf.Add(wireOf([]eventRow{e})[0]); len(closed) > 0 {
			groups = append(groups, closed)
		}
	}
	groups = append(groups, buf.Flush()...)

	multi := 0
	for _, g := range groups {
		if len(g) >= 2 {
			multi++
		}
	}
	t.Logf("akış: %d olay → %d grup (%d tanesi çok-olaylı)", len(w.Events), len(groups), multi)
	if multi == 0 {
		t.Fatal("hiç çok-olaylı grup oluşmadı — W = 1 sa'te gruplama çalışmıyor")
	}

	// ── Birleştirme + kontur + poligon ──
	var fusedOK, degenerate, dMaxRejected int
	var areas50, areas90, areas95 []float64
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}

		res, err := engine.FuseGroup(g)
		if err != nil {
			// d > d_max (DMaxError) ve boş kesişim BEKLENEN durumlardır.
			if res.DistinctCount > 2 {
				dMaxRejected++
			} else {
				degenerate++
			}
			continue
		}

		// (21) normalizasyon ve sonluluk
		total := 0.0
		for cell, v := range res.Mass {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				t.Fatalf("hücre %v kütlesi geçersiz: %g", cell, v)
			}
			total += v
		}
		if math.Abs(total-1) > 1e-9 {
			t.Fatalf("Σ kütle = %.15f", total)
		}
		if res.DistinctCount > 2 {
			t.Fatalf("d = %d > d_max = 2 kabul edildi", res.DistinctCount)
		}
		if res.DistinctCount == 2 && res.Alpha != 0.265 {
			t.Fatalf("d = 2'de α = %g, 0,265 bekleniyordu", res.Alpha)
		}
		if res.Lambda != 1.046875 {
			t.Fatalf("λ = %g, 1,046875 bekleniyordu", res.Lambda)
		}
		if res.Window != time.Hour {
			t.Fatalf("pencere %s", res.Window)
		}
		// (16) gruptaki tüm kayıtlar pencere içinde
		if span := res.LastEventAt.Sub(res.FirstEventAt); span >= time.Hour {
			t.Fatalf("grup penceresi aştı: Δt = %s", span)
		}

		// ── Güven konturları ve poligon ──
		contours, err := core.Contours(res.Mass, grid, contourLevels)
		if err != nil {
			t.Fatalf("Contours: %v", err)
		}
		shapes, err := core.FusedShapes(res, w.Analysis, grid, contourLevels)
		if err != nil {
			t.Fatalf("FusedShapes: %v", err)
		}
		if len(shapes) != len(contourLevels) {
			t.Fatalf("%d şekil, %d bekleniyordu (taban çizgisi olmamalı)",
				len(shapes), len(contourLevels))
		}
		for _, sh := range shapes {
			if sh.Method != core.MethodM {
				t.Fatalf("birleşik çıktıda %q yöntemi var — taban çizgisi üretilmemeli", sh.Method)
			}
			if !(sh.AreaKM2 > 0) || len(sh.Geometry) == 0 {
				t.Fatalf("poligon üretilmedi (seviye %.2f, alan %g)", sh.Confidence, sh.AreaKM2)
			}
		}

		for _, c := range contours {
			a := float64(len(c.Cells)) * cellArea
			switch c.Level {
			case 0.50:
				areas50 = append(areas50, a)
			case 0.90:
				areas90 = append(areas90, a)
			case 0.95:
				areas95 = append(areas95, a)
			}
		}
		fusedOK++
	}

	t.Logf("birleştirme: %d başarılı · %d dejenere (boş kesişim) · %d d>d_max reddi",
		fusedOK, degenerate, dMaxRejected)
	if fusedOK == 0 {
		t.Fatal("hiçbir grup birleştirilemedi")
	}
	t.Logf("medyan alan: C50 %.5f · C90 %.5f · C95 %.5f km²",
		quantile(areas50, 0.50), quantile(areas90, 0.50), quantile(areas95, 0.50))

	// Alan sıralaması: C50 ≤ C90 ≤ C95
	if quantile(areas50, 0.50) > quantile(areas90, 0.50) ||
		quantile(areas90, 0.50) > quantile(areas95, 0.50) {
		t.Error("alan sıralaması bozuk")
	}
}

// TestE2E_SingleEventUnchanged, N = 1'de sürücünün tek-olay davranışının
// değişmediğini sınar (teslim gereği 19).
//
// `Engine.Process` (üretim tek-olay yolu) ile `Engine.FuseGroup` aynı tek
// kayıt için AYNI kütleyi vermelidir — ADR-40'ın N=1 kimliği sürücü
// düzeyinde de geçerlidir.
func TestE2E_SingleEventUnchanged(t *testing.T) {
	w := buildWorld(t, calibConfig, 702, 20, 2)
	engine := e2eEngine(t, w)

	checked := 0
	for _, e := range w.Events {
		if checked >= 25 {
			break
		}
		rec := wireOf([]eventRow{e})[0]

		single, err := engine.Process(rec)
		if err != nil {
			continue
		}
		fused, err := engine.FuseGroup([]htswire.Record{rec})
		if err != nil {
			t.Fatalf("FuseGroup(tek kayıt): %v", err)
		}
		checked++

		if fused.DistinctCount != 1 {
			t.Fatalf("tek kayıtta d = %d", fused.DistinctCount)
		}
		if fused.Alpha != 1 {
			t.Fatalf("tek kayıtta α = %g, 1 olmalı", fused.Alpha)
		}
		if len(fused.Mass) != len(single.Mass) {
			t.Fatalf("%d hücre, tek-olay %d", len(fused.Mass), len(single.Mass))
		}
		for cell, v := range single.Mass {
			if fused.Mass[cell] != v {
				t.Fatalf("hücre %v: birleşik %.17g ≠ tek-olay %.17g", cell, fused.Mass[cell], v)
			}
		}
	}
	if checked == 0 {
		t.Fatal("hiç kayıt sınanamadı")
	}
	t.Logf("%d kayıtta N=1 özdeşliği bit düzeyinde doğrulandı", checked)
}

// TestE2E_TwoEventsActuallyFuse, N = 2'de birleştirmenin gerçekten devreye
// girdiğini sınar (teslim gereği 20).
func TestE2E_TwoEventsActuallyFuse(t *testing.T) {
	w := buildWorld(t, calibConfig, 703, 40, 3)
	engine := e2eEngine(t, w)

	found := 0
	for _, sub := range w.subscribers() {
		if found >= 10 {
			break
		}
		head, ok := firstWindow(w.bySubscriber()[sub], time.Hour, 2)
		if !ok {
			continue
		}
		group := wireOf(head)

		res, err := engine.FuseGroup(group)
		if err != nil {
			continue // dejenere ya da d > d_max — beklenen
		}
		if res.DistinctCount < 2 {
			continue // aynı gözlem; dedup devrede, birleştirme yok
		}
		found++

		// Birleştirme gerçekten daralttı mı?
		one, err := engine.FuseGroup(group[:1])
		if err != nil {
			t.Fatalf("tek kayıt: %v", err)
		}
		posOne, posTwo := 0, 0
		for _, v := range one.Mass {
			if v > 0 {
				posOne++
			}
		}
		for _, v := range res.Mass {
			if v > 0 {
				posTwo++
			}
		}
		if posTwo > posOne {
			t.Errorf("abone %s: birleştirme desteği BÜYÜTTÜ (%d > %d) — kesişim olmalı",
				sub[:8], posTwo, posOne)
		}
		if res.EventCount != 2 {
			t.Errorf("EventCount = %d, 2 bekleniyordu", res.EventCount)
		}
		if res.Alpha != 0.265 {
			t.Errorf("α = %g, 0,265 bekleniyordu", res.Alpha)
		}
	}
	if found == 0 {
		t.Fatal("d = 2 olan hiç grup bulunamadı — birleştirme hiç devreye girmiyor")
	}
	t.Logf("%d grupta d = 2 birleştirmesi doğrulandı", found)
}
