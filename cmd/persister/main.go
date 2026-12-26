// cmd/persister — Kafka → PostgreSQL kalıcılaştırıcısı (G2 · T-E04-01).
//
// Tek ikili, iki **rol**:
//
//	HTS_PERSIST_MODE=records      S1b — hts.records     → hts_records
//	HTS_PERSIST_MODE=groundtruth  S3a — hts.groundtruth → ground_truth
//
// Roller ayrı çalıştırılır ve ayrı veritabanı kimlikleriyle bağlanır
// (`svc_gt_persister` yalnızca ground truth yazabilir). Aynı ikilinin iki
// modu olması kör testi zayıflatmaz: mod, hangi topic'e abone olunacağını
// belirler ve `records` modunda `hts.groundtruth`'a **hiç** abone olunmaz.
// Yetki sınırı kod değil, veritabanı rolü ve Kafka ACL'i tarafından çizilir.
//
// Ortam değişkenleri:
//
//	HTS_PERSIST_MODE  records | groundtruth (zorunlu)
//	HTS_GROUP         tüketici grubu; boşsa moddan türetilir
//	HTS_IDLE_TIMEOUT  akış boşta kalınca çıkış süresi (örn. "20s"); boşsa süresiz
//	POSTGRES_* · KAFKA_BROKERS
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/observability"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/observability/health"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/persist"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
)

const serviceVersion = "0.5.0-sprint5"

// healthAddrFor, rol başına sağlık ucunu döndürür.
//
// İki rol aynı makinede birlikte çalışır (toplu koşum); tek bir sabit port
// ikincisinin bağlanamayıp düşmesine yol açardı. HTS_HEALTH_ADDR ile
// geçersiz kılınabilir.
func healthAddrFor(mode string) string {
	if v := os.Getenv("HTS_HEALTH_ADDR"); v != "" {
		return v
	}
	if mode == "groundtruth" {
		return ":8084"
	}
	return ":8083"
}

func main() {
	if err := execute(); err != nil {
		slog.Error("persister durdu", "hata", err)
		os.Exit(1)
	}
}

func execute() error {
	mode := os.Getenv("HTS_PERSIST_MODE")
	if mode != "records" && mode != "groundtruth" {
		return fmt.Errorf("HTS_PERSIST_MODE 'records' veya 'groundtruth' olmalı (%q)", mode)
	}
	serviceName := "hts-persister-" + mode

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

	healthAddr := healthAddrFor(mode)
	h := health.New(serviceName, serviceVersion)
	go h.MustServe(healthAddr)

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(initCtx, dsnFromEnv())
	if err != nil {
		return fmt.Errorf("PostgreSQL bağlantısı: %w", err)
	}
	defer pool.Close()

	brokers := strings.Split(envOr("KAFKA_BROKERS", "localhost:9092"), ",")
	group := envOr("HTS_GROUP", "hts-persister-"+mode)

	var idle time.Duration
	if v := os.Getenv("HTS_IDLE_TIMEOUT"); v != "" {
		if idle, err = time.ParseDuration(v); err != nil {
			return fmt.Errorf("HTS_IDLE_TIMEOUT geçersiz (%q): %w", v, err)
		}
	}

	slog.Info("persister başlatıldı", "mod", mode, "grup", group, "health", healthAddr)

	topics, err := kafka.TopicsFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	slog.Info("kafka topic adları çözüldü", "topics", topics.String(), "test_topic", topics.IsTest())

	// Yabancı koşu süzgeci (Faz 2.5). HTS_RUN_ID verilirse yalnızca o koşunun
	// satırları yazılır.
	//
	// Neden gerekli: üretim topic'leri koşular arasında paylaşılır (retention
	// 7 gün) ve her koşu YENİ bir tüketici grubu açar; franz-go'nun varsayılan
	// sıfırlama offset'i topic'in BAŞIDIR, dolayısıyla süzgeç olmadan her koşu
	// tutulan bütün geçmişi yeniden yazar. Ölçülen sonuç: 48 yabancı run_id,
	// 17.072 + 14.744 yetim satır.
	//
	// Tanımsızsa eski davranış korunur (süzgeç yok) — mevcut dağıtımlar
	// bozulmaz, ama pilot betiği bunu AÇIKÇA verir.
	var filterRunID uuid.UUID
	if raw := strings.TrimSpace(os.Getenv("HTS_RUN_ID")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return fmt.Errorf("HTS_RUN_ID geçersiz (%q): %w", raw, err)
		}
		filterRunID = id
		slog.Info("yabancı koşu süzgeci etkin", "run_id", filterRunID)
	} else {
		slog.Warn("HTS_RUN_ID tanımsız: yabancı koşu süzgeci KAPALI — " +
			"paylaşılan topic'teki tüm tutulan mesajlar yazılabilir (Faz 2.5)")
	}

	switch mode {
	case "records":
		consumer, err := persist.New(persist.Config[postgres.HTSRecordRow]{
			Brokers:     brokers,
			Topic:       topics.Records,
			Group:       group,
			Decode:      persist.DecodeRecordRow,
			Write:       pool.InsertHTSRecords,
			RunID:       filterRunID,
			RunIDOf:     func(r postgres.HTSRecordRow) uuid.UUID { return r.RunID },
			IdleTimeout: idle,
			Logger:      logger,
		})
		if err != nil {
			return err
		}
		defer consumer.Close()

		runErr := consumer.Run(ctx)
		slog.Info("persister kapatıldı", "mod", mode,
			"yazılan", consumer.Written(), "çözümlenemeyen", consumer.Failed(),
			"yabancı_koşu", consumer.Foreign())
		return runErr

	default: // groundtruth
		consumer, err := persist.New(persist.Config[postgres.GroundTruthRow]{
			Brokers:     brokers,
			Topic:       topics.GroundTruth,
			Group:       group,
			Decode:      persist.DecodeGroundTruthRow,
			Write:       pool.InsertGroundTruth,
			RunID:       filterRunID,
			RunIDOf:     func(r postgres.GroundTruthRow) uuid.UUID { return r.RunID },
			IdleTimeout: idle,
			Logger:      logger,
		})
		if err != nil {
			return err
		}
		defer consumer.Close()

		runErr := consumer.Run(ctx)
		slog.Info("persister kapatıldı", "mod", mode,
			"yazılan", consumer.Written(), "çözümlenemeyen", consumer.Failed(),
			"yabancı_koşu", consumer.Foreign())
		return runErr
	}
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
