// cmd/analysis-engine — S2 Analiz Motoru giriş noktası (T-E03-01..13).
//
// Zincir:
//
//	senaryo config → Redis envanteri → kütle ızgarası → Kafka tüketicisi
//	  → core.Estimate → core.Shapes → PostgreSQL `estimates`
//
// Servis `hts.groundtruth` topic'ine **abone olmaz** ve `ground_truth`
// tablosuna sorgu atmaz (kör test, K6). Kafka ACL'i ve PostgreSQL rolü zaten
// reddederdi; kodda denemenin hiç bulunmaması tasarımın açık ifadesidir.
//
// Yapılandırma ortam değişkenlerinden okunur (.env):
//
//	HTS_CONFIG      senaryo YAML yolu (zorunlu)
//	HTS_RUN_ID      işlenecek koşunun kimliği (zorunlu — ADR-05)
//	HTS_LAMBDA      kalibrasyon parametresi (varsayılan 1.0; S5'te λ* gelir)
//	HTS_SAMPLE_MODE validation | calibration | full (varsayılan validation)
//	HTS_IDLE_TIMEOUT akış boşta kalınca çıkış süresi (örn. "20s"); boşsa süresiz
//	POSTGRES_*      bağlantı bilgileri
//	KAFKA_BROKERS   virgülle ayrılmış broker listesi
//	REDIS_ADDR      Redis adresi
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/driver"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/observability"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/observability/health"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

const (
	serviceName    = "hts-analysis-engine"
	serviceVersion = "0.4.0-sprint4"
	healthAddr     = ":8082"
	metricsAddr    = ":2113" // prometheus.yml: hts-analysis-engine hedefi
	consumerGroup  = "hts-analysis-engine"
)

func main() {
	if err := run(); err != nil {
		slog.Error("analysis-engine durdu", "hata", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	prov, err := observability.Init(ctx, observability.Config{
		ServiceName:    serviceName,
		ServiceVersion: serviceVersion,
	})
	if err != nil {
		return fmt.Errorf("OTel başlatılamadı: %w", err)
	}
	defer func() { _ = prov.Shutdown(context.Background()) }()

	h := health.New(serviceName, serviceVersion)
	go h.MustServe(healthAddr)
	go prov.MustServeMetrics(envOr("HTS_METRICS_ADDR", metricsAddr))

	scn, runID, lambda, err := loadSettings()
	if err != nil {
		return err
	}

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// ─── Envanter (Redis) ────────────────────────────────────────────────────
	rdb, err := redis.NewClient(initCtx, envOr("REDIS_ADDR", "localhost:6379"))
	if err != nil {
		return fmt.Errorf("Redis bağlantısı: %w", err)
	}
	defer func() { _ = rdb.Close() }()

	inventory, err := params.Load(initCtx, rdb, runID, scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		return fmt.Errorf("envanter yüklenemedi (koşu %s): %w", runID, err)
	}

	// ─── Izgara ve motor ─────────────────────────────────────────────────────
	grid, err := density.NewGrid(scn.Analysis.GridResolutionM)
	if err != nil {
		return fmt.Errorf("ızgara kurulamadı: %w", err)
	}

	var tech ta.Technology
	if scn.TimingAdvance.Enabled {
		if tech, err = ta.Parse(scn.TimingAdvance.Technology); err != nil {
			return fmt.Errorf("TA teknolojisi çözülemedi: %w", err)
		}
	}

	// Baskınlık haritası (ADR-37): komşu kısıtı bölgenin her noktasında gerçek
	// en güçlü rakibe karşı hesaplanır. Harita boş kurulur ve olaylar geldikçe
	// tembel dolar; ızgara koşuya demirli olduğu için (T-E03-05) bir kez
	// hesaplanan hücre koşunun kalanında yeniden kullanılır.
	var dominance *density.Dominance
	if scn.Radio.StrictModelValidity {
		dominance, err = density.NewStrictDominance(inventory, grid, rf.UTHeightM,
			scn.Analysis.NeighborMaxCount)
	} else {
		dominance, err = density.NewDominance(inventory, grid, rf.UTHeightM,
			scn.Analysis.NeighborMaxCount)
	}
	if err != nil {
		return fmt.Errorf("baskınlık haritası kurulamadı: %w", err)
	}

	opts := core.DefaultOptions(density.Config{
		RxSensitivityDBm:    scn.Network.EffectiveRxThresholdDBm(),
		SigmaNominalDB:      scn.Radio.ShadowingSigmaDB,
		Lambda:              lambda,
		UTHeightM:           rf.UTHeightM,
		StrictModelValidity: scn.Radio.StrictModelValidity,
	}, scn.Analysis.NeighborMaxCount)
	// Arama bölgesi, fiziksel hüzme genişliğinden ayrıdır (ADR-36).
	opts.SearchWidthDeg = scn.Analysis.SearchWidthDeg
	opts.IncludeAngular = scn.Analysis.EffectiveIncludeAngular()
	opts.Dominance = dominance

	logger.Info("analiz bölgesi yapılandırıldı",
		"search_width_deg", opts.SearchWidthDeg,
		"grid_resolution_m", scn.Analysis.GridResolutionM,
		"dominance_top_k", dominance.TopK(),
		"not", "arama genişliği fiziksel hüzme genişliği (65°) DEĞİLDİR — ADR-36")

	engine, err := driver.NewEngine(driver.EngineConfig{
		Inventory:  inventory,
		Grid:       grid,
		Options:    opts,
		Technology: tech,
		TAEnabled:  scn.TimingAdvance.Enabled,
		Fusion:     productionFusion(),
	})
	if err != nil {
		return fmt.Errorf("motor kurulamadı: %w", err)
	}

	// ─── Yazıcı (PostgreSQL) ─────────────────────────────────────────────────
	dsn, err := postgres.AnalysisDSNFromEnv()
	if err != nil {
		return fmt.Errorf("PostgreSQL yapılandırması: %w", err)
	}
	pool, err := postgres.NewPoolWithRole(initCtx, dsn, postgres.RoleAnalysis)
	if err != nil {
		return fmt.Errorf("PostgreSQL bağlantısı: %w", err)
	}
	defer pool.Close()

	persister, err := driver.NewPersister(driver.PersisterConfig{
		Inventory: inventory,
		Grid:      grid,
		Levels:    scn.Analysis.ContourLevels,
		Sink:      pool,
	})
	if err != nil {
		return fmt.Errorf("tahmin yazıcısı kurulamadı: %w", err)
	}

	// ─── Örnekleme politikası (ADR-14, ADR-24) ───────────────────────────────
	status, err := pool.RunStatusOf(initCtx, runID)
	if err != nil {
		return fmt.Errorf("koşu durumu okunamadı: %w", err)
	}
	sampler, err := buildSampler(scn, status)
	if err != nil {
		return err
	}

	// ─── Tüketici ────────────────────────────────────────────────────────────
	var idle time.Duration
	if v := os.Getenv("HTS_IDLE_TIMEOUT"); v != "" {
		if idle, err = time.ParseDuration(v); err != nil {
			return fmt.Errorf("HTS_IDLE_TIMEOUT geçersiz (%q): %w", v, err)
		}
	}

	topics, err := kafka.TopicsFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	logger.Info("kafka topic adları çözüldü (yalnız kayıt akışı tüketilir)",
		"records_topic", topics.Records, "test_topic", topics.IsTest())

	consumer, err := driver.NewConsumer(driver.ConsumerConfig{
		Brokers:      strings.Split(envOr("KAFKA_BROKERS", "localhost:9092"), ","),
		RecordsTopic: topics.Records,
		IdleTimeout:  idle,
		Group:        consumerGroup,
		Engine:       engine,
		Handler:      &fusionSink{Persister: persister, log: logger},
		Sampler:      sampler,
		RunID:        runID,
		Logger:       logger,
	})
	if err != nil {
		return fmt.Errorf("tüketici kurulamadı: %w", err)
	}
	defer consumer.Close()

	slog.Info("analysis-engine başlatıldı",
		"health", healthAddr, "run_id", runID, "senaryo", scn.Run.Scenario,
		"hücre", inventory.Len(), "çözünürlük_m", scn.Analysis.GridResolutionM,
		"lambda", lambda, "örnekleme", sampler.Mode())

	runErr := consumer.Run(ctx)

	// Kapanışta tampon boşaltılır: yarım kalan parti kaybolmaz.
	flushCtx, flushCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer flushCancel()
	if err := persister.Flush(flushCtx); err != nil {
		slog.Error("kapanışta tampon boşaltılamadı", "hata", err)
	}

	// Analiz sayacı bütünlük denetiminin girdisidir (ADR-23 denetim 4).
	analyzed, skipped := consumer.Stats()
	if err := pool.SetAnalyzedEvents(flushCtx, runID, analyzed); err != nil {
		slog.Error("analiz sayacı yazılamadı", "hata", err)
	}

	events, rows := persister.Stats()
	slog.Info("analysis-engine kapatıldı",
		"işlenen_olay", events, "tahmin_satırı", rows,
		"örneklemde", analyzed, "elenen", skipped)
	return runErr
}

// buildSampler, örnekleme politikasını senaryo config'inden kurar (ADR-14).
//
// Kalibrasyon modunda seyreltme oranı için koşunun **gerçek** olay hacmi
// gerekir; bu sayı simülatör tarafından `run_config.published_events`'e
// yazılmıştır (ADR-23). Tahmin yerine ölçülmüş değeri kullanmak, örneklem
// büyüklüğünü Poisson dalgalanmasından bağımsız kılar.
//
// Hacmi simülatör paketinden türetmek de mümkündü (ajan × gün × günlük hedef)
// ama bu, analiz ikilisinin `internal/simulator`'a bağımlı olması demekti —
// ADR-20 bunu açıkça yasaklıyor.
func buildSampler(scn *config.Scenario, status postgres.RunStatus) (sampling.Policy, error) {
	mode, err := sampling.ParseMode(envOr("HTS_SAMPLE_MODE", string(sampling.ModeValidation)))
	if err != nil {
		return sampling.Policy{}, err
	}

	cfg := sampling.Config{
		Mode:             mode,
		Seed:             scn.Run.Seed,
		SplitRatio:       scn.Calibration.SplitRatio,
		TargetEvents:     scn.Analysis.Sample.CalibrationEvents,
		ValidationEvents: scn.Analysis.Sample.ValidationEvents,
	}

	if mode == sampling.ModeCalibration ||
		(mode == sampling.ModeValidation && cfg.ValidationEvents > 0) {
		if status.PublishedEvents == nil {
			return sampling.Policy{}, fmt.Errorf(
				"örneklem sınırı koşunun bitmiş olmasını gerektirir: " +
					"run_config.published_events boş (önce simülasyonu tamamlayın)")
		}
		cfg.ExpectedTotalEvents = int(*status.PublishedEvents)
	}

	sampler, err := sampling.New(cfg)
	if err != nil {
		return sampling.Policy{}, fmt.Errorf("örnekleme politikası: %w", err)
	}
	return sampler, nil
}

// loadSettings, senaryo config'ini ve koşu parametrelerini okur.
func loadSettings() (*config.Scenario, uuid.UUID, float64, error) {
	path := os.Getenv("HTS_CONFIG")
	if path == "" {
		return nil, uuid.Nil, 0, fmt.Errorf("HTS_CONFIG tanımlı değil (senaryo YAML yolu)")
	}
	scn, err := config.Load(path)
	if err != nil {
		return nil, uuid.Nil, 0, fmt.Errorf("senaryo config'i okunamadı: %w", err)
	}

	raw := os.Getenv("HTS_RUN_ID")
	if raw == "" {
		return nil, uuid.Nil, 0, fmt.Errorf("HTS_RUN_ID tanımlı değil (ADR-05)")
	}
	runID, err := uuid.Parse(raw)
	if err != nil {
		return nil, uuid.Nil, 0, fmt.Errorf("HTS_RUN_ID geçersiz (%q): %w", raw, err)
	}

	// λ varsayılanı kalibre edilmiş değerdir: λ* = 1,046875 (ADR-39/ADR-40).
	//
	// Üretimin bisection'ıyla, `IncludeAngular = false` altında, 15 tohum ×
	// 200 olay ('C' bölümü) ile bulundu ve 5. iterasyonda kapsama@90 = 0,9000
	// ile yakınsadı. Kaynak: docs/results/experiment0/lambda_star.json.
	//
	// Eskiden 1,0 idi ("kalibrasyon öncesinde nominal σ"); kalibrasyon artık
	// tamamlandığı için varsayılan ölçülen değerdir. HTS_LAMBDA ile
	// geçersiz kılınabilir — kalibrasyon döngüsü bunu kullanır.
	lambda := 1.046875
	if v := os.Getenv("HTS_LAMBDA"); v != "" {
		if lambda, err = strconv.ParseFloat(v, 64); err != nil {
			return nil, uuid.Nil, 0, fmt.Errorf("HTS_LAMBDA geçersiz (%q): %w", v, err)
		}
	}
	return scn, runID, lambda, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// ─── Çok-olaylı birleştirme parametreleri (ADR-40) ───────────────────────────

// Aşağıdaki sabitlerin HİÇBİRİ seçilmemiştir; hepsi Faz 3A-2'de ölçülmüştür.
// Kaynak dosyalar docs/results/experiment0/ altındadır ve her biri
// `go test -run TestPhase3A2 ./tests/experiment/` ile yeniden üretilir.
const (
	// fusionAlpha2, d = 2 için bağımlılık düzeltmesidir.
	//
	// alpha_production_window.csv · W = 1 sa · 15 kalibrasyon / 30 doğrulama
	// tohumu: doğrulama kapsama@90 = 0,8889, Wilson CI [0,8458 · 0,9211] —
	// hedef 0,90 aralığın İÇİNDE. Düzeltmesiz (α = 1) aynı gruplarda 0,7481.
	fusionAlpha2 = 0.265

	// fusionDMax, kabul edilen en büyük ayrık gözlem sayısıdır.
	//
	// α yalnızca d = 2 için yakınsadı. d = 3'te alt sınıra dayandı (0,0201) ve
	// doğrulama kümesinde hiç d = 3 grubu çıkmadı. d ≥ 3 KALİBRE DEĞİLDİR.
	fusionDMax = 2

	// fusionWindow, gözlem penceresidir (durağan hedef varsayımının taşıyıcısı).
	//
	// window_effect.csv · gerçek konum yayılımı: 1 sa → 13,6 m ·
	// 6 sa → 19,8 m · 24 sa → 1220,2 m. 24 saatte hedef artık durağan değildir.
	fusionWindow = time.Hour
)

// productionFusion, ADR-40'ın üretim yapılandırmasını kurar.
//
// `Options` alanı BİLEREK boş bırakılır: sürücü onu tek-olay motorununkiyle
// doldurur, böylece iki yol aynı λ, arama genişliği, baskınlık haritası ve
// `IncludeAngular` ayarını paylaşır.
//
// Politika `DMaxError`'dır: d > d_max olan bir grup için sessizce kalibre
// olmayan bir sonuç üretmektense açıkça reddedilir. Tüketici bu hatayı
// yutmaz, sayacında gösterir ve tek-olay tahminleri etkilenmez.
func productionFusion() core.FuseOptions {
	return core.FuseOptions{
		Alpha:       core.AlphaModel{ByDistinct: map[int]float64{2: fusionAlpha2}},
		MaxDistinct: fusionDMax,
		DMaxPolicy:  core.DMaxError,
		Window:      fusionWindow,
	}
}

// ─── Birleşik posteriorun teslim noktası ─────────────────────────────────────

// fusionSink, tek-olay kalıcılaştırıcısını sarar ve birleşik posterioru
// **gözlemlenebilir kılar** (ADR-40 §Gözlemlenebilirlik).
//
// # Neden `estimates` tablosuna YAZMIYOR
//
// İki sert kısıt var ve ikisi de bilinçli tasarımdır:
//
//  1. `estimates.method` CHECK ('B0','B1','M') — birleşik satırın yeni bir
//     yöntem kodu olması gerekir (migration)
//  2. `verify_integrity` (ADR-23) `estimates = 5 × analyzed_events`
//     değişmezini denetler — birleşik satır eklemek bu denetimi KIRAR
//
// Birleşik posterioru yazmak, şema kararı + bütünlük değişmezinin yeniden
// tanımlanması demektir. O ayrı bir karardır; sessizce yapılırsa K6/ADR-23
// zincirinin anlamı bozulur. Bu yüzden birleştirme ardışık düzende **üretilir
// ve ölçülür**, ama kalıcılaştırılmaz.
//
// Tek-olay yolu bu sarmalayıcıdan hiç etkilenmez: `Handle` doğrudan
// kalıcılaştırıcıya geçer.
type fusionSink struct {
	*driver.Persister
	log   *slog.Logger
	count int64
}

// HandleFusion, birleşik posterioru kayda geçirir.
//
// Log değeri hiçbir kimlik taşımaz (`core.FuseResult.LogValue`): abone,
// olay kimliği ve hücre kimliği dışarıda kalır, zaman aralığı süre olarak
// yazılır.
func (s *fusionSink) HandleFusion(_ context.Context, group []htswire.Record,
	res core.FuseResult) error {

	s.count++
	s.log.Info("birleşik posterior", slog.Any("fusion", res),
		slog.Int("group_size", len(group)))
	return nil
}
