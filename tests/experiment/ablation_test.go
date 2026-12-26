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
	"context"
	"math"
	"net"
	"net/url"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// TestADR42_AblationInvariants, M0–M3 modellerinin aynı olay kohortunda çalıştırıldığını,
// kütlelerinin 1'e normalize edildiğini ve deterministik sonuçlar ürettiğini doğrular (ADR-42).
func TestADR42_AblationInvariants(t *testing.T) {
	w := buildWorld(t, "../../configs/urban_ta.yaml", 42, 10, 1)

	var samples []ablation.Sample
	for _, e := range w.Events {
		if !e.Covered || e.PartitionKey != "V" {
			continue
		}
		samples = append(samples, ablation.Sample{
			EventID:      e.EventID,
			PseudoMSISDN: e.PseudoMSISDN,
			AgentID:      e.AgentID,
			CellID:       e.CellID,
			TAValue:      e.TAValue,
			Truth:        e.TruthWGS,
		})
	}
	if len(samples) < 5 {
		t.Fatalf("yeterli doğrulama olayı yok: %d", len(samples))
	}

	tech, err := ta.Parse(w.Scenario.TimingAdvance.Technology)
	if err != nil {
		t.Fatal(err)
	}

	cfg := ablation.Config{
		RunID:             w.RunID,
		Scenario:          w.Scenario.Run.Scenario,
		Inventory:         w.Analysis,
		GridResolutionM:   w.Scenario.Analysis.GridResolutionM,
		SearchWidthDeg:    w.Scenario.Analysis.SearchWidthDeg,
		Levels:            w.Scenario.Analysis.ContourLevels,
		Density: density.Config{
			RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
			SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
			Lambda:           1.0,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: w.Scenario.Analysis.NeighborMaxCount,
		Technology:        tech,
		TAEnabled:         w.Scenario.TimingAdvance.Enabled,
		IncludeAngular:    false,
		Samples:           samples,
		Seed:              w.Seed,
	}

	// 1. Koşu
	res1, err := ablation.Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ablation.Run başarısız: %v", err)
	}

	// 2. Koşu (Determinizm denetimi - K10)
	res2, err := ablation.Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ablation.Run (2) başarısız: %v", err)
	}

	models := []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3}

	for _, m := range models {
		s1, ok1 := res1.Models[m]
		s2, ok2 := res2.Models[m]
		if !ok1 || !ok2 {
			t.Fatalf("Model %s sonuçlarda bulunamadı", m)
		}

		// Kohort büyüklüğü ve başarı oranı denetimi
		if s1.TotalEvents != len(samples) {
			t.Errorf("Model %s: toplam olay uyuşmuyor: beklenen %d, bulunan %d", m, len(samples), s1.TotalEvents)
		}
		if s1.SuccessRate < 0.999 {
			t.Errorf("Model %s: başarı oranı %f < 1.0", m, s1.SuccessRate)
		}

		// Kapsama oranı geçerlilik denetimi ([0, 1] aralığında olmalı)
		if s1.Coverage50 < 0 || s1.Coverage50 > 1.0 {
			t.Errorf("Model %s: Coverage50 geçersiz: %f", m, s1.Coverage50)
		}
		if s1.Coverage90 < 0 || s1.Coverage90 > 1.0 {
			t.Errorf("Model %s: Coverage90 geçersiz: %f", m, s1.Coverage90)
		}
		if s1.Coverage95 < 0 || s1.Coverage95 > 1.0 {
			t.Errorf("Model %s: Coverage95 geçersiz: %f", m, s1.Coverage95)
		}

		// K10 Determinizm: İki bağımsız çalıştırma metrik alanlarında bit-düzeyinde özdeş sonuç vermelidir (süre hariç)
		if s1.Coverage50 != s2.Coverage50 || s1.Coverage90 != s2.Coverage90 || s1.Coverage95 != s2.Coverage95 {
			t.Errorf("Model %s kapsama deterministik değil: %f/%f/%f vs %f/%f/%f",
				m, s1.Coverage50, s1.Coverage90, s1.Coverage95, s2.Coverage50, s2.Coverage90, s2.Coverage95)
		}
		if s1.MedianAreaKM2_90 != s2.MedianAreaKM2_90 || s1.MedianErrorM != s2.MedianErrorM {
			t.Errorf("Model %s alan/hata deterministik değil: (%f, %f) vs (%f, %f)",
				m, s1.MedianAreaKM2_90, s1.MedianErrorM, s2.MedianAreaKM2_90, s2.MedianErrorM)
		}

		t.Logf("Model %-4s | Cov@50=%5.1f%% Cov@90=%5.1f%% Cov@95=%5.1f%% | MedAlan@90=%7.4f km² | MedHata=%6.1f m",
			m, s1.Coverage50*100, s1.Coverage90*100, s1.Coverage95*100, s1.MedianAreaKM2_90, s1.MedianErrorM)
	}
}

// TestADR42_AblationOrthogonality, M0, M1, M2 ve M3'ün matematiksel ayrımını ve
// kanıt bileşenlerinin birbirine karışmadığını (çapraz kirlenme olmadığını) sınar.
func TestADR42_AblationOrthogonality(t *testing.T) {
	w := buildWorld(t, "../../configs/urban_ta.yaml", 42, 10, 1)

	var targetSample *eventRow
	for i := range w.Events {
		e := &w.Events[i]
		if e.Covered && e.TAValue != nil {
			targetSample = e
			break
		}
	}
	if targetSample == nil {
		t.Fatal("TA'lı olay bulunamadı")
	}

	grid, err := density.NewGrid(w.Scenario.Analysis.GridResolutionM)
	if err != nil {
		t.Fatal(err)
	}

	tech, err := ta.Parse(w.Scenario.TimingAdvance.Technology)
	if err != nil {
		t.Fatal(err)
	}

	recTA1 := core.Record{
		EventID:    targetSample.EventID,
		CellID:     targetSample.CellID,
		TAValue:    targetSample.TAValue,
		Technology: tech,
	}
	ta2 := *targetSample.TAValue + 10
	recTA2 := recTA1
	recTA2.TAValue = &ta2

	opts1 := core.Options{
		Config: density.Config{
			RxSensitivityDBm: w.Scenario.Network.RxSensitivityDBm,
			SigmaNominalDB:   w.Scenario.Radio.ShadowingSigmaDB,
			Lambda:           1.0,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: w.Scenario.Analysis.NeighborMaxCount,
		SearchWidthDeg:    w.Scenario.Analysis.SearchWidthDeg,
	}
	opts2 := opts1
	opts2.Config.Lambda = 2.5

	// 1. M0: Ne TA ne radyo etkisi içerir
	m0_1, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts1, core.ModelM0)
	m0_2, _ := core.EstimateVariant(recTA2, w.Analysis, grid, opts1, core.ModelM0)
	m0_3, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts2, core.ModelM0)

	if !reflect.DeepEqual(m0_1.Mass, m0_2.Mass) || !reflect.DeepEqual(m0_1.Mass, m0_3.Mass) {
		t.Errorf("M0 TA veya radyo parametresinden etkilendi — ortogonallik ihlali")
	}

	// 2. M1: TA etkisi içerir, radyo parametresinden etkilenmez
	m1_1, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts1, core.ModelM1)
	m1_2, _ := core.EstimateVariant(recTA2, w.Analysis, grid, opts1, core.ModelM1)
	m1_3, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts2, core.ModelM1)

	if reflect.DeepEqual(m1_1.Mass, m1_2.Mass) {
		t.Errorf("M1 TA değişiminden etkilenmedi — TA kanıtı uygulanmıyor")
	}
	if !reflect.DeepEqual(m1_1.Mass, m1_3.Mass) {
		t.Errorf("M1 radyo parametresinden etkilendi — radyo sızıntısı var")
	}

	// 3. M2: Radyo etkisi içerir, TA değişiminden etkilenmez
	m2_1, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts1, core.ModelM2)
	m2_2, _ := core.EstimateVariant(recTA2, w.Analysis, grid, opts1, core.ModelM2)
	m2_3, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts2, core.ModelM2)

	if !reflect.DeepEqual(m2_1.Mass, m2_2.Mass) {
		t.Errorf("M2 TA değişiminden etkilendi — TA sızıntısı var")
	}
	if reflect.DeepEqual(m2_1.Mass, m2_3.Mass) {
		t.Errorf("M2 radyo parametresi değişiminden etkilenmedi — radyo kanıtı uygulanmıyor")
	}

	// 4. M3: Hem TA hem radyo etkisi içerir
	m3_1, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts1, core.ModelM3)
	m3_2, _ := core.EstimateVariant(recTA2, w.Analysis, grid, opts1, core.ModelM3)
	m3_3, _ := core.EstimateVariant(recTA1, w.Analysis, grid, opts2, core.ModelM3)

	if reflect.DeepEqual(m3_1.Mass, m3_2.Mass) {
		t.Errorf("M3 TA değişiminden etkilenmedi")
	}
	if reflect.DeepEqual(m3_1.Mass, m3_3.Mass) {
		t.Errorf("M3 radyo parametresi değişiminden etkilenmedi")
	}

	// M3 kütlesinin toplamı 1 olmalıdır
	sum3 := 0.0
	for _, p := range m3_1.Mass {
		sum3 += p
	}
	if math.Abs(sum3-1.0) > 1e-9 {
		t.Errorf("M3 kütle toplamı 1 değil: %f", sum3)
	}
}

// TestADR42_EstimatesTableNotModified, ablation deneyinin üretim 'estimates' tablosuna
// kesinlikle hiçbir satır yazmadığını (estimates satır sayısının değişmediğini) doğrular.
func TestADR42_EstimatesTableNotModified(t *testing.T) {
	host := os.Getenv("POSTGRES_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("POSTGRES_PORT")
	if port == "" {
		port = "5432"
	}
	db := os.Getenv("POSTGRES_DB")
	if db == "" {
		db = "hts_kga"
	}
	adminUser := os.Getenv("POSTGRES_USER")
	if adminUser == "" {
		adminUser = "hts_admin"
	}
	adminPw := os.Getenv("POSTGRES_PASSWORD")
	if adminPw == "" {
		t.Skip("POSTGRES_PASSWORD tanımlı değil (.env); canlı DB testi atlandı — kaynakta varsayılan parola yok (Faz 3.3)")
	}

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(adminUser, adminPw),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + db,
		RawQuery: "sslmode=disable",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(ctx, u.String())
	if err != nil {
		t.Skipf("PostgreSQL erişilemedi, test atlandı: %v", err)
		return
	}
	defer pool.Close()

	// Sentetik ablation çalıştırması
	w := buildWorld(t, "../../configs/urban_ta.yaml", 42, 5, 1)

	var countBefore int64
	if err := pool.Querier().QueryRow(ctx, "SELECT count(*) FROM estimates WHERE run_id = $1", w.RunID).Scan(&countBefore); err != nil {
		t.Fatalf("estimates tablosu okunamadı: %v", err)
	}

	var samples []ablation.Sample
	for _, e := range w.Events {
		if e.Covered && e.PartitionKey == "V" {
			samples = append(samples, ablation.Sample{
				EventID:      e.EventID,
				PseudoMSISDN: e.PseudoMSISDN,
				AgentID:      e.AgentID,
				CellID:       e.CellID,
				TAValue:      e.TAValue,
				Truth:        e.TruthWGS,
			})
		}
	}
	if len(samples) > 0 {
		tech, _ := ta.Parse(w.Scenario.TimingAdvance.Technology)
		cfg := ablation.Config{
			RunID:           w.RunID,
			Scenario:        w.Scenario.Run.Scenario,
			Inventory:       w.Analysis,
			GridResolutionM: w.Scenario.Analysis.GridResolutionM,
			SearchWidthDeg:  180.0,
			Levels:          []float64{0.90},
			Density: density.Config{
				RxSensitivityDBm: -110,
				SigmaNominalDB:   7,
				Lambda:           1.0,
				UTHeightM:        1.5,
			},
			NeighbourMaxCount: 8,
			Technology:        tech,
			TAEnabled:         true,
			Samples:           samples,
			Seed:              42,
		}
		_, err := ablation.Run(ctx, cfg)
		if err != nil {
			t.Fatalf("ablation.Run hata verdi: %v", err)
		}
	}

	var countAfter int64
	if err := pool.Querier().QueryRow(ctx, "SELECT count(*) FROM estimates WHERE run_id = $1", w.RunID).Scan(&countAfter); err != nil {
		t.Fatalf("estimates tablosu okunamadı: %v", err)
	}

	if countAfter != 0 || countBefore != countAfter {
		t.Fatalf("İHLAL: ablation deneyi 'estimates' tablosuna satır yazdı! (Önce: %d, Sonra: %d)",
			countBefore, countAfter)
	}
	t.Logf("OK: 'estimates' tablosu satır sayısı değişmedi (%d -> %d), deneye ait satır yazılmadı", countBefore, countAfter)
}
