package calibration

import (
	"context"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// ADR-36 / Faz 2.4 — tanılama üst sınırının hangi açıya dayandığı.
//
// Bu testler tek bir karıştırmayı kapatır: kapsamanın teorik üst sınırı
// **aday arama bölgesinden** (SearchWidthDeg) gelir, fiziksel 3 dB hüzme
// genişliğinden (BeamWidthDeg) gelmez. İkisini karıştırmak, 180°'de arayan
// bir modelin kapsamasını 65°'lik bir tavanla kıyaslamak demektir — Faz 2.3'te
// `TestValidation_LambdaPilotSweep`'i düşüren hata buydu.
//
// Kurgu: tek site, azimut 0°, gerçek konumlar eksenden 0°…175° arasına
// yerleştirilir. Böylece bir konumun hangi dilime düştüğü **analitik olarak
// bilinir** ve testin beklentisi ölçümden türetilmez.

const (
	diagOriginLat = 38.6748
	diagOriginLon = 39.2225
	diagRMaxM     = 5000.0
	diagBeamDeg   = 65.0
)

// diagFixture, bilinen açılara yerleştirilmiş örneklemlerle bir Runner kurar.
//
// Runner doğrudan kurulur (white-box): `Diagnose` yalnızca samples, inventory,
// projector, grid ve searchWidthDeg alanlarını okur; veritabanı veya λ
// kalibrasyonu gerekmez.
func diagFixture(t *testing.T, searchWidthDeg, beamWidthDeg float64) *Runner {
	t.Helper()

	offAxisDeg := diagOffAxisLadder()

	runID := uuid.MustParse("44444444-5555-4666-8777-888888888888")
	cell := redis.CellParams{
		CellID:     uuid.NewSHA1(uuid.NameSpaceOID, []byte("diag-cell")),
		SiteID:     uuid.NewSHA1(uuid.NameSpaceOID, []byte("diag-site")),
		Azimuth:    0,
		BeamWidth:  beamWidthDeg,
		FreqMHz:    1800,
		EIRPdBm:    60,
		AntHeightM: 25,
		TiltDeg:    6,
		RMaxM:      diagRMaxM,
		Morphology: "urban",
		ModelType:  "UMa",
		Lat:        diagOriginLat,
		Lon:        diagOriginLon,
	}

	inv, err := params.Load(context.Background(), staticCellSource{cells: []redis.CellParams{cell}},
		runID, diagOriginLat, diagOriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	grid, err := density.NewGrid(100)
	if err != nil {
		t.Fatalf("density.NewGrid: %v", err)
	}
	proj := inv.Projector()

	// Konumlar yarıçapın ortasına yerleştirilir: r_max sınırı ve ızgara
	// kenarı etkileri açı denetimini bulandırmasın.
	const radiusM = diagRMaxM * 0.5
	samples := make([]Sample, 0, len(offAxisDeg))
	for i, deg := range offAxisDeg {
		rad := deg * math.Pi / 180
		pt := geo.Point{X: radiusM * math.Sin(rad), Y: radiusM * math.Cos(rad)}
		samples = append(samples, Sample{
			EventID:      uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i), byte(i >> 8)}),
			PseudoMSISDN: "diag-sub",
			AgentID:      i,
			CellID:       cell.CellID,
			Truth:        proj.Inverse(pt),
		})
	}

	return &Runner{
		inventory:      inv,
		grid:           grid,
		projector:      proj,
		samples:        samples,
		searchWidthDeg: searchWidthDeg,
	}
}

// diagOffAxisLadder, 1°'den 176°'e 5° adımlarla açı merdivenidir (36 örnek).
//
// # Neden 0° değil 1°'den başlıyor
//
// `Sector.Contains` sınırları DÂHİL sayar (`|offAxis| <= halfWidth`). Ama
// örneklemler WGS84'e çevrilip geri projekte edildiği için tam sınıra oturan
// bir açı kayan nokta gürültüsüyle sınırın bir ULP üstüne çıkabiliyor:
// 0°/5°/…/175° merdiveninde 15° (30° hüzmenin yarısı) dışarıda kalıyordu,
// 90° (180° aramanın yarısı) içeride.
//
// Bu bir ürün kusuru değil, bıçak sırtı bir ölçümdür. Testin ölçmesi gereken
// şey sınır dahilliği değil, **hangi açının hangi orana girdiği**; bu yüzden
// merdiven kullanılan yarı açıklıkların (15 · 32,5 · 45 · 60 · 90) hiçbirine
// oturmayacak biçimde 1° kaydırıldı. Her örnek sınırdan en az 2° uzakta.
func diagOffAxisLadder() []float64 {
	out := make([]float64, 0, 36)
	for deg := 1.0; deg < 180.0; deg += 5 {
		out = append(out, deg)
	}
	return out
}

// expectedWithinHalfWidth, merdivendeki kaç açının verilen açıklığın yarısına
// düştüğünü analitik olarak sayar.
func expectedWithinHalfWidth(ladder []float64, widthDeg float64) int {
	n := 0
	for _, deg := range ladder {
		if deg <= widthDeg/2+1e-9 {
			n++
		}
	}
	return n
}

// TestDiagnose_UpperBoundFollowsSearchWidth, üst sınırın arama açıklığıyla
// değiştiğini ve hüzme genişliğiyle DEĞİŞMEDİĞİNİ sınar.
//
// Bölüm 1.4'ün üç yapılandırması: 180/65, 120/65, 65/65.
func TestDiagnose_UpperBoundFollowsSearchWidth(t *testing.T) {
	ladder := diagOffAxisLadder()

	cases := []struct {
		name           string
		searchWidthDeg float64
		beamWidthDeg   float64
	}{
		{"arama 180° · hüzme 65° (ADR-36 üretim)", 180, diagBeamDeg},
		{"arama 120° · hüzme 65°", 120, diagBeamDeg},
		{"arama 65° · hüzme 65° (ADR-36 öncesi)", diagBeamDeg, diagBeamDeg},
	}

	var prevUpper float64
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := diagFixture(t, tc.searchWidthDeg, tc.beamWidthDeg).Diagnose()
			if err != nil {
				t.Fatalf("Diagnose: %v", err)
			}

			// Raporlanması zorunlu alanlar (Bölüm 1.2).
			if d.SearchWidthDeg != tc.searchWidthDeg {
				t.Errorf("SearchWidthDeg = %.1f, beklenen %.1f", d.SearchWidthDeg, tc.searchWidthDeg)
			}
			if d.BeamWidthDeg != tc.beamWidthDeg {
				t.Errorf("BeamWidthDeg = %.1f, beklenen %.1f", d.BeamWidthDeg, tc.beamWidthDeg)
			}
			if d.UpperBoundBasis == "" {
				t.Error("UpperBoundBasis boş — rapor sayının dayanağını söylemiyor")
			}
			if !d.BeamWidthUniform {
				t.Error("tek hüzme genişlikli envanterde BeamWidthUniform false")
			}

			// Geometrik arama oranı analitik beklentiyle eşleşmeli.
			wantGeom := expectedWithinHalfWidth(ladder, tc.searchWidthDeg)
			if d.InSearchRegionGeom != wantGeom {
				t.Errorf("InSearchRegionGeom = %d, analitik beklenti %d (arama %.1f°)",
					d.InSearchRegionGeom, wantGeom, tc.searchWidthDeg)
			}

			// Hüzme oranı arama açıklığından BAĞIMSIZ olmalı.
			wantBeam := expectedWithinHalfWidth(ladder, tc.beamWidthDeg)
			if d.InBeam != wantBeam {
				t.Errorf("InBeam = %d, analitik beklenti %d (hüzme %.1f°)",
					d.InBeam, wantBeam, tc.beamWidthDeg)
			}

			// Üst sınır hüzme oranına EŞİT OLMAMALI (arama daha genişken).
			if tc.searchWidthDeg > tc.beamWidthDeg+1e-9 && d.UpperBound() <= d.InBeamRatio()+1e-9 {
				t.Errorf("arama (%.1f°) hüzmeden (%.1f°) geniş ama üst sınır (%.4f) "+
					"hüzme oranını (%.4f) aşmıyor — fiziksel hüzme teorik üst sınıra "+
					"yanlışlıkla uygulanmış olabilir",
					tc.searchWidthDeg, tc.beamWidthDeg, d.UpperBound(), d.InBeamRatio())
			}

			// 65°/65° özel durumunda yeni tanım eski tanımla çakışır.
			if math.Abs(tc.searchWidthDeg-tc.beamWidthDeg) < 1e-9 {
				if math.Abs(d.SearchRegionRatio()-d.InBeamRegionRatio()) > 1e-9 {
					t.Errorf("arama == hüzme iken SearchRegionRatio (%.6f) ile ızgara tabanlı "+
						"hüzme oranı (%.6f) çakışmalıydı",
						d.SearchRegionRatio(), d.InBeamRegionRatio())
				}
			}

			// UpperBound, SearchRegionRatio'nun ta kendisi olmalı.
			if d.UpperBound() != d.SearchRegionRatio() {
				t.Errorf("UpperBound (%.6f) != SearchRegionRatio (%.6f)",
					d.UpperBound(), d.SearchRegionRatio())
			}

			t.Logf("%s", d.Summary())

			// Arama daraldıkça üst sınır küçülmeli (monotonluk).
			if i > 0 && d.UpperBound() > prevUpper+1e-9 {
				t.Errorf("arama bölgesi daraldı ama üst sınır büyüdü: %.4f > %.4f",
					d.UpperBound(), prevUpper)
			}
			prevUpper = d.UpperBound()
		})
	}
}

// TestDiagnose_BeamWidthDoesNotMoveUpperBound, hüzme genişliği değişirken
// arama açıklığı sabitken üst sınırın SABİT kaldığını sınar.
//
// Karıştırmanın en doğrudan testi: 65° → 30° hüzme daralmasında InBeamRatio
// düşmeli, UpperBound değişmemelidir.
func TestDiagnose_BeamWidthDoesNotMoveUpperBound(t *testing.T) {
	ladder := diagOffAxisLadder()

	wide, err := diagFixture(t, 180, 65).Diagnose()
	if err != nil {
		t.Fatalf("Diagnose(hüzme 65): %v", err)
	}
	narrow, err := diagFixture(t, 180, 30).Diagnose()
	if err != nil {
		t.Fatalf("Diagnose(hüzme 30): %v", err)
	}

	if wide.UpperBound() != narrow.UpperBound() {
		t.Errorf("hüzme 65° → 30° değişti ama üst sınır değişti: %.6f != %.6f — "+
			"üst sınır hüzmeye bağlanmış (ADR-36 ihlali)",
			wide.UpperBound(), narrow.UpperBound())
	}
	if !(narrow.InBeamRatio() < wide.InBeamRatio()-1e-9) {
		t.Errorf("hüzme daraldı ama InBeamRatio düşmedi: %.6f >= %.6f",
			narrow.InBeamRatio(), wide.InBeamRatio())
	}
	if got, want := narrow.InBeam, expectedWithinHalfWidth(ladder, 30); got != want {
		t.Errorf("InBeam(30°) = %d, analitik beklenti %d", got, want)
	}
	t.Logf("hüzme 65° → InBeamRatio %.4f · hüzme 30° → %.4f · üst sınır sabit %.4f",
		wide.InBeamRatio(), narrow.InBeamRatio(), wide.UpperBound())
}

// TestDiagnose_SearchWidthMovesSearchRegionRatio, arama açıklığı değişirken
// hüzme sabitken InBeamRatio'nun SABİT kaldığını sınar (simetrik denetim).
func TestDiagnose_SearchWidthMovesSearchRegionRatio(t *testing.T) {
	a, err := diagFixture(t, 180, diagBeamDeg).Diagnose()
	if err != nil {
		t.Fatalf("Diagnose(180): %v", err)
	}
	b, err := diagFixture(t, 90, diagBeamDeg).Diagnose()
	if err != nil {
		t.Fatalf("Diagnose(90): %v", err)
	}

	if !(b.SearchRegionGeomRatio() < a.SearchRegionGeomRatio()-1e-9) {
		t.Errorf("arama 180° → 90° daraldı ama SearchRegionGeomRatio düşmedi: %.6f >= %.6f",
			b.SearchRegionGeomRatio(), a.SearchRegionGeomRatio())
	}
	if a.InBeamRatio() != b.InBeamRatio() {
		t.Errorf("arama açıklığı değişti ama InBeamRatio değişti: %.6f != %.6f — "+
			"fiziksel hüzme tanısı arama bölgesine bağlanmış",
			a.InBeamRatio(), b.InBeamRatio())
	}
}

// TestDiagnose_DeprecatedFieldsKeepHistoricalMeaning, eski alanların ADR-36
// öncesi anlamlarını KORUDUĞUNU sınar.
//
// Sprint 5'in tarihî ölçümleriyle karşılaştırılabilirlik buna bağlıdır: aynı
// adı yeni bir anlamla kullanmak o karşılaştırmayı sessizce geçersiz kılardı.
func TestDiagnose_DeprecatedFieldsKeepHistoricalMeaning(t *testing.T) {
	d, err := diagFixture(t, 180, diagBeamDeg).Diagnose()
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}

	if d.InWedge != d.InBeam {
		t.Errorf("InWedge (%d) != InBeam (%d) — tarihî alan anlamını kaybetmiş", d.InWedge, d.InBeam)
	}
	if d.InRegion != d.InBeamRegion {
		t.Errorf("InRegion (%d) != InBeamRegion (%d)", d.InRegion, d.InBeamRegion)
	}
	if d.WedgeRatio() != d.InBeamRatio() {
		t.Errorf("WedgeRatio (%.6f) != InBeamRatio (%.6f)", d.WedgeRatio(), d.InBeamRatio())
	}
	if d.RegionRatio() != d.InBeamRegionRatio() {
		t.Errorf("RegionRatio (%.6f) != InBeamRegionRatio (%.6f)",
			d.RegionRatio(), d.InBeamRegionRatio())
	}
	// Ve en önemlisi: eski alan ÜST SINIR DEĞİL.
	if d.WedgeRatio() == d.UpperBound() {
		t.Error("180° aramada WedgeRatio ile UpperBound eşit çıktı — " +
			"eski alan hâlâ üst sınır olarak hesaplanıyor olabilir")
	}
}

// TestDiagnose_UndefinedSearchWidthFallsBackVisibly, `search_width_deg`
// tanımsızken (0) kestiricinin hüzme genişliğine düştüğünü ve tanının bunu
// RAPORLADIĞINI sınar.
//
// Sessiz geri düşüş, raporu okuyan kişiye 180° sanılan bir sayıyı 65° olarak
// verirdi.
func TestDiagnose_UndefinedSearchWidthFallsBackVisibly(t *testing.T) {
	d, err := diagFixture(t, 0, diagBeamDeg).Diagnose()
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}
	if d.SearchWidthDeg != diagBeamDeg {
		t.Errorf("geri düşüşte SearchWidthDeg = %.1f, beklenen %.1f (hüzme genişliği)",
			d.SearchWidthDeg, diagBeamDeg)
	}
	if d.UpperBoundBasis == UpperBoundBasisSearchRegionGrid {
		t.Error("geri düşüş UpperBoundBasis'te görünmüyor — rapor sessizce yanıltır")
	}
	if math.Abs(d.SearchRegionRatio()-d.InBeamRegionRatio()) > 1e-9 {
		t.Errorf("geri düşüşte arama ızgara oranı hüzme ızgara oranına eşit olmalıydı: %.6f != %.6f",
			d.SearchRegionRatio(), d.InBeamRegionRatio())
	}
	t.Logf("%s", d.Summary())
}
