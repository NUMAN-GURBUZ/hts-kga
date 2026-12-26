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
// Package experiment, DENEY koşumlarını barındırır — üretim kodu içermez.
//
// # Neden burada
//
// Experiment 0 (Faz 3A) şu soruyu ölçer: aynı hedefe ait HTS kayıtları ne
// kadar bağımsız bilgi taşır? Cevabı bulmak için hem **üretici** modelin
// (simülatör: ajan hareketi, gölgeleme alanı, best-server, Poisson olay
// üreteci, TA) hem **çıkarım** modelinin (core.Estimate) aynı anda
// koşturulması gerekir.
//
// ADR-20 analiz ağacının simülatöre bağımlı olmasını yasaklar ve
// `tests/isolation` bunu derleme zamanında zorlar. `tests/consistency` ile
// aynı çözüm uygulanır: karşılaştırma **üçüncü bir yere** konur. Bu paket
// üretim kodu içermez, hiçbir üretim paketi onu import etmez.
//
// # Neden veritabanı kullanılmıyor
//
// Deney, gerçek `hts_records` satırlarına değil, o satırları **üreten** kod
// yoluna ihtiyaç duyar; ayrıca her olayın ground truth'una ve gölgeleme
// alanının kendisine erişmesi gerekir. Simülatör bellekte uçtan uca
// koşturulduğunda üçü de elde edilir ve deney altyapısız, saniyeler içinde,
// tekrarlanabilir biçimde koşar.
//
// Koşulan kod yolu üretimin **aynısıdır**: `run.Runner` → `agent.World` →
// `radio.Selector` → `event.Builder` → `injector.Apply` → `event.Publisher`.
// Tek fark, Kafka üreticisi yerine bellek toplayıcısının bağlanmasıdır —
// mevcut `run_test.go` da bunu yapar.
package experiment

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/event"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/inventory"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/radio"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/run"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/kafka"
)

// experimentSalt, takma ad üreticisinin deney tuzudur.
//
// Üretimin `HMAC_SALT` değeri DEĞİLDİR ve olmamalıdır: gruplama için gereken
// tek şey `pseudo_msisdn`'in koşu boyunca ajan başına sabit olmasıdır. Sabit
// bir deney tuzu bunu sağlar ve gerçek sırrı deneye sokmaz.
const experimentSalt = "experiment-0-fixed-salt-not-a-secret-32+"

// ─── Bellek toplayıcısı ───────────────────────────────────────────────────────

// memorySink, yayınlanan Kafka mesajlarını bellekte toplar ve çözer.
//
// `event.Sink` arayüzünü uygular; `run.Runner` onu gerçek üreticiden ayırt
// edemez. `run_test.go`'daki aynı desendir.
type memorySink struct {
	records []htswire.Record
	truths  []htswire.GroundTruth
}

func (s *memorySink) Publish(_ context.Context, messages ...kafka.Message) error {
	for _, m := range messages {
		switch m.Topic {
		case kafka.TopicRecords:
			rec, err := htswire.DecodeRecord(m.Value)
			if err != nil {
				return fmt.Errorf("deney: kayıt çözümlenemedi: %w", err)
			}
			s.records = append(s.records, rec)
		case kafka.TopicGroundTruth:
			gt, err := htswire.DecodeGroundTruth(m.Value)
			if err != nil {
				return fmt.Errorf("deney: ground truth çözümlenemedi: %w", err)
			}
			s.truths = append(s.truths, gt)
		}
	}
	return nil
}

// ─── Koşu çıktısı ─────────────────────────────────────────────────────────────

// eventRow, bir HTS kaydı ile onun ground truth'unun birleşimidir.
//
// Deney her ikisini de görür; analiz motoru yalnızca kayıt tarafını görür ve
// bu ayrım kodda korunur — `core.Estimate` çağrılarına yalnızca `CellID` ve
// `TAValue` geçirilir.
type eventRow struct {
	EventID      uuid.UUID
	Time         time.Time
	PseudoMSISDN string
	CellID       uuid.UUID
	TAValue      *int

	// ── yalnızca ölçüm için (motora verilmez) ──
	AgentID      int
	TruthENU     geo.Point
	TruthWGS     geo.WGS84
	Covered      bool
	InjectedRule *int
	PartitionKey string
}

// TAOrMinusOne, gözlem demetinin karşılaştırılabilir TA bileşenidir.
func (e eventRow) TAOrMinusOne() int {
	if e.TAValue == nil {
		return -1
	}
	return *e.TAValue
}

// observation, kütle üretimini belirleyen demettir.
//
// `core.Estimate` yalnızca bu üç alana bakar (Technology koşu boyunca sabit).
// İki olayın "aynı bilgi" taşıyıp taşımadığının kod düzeyindeki tanımı budur:
// aynı demet → bit düzeyinde aynı kütle haritası.
type observation struct {
	CellID  uuid.UUID
	TAValue int // -1 = TA yok
}

func (e eventRow) observation() observation {
	return observation{CellID: e.CellID, TAValue: e.TAOrMinusOne()}
}

// world, tek bir deney koşusunun tüm çıktısıdır.
type world struct {
	Scenario  *config.Scenario
	RunID     uuid.UUID
	Seed      int64
	Inventory *inventory.Inventory
	Analysis  *params.Inventory
	Projector *geo.Projector

	// Field ve siteOf, gölgeleme bağımlılığının DOĞRUDAN ölçümü içindir:
	// aynı alan aynı tohumla yeniden kurulur, böylece iki olayın gerçekten
	// aynı S ve LOS değerini görüp görmediği çıkarımla değil, hesapla
	// belirlenir.
	Field  *radio.ShadowingField
	siteOf map[uuid.UUID]radio.Source // cell_id → sitenin gölgeleme kaynağı

	Events []eventRow
	Stats  run.Stats
}

// staticSource, envanteri Redis'e gitmeden analiz tarafına verir.
type staticSource struct{ cells []redis.CellParams }

func (s staticSource) ScanCells(context.Context, uuid.UUID) ([]redis.CellParams, error) {
	return s.cells, nil
}

// buildWorld, verilen senaryo ve tohumla simülatörü uçtan uca koşturur.
//
// Değiştirilen tek şey ölçek (ajan sayısı, gün sayısı) ve tohumdur; fizik,
// profiller, olay yoğunluğu ve enjeksiyon oranı config dosyasından gelir.
func buildWorld(t testing.TB, configPath string, seed int64, agents, days int) *world {
	t.Helper()

	scn, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("senaryo yüklenemedi (%s): %v", configPath, err)
	}
	// Ölçek küçültme: 30 gün × 1000 ajan bir deney döngüsü için gereksiz
	// büyüktür. Fizik ve olay yoğunluğu (λ = 10 olay/ajan/gün) değişmez.
	scn.Run.Seed = seed
	scn.Simulation.Agents = agents
	scn.Simulation.DurationDays = days
	if err := scn.Validate(); err != nil {
		t.Fatalf("ölçek küçültme sonrası config geçersiz: %v", err)
	}

	runID := uuid.NewSHA1(uuid.NameSpaceOID,
		[]byte(fmt.Sprintf("experiment-0:%s:%d:%d:%d", configPath, seed, agents, days)))

	projector, err := geo.NewProjector(scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("NewProjector: %v", err)
	}
	inv, err := inventory.Build(runID, scn, projector)
	if err != nil {
		t.Fatalf("inventory.Build: %v", err)
	}
	pseudo, err := event.NewPseudonymizer([]byte(experimentSalt))
	if err != nil {
		t.Fatalf("NewPseudonymizer: %v", err)
	}

	sink := &memorySink{}
	runner, err := run.New(run.Config{
		RunID:         runID,
		Scenario:      scn,
		Inventory:     inv,
		Projector:     projector,
		Pseudonymizer: pseudo,
		Sink:          sink,
		RunStart:      time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), // pazartesi
		Logger:        slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	if err != nil {
		t.Fatalf("run.New: %v", err)
	}

	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("koşu: %v", err)
	}

	return &world{
		Scenario:  scn,
		RunID:     runID,
		Seed:      seed,
		Inventory: inv,
		Analysis:  analysisInventory(t, inv, scn, projector),
		Projector: projector,
		Field:     shadowingField(t, scn),
		siteOf:    shadowingSources(t, inv, scn),
		Events:    joinEvents(t, sink, projector),
		Stats:     stats,
	}
}

// analysisInventory, simülatör envanterini analiz görünümüne çevirir.
//
// Üretimde bu dönüşüm Redis üzerinden olur (`storage/redis/bulk.go` yazar,
// `params.Load` okur). Deney aynı ara tipi (`redis.CellParams`) kullanır,
// böylece analiz tarafı üretimdekiyle **aynı** yoldan kurulur.
func analysisInventory(t testing.TB, inv *inventory.Inventory,
	scn *config.Scenario, _ *geo.Projector) *params.Inventory {
	t.Helper()

	raw := make([]redis.CellParams, 0, len(inv.Cells))
	for _, c := range inv.Cells {
		raw = append(raw, redis.CellParams{
			CellID: c.ID, SiteID: c.SiteID,
			Azimuth: c.Azimuth, BeamWidth: c.BeamWidth, FreqMHz: c.FreqMHz,
			EIRPdBm: c.EIRPdBm, AntHeightM: c.AntHeightM, TiltDeg: c.TiltDeg,
			RMaxM: c.RMaxM, Morphology: string(c.Morphology), ModelType: string(c.ModelType),
			Lat: c.Location.Lat, Lon: c.Location.Lon,
		})
	}

	out, err := params.Load(context.Background(), staticSource{raw}, inv.RunID,
		scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("params.Load: %v", err)
	}
	return out
}

// shadowingField, koşunun gölgeleme alanını yeniden kurar.
//
// `run.New` de aynı iki girdiden kurar (`run.go:150`): tohum ve h_UT. Alan
// konumun saf fonksiyonu olduğu için yeniden kurulan alan, koşuda kullanılanla
// **birebir aynıdır** — bu, gölgeleme bağımlılığını çıkarımla değil hesapla
// ölçmeyi mümkün kılar.
func shadowingField(t testing.TB, scn *config.Scenario) *radio.ShadowingField {
	t.Helper()
	field, err := radio.NewShadowingField(scn.Run.Seed, rf.UTHeightM)
	if err != nil {
		t.Fatalf("NewShadowingField: %v", err)
	}
	return field
}

// shadowingSources, hücre kimliğinden sitenin gölgeleme kaynağına eşleme kurar.
//
// Anahtar `radio.AxialKey(q, r)`'dir — ADR-35 gereği run_id'den bağımsız;
// `run.buildNetwork` de aynısını kullanır.
func shadowingSources(t testing.TB, inv *inventory.Inventory,
	scn *config.Scenario) map[uuid.UUID]radio.Source {
	t.Helper()

	model, err := rf.ModelFor(scn.Profile.PropagationModel)
	if err != nil {
		t.Fatalf("rf.ModelFor: %v", err)
	}
	bySite := make(map[uuid.UUID]radio.Source, len(inv.Layout.Sites))
	for _, s := range inv.Layout.Sites {
		bySite[s.ID] = radio.Source{Key: radio.AxialKey(s.Axial.Q, s.Axial.R), ENU: s.ENU, Model: model}
	}

	out := make(map[uuid.UUID]radio.Source, len(inv.Cells))
	for _, c := range inv.Cells {
		src, ok := bySite[c.SiteID]
		if !ok {
			t.Fatalf("hücre %s'in sitesi yerleşimde yok", c.ID)
		}
		out[c.ID] = src
	}
	return out
}

// joinEvents, kayıtları ground truth'larıyla `event_id` üzerinden eşler.
//
// Eşleşmeyen kayıt olamaz (ADR-01); olursa deney durur — sessiz bir veri
// kaybıyla ölçüm yapmak sonucu geçersiz kılardı.
func joinEvents(t testing.TB, sink *memorySink, projector *geo.Projector) []eventRow {
	t.Helper()

	truths := make(map[uuid.UUID]htswire.GroundTruth, len(sink.truths))
	for _, g := range sink.truths {
		truths[g.EventID] = g
	}

	out := make([]eventRow, 0, len(sink.records))
	for _, r := range sink.records {
		g, ok := truths[r.EventID]
		if !ok {
			t.Fatalf("kayıt %s için ground truth yok (ADR-01 ihlali)", r.EventID)
		}
		wgs := geo.WGS84{Lat: g.Lat, Lon: g.Lon}
		out = append(out, eventRow{
			EventID: r.EventID, Time: r.Time, PseudoMSISDN: r.PseudoMSISDN,
			CellID: r.CellID, TAValue: r.TAValue,
			AgentID: g.AgentID, TruthENU: projector.Forward(wgs), TruthWGS: wgs,
			Covered: g.Covered, InjectedRule: g.InjectedRule, PartitionKey: g.PartitionKey,
		})
	}

	// Kanonik sıra: abone, sonra zaman, sonra olay kimliği. Kayan nokta
	// toplamları ve pencere dilimlemesi sıraya duyarlıdır (K10).
	sort.Slice(out, func(i, j int) bool {
		if out[i].PseudoMSISDN != out[j].PseudoMSISDN {
			return out[i].PseudoMSISDN < out[j].PseudoMSISDN
		}
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].EventID.String() < out[j].EventID.String()
	})
	return out
}

// bySubscriber, olayları abone takma adına göre gruplar.
//
// # Neden pseudo_msisdn
//
//	agent_id       ground_truth'ta — analiz göremez, K6 kör testini deler
//	event_id       tekil olay kimliği — gruplama anahtarı DEĞİLDİR
//	pseudo_imei    enjeksiyon kural 5 onu değiştirir
//	pseudo_msisdn  hts_records'ta, ajan başına sabit, Kafka partition anahtarı
//
// Deney ground truth'u görebilse de gruplamayı **analizin görebileceği**
// alanla yapar: ölçülen şey, üretimde kurulabilecek gruplamadır.
func (w *world) bySubscriber() map[string][]eventRow {
	out := make(map[string][]eventRow)
	for _, e := range w.Events {
		out[e.PseudoMSISDN] = append(out[e.PseudoMSISDN], e)
	}
	return out
}

// subscribers, aboneleri deterministik sırada döndürür.
func (w *world) subscribers() []string {
	groups := w.bySubscriber()
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestHarness_Smoke, koşum aracının gerçekten olay ürettiğini doğrular.
//
// Deneyin kendisi değil, deneyin ön koşuludur: sıfır olayla ölçülen her şey
// anlamsız olurdu.
func TestHarness_Smoke(t *testing.T) {
	w := buildWorld(t, "../../configs/urban_ta.yaml", 42, 40, 5)

	t.Logf("koşu: %d olay · %d kayıt · %d abone · %d hücre · %d site · süre %s",
		w.Stats.Events, len(w.Events), len(w.subscribers()),
		w.Inventory.CellCount(), w.Inventory.SiteCount(), w.Stats.Duration.Round(time.Millisecond))
	t.Logf("kapsama dışı %d · enjekte %d", w.Stats.Uncovered, w.Stats.Injected)

	if len(w.Events) == 0 {
		t.Fatal("hiç kayıt üretilmedi")
	}
	if len(w.subscribers()) == 0 {
		t.Fatal("hiç abone yok")
	}

	// Olay/ajan/gün yoğunluğu λ = 10 hedefine yakın olmalı; sapma, ölçek
	// küçültmenin fiziği bozmadığının kontrolüdür.
	perAgentDay := float64(w.Stats.Events) / float64(40*5)
	t.Logf("olay/ajan/gün = %.2f (hedef λ = %.1f)", perAgentDay, event.DailyEventTarget)
	if perAgentDay < 5 || perAgentDay > 15 {
		t.Errorf("olay yoğunluğu beklenen aralıkta değil: %.2f", perAgentDay)
	}
}

// assertZeroSubscriberLeakage, uçtan uca simülasyon çıktısında kalibrasyon ('C')
// ve doğrulama ('V') abone kümelerinin tamamen ayrık olduğunu doğrular:
// C_agents ∩ V_agents = ∅ ve C_subscribers ∩ V_subscribers = ∅.
func (w *world) assertZeroSubscriberLeakage(t testing.TB) (cAgentCount, vAgentCount int) {
	t.Helper()

	cAgents := make(map[int]struct{})
	vAgents := make(map[int]struct{})
	cSubs := make(map[string]struct{})
	vSubs := make(map[string]struct{})

	for _, e := range w.Events {
		switch e.PartitionKey {
		case "C":
			cAgents[e.AgentID] = struct{}{}
			cSubs[e.PseudoMSISDN] = struct{}{}
		case "V":
			vAgents[e.AgentID] = struct{}{}
			vSubs[e.PseudoMSISDN] = struct{}{}
		default:
			t.Fatalf("olay %s: tanımsız partition_key %q", e.EventID, e.PartitionKey)
		}
	}

	for id := range cAgents {
		if _, leaked := vAgents[id]; leaked {
			t.Fatalf("SIZINTI (C_agents ∩ V_agents ≠ ∅): agent_id=%d hem C hem V kümesinde!", id)
		}
	}
	for sub := range cSubs {
		if _, leaked := vSubs[sub]; leaked {
			t.Fatalf("SIZINTI (C_subs ∩ V_subs ≠ ∅): pseudo_msisdn=%s hem C hem V kümesinde!", sub)
		}
	}
	return len(cAgents), len(vAgents)
}

// TestHarness_SubscriberSplitNoLeakage, gerçek simülatör koşusunda (çoklu gün,
// abone başına ~100 olay) C_agents ∩ V_agents = ∅ kabul kriterini kanıtlar.
func TestHarness_SubscriberSplitNoLeakage(t *testing.T) {
	// 50 abone × 10 gün ≈ abone başına ~100 olay (~5.000 toplam olay).
	w := buildWorld(t, "../../configs/urban_ta.yaml", 42, 50, 10)
	cAgents, vAgents := w.assertZeroSubscriberLeakage(t)
	if cAgents == 0 || vAgents == 0 {
		t.Fatalf("boş küme oluştu: |C_agents|=%d, |V_agents|=%d", cAgents, vAgents)
	}

	// Her abonenin tüm olaylarının tek bir bölüm anahtarına sahip olduğunu doğrula.
	maxEventsForSingleAgent := 0
	for sub, evts := range w.bySubscriber() {
		if len(evts) > maxEventsForSingleAgent {
			maxEventsForSingleAgent = len(evts)
		}
		firstPart := evts[0].PartitionKey
		for _, e := range evts[1:] {
			if e.PartitionKey != firstPart {
				t.Fatalf("abone %s (agent %d): olay %s bölümü %s != %s",
					sub, e.AgentID, e.EventID, e.PartitionKey, firstPart)
			}
		}
	}

	t.Logf("KABUL KRİTERİ DOĞRULANDI: C_agents ∩ V_agents = ∅ · |C_agents|=%d |V_agents|=%d · "+
		"toplam_olay=%d · maks_olay/abone=%d",
		cAgents, vAgents, len(w.Events), maxEventsForSingleAgent)
}
