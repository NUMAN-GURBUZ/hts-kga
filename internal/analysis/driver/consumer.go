// T-E03-01 — Kafka consumer + OTel bağlam çıkarımı (O-05).

package driver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
)

// tracer, üreticinin span'ine bağlanan tüketici span'lerini açar (O-05).
var tracer = otel.Tracer("github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/driver")

// Handler, üretilen kütlenin teslim edileceği yerdir.
//
// Sprint 3 kapsamında çıktı **bellekte kalır**: kontur, MULTIPOLYGON, centroid
// ve `estimates` yazımı S4'e aittir. Arayüz burada tanımlıdır ki S4 geldiğinde
// consumer'a dokunulmasın.
type Handler interface {
	Handle(ctx context.Context, rec htswire.Record, result core.Result) error
}

// FusionHandler, birleşik posterioru alan işleyicidir (ADR-40).
//
// Ayrı bir arayüzdür: tek-olay `Handler`'ı uygulayan mevcut işleyiciler
// değişmeden çalışmaya devam eder. Tüketici bu arayüzü uygulamayan bir
// işleyiciyle birleştirme yapmaz.
type FusionHandler interface {
	HandleFusion(ctx context.Context, group []htswire.Record, result core.FuseResult) error
}

// Flusher, tamponlu bir işleyicinin boşaltma yeteneğidir.
//
// Tüketici, offset commit'inden **önce** çağırır: tampon dolu kalıp offset
// ilerleseydi, o andaki bir çökme yazılmamış tahminleri geri getirilemez
// biçimde kaybederdi. İşleyici bu arayüzü uygulamıyorsa adım atlanır.
type Flusher interface {
	Flush(ctx context.Context) error
}

// HandlerFunc, işlev tipindeki Handler uyarlayıcısıdır.
type HandlerFunc func(ctx context.Context, rec htswire.Record, result core.Result) error

// Handle, Handler arayüzünü uygular.
func (f HandlerFunc) Handle(ctx context.Context, rec htswire.Record, result core.Result) error {
	return f(ctx, rec, result)
}

// Consumer, `hts.records` akışını tüketip kütle üretir.
//
// `hts.groundtruth` topic'ine **abone olmaz** — Kafka ACL'i zaten reddederdi
// (kör test, katman 1), ama koda da yazılmaz: erişim denemesi bile
// yapılmaması tasarımın açık ifadesidir.
type Consumer struct {
	client  *kgo.Client
	engine  *Engine
	handler Handler
	sampler sampling.Policy
	runID   uuid.UUID
	idle    time.Duration
	seen    time.Time
	log     *slog.Logger

	analyzed          int64
	skipped           int64
	foreign           int64
	invalidSubscriber int64

	// fusion, çok-olaylı birleştirmenin akış tarafıdır (ADR-40).
	// nil ise birleştirme kapalıdır ve tek-olay yolu hiç etkilenmez.
	fusion   *FusionBuffer
	fuseSink FusionHandler
	fused    int64
	fuseSkip int64
}

// ConsumerConfig, tüketicinin kurulum parametreleridir.
type ConsumerConfig struct {
	// Brokers, Kafka broker adresleridir.
	Brokers []string
	// Group, tüketici grubu kimliğidir.
	Group string
	// Engine, kütle üreten sürücü çekirdeğidir.
	Engine *Engine
	// Handler, üretilen kütleyi alır.
	Handler Handler
	// RunID, işlenecek koşudur (ADR-05).
	//
	// Topic koşular arasında paylaşılır ve geçmiş koşuların kayıtları
	// silinmez (retention 7 gün). Başka bir koşunun kaydı bu koşunun
	// envanterinde bulunmayan bir hücreye işaret eder ve kütle üretimi
	// "hücre envanterde yok" diye düşer — sessiz bir hata değil, ama
	// gürültülü ve yanlış: o kayıt bu servise ait değildir.
	//
	// Ayrıca sayaçları bozar: analyzed_events başka koşuların olaylarını da
	// sayarsa bütünlük denetimi (ADR-23) tutmaz.
	RunID uuid.UUID
	// Sampler, hangi olayların işleneceğini belirler (ADR-14, ADR-24).
	//
	// Filtre kütle hesabından **önce** uygulanır: elenen olay için ne kütle
	// üretilir ne de satır yazılır. Sıfır değeri geçersizdir; çağıran açıkça
	// bir mod seçmelidir — sessiz bir "hepsini işle" varsayımı, örnekleme
	// kararını (ADR-14) kazara devre dışı bırakırdı.
	Sampler sampling.Policy
	// IdleTimeout, hiç kayıt gelmediğinde tüketicinin kendiliğinden duracağı
	// süredir; 0 ise süresiz çalışır (toplu koşum için — T-E04-08).
	IdleTimeout time.Duration
	// RecordsTopic, abone olunacak kayıt topic'idir.
	//
	// Boşsa üretim adı (`hts.records`) kullanılır; mevcut çağrı yerleri
	// değişmeden çalışır. Entegrasyon testleri `hts.test.<run>.records`
	// verir, böylece üretim topic'inden tüketim yapılmaz (Faz 2.4 Bölüm 3).
	//
	// Ground truth topic'i burada BİLİNÇLİ OLARAK yoktur: bu servis ona hiç
	// abone olmaz ve yapılandırılabilir bir alan sunmak, yanlışlıkla abone
	// olmanın yolunu açardı (kör test katman 1).
	RecordsTopic string
	// Logger, isteğe bağlıdır; nil ise slog.Default kullanılır.
	Logger *slog.Logger
}

// NewConsumer, tüketiciyi kurar ve `hts.records` topic'ine abone olur.
func NewConsumer(cfg ConsumerConfig) (*Consumer, error) {
	switch {
	case len(cfg.Brokers) == 0:
		return nil, fmt.Errorf("tüketici: en az bir broker adresi gerekli")
	case cfg.Group == "":
		return nil, fmt.Errorf("tüketici: grup kimliği zorunlu")
	case cfg.Engine == nil:
		return nil, fmt.Errorf("tüketici: motor zorunlu")
	case cfg.Handler == nil:
		return nil, fmt.Errorf("tüketici: işleyici zorunlu")
	case !cfg.Sampler.Mode().Valid():
		return nil, fmt.Errorf("tüketici: örnekleme politikası zorunlu (ADR-14)")
	case cfg.RunID == uuid.Nil:
		return nil, fmt.Errorf("tüketici: run_id zorunlu (ADR-05)")
	}

	// Kimlik ortamdan gelir (ADR-32/4): `svc_analysis` yalnızca hts.records
	// üzerinde READ taşır; hts.groundtruth üzerinde hiçbir yetkisi yoktur
	// (kör test katman 1).
	base, err := kafka.ClientOptions(cfg.Brokers, kafka.CredentialsFromEnv())
	if err != nil {
		return nil, fmt.Errorf("tüketici: %w", err)
	}
	recordsTopic := cfg.RecordsTopic
	if recordsTopic == "" {
		recordsTopic = kafka.TopicRecords
	}
	client, err := kgo.NewClient(append(base,
		kgo.ConsumerGroup(cfg.Group),
		kgo.ConsumeTopics(recordsTopic),
		// Offset yalnızca işlem başarıyla bittikten sonra ilerletilir:
		// otomatik commit, hata durumunda işlenmemiş kaydı atlardı.
		kgo.DisableAutoCommit(),
	)...)
	if err != nil {
		return nil, fmt.Errorf("tüketici: bağlantı kurulamadı: %w", err)
	}

	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	if err := kafka.RegisterLagGauge(meter, client, cfg.Group); err != nil {
		log.Warn("kafka lag ölçer kaydedilemedi", "hata", err)
	}
	c := &Consumer{
		client:  client,
		engine:  cfg.Engine,
		handler: cfg.Handler,
		sampler: cfg.Sampler,
		runID:   cfg.RunID,
		idle:    cfg.IdleTimeout,
		seen:    time.Now(),
		log:     log,
	}

	// Birleştirme yalnızca İKİ koşul birden sağlanınca açılır: motor
	// yapılandırılmış olmalı VE işleyici birleşik sonucu alabilmeli.
	// Biri eksikse tek-olay yolu aynen çalışır; sessiz bir yarı-açık durum
	// oluşmaz.
	if cfg.Engine.FusionEnabled() {
		sink, ok := cfg.Handler.(FusionHandler)
		if !ok {
			log.Warn("birleştirme yapılandırılmış ama işleyici FusionHandler değil — kapalı kalıyor",
				"window", cfg.Engine.FusionWindow())
		} else {
			buf, err := NewFusionBuffer(cfg.Engine.FusionWindow())
			if err != nil {
				return nil, fmt.Errorf("tüketici: %w", err)
			}
			c.fusion, c.fuseSink = buf, sink
			log.Info("çok-olaylı birleştirme açık (ADR-40)",
				"window", cfg.Engine.FusionWindow(),
				"grouping_key", "pseudo_msisdn")
		}
	}
	return c, nil
}

// Run, bağlam iptal edilene kadar kayıtları tüketir.
//
// Her kayıt için:
//
//  1. `traceparent` başlığından izleme bağlamı çıkarılır (O-05)
//  2. Gövde çözülür (pkg/htswire sözleşmesi)
//  3. Saf çekirdek çağrılır (core.Estimate)
//  4. Sonuç işleyiciye verilir
//  5. Offset commit edilir
//
// Çözümlenemeyen kayıt akışı durdurmaz: sayaç artar, kayıt loglanır ve
// tüketim devam eder. Tek bir bozuk mesaj yüzünden 300.000 olayın işlenmemesi
// kabul edilemez; ama sessizce yutulması da kabul edilemez.
func (c *Consumer) Run(ctx context.Context) error {
	// Son pencereler hiçbir zaman "bir sonraki kayıtla" kapanmaz; çıkışta
	// elle kapatılmalıdır. İptal edilmiş bağlamla teslim edilemeyeceği için
	// iptal zinciri koparılır — değerler (trace, tenant) korunur.
	defer c.FlushFusion(context.WithoutCancel(ctx))

	for {
		if err := ctx.Err(); err != nil {
			return nil
		}

		if c.idle > 0 && time.Since(c.seen) > c.idle {
			c.log.Info("akış boşta, tüketici duruyor",
				"boşta", c.idle, "işlenen", c.analyzed, "elenen", c.skipped)
			return nil
		}

		pollCtx, cancel := pollContext(ctx, c.idle)
		fetches := c.client.PollFetches(pollCtx)
		cancel()

		if errs := fetches.Errors(); len(errs) > 0 {
			if errors.Is(errs[0].Err, context.DeadlineExceeded) && ctx.Err() == nil {
				continue
			}
			if errors.Is(errs[0].Err, context.Canceled) {
				return nil
			}
			return fmt.Errorf("tüketici: getirme hatası (%s): %w", errs[0].Topic, errs[0].Err)
		}

		hadRecords := fetches.NumRecords() > 0

		var failed int
		fetches.EachRecord(func(msg *kgo.Record) {
			msgCtx := kafka.Propagator().Extract(ctx, kafka.NewHeaderCarrier(&msg.Headers))
			msgCtx, span := tracer.Start(msgCtx, "kafka.consume",
				trace.WithSpanKind(trace.SpanKindConsumer),
				trace.WithAttributes(
					attribute.String("messaging.destination.name", msg.Topic),
					attribute.Int64("messaging.kafka.partition", int64(msg.Partition)),
					attribute.Int64("messaging.kafka.offset", msg.Offset),
				))
			defer span.End()

			rec, err := htswire.DecodeRecord(msg.Value)
			if err != nil {
				failed++
				eventsTotal.Add(msgCtx, 1, outcomeAttr("decode_error"))
				c.log.Error("kayıt çözümlenemedi, atlanıyor",
					"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "hata", err)
				return
			}

			if rec.RunID != c.runID {
				c.foreign++
				eventsTotal.Add(msgCtx, 1, outcomeAttr("foreign_run"))
				return
			}
			included, err := checkRecordSample(c.sampler, c.log, rec, msg.Partition, msg.Offset)
			if err != nil {
				failed++
				c.invalidSubscriber++
				eventsTotal.Add(msgCtx, 1, outcomeAttr("invalid_subscriber"))
				return
			}
			if !included {
				c.skipped++
				eventsTotal.Add(msgCtx, 1, outcomeAttr("sampled_out"))
				return
			}

			result, err := c.engine.Process(rec)
			if err != nil {
				// Enjeksiyon kural 1 (sahte hücre) envanterde olmayan bir
				// cell_id yazar (ADR-09); o kayıt için kütle üretilemez ve
				// bu **beklenen** bir durumdur. Sayaç artmaz: analyzed_events
				// yalnızca gerçekten tahmin üretilen olayları saymalıdır,
				// yoksa bütünlük denetimi (ADR-23) tutmaz.
				failed++
				eventsTotal.Add(msgCtx, 1, outcomeAttr("mass_unproducible"))
				c.log.Warn("kütle üretilemedi, atlanıyor",
					"event_id", rec.EventID, "cell_id", rec.CellID, "hata", err)
				return
			}

			if err := c.handler.Handle(msgCtx, rec, result); err != nil {
				failed++
				eventsTotal.Add(msgCtx, 1, outcomeAttr("handler_error"))
				c.log.Error("kütle teslim edilemedi", "event_id", rec.EventID, "hata", err)
				return
			}
			c.analyzed++
			eventsTotal.Add(msgCtx, 1, outcomeAttr("analyzed"))

			// Birleştirme, tek-olay yolunun ÜSTÜNE eklenir: kayıt zaten
			// işlendi ve teslim edildi. Grup kapandığında birleşik posterior
			// ayrıca üretilir.
			if c.fusion != nil {
				if closed := c.fusion.Add(rec); len(closed) > 0 {
					c.emitFusion(msgCtx, closed)
				}
			}
		})

		if flusher, ok := c.handler.(Flusher); ok {
			if err := flusher.Flush(ctx); err != nil {
				return fmt.Errorf("tüketici: tampon boşaltılamadı, offset ilerletilmiyor: %w", err)
			}
		}

		if err := c.client.CommitUncommittedOffsets(ctx); err != nil {
			return fmt.Errorf("tüketici: offset commit edilemedi: %w", err)
		}
		if failed > 0 {
			c.log.Warn("bu partide işlenemeyen kayıt var", "adet", failed)
		}

		// Boşta sayacı parti **işlendikten sonra** sıfırlanır.
		//
		// Başta sıfırlansaydı, işleme süresi boşta süresi sayılırdı: kırsal
		// TA'sız senaryoda tek bir parti ~20 sn sürüyor ve eşik 20 sn olduğu
		// için tüketici, akışta 277.000 kayıt dururken kendini boşta sanıp
		// çıkıyordu (senaryo D ilk koşumda 3.000 yerine 225 olay analiz etti).
		if hadRecords {
			c.seen = time.Now()
		}
	}
}

// pollContext, yoklama için süreli bir bağlam üretir (bkz. internal/persist).
func pollContext(ctx context.Context, idle time.Duration) (context.Context, context.CancelFunc) {
	if idle <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, idle)
}

// Stats, örnekleme sonrası işlenen ve elenen olay sayılarını döndürür.
//
// İşlenen sayısı `run_config.analyzed_events` sütununa yazılır (ADR-23):
// bütünlük denetimi `estimates = 5 × analyzed_events` beklentisini buradan
// kurar.
func (c *Consumer) Stats() (analyzed, skipped int64) {
	return c.analyzed, c.skipped
}

// Foreign, başka koşulara ait olduğu için atlanan kayıt sayısını döndürür.
func (c *Consumer) Foreign() int64 { return c.foreign }

// InvalidSubscriber, boş veya geçersiz abone kimliği nedeniyle fail-closed
// reddedilen kayıt sayısını döndürür (`sampled_out` sayacından ayrıdır).
func (c *Consumer) InvalidSubscriber() int64 { return c.invalidSubscriber }

// checkRecordSample, kaydın örnekleme kararını hesaplar; geçersiz abone
// kimliğinde hatayı açıkça loglar ve çağıranın `sampled_out` yerine
// `invalid_subscriber` olarak işlemesini sağlar.
func checkRecordSample(sampler sampling.Policy, log *slog.Logger, rec htswire.Record,
	partition int32, offset int64) (bool, error) {

	included, err := sampler.Includes(rec.PseudoMSISDN, rec.EventID)
	if err != nil {
		if log != nil {
			log.Error("abone kimliği geçersiz, kayıt reddedildi (fail-closed)",
				"event_id", rec.EventID,
				"run_id", rec.RunID,
				"partition", partition,
				"offset", offset,
				"hata", err)
		}
		return false, err
	}
	return included, nil
}

// Close, tüketiciyi kapatır.
func (c *Consumer) Close() {
	if c.client != nil {
		c.client.Close()
	}
}

// emitFusion, kapanan bir grubu birleştirir ve işleyiciye teslim eder.
//
// Hata **yutulmaz ama akışı durdurmaz**: birleştirme tek-olay yolunun üstüne
// eklenen bir yetenektir; dejenere bir grup (boş kesişim) ya da d > d_max
// beklenen durumlardır ve tek-olay tahminlerinin yazılmasını engellememelidir.
func (c *Consumer) emitFusion(ctx context.Context, group []htswire.Record) {
	if len(group) < 2 {
		// Tek kayıtlık grup: birleştirme tek-olay Estimate'iyle özdeştir
		// (ADR-40 N=1 kimliği), ayrıca yazmanın bilgi değeri yok.
		return
	}

	res, err := c.engine.FuseGroup(group)
	if err != nil {
		c.fuseSkip++
		c.log.Debug("grup birleştirilemedi",
			"olay_sayısı", len(group), "hata", err)
		return
	}
	if err := c.fuseSink.HandleFusion(ctx, group, res); err != nil {
		c.fuseSkip++
		c.log.Error("birleşik posterior teslim edilemedi",
			"olay_sayısı", len(group), "hata", err)
		return
	}
	c.fused++
	c.log.Debug("birleşik posterior üretildi", slog.Any("fusion", res))
}

// FlushFusion, akış sonunda kalan açık grupları kapatır.
//
// Tüketici döngüsü çıkarken çağrılır: son pencere hiçbir zaman "bir sonraki
// kayıtla" kapanmayacağı için, çağrılmazsa her abonenin son grubu kaybolurdu.
func (c *Consumer) FlushFusion(ctx context.Context) {
	if c.fusion == nil {
		return
	}
	for _, group := range c.fusion.Flush() {
		c.emitFusion(ctx, group)
	}
}

// FusionStats, birleştirme sayaçlarıdır (üretilen, atlanan).
func (c *Consumer) FusionStats() (fused, skipped int64) { return c.fused, c.fuseSkip }
