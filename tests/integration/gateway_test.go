// KT9 — API Gateway kabul testi (S7, ADR-33/1).
//
// ADR-33 KT9'u yedi ölçülebilir maddeye bağladı; bu dosya onları sınar.
// Yeni eşik icat edilmez: hepsi ADR-13'ün zaten karara bağladığı kısıtlardır.
package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/gateway/audit"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/gateway/query"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/gateway/rest"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/inventory"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// envGatewayDSN, gateway'in KENDİ rolüyle bağlanacağı DSN'dir.
//
// Testin `hts_admin` ile koşması KT9.7'yi anlamsız kılardı: kör testin
// gateway'e kadar uzadığını kanıtlamak, gateway'in rolüyle denemeyi gerektirir.
const envGatewayDSN = "HTS_TEST_GATEWAY_DSN"

// gatewayFixture, testin ihtiyaç duyduğu ortamdır.
type gatewayFixture struct {
	srv *httptest.Server
	// db, gateway'in KENDİ rolüdür (svc_gateway).
	db *pgxpool.Pool
	// auditDB, denetim izini DOĞRULAMAK için ayrı bir bağlantıdır.
	//
	// svc_gateway `audit_log`'a INSERT eder ama SELECT **edemez** — denetlenen
	// taraf denetim kaydını okuyamamalıdır (en az yetki). Testin doğrulayıcı
	// rolü ayrı bir kimlikle bağlanır; bu ayrım tasarımın kanıtıdır, engeli
	// değil.
	auditDB *pgxpool.Pool
	runID   uuid.UUID
	subject string
}

// setupGateway, gateway'i svc_gateway rolüyle ayağa kaldırır ve içinde veri
// bulunan bir koşu seçer.
func setupGateway(t *testing.T) gatewayFixture {
	t.Helper()

	dsn := os.Getenv(envGatewayDSN)
	if dsn == "" {
		t.Skipf("gateway testi atlandı: %s tanımlı değil", envGatewayDSN)
	}

	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("svc_gateway bağlantısı: %v", err)
	}
	t.Cleanup(db.Close)

	// Koşu testin KENDİSİ tarafından oluşturulur (Faz 3.6). Eskiden test
	// DB'sinde zaten bulunan "en çok bulgusu olan koşu" seçiliyordu; o
	// koşular integrity testlerinin TEMİZLENMEMİŞ artıklarıydı. Artıklar
	// silinince KT9.1/3–7 "bulgu içeren koşu yok" diyerek SKIP oldu — yani
	// testlerin geçmesi bir sızıntıya bağlıydı.
	runID, subject := seedGatewayRun(t)

	svc, err := query.New(db)
	if err != nil {
		t.Fatalf("query.New: %v", err)
	}
	auditor, err := audit.New(db, nil)
	if err != nil {
		t.Fatalf("audit.New: %v", err)
	}
	handler, err := rest.New(rest.Config{Service: svc, Auditor: auditor})
	if err != nil {
		t.Fatalf("rest.New: %v", err)
	}

	srv := httptest.NewServer(handler.Routes())
	t.Cleanup(srv.Close)

	// Denetim izini okuyacak ayrı bağlantı (bkz. gatewayFixture.auditDB).
	var auditDB *pgxpool.Pool
	if adminDSN := os.Getenv(envPGDSN); adminDSN != "" {
		if pool, err := pgxpool.New(ctx, adminDSN); err == nil {
			auditDB = pool
			t.Cleanup(pool.Close)
		}
	}

	return gatewayFixture{srv: srv, db: db, auditDB: auditDB, runID: runID, subject: subject}
}

// seedGatewayRun, KT9.1/3–7 için küçük, kendine ait bir koşu yazar ve
// yalnız bu run_id'yi hedefleyen temizliği OLUŞTURMADAN ÖNCE kaydeder.
//
//   - Hücreler gerçek envanterden gelir (smoke.yaml, inventory.Build +
//     Store.Persist): KT9.3 geçerli GeoJSON'u, KT9.4 bbox daraltmasını
//     gerçek hücre konumları üzerinde sınar.
//   - İki hücreye HTS kaydı yazılır: biri k=5 eşiğinin ÜSTÜNDE (k+1 abone),
//     biri ALTINDA (2 abone). KT9.5 böylece hem döndürülen hem bastırılan
//     hücreyi görür; boş yanıtla "k-anonimlik tuttu" denmez.
//   - Eşiğin altındaki hücrenin kayıtlarına kural 2 bulgusu yazılır:
//     KT9.3/KT9.7'nin `findings?rule_id=2` isteği boş olmayan veri döndürür.
func seedGatewayRun(t *testing.T) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	pool, rdb := requireInfra(t)
	admin := adminPool(t)

	scn, err := config.Load(configsDir + "/smoke.yaml")
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	proj, err := geo.NewProjector(scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("NewProjector: %v", err)
	}

	runID := uuid.New()
	t.Cleanup(func() {
		purgeRunEverywhere(t, admin, runID)
		assertRunPurged(t, admin, runID)
		if _, err := rdb.DeleteRunKeys(context.Background(), runID); err != nil {
			t.Errorf("temizlik (redis %s): %v", runID, err)
		}
	})

	inv, err := inventory.Build(runID, scn, proj)
	if err != nil {
		t.Fatalf("inventory.Build: %v", err)
	}
	if err := (inventory.Store{DB: pool, Cache: rdb}).Persist(ctx, inv, scn, postgres.GitSHA()); err != nil {
		t.Fatalf("envanter yazılamadı: %v", err)
	}

	var cells []string
	rows, err := admin.Query(ctx,
		`SELECT cell_id::text FROM cells WHERE run_id = $1::uuid ORDER BY cell_id LIMIT 2`, runID.String())
	if err != nil {
		t.Fatalf("hücre okunamadı: %v", err)
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cells = append(cells, c)
	}
	rows.Close()
	if len(cells) != 2 {
		t.Fatalf("fikstür için 2 hücre gerekiyordu, %d bulundu", len(cells))
	}

	// (hücre, abone) çiftleri: hücre 0'da k+1, hücre 1'de 2 farklı abone.
	var ids, subs, cellIDs []string
	var times []time.Time
	base := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	add := func(cell string, nSubs int) {
		for i := 0; i < nSubs; i++ {
			n := len(ids)
			ids = append(ids, uuid.NewSHA1(uuid.NameSpaceOID,
				[]byte(fmt.Sprintf("kt9-gw-%s-%d", runID, n))).String())
			subs = append(subs, fmt.Sprintf("kt9-gw-sub-%d", i))
			cellIDs = append(cellIDs, cell)
			times = append(times, base.Add(time.Duration(n)*time.Minute))
		}
	}
	add(cells[0], query.KAnonymity+1)
	add(cells[1], 2)
	below := len(ids) - 2

	if _, err := admin.Exec(ctx, `
        INSERT INTO hts_records (run_id, event_id, time, pseudo_msisdn, event_type, cell_id, scenario)
        SELECT $1::uuid, e.id::uuid, e.t, e.sub, 'MOC', e.cell::uuid, 'A'
        FROM unnest($2::text[], $3::timestamptz[], $4::text[], $5::text[]) AS e(id, t, sub, cell)`,
		runID.String(), ids, times, subs, cellIDs); err != nil {
		t.Fatalf("fikstür HTS kayıtları eklenemedi: %v", err)
	}
	if _, err := admin.Exec(ctx, `
        INSERT INTO integrity_findings
            (run_id, event_id, time, rule_id, rule_name, margin, evidence, scenario, detected_in)
        SELECT $1::uuid, e.id::uuid, e.t, 2, 'imkânsız hız', 1.0,
               '{"v": 1, "rule": 2, "fixture": "kt9-gateway"}'::jsonb, 'A', 'batch'
        FROM unnest($2::text[], $3::timestamptz[]) AS e(id, t)`,
		runID.String(), ids[below:], times[below:]); err != nil {
		t.Fatalf("fikstür bulguları eklenemedi: %v", err)
	}
	return runID, subs[0]
}

// get, bir uca istek atar ve durum kodu + gövdeyi döndürür.
func (f gatewayFixture) get(t *testing.T, path string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(f.srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

// ─── KT9.1 — zorunlu süzgeç ───────────────────────────────────────────────────

// TestKT9_1_RunIDRequired, ADR-13'ün "görselleştirme daima filtrelidir"
// kuralını sınar.
func TestKT9_1_RunIDRequired(t *testing.T) {
	f := setupGateway(t)

	for _, path := range []string{
		"/api/v1/cells",
		"/api/v1/estimates?subscriber=x",
		"/api/v1/findings",
		"/api/v1/metrics",
		"/api/v1/integrity-metrics",
		"/api/v1/aggregate/cell-activity",
	} {
		t.Run(path, func(t *testing.T) {
			status, body := f.get(t, path)
			if status != http.StatusBadRequest {
				t.Errorf("HTTP %d, beklenen 400 (%s)", status, body)
			}
			if !strings.Contains(string(body), "run_id") {
				t.Errorf("hata mesajı run_id'yi işaret etmeli: %s", body)
			}
		})
	}

	// Tahmin ucunda abone de zorunludur (ADR-13: tek abone, tek aralık).
	status, body := f.get(t, "/api/v1/estimates?run_id="+f.runID.String())
	if status != http.StatusBadRequest || !strings.Contains(string(body), "subscriber") {
		t.Errorf("abonesiz estimates 400 vermeli: HTTP %d %s", status, body)
	}
}

// ─── KT9.2 — 500 geometri sınırı ──────────────────────────────────────────────

// geometryLimitFixture, KT9.2 için KENDİ koşusunu ve bulgularını kurar.
//
// # Neden kendi fikstürü (Faz 2.4)
//
// Test eskiden `setupGateway`'in seçtiği "en çok bulgusu olan koşu"ya
// dayanıyordu ve o koşunun 500'den fazla bulgu taşıdığını VARSAYIYORDU. Bu,
// geliştirme veritabanının o anki içeriğine bağlı bir varsayımdı: temiz
// `hts_kga_test` veritabanında en zengin koşu 11 bulgu taşıyor, dolayısıyla
// gateway doğru biçimde 200 döndürüyor ve test "ürün bozuk" diye yanlış alarm
// veriyordu (Faz 2.3'te ölçüldü).
//
// Artık test sınırı kendi kurduğu veriyle sınıyor: üretim verisine bağımlı
// değil, tekrarlanabilir ve sınırın **iki yanını** da ölçüyor.
//
// Yazma `hts_admin` (HTS_TEST_PG_DSN) ile yapılır; `svc_gateway` yalnızca
// SELECT yetkisine sahiptir ve öyle kalmalıdır. Okuma yine gateway'in kendi
// rolüyle yapılır.
func geometryLimitFixture(t *testing.T, findings int) gatewayFixture {
	t.Helper()

	gwDSN := os.Getenv(envGatewayDSN)
	if gwDSN == "" {
		t.Skipf("gateway testi atlandı: %s tanımlı değil", envGatewayDSN)
	}
	adminDSN := os.Getenv(envPGDSN)
	if adminDSN == "" {
		t.Skipf("KT9.2 fikstürü atlandı: %s tanımlı değil (bulgu yazımı için gerekli)", envPGDSN)
	}

	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatalf("hts_admin bağlantısı: %v", err)
	}
	t.Cleanup(admin.Close)

	runID := uuid.New()
	if _, err := admin.Exec(ctx, `
        INSERT INTO run_config (run_id, scenario, morphology, seed, git_sha, config_yaml)
        VALUES ($1::uuid, 'A', 'urban', 42, 'kt9-2-fixture', '{}'::jsonb)`,
		runID.String()); err != nil {
		t.Fatalf("fikstür koşusu eklenemedi: %v", err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Yalnızca bu testin kendi run_id'si silinir.
		if _, err := admin.Exec(c,
			`DELETE FROM integrity_findings WHERE run_id = $1::uuid`, runID.String()); err != nil {
			t.Errorf("temizlik (integrity_findings): %v", err)
		}
		if _, err := admin.Exec(c,
			`DELETE FROM hts_records WHERE run_id = $1::uuid`, runID.String()); err != nil {
			t.Errorf("temizlik (hts_records): %v", err)
		}
		if _, err := admin.Exec(c,
			`DELETE FROM run_config WHERE run_id = $1::uuid`, runID.String()); err != nil {
			t.Errorf("temizlik (run_config): %v", err)
		}
	})

	// `findings` adet sentetik bulgu ve her birine eşlik eden bir HTS kaydı.
	//
	// HTS kaydı ZORUNLUDUR: `Findings` sorgusu
	// `JOIN hts_records ON (run_id, event_id)` ile INNER JOIN yapar — bulgu
	// her zaman bir kayda ait olduğu için. Yalnızca `integrity_findings`
	// yazan bir fikstür sıfır satır döndürür ve test sınırı hiç sınamamış
	// olurdu.
	//
	// `cells` satırı YAZILMAZ: hücre yoksa `LEFT JOIN cells` NULL verir ve
	// bulgular `geometry: null` ile döner (kural 1'in gerçek davranışı,
	// RFC 7946 bunu destekler). KT9.2'nin sınadığı şey SAYI sınırıdır,
	// geometrinin şekli değil.
	//
	// Bulgular dakika aralıklarına yayılır ki zaman süzgeciyle daraltma
	// ölçülebilsin. `integrity_findings_uniq` (run_id, event_id, rule_id)
	// yüzünden her bulguya ayrı bir event_id verilir.
	base := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	ids := make([]string, findings)
	times := make([]time.Time, findings)
	cellID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("kt9-2-missing-cell")).String()
	for i := 0; i < findings; i++ {
		ids[i] = uuid.NewSHA1(uuid.NameSpaceOID,
			[]byte(fmt.Sprintf("kt9-2-%s-%d", runID, i))).String()
		times[i] = base.Add(time.Duration(i) * time.Minute)
	}

	recTag, err := admin.Exec(ctx, `
        INSERT INTO hts_records
            (run_id, event_id, time, pseudo_msisdn, event_type, cell_id, scenario)
        SELECT $1::uuid, e.id::uuid, e.t, 'kt9-2-sub', 'MOC', $4::uuid, 'A'
        FROM unnest($2::text[], $3::timestamptz[]) AS e(id, t)`,
		runID.String(), ids, times, cellID)
	if err != nil {
		t.Fatalf("fikstür HTS kayıtları eklenemedi: %v", err)
	}
	if recTag.RowsAffected() != int64(findings) {
		t.Fatalf("fikstür %d HTS kaydı yazdı, %d beklenirdi", recTag.RowsAffected(), findings)
	}

	tag, err := admin.Exec(ctx, `
        INSERT INTO integrity_findings
            (run_id, event_id, time, rule_id, rule_name, margin, evidence, scenario, detected_in)
        SELECT $1::uuid, e.id::uuid, e.t, 1, 'envanter tutarsızlığı', 1.0,
               '{"v": 1, "rule": 1, "fixture": "kt9-2"}'::jsonb, 'A', 'stream'
        FROM unnest($2::text[], $3::timestamptz[]) AS e(id, t)`,
		runID.String(), ids, times)
	if err != nil {
		t.Fatalf("fikstür bulguları eklenemedi: %v", err)
	}
	if tag.RowsAffected() != int64(findings) {
		t.Fatalf("fikstür %d bulgu yazdı, %d beklenirdi", tag.RowsAffected(), findings)
	}

	// Fikstürün sorgunun gördüğü şekliyle gerçekten `findings` satır
	// ürettiğini doğrula: aksi hâlde test, sınırı sınadığını sanırken boş
	// sonuç ölçerdi (Faz 2.4'te bu tam olarak başımıza geldi).
	var joined int
	if err := admin.QueryRow(ctx, `
        SELECT count(*) FROM integrity_findings f
          JOIN hts_records h ON h.run_id = f.run_id AND h.event_id = f.event_id
         WHERE f.run_id = $1::uuid AND f.suppressed_by IS NULL`,
		runID.String()).Scan(&joined); err != nil {
		t.Fatalf("fikstür doğrulaması: %v", err)
	}
	if joined != findings {
		t.Fatalf("fikstür sorgunun göreceği %d satır üretti, %d beklenirdi", joined, findings)
	}

	// Gateway KENDİ rolüyle bağlanır (KT9.7'nin anlamı buna bağlı).
	db, err := pgxpool.New(ctx, gwDSN)
	if err != nil {
		t.Fatalf("svc_gateway bağlantısı: %v", err)
	}
	t.Cleanup(db.Close)

	svc, err := query.New(db)
	if err != nil {
		t.Fatalf("query.New: %v", err)
	}
	auditor, err := audit.New(db, nil)
	if err != nil {
		t.Fatalf("audit.New: %v", err)
	}
	handler, err := rest.New(rest.Config{Service: svc, Auditor: auditor})
	if err != nil {
		t.Fatalf("rest.New: %v", err)
	}
	srv := httptest.NewServer(handler.Routes())
	t.Cleanup(srv.Close)

	return gatewayFixture{srv: srv, db: db, auditDB: admin, runID: runID}
}

// TestKT9_2_GeometryLimit, ADR-13'ün üst sınırının **reddederek**
// uygulandığını sınar.
//
// Sessizce kırpmak, kullanıcıya eksik bir haritayı tam sanmasına yol açardı;
// ADR-13 açıkça "aşılırsa 400 + açıklama" diyor ve açıklama nasıl
// daraltılacağını söylemelidir.
//
// Sınırın İKİ YANI da ölçülür: tam sınırda (500) istek kabul edilmeli, bir
// fazlasında (501) reddedilmeli. Yalnızca "büyük sayı reddedildi" demek,
// sınırın yerini değil varlığını kanıtlardı.
func TestKT9_2_GeometryLimit(t *testing.T) {
	t.Run("sınır aşıldı (501) → 400 + açıklama", func(t *testing.T) {
		f := geometryLimitFixture(t, query.MaxGeometries+1)

		status, body := f.get(t, "/api/v1/findings?run_id="+f.runID.String())
		if status != http.StatusBadRequest {
			t.Fatalf("sınır aşımı 400 vermeliydi: HTTP %d (gövde %d bayt)", status, len(body))
		}

		msg := string(body)
		for _, want := range []string{
			strconv.Itoa(query.MaxGeometries),     // üst sınır
			strconv.Itoa(query.MaxGeometries + 1), // istenen sayı
			"ADR-13",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("açıklama %q içermeli: %s", want, msg)
			}
		}
		// Açıklama eyleme dönüştürülebilir olmalı.
		if !strings.Contains(msg, "rule_id") && !strings.Contains(msg, "zaman") {
			t.Errorf("açıklama nasıl daraltılacağını söylemeli: %s", msg)
		}
		// Reddedilen istek VERİ DÖNDÜRMEMELİ: kısmi harita sızmamalı.
		if strings.Contains(msg, "FeatureCollection") {
			t.Errorf("reddedilen istek geometri döndürdü — sessiz kırpma: %s", msg)
		}
	})

	t.Run("tam sınırda (500) → 200", func(t *testing.T) {
		f := geometryLimitFixture(t, query.MaxGeometries)

		status, body := f.get(t, "/api/v1/findings?run_id="+f.runID.String())
		if status != http.StatusOK {
			t.Fatalf("tam sınırda istek kabul edilmeliydi: HTTP %d (%s)", status, truncate(body))
		}
		if !strings.Contains(string(body), "FeatureCollection") {
			t.Errorf("200 yanıtı GeoJSON olmalı: %s", truncate(body))
		}
		// Yanıt TAM sınır kadar geometri taşımalı — ne eksik ne fazla.
		// Yalnızca "FeatureCollection var mı" demek BOŞ bir koleksiyonu da
		// geçirirdi ve test sınırı sınadığını sanırken hiçbir şey ölçmezdi.
		if n := strings.Count(string(body), `"type" : "Feature"`); n != query.MaxGeometries {
			t.Errorf("yanıt %d geometri taşıyor, tam %d beklenirdi", n, query.MaxGeometries)
		}
	})

	t.Run("süzgeçle daraltma sınırı aşmayı çözer", func(t *testing.T) {
		f := geometryLimitFixture(t, query.MaxGeometries+1)

		// Fikstür bulgularını dakika aralıklarına yaydığı için 100 dakikalık
		// bir pencere 100 bulgu seçer: ADR-13'ün önerdiği daraltma gerçekten
		// işe yarıyor mu?
		status, body := f.get(t,
			"/api/v1/findings?run_id="+f.runID.String()+
				"&from=2026-01-05T00:00:00Z&to=2026-01-05T01:40:00Z")
		if status != http.StatusOK {
			t.Fatalf("daraltılmış istek kabul edilmeliydi: HTTP %d (%s)", status, truncate(body))
		}
		if n := strings.Count(string(body), `"type" : "Feature"`); n == 0 || n > query.MaxGeometries {
			t.Errorf("daraltılmış yanıt %d geometri taşıyor (0 < n <= %d beklenirdi)",
				n, query.MaxGeometries)
		}
	})
}

// truncate, hata mesajlarında uzun GeoJSON gövdelerini kısaltır.
func truncate(body []byte) string {
	const max = 300
	if len(body) <= max {
		return string(body)
	}
	return string(body[:max]) + fmt.Sprintf("… (+%d bayt)", len(body)-max)
}

// ─── KT9.3 — GeoJSON geçerliliği ──────────────────────────────────────────────

// TestKT9_3_ValidGeoJSON, her geometri ucunun geçerli FeatureCollection
// döndürdüğünü sınar.
func TestKT9_3_ValidGeoJSON(t *testing.T) {
	f := setupGateway(t)

	paths := []string{
		"/api/v1/cells?run_id=" + f.runID.String(),
		"/api/v1/findings?run_id=" + f.runID.String() + "&rule_id=2",
		"/api/v1/estimates?run_id=" + f.runID.String() + "&subscriber=" + f.subject,
	}

	for _, path := range paths {
		t.Run(path[:strings.Index(path, "?")], func(t *testing.T) {
			status, body := f.get(t, path)
			if status != http.StatusOK {
				t.Fatalf("HTTP %d: %s", status, body)
			}

			var doc struct {
				Type     string `json:"type"`
				Features []struct {
					Type     string          `json:"type"`
					Geometry json.RawMessage `json:"geometry"`
				} `json:"features"`
			}
			if err := json.Unmarshal(body, &doc); err != nil {
				t.Fatalf("geçerli JSON değil: %v", err)
			}
			if doc.Type != "FeatureCollection" {
				t.Errorf("type = %q, beklenen FeatureCollection", doc.Type)
			}
			for i, feat := range doc.Features {
				if feat.Type != "Feature" {
					t.Errorf("features[%d].type = %q", i, feat.Type)
				}
			}
		})
	}
}

// ─── KT9.4 — viewport süzgeci ─────────────────────────────────────────────────

// TestKT9_4_BBoxNarrowsResult, bbox'ın ST_Intersects ile uygulandığını sınar.
func TestKT9_4_BBoxNarrowsResult(t *testing.T) {
	f := setupGateway(t)
	base := "/api/v1/cells?run_id=" + f.runID.String()

	status, body := f.get(t, base)
	if status != http.StatusOK {
		t.Fatalf("HTTP %d: %s", status, body)
	}
	full := countFeatures(t, body)
	if full == 0 {
		t.Skip("koşuda hücre yok")
	}

	// Koşunun merkezini bul ve çevresinde küçük bir kutu iste.
	var lon, lat float64
	if err := f.db.QueryRow(context.Background(), `
        SELECT ST_X(ST_Centroid(ST_Collect(location::geometry))),
               ST_Y(ST_Centroid(ST_Collect(location::geometry)))
          FROM cells WHERE run_id = $1`, f.runID).Scan(&lon, &lat); err != nil {
		t.Fatalf("merkez hesaplanamadı: %v", err)
	}

	const d = 0.01 // ~1 km
	narrow := fmt.Sprintf("%s&bbox=%f,%f,%f,%f", base, lon-d, lat-d, lon+d, lat+d)
	status, body = f.get(t, narrow)
	if status != http.StatusOK {
		t.Fatalf("bbox isteği HTTP %d: %s", status, body)
	}
	clipped := countFeatures(t, body)

	if clipped >= full {
		t.Errorf("bbox sonucu daraltmadı: %d → %d", full, clipped)
	}
	t.Logf("bbox süzgeci: %d → %d hücre", full, clipped)

	// Geçersiz bbox reddedilmeli.
	status, _ = f.get(t, base+"&bbox=1,2,3")
	if status != http.StatusBadRequest {
		t.Errorf("eksik bbox 400 vermeliydi: HTTP %d", status)
	}
}

// ─── KT9.5 — k-anonimlik ──────────────────────────────────────────────────────

// TestKT9_5_KAnonymity, aggregate uçta k=5 eşiğinin uygulandığını sınar
// (ADR-15, ADR-33/5).
func TestKT9_5_KAnonymity(t *testing.T) {
	f := setupGateway(t)

	status, body := f.get(t, "/api/v1/aggregate/cell-activity?run_id="+f.runID.String())
	if status != http.StatusOK {
		t.Fatalf("HTTP %d: %s", status, body)
	}

	var resp struct {
		FeatureCollection json.RawMessage `json:"feature_collection"`
		Count             int             `json:"count"`
		SuppressedCells   int             `json:"suppressed_cells"`
		K                 int             `json:"k"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("yanıt çözümlenemedi: %v — %s", err, body)
	}
	if resp.K != query.KAnonymity {
		t.Errorf("k = %d, beklenen %d", resp.K, query.KAnonymity)
	}

	// Döndürülen HER hücrenin abone sayısı k'nın üstünde olmalı — kuralın
	// gerçekten uygulandığının kanıtı.
	var coll struct {
		Features []struct {
			Properties struct {
				Subscribers int `json:"subscribers"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(resp.FeatureCollection, &coll); err != nil {
		t.Fatalf("koleksiyon çözümlenemedi: %v", err)
	}
	for i, feat := range coll.Features {
		if feat.Properties.Subscribers < query.KAnonymity {
			t.Errorf("features[%d]: %d abone < k=%d — k-anonimlik delinmiş",
				i, feat.Properties.Subscribers, query.KAnonymity)
		}
	}

	// Bastırma sessiz olmamalı.
	var belowK int64
	if err := f.db.QueryRow(context.Background(), `
        SELECT count(*) FROM (
            SELECT h.cell_id FROM hts_records h
              JOIN cells c ON c.run_id = h.run_id AND c.cell_id = h.cell_id
             WHERE h.run_id = $1
             GROUP BY h.cell_id
            HAVING count(DISTINCT h.pseudo_msisdn) < $2) x`,
		f.runID, query.KAnonymity).Scan(&belowK); err != nil {
		t.Fatalf("bastırılan sayımı: %v", err)
	}
	if int64(resp.SuppressedCells) != belowK {
		t.Errorf("suppressed_cells = %d, veritabanı %d diyor", resp.SuppressedCells, belowK)
	}
	t.Logf("k=%d · döndürülen %d hücre · bastırılan %d", resp.K, resp.Count, resp.SuppressedCells)
}

// ─── KT9.6 — denetim izi ──────────────────────────────────────────────────────

// TestKT9_6_AuditTrail, her API isteğinin audit_log'a yazıldığını sınar
// (ADR-15).
func TestKT9_6_AuditTrail(t *testing.T) {
	f := setupGateway(t)
	if f.auditDB == nil {
		t.Skipf("denetim doğrulaması atlandı: %s tanımlı değil", envPGDSN)
	}
	ctx := context.Background()

	// svc_gateway audit_log'u OKUYAMAZ — bu, en az yetkinin kanıtıdır.
	if err := f.db.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(new(int64)); err == nil {
		t.Error("gateway kendi denetim kaydını okuyabildi — en az yetki ihlali")
	}

	before := f.auditCount(t, ctx)

	if status, body := f.get(t, "/api/v1/cells?run_id="+f.runID.String()); status != http.StatusOK {
		t.Fatalf("HTTP %d: %s", status, body)
	}
	// Hatalı istek de iz bırakmalı: reddedilen erişim de bir erişim denemesidir.
	f.get(t, "/api/v1/cells")

	after := f.auditCount(t, ctx)
	if after < before+2 {
		t.Errorf("denetim satırı yazılmadı: %d → %d (en az +2 bekleniyordu)", before, after)
	}

	var principal string
	if err := f.auditDB.QueryRow(ctx, `
        SELECT principal FROM audit_log ORDER BY audit_id DESC LIMIT 1`).Scan(&principal); err != nil {
		t.Fatalf("son denetim satırı okunamadı: %v", err)
	}
	if principal != audit.Principal {
		t.Errorf("principal = %q, beklenen %q (ADR-15)", principal, audit.Principal)
	}
}

func (f gatewayFixture) auditCount(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	var n int64
	if err := f.auditDB.QueryRow(ctx,
		`SELECT count(*) FROM audit_log WHERE principal = $1`, audit.Principal).Scan(&n); err != nil {
		t.Fatalf("denetim sayımı: %v", err)
	}
	return n
}

// ─── KT9.7 — kör test API katmanına kadar uzar ────────────────────────────────

// TestKT9_7_BlindTestHoldsAtAPI, gateway'in ground_truth'u göremediğini sınar
// (ADR-33/2).
//
// Bu, K6'nın beşinci uygulama noktasıdır: yeni bir okuma yüzeyi açılırken
// altı sprintlik kör test yatırımı korunuyor mu?
func TestKT9_7_BlindTestHoldsAtAPI(t *testing.T) {
	f := setupGateway(t)
	ctx := context.Background()

	// Rol düzeyinde: svc_gateway ground_truth'a erişemez.
	var n int64
	err := f.db.QueryRow(ctx, `SELECT count(*) FROM ground_truth`).Scan(&n)
	if err == nil {
		t.Fatal("gateway ground_truth'u OKUYABİLDİ — kör test API katmanında delik (ADR-33/2)")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "permission denied") {
		t.Errorf("beklenen 'permission denied', gelen: %v", err)
	}
	t.Logf("kör test korunuyor: %v", err)

	// Yanıt düzeyinde: hiçbir uç enjeksiyon etiketi ya da gerçek konum
	// sızdırmamalı.
	paths := []string{
		"/api/v1/cells?run_id=" + f.runID.String(),
		"/api/v1/findings?run_id=" + f.runID.String() + "&rule_id=2",
		"/api/v1/integrity-metrics?run_id=" + f.runID.String(),
	}
	banned := []string{"injected_rule", "true_location", "agent_id", "partition_key"}

	for _, path := range paths {
		_, body := f.get(t, path)
		lower := strings.ToLower(string(body))
		for _, word := range banned {
			if strings.Contains(lower, word) {
				t.Errorf("%s yanıtında yasaklı alan %q var — kör test sızıntısı", path, word)
			}
		}
	}
}

// countFeatures, FeatureCollection'daki geometri sayısını döndürür.
func countFeatures(t *testing.T, body []byte) int {
	t.Helper()
	var doc struct {
		Features []json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("koleksiyon çözümlenemedi: %v", err)
	}
	return len(doc.Features)
}
