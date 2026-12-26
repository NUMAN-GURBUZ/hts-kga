// cmd/sweep — Arama bölgesi genişliği süpürmesi (T-E09-04, ADR-36).
//
// Tamamlanmış bir koşunun 'V' kümesini alır, aynı olayları farklı arama
// genişlikleriyle yeniden analiz eder ve **alan–kapsama takas eğrisini** üretir.
//
// # Ne yapmaz
//
// `estimates` tablosuna yazmaz, `metrics` tablosuna yazmaz, koşunun λ'sını
// değiştirmez. Salt-okunur bir ölçüm aracıdır: girdisi tamamlanmış bir koşu,
// çıktısı CSV + JSON dosyalarıdır. Bu bilinçlidir — bir deneyin üretim
// verisini değiştirmemesi gerekir.
//
// # λ hakkında
//
// Süpürme λ'yı **sabit tutar** (varsayılan: koşunun kalibre edilmiş λ*'ı).
// Genişlik başına yeniden kalibrasyon iki değişkeni birbirine karıştırırdı;
// bu deneyin sorusu "bölge tanımı kapsamayı ve alanı nasıl değiştiriyor",
// "her bölge tanımı için en iyi λ nedir" değil. λ her satırda kayıtlıdır.
//
// Ortam değişkenleri:
//
//	HTS_CONFIG        senaryo YAML yolu (zorunlu)
//	HTS_RUN_ID        ölçülecek koşu (zorunlu)
//	HTS_SWEEP_WIDTHS  virgülle ayrılmış genişlikler (varsayılan 65,90,120,180,360)
//	HTS_SWEEP_LIMIT   örneklem üst sınırı (varsayılan 0 = 'V' kümesinin tamamı)
//	HTS_SWEEP_LAMBDA  λ'yı elle sabitle (varsayılan: run_config.lambda, yoksa 1.0)
//	HTS_SWEEP_OUT     çıktı dosya ön eki (varsayılan docs/results/sweep-<senaryo>)
//	POSTGRES_* · REDIS_ADDR
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/validation/sweep"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

func main() {
	if err := execute(); err != nil {
		slog.Error("süpürme başarısız", "hata", err)
		os.Exit(1)
	}
}

func execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	scn, runID, err := loadSettings()
	if err != nil {
		return err
	}
	widths, err := parseWidths(envOr("HTS_SWEEP_WIDTHS", ""))
	if err != nil {
		return err
	}
	limit, err := envInt("HTS_SWEEP_LIMIT", 0)
	if err != nil {
		return err
	}

	initCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(initCtx, dsnFromEnv())
	if err != nil {
		return fmt.Errorf("PostgreSQL bağlantısı: %w", err)
	}
	defer pool.Close()

	// Önkoşul: yarım koşu üzerinde ölçüm yapılmaz (ADR-04 ile aynı disiplin).
	status, err := pool.RunStatusOf(initCtx, runID)
	if err != nil {
		return err
	}
	if !status.Finished() {
		return fmt.Errorf("süpürme: koşu %s tamamlanmamış (finished_at NULL) — "+
			"yarım veri üzerinde ölçüm yapılmaz", runID)
	}

	lambda, err := resolveLambda(status)
	if err != nil {
		return err
	}

	rdb, err := redis.NewClient(initCtx, envOr("REDIS_ADDR", "localhost:6379"))
	if err != nil {
		return fmt.Errorf("Redis bağlantısı: %w", err)
	}
	defer func() { _ = rdb.Close() }()

	inventory, err := params.Load(initCtx, rdb, runID, scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		return fmt.Errorf("envanter yüklenemedi: %w", err)
	}

	samples, err := sweep.LoadValidationSet(initCtx, pool.Querier(), runID, limit, scn.Run.Seed)
	if err != nil {
		return err
	}

	var tech ta.Technology
	if scn.TimingAdvance.Enabled {
		if tech, err = ta.Parse(scn.TimingAdvance.Technology); err != nil {
			return fmt.Errorf("TA teknolojisi: %w", err)
		}
	}

	logger.Info("süpürme başlıyor",
		"run_id", runID, "senaryo", scn.Run.Scenario, "morphology", string(scn.Morphology),
		"seed", scn.Run.Seed, "lambda", lambda, "örneklem", len(samples),
		"genişlikler", widths, "ızgara_m", scn.Analysis.GridResolutionM)

	started := time.Now()
	result, err := sweep.Run(ctx, sweep.Config{
		Inventory:       inventory,
		Samples:         samples,
		WidthsDeg:       widths,
		GridResolutionM: scn.Analysis.GridResolutionM,
		Levels:          scn.Analysis.ContourLevels,
		Density: density.Config{
			RxSensitivityDBm: scn.Network.RxSensitivityDBm,
			SigmaNominalDB:   scn.Radio.ShadowingSigmaDB,
			Lambda:           lambda,
			UTHeightM:        rf.UTHeightM,
		},
		NeighbourMaxCount: scn.Analysis.NeighborMaxCount,
		Technology:        tech,
		TAEnabled:         scn.TimingAdvance.Enabled,
		// ADR-39: üretim kütlesi `w_rad · w_nbr`'dir; w_ang çifte sayımdır.
		// Süpürme üretim modelini ölçer, bu yüzden aynı yapılandırmayı kullanır.
		IncludeAngular: false,
	})
	if err != nil {
		return err
	}

	report := sweep.Report{
		Meta: sweep.Meta{
			RunID: runID, Scenario: scn.Run.Scenario, Morphology: string(scn.Morphology),
			Seed: scn.Run.Seed, GitSHA: postgres.GitSHA(), Lambda: lambda,
			GridResolutionM: scn.Analysis.GridResolutionM,
			TAEnabled:       scn.TimingAdvance.Enabled, Technology: tech.String(),
			SampleSize: len(samples), SampleLimit: limit, PartitionKey: "V",
			IncludeAngular: false, WidthsDeg: widths,
			StartedAt: started, DurationS: time.Since(started).Seconds(),
		},
		Rows:       result.Rows,
		Reductions: result.Reductions,
	}

	prefix := envOr("HTS_SWEEP_OUT", filepath.Join("docs", "results", "sweep-"+scn.Run.Scenario))
	if err := writeFile(prefix+".csv", report.WriteCSV); err != nil {
		return err
	}
	if err := writeFile(prefix+".json", report.WriteJSON); err != nil {
		return err
	}

	fmt.Print(report.Summary())
	logger.Info("süpürme tamamlandı",
		"satır", len(report.Rows), "süre", time.Since(started).Round(time.Second),
		"csv", prefix+".csv", "json", prefix+".json")
	return nil
}

// writeFile, yazıcıyı dosyaya uygular.
func writeFile(path string, write func(w io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("çıktı dizini (%s): %w", path, err)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("çıktı dosyası (%s): %w", path, err)
	}
	defer func() { _ = f.Close() }()
	if err := write(f); err != nil {
		return err
	}
	return f.Sync()
}

// resolveLambda, kullanılacak λ'yı çözer.
//
// Öncelik: HTS_SWEEP_LAMBDA > run_config.lambda > 1.0. Sonuncusu bir varsayılan
// değil, açık bir uyarıyla gelir: kalibre edilmemiş bir koşuda ölçülen kapsama
// modelin kalibre hâlini temsil etmez.
func resolveLambda(status postgres.RunStatus) (float64, error) {
	if raw := os.Getenv("HTS_SWEEP_LAMBDA"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(v > 0) {
			return 0, fmt.Errorf("HTS_SWEEP_LAMBDA pozitif bir sayı olmalı (%q)", raw)
		}
		slog.Info("λ elle sabitlendi", "lambda", v)
		return v, nil
	}
	if status.Lambda != nil {
		return *status.Lambda, nil
	}
	slog.Warn("koşu kalibre edilmemiş (run_config.lambda NULL) — λ = 1,0 kullanılıyor",
		"not", "ölçülen kapsama modelin kalibre hâlini temsil etmez")
	return 1.0, nil
}

// parseWidths, virgülle ayrılmış genişlik listesini çözer.
func parseWidths(raw string) ([]float64, error) {
	if strings.TrimSpace(raw) == "" {
		return sweep.DefaultWidthsDeg, nil
	}
	var out []float64
	for _, part := range strings.Split(raw, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return nil, fmt.Errorf("HTS_SWEEP_WIDTHS geçersiz (%q): %w", part, err)
		}
		if !(v > 0 && v <= 360) {
			return nil, fmt.Errorf("HTS_SWEEP_WIDTHS: genişlik (0,360] olmalı (%g)", v)
		}
		out = append(out, v)
	}
	return out, nil
}

func loadSettings() (*config.Scenario, uuid.UUID, error) {
	path := os.Getenv("HTS_CONFIG")
	if path == "" {
		return nil, uuid.Nil, fmt.Errorf("HTS_CONFIG tanımlı değil (senaryo YAML yolu)")
	}
	scn, err := config.Load(path)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("senaryo config'i okunamadı: %w", err)
	}

	raw := os.Getenv("HTS_RUN_ID")
	if raw == "" {
		return nil, uuid.Nil, fmt.Errorf("HTS_RUN_ID tanımlı değil (ADR-05)")
	}
	runID, err := uuid.Parse(raw)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("HTS_RUN_ID geçersiz (%q): %w", raw, err)
	}
	return scn, runID, nil
}

func dsnFromEnv() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		envOr("POSTGRES_USER", "hts_admin"),
		envOr("POSTGRES_PASSWORD", ""),
		envOr("POSTGRES_HOST", "localhost"),
		envOr("POSTGRES_PORT", "5432"),
		envOr("POSTGRES_DB", "hts_kga"))
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s negatif olmayan bir tam sayı olmalı (%q)", key, raw)
	}
	return v, nil
}
