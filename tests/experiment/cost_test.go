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
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ─── Deneylerin maliyeti nereden geliyor ─────────────────────────────────────
//
// ADR-39 deneyi saatler sürüyor. "Yavaş" bir izlenim değil, ölçülebilir bir
// büyüklüktür ve nereden geldiği bilinmeden ne hızlandırılabilir ne de
// savunulabilir. Bu test maliyeti bileşenlerine ayırır.
//
// # Ölçülen sonuç (12th Gen i5-12450H, 166 olay)
//
//	                          soğuk geçiş   sıcak geçiş   + Shapes   bölge (hücre/olay)
//	A kentsel TA'lı  50 m       20,7 ms       14,5 ms      4,0 ms       27 887
//	C kırsal TA'lı  150 m       54,5 ms       36,3 ms     14,7 ms       70 986
//
// # Baskın maliyet: bölge boyutu, önbellek değil
//
// İlk hipotez "baskınlık haritasının soğuk başlangıcı" idi. ÖLÇÜM BUNU
// ÇÜRÜTTÜ: soğuk ile sıcak arasındaki fark toplamın yalnızca %30'u.
// Kalan %70, her olayda taranan hücre sayısıdır.
//
// Kentsel senaryoda aritmetik birebir tutuyor:
//
//	r_max ≈ 6 624 m · arama bölgesi 180° (ADR-36)
//	alan = π·r²/2 = 68,9 km²
//	50 m altıgen hücre ≈ 2 470 m²
//	68,9e6 / 2 470 ≈ 27 895 hücre        ölçülen: 27 887
//
// Yani bölge boyutu bir kusur değil, ADR-36'nın kararının doğrudan sonucudur:
// aramayı 65°'den 180°'ye açmak K1'i kurtardı ve hücre sayısını ~2,8 katına
// çıkardı. Her hücre için 3GPP yol kaybı + anten deseni + Φ(·) hesaplanır.
//
// # Deneyin toplam iş yükü
//
// λ taraması = 4 senaryo × 3 tohum × 7 λ × 2 yapılandırma = 168 `sweep.Run`
// çağrısı. Çağrı başına ~166 olay:
//
//	kentsel (A, B)   84 çağrı × 166 olay × 27 887 hücre ≈  389 milyon
//	kırsal  (C, D)   84 çağrı × 165 olay × 70 986 hücre ≈  984 milyon
//	                                             toplam ≈ 1,37 MİLYAR hücre değerlendirmesi
//
// Saatler süren şey budur ve bir yavaşlık değil, ölçümün büyüklüğüdür.
//
// # Kabul edilmiş iki israf
//
//  1. Baskınlık haritası λ'ya ve `IncludeAngular`'a BAĞLI DEĞİLDİR (yalnızca
//     envanter + ızgara + UT yüksekliği + topK). Ama `sweep.Run` her çağrıda
//     yenisini kurar, dolayısıyla soğuk başlangıç 12 kez (senaryo × tohum)
//     yerine 168 kez ödenir. Ölçülen soğuk payı %30 olduğuna göre kayıp
//     toplam sürenin ~%28'i.
//
//  2. `sweep.observe` konturları İKİ KEZ hesaplar: bir kez `core.Shapes`'in
//     içinde, bir kez de kapsama için doğrudan.
//
// İkisi de `internal/validation/sweep`'te, yani ÜRETİM kodundadır. Bu aşamada
// üretim koduna dokunmama kuralı var; ayrıca ADR-39 kararını bu deneye özel
// bir ölçüm yoluna dayandırmamak için süpürme bilerek olduğu gibi kullanıldı.
// Daralma formülünün üretimle aynı olması, %28'lik CPU'dan daha değerlidir.
//
// Hızlandırma istenirse doğru yer `sweep.Run`'un imzasıdır (haritayı dışarıdan
// almak, konturu bir kez hesaplayıp Shapes'e vermek) — ayrı bir iş kalemi.

// TestExperimentCostBreakdown, deney maliyetini bileşenlerine ayırır.
func TestExperimentCostBreakdown(t *testing.T) {
	if testing.Short() {
		t.Skip("maliyet tanısı tam koşuda ölçülür")
	}

	for _, sc := range []adr39Scenario{adr39Scenarios[0], adr39Scenarios[2]} {
		aw := buildADR39World(t, sc, adr39Seeds[0])
		grid, err := density.NewGrid(aw.Scenario.Analysis.GridResolutionM)
		if err != nil {
			t.Fatalf("NewGrid: %v", err)
		}

		dom, err := density.NewDominance(aw.Analysis, grid, rf.UTHeightM,
			aw.Scenario.Analysis.NeighborMaxCount)
		if err != nil {
			t.Fatalf("NewDominance: %v", err)
		}
		opts := core.Options{
			Config: density.Config{
				RxSensitivityDBm: aw.Scenario.Network.RxSensitivityDBm,
				SigmaNominalDB:   aw.Scenario.Radio.ShadowingSigmaDB,
				Lambda:           1.0, UTHeightM: rf.UTHeightM,
			},
			NeighbourMaxCount: aw.Scenario.Analysis.NeighborMaxCount,
			IncludeAngular:    true,
			SearchWidthDeg:    aw.Scenario.Analysis.SearchWidthDeg,
			Dominance:         dom,
		}

		recs := make([]core.Record, 0, len(aw.Samples))
		for _, s := range aw.Samples {
			r := core.Record{EventID: s.EventID, CellID: s.CellID, Technology: aw.Tech}
			if aw.Scenario.TimingAdvance.Enabled {
				r.TAValue = s.TAValue
			}
			recs = append(recs, r)
		}

		// 1. Soğuk geçiş — baskınlık haritası boş, her hücre ilk kez hesaplanır.
		t0 := time.Now()
		cells := 0
		distinct := map[geo.Axial]struct{}{}
		for _, r := range recs {
			res, err := core.Estimate(r, aw.Analysis, grid, opts)
			if err != nil {
				continue
			}
			cells += res.CellCount
			for c := range res.Mass {
				distinct[c] = struct{}{}
			}
		}
		cold := time.Since(t0)

		// 2. Sıcak geçiş — AYNI harita; fark yalnızca memoizasyondur.
		t1 := time.Now()
		for _, r := range recs {
			_, _ = core.Estimate(r, aw.Analysis, grid, opts)
		}
		warm := time.Since(t1)

		// 3. Shapes — poligonlaştırma + izdüşüm (sıcak geçişin üstüne).
		t2 := time.Now()
		for _, r := range recs {
			res, err := core.Estimate(r, aw.Analysis, grid, opts)
			if err != nil {
				continue
			}
			_, _ = core.Shapes(r, res, aw.Analysis, grid, adr39Levels)
		}
		shapes := time.Since(t2) - warm

		perEvent := func(d time.Duration) float64 {
			return float64(d.Microseconds()) / 1000 / float64(len(recs))
		}
		t.Logf("%s · ızgara %.0f m · envanter %d hücre · olay %d",
			sc.Label, aw.Scenario.Analysis.GridResolutionM, aw.Analysis.Len(), len(recs))
		t.Logf("   bölge: olay başına ort %d hücre · ayrık dokunulan hücre %d",
			cells/len(recs), len(distinct))
		t.Logf("   soğuk geçiş  %8s  (%5.1f ms/olay)", cold.Round(time.Millisecond), perEvent(cold))
		t.Logf("   sıcak geçiş  %8s  (%5.1f ms/olay)  → önbellek kazancı ×%.1f",
			warm.Round(time.Millisecond), perEvent(warm), float64(cold)/float64(warm))
		t.Logf("   + Shapes     %8s  (%5.1f ms/olay)", shapes.Round(time.Millisecond), perEvent(shapes))
		t.Logf("   soğuk başlangıcın toplam içindeki payı: %%%.1f — BASKIN DEĞİL",
			100*float64(cold-warm)/float64(cold))
		t.Log("")
	}
}
