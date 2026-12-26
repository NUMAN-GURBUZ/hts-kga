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
	"fmt"
	"net"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/ablation"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

type dbCellSource struct {
	pool *postgres.Pool
}

func (s *dbCellSource) ScanCells(ctx context.Context, runID uuid.UUID) ([]redis.CellParams, error) {
	rows, err := s.pool.Querier().Query(ctx, `
		SELECT cell_id, site_id, azimuth, beam_width, freq_mhz, eirp_dbm,
		       ant_height, tilt_deg, r_max_m, morphology, model_type,
		       ST_Y(location::geometry) AS lat,
		       ST_X(location::geometry) AS lon
		  FROM cells
		 WHERE run_id = $1::uuid
		 ORDER BY lat, lon, cell_id`, runID.String())
	if err != nil {
		return nil, fmt.Errorf("postgres hücre taraması: %w", err)
	}
	defer rows.Close()

	var out []redis.CellParams
	for rows.Next() {
		var c redis.CellParams
		if err := rows.Scan(&c.CellID, &c.SiteID, &c.Azimuth, &c.BeamWidth, &c.FreqMHz,
			&c.EIRPdBm, &c.AntHeightM, &c.TiltDeg, &c.RMaxM, &c.Morphology, &c.ModelType,
			&c.Lat, &c.Lon); err != nil {
			return nil, fmt.Errorf("postgres hücre satırı: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func TestDiagnoseMissingEvents(t *testing.T) {
	host := os.Getenv("POSTGRES_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("POSTGRES_PORT")
	if port == "" {
		port = "5432"
	}
	user := os.Getenv("POSTGRES_USER")
	if user == "" {
		user = "hts_admin"
	}
	pw := os.Getenv("POSTGRES_PASSWORD")
	if pw == "" {
		t.Skip("POSTGRES_PASSWORD tanımlı değil (.env); canlı DB testi atlandı — kaynakta varsayılan parola yok (Faz 3.3)")
	}
	db := os.Getenv("POSTGRES_DB")
	if db == "" {
		db = "hts_kga"
	}

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pw),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + db,
		RawQuery: "sslmode=disable",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(ctx, u.String())
	if err != nil {
		t.Skipf("PostgreSQL bağlantısı kurulamadı: %v", err)
		return
	}
	defer pool.Close()

	scn, err := config.Load("../../configs/urban_ta.yaml")
	if err != nil {
		t.Fatalf("config: %v", err)
	}

	runID := uuid.MustParse("edb59965-3ff6-4353-a3aa-8565e5b591d4")
	samples, err := ablation.LoadValidationSet(ctx, pool.Querier(), runID, 100, scn.Run.Seed)
	if err != nil {
		t.Fatalf("LoadValidationSet: %v", err)
	}
	t.Logf("Yüklenen örneklem sayısı: %d", len(samples))

	cellSrc := &dbCellSource{pool: pool}
	inventory, err := params.Load(ctx, cellSrc, runID, scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}

	grid, err := density.NewGrid(scn.Analysis.GridResolutionM)
	if err != nil {
		t.Fatalf("grid: %v", err)
	}

	dominance, err := density.NewDominance(inventory, grid, rf.UTHeightM, scn.Analysis.NeighborMaxCount)
	if err != nil {
		t.Fatalf("dominance: %v", err)
	}

	opts := core.Options{
		Config: density.Config{
			RxSensitivityDBm: scn.Network.RxSensitivityDBm,
			SigmaNominalDB:   scn.Radio.ShadowingSigmaDB,
			Lambda:           2.999695,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: scn.Analysis.NeighborMaxCount,
		IncludeAngular:    false,
		SearchWidthDeg:    180.0,
		Dominance:         dominance,
	}

	var tech ta.Technology
	if scn.TimingAdvance.Enabled {
		tech, _ = ta.Parse(scn.TimingAdvance.Technology)
	}

	models := []core.ModelVariant{core.ModelM0, core.ModelM1, core.ModelM2, core.ModelM3}
	levels := []float64{0.50, 0.90, 0.95}

	var missingSamples []ablation.Sample
	for i, s := range samples {
		rec := core.Record{
			EventID:    s.EventID,
			CellID:     s.CellID,
			Technology: tech,
			TAValue:    s.TAValue,
		}

		failedAny := false
		for _, m := range models {
			res, err := core.EstimateVariant(rec, inventory, grid, opts, m)
			if err != nil {
				t.Logf("[DIAG] Sample #%d (Event: %s) Model %s EstimateVariant FAIL: %v", i, s.EventID, m, err)
				failedAny = true
				continue
			}
			_, err = core.Contours(res.Mass, grid, levels)
			if err != nil {
				t.Logf("[DIAG] Sample #%d (Event: %s) Model %s Contours FAIL: %v", i, s.EventID, m, err)
				failedAny = true
				continue
			}
		}
		if failedAny {
			missingSamples = append(missingSamples, s)
		}
	}

	t.Logf("Toplam başarısız olan olay sayısı: %d", len(missingSamples))
	for _, ms := range missingSamples {
		taStr := "nil"
		if ms.TAValue != nil {
			taStr = fmt.Sprintf("%d", *ms.TAValue)
		}
		t.Logf("Eksik Olay ID: %s, CellID: %s, TA: %s, Truth: Lat=%.6f, Lon=%.6f",
			ms.EventID, ms.CellID, taStr, ms.Truth.Lat, ms.Truth.Lon)
	}
}
