package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/runmeta"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/inventory"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// Koşu kökeninin UÇTAN UCA doğrulaması — Faz 2.5 Kontrol C.
//
// # Neden bu test gerekliydi
//
// `pilotgate_test.go` kapının karar mantığını sınıyor ama girdiyi **elle**
// kuruyor: `postgres.RunStatus` yapısını testin kendisi dolduruyor. Yani
// şu soru yanıtsız kalıyordu:
//
//	Üretim yazma yolu (cmd/simulator'ın çağırdığı fonksiyonlar) ile üretim
//	okuma yolu (RunStatusOf) birleştiğinde, kapının beklediği değerler
//	gerçekten oluşuyor mu?
//
// Elle kurulmuş bir fixture bu soruyu yanıtlamaz: yazma yolundaki bir alan
// adı değişikliği, bir JSON etiketi hatası veya eksik bir `SetRunProvenance`
// çağrısı testlerden geçerdi ve ilk gerçek pilot koşusunda ortaya çıkardı.
//
// Bu test zinciri gerçek fonksiyonlarla kurar:
//
//	runmeta.ConfigHashOf → SetRunProvenance ─┐
//	codeid.CaptureAuto   ───────────────────┤→ RunStatusOf → validatePilotRunCompatibility
//	inventory.CheckInventory → SetModelValidity ┘
//
// # Simülasyon BAŞLATILMAZ
//
// Ne ajan üretilir, ne Kafka'ya yayın yapılır, ne analiz koşar. Yalnızca
// `run_config` satırı ve köken alanları yazılır — yani pilotun ilk adımının
// **kayıt kısmı** sınanır, deneyin kendisi değil.
//
// İzole test veritabanında koşar (`HTS_TEST_PG_DSN`); geliştirme
// veritabanına dokunmaz ve kendi satırını siler.

const envLivePGDSN = "HTS_TEST_PG_DSN"

// liveTestPool, izole test veritabanına bağlanır.
func liveTestPool(t *testing.T) *postgres.Pool {
	t.Helper()
	dsn := os.Getenv(envLivePGDSN)
	if dsn == "" {
		t.Skipf("canlı köken testi atlandı: %s tanımlı değil "+
			"(make test-integration izole test DB'sini verir)", envLivePGDSN)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := postgres.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("test veritabanına bağlanılamadı: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// writeProvenancedRun, ÜRETİM yazma yolunu kullanarak köken bilgisi tam bir
// koşu kaydı oluşturur.
//
// `cmd/simulator/main.go`'nun koşu başında yaptığı üç şeyin aynısı:
// envanter/koşu kaydı, ADR-38 geçerlilik raporu, Faz 2.3 köken alanları.
func writeProvenancedRun(t *testing.T, pool *postgres.Pool, scn *config.Scenario) (uuid.UUID, codeid.Identity) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	runID := uuid.New()
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Yalnızca bu testin kendi run_id'si. Cells FK ile bağlı olduğundan
		// run_config silinince ON DELETE CASCADE ile gider.
		if err := pool.DeleteRun(c, runID); err != nil {
			t.Logf("temizlik (run %s): %v", runID, err)
		}
	})

	proj, err := geo.NewProjector(scn.Area.OriginLat, scn.Area.OriginLon)
	if err != nil {
		t.Fatalf("geo.NewProjector: %v", err)
	}
	inv, err := inventory.Build(runID, scn, proj)
	if err != nil {
		t.Fatalf("inventory.Build: %v", err)
	}

	// Kaynak kod kimliği koşu kaydından ÖNCE: git_sha'nın kanonik kaynağı
	// `codeID.GitHead`'dir (üretimdeki kuralın aynısı, Faz 2.5).
	codeID, err := codeid.CaptureAuto()
	if err != nil {
		t.Fatalf("codeid.CaptureAuto: %v", err)
	}

	configJSON, err := json.Marshal(scn)
	if err != nil {
		t.Fatalf("senaryo JSON'a çevrilemedi: %v", err)
	}
	if err := pool.InsertRun(ctx, postgres.RunRow{
		RunID:      runID,
		Scenario:   scn.Run.Scenario,
		Morphology: string(scn.Morphology),
		Seed:       scn.Run.Seed,
		GitSHA:     codeID.GitSHAOr(postgres.GitSHA()),
		ConfigJSON: configJSON,
	}); err != nil {
		t.Fatalf("InsertRun: %v", err)
	}

	// ADR-38 geçerlilik raporu — üretimdeki çağrının aynısı.
	validity, err := inventory.CheckInventory(inv.Cells, rf.UTHeightM)
	if err != nil {
		t.Fatalf("CheckInventory: %v", err)
	}
	if scn.Radio.StrictModelValidity && !validity.OK() {
		t.Fatalf("strict_model_validity=true iken geçerlilik ihlali: %s", validity.Summary())
	}
	if err := pool.SetModelValidity(ctx, runID, validity); err != nil {
		t.Fatalf("SetModelValidity: %v", err)
	}

	// Faz 2.3 köken alanları — üretimdeki çağrının aynısı.
	if err := pool.SetRunProvenance(ctx, runID, runmeta.ConfigHashOf(scn), codeID); err != nil {
		t.Fatalf("SetRunProvenance: %v", err)
	}

	// Koşunun tamamlanması: kapı yarım koşu kabul etmez.
	if err := pool.CompleteRun(ctx, runID, 0); err != nil {
		t.Fatalf("CompleteRun: %v", err)
	}
	return runID, codeID
}

// TestPilotGate_Live_AcceptsFreshlyRecordedRun, üretim yazma yolu ile
// kaydedilmiş bir koşunun kapıdan GEÇTİĞİNİ kanıtlar.
//
// Dört ana senaryo için ayrı ayrı: A/B/C/D config'leri farklı morfoloji,
// yayılım modeli ve TA ayarları taşıyor ve her biri kendi config_hash'ini
// üretiyor.
func TestPilotGate_Live_AcceptsFreshlyRecordedRun(t *testing.T) {
	pool := liveTestPool(t)

	for _, cfgPath := range []string{
		"../../configs/urban_ta.yaml",
		"../../configs/urban_no_ta.yaml",
		"../../configs/rural_ta.yaml",
		"../../configs/rural_no_ta.yaml",
	} {
		t.Run(cfgPath, func(t *testing.T) {
			scn, err := config.Load(cfgPath)
			if err != nil {
				t.Fatalf("config.Load: %v", err)
			}
			// Pilot ölçeği gereksiz: kapı envanter büyüklüğüne bakmaz.
			scn.Simulation.Agents = 10
			scn.Simulation.DurationDays = 1

			runID, codeID := writeProvenancedRun(t, pool, scn)

			// ÜRETİM okuma yolu.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			status, err := pool.RunStatusOf(ctx, runID)
			if err != nil {
				t.Fatalf("RunStatusOf: %v", err)
			}

			// Bölüm 6'nın istediği alanların DB'den gerçekten geldiğini
			// alan alan doğrula.
			if status.ConfigHash == "" {
				t.Error("config_hash DB'den boş döndü")
			}
			if want := runmeta.ConfigHashOf(scn); status.ConfigHash != want {
				t.Errorf("config_hash = %s, beklenen %s", status.ConfigHash, want)
			}
			if len(status.CodeIdentity) == 0 {
				t.Fatal("code_identity DB'den boş döndü")
			}
			var gotCode codeid.Identity
			if err := json.Unmarshal(status.CodeIdentity, &gotCode); err != nil {
				t.Fatalf("code_identity JSON çözülemedi: %v", err)
			}
			for _, f := range []struct {
				name      string
				got, want string
			}{
				{"git_head", gotCode.GitHead, codeID.GitHead},
				{"tracked_diff_sha256", gotCode.TrackedDiffSHA256, codeID.TrackedDiffSHA256},
				{"source_tree_sha256", gotCode.SourceTreeSHA256, codeID.SourceTreeSHA256},
				{"go_version", gotCode.GoVersion, codeID.GoVersion},
			} {
				if f.got == "" {
					t.Errorf("code_identity.%s boş", f.name)
				}
				if f.got != f.want {
					t.Errorf("code_identity.%s = %q, yazılan %q", f.name, f.got, f.want)
				}
			}
			if gotCode.WorktreeDirty != codeID.WorktreeDirty {
				t.Errorf("code_identity.worktree_dirty = %t, yazılan %t",
					gotCode.WorktreeDirty, codeID.WorktreeDirty)
			}
			if len(status.ModelValidity) == 0 {
				t.Error("model_validity DB'den boş döndü")
			}
			if status.GitSHA == "" || status.GitSHA == "unknown" {
				t.Errorf("git_sha = %q (bilinmiyor)", status.GitSHA)
			}
			if status.Seed != scn.Run.Seed {
				t.Errorf("seed = %d, beklenen %d", status.Seed, scn.Run.Seed)
			}
			if status.Scenario != scn.Run.Scenario {
				t.Errorf("scenario = %q, beklenen %q", status.Scenario, scn.Run.Scenario)
			}

			// ÜRETİM KAPISI — asıl iddia.
			if err := validatePilotRunCompatibility(status, scn, codeID); err != nil {
				t.Fatalf("köken bilgisi TAM bir koşu pilot kapısından geçemedi: %v", err)
			}
			t.Logf("kabul edildi · run=%s config_hash=%s git_head=%s dirty=%t go=%s",
				runID, status.ConfigHash[:16], gotCode.GitHead[:8],
				gotCode.WorktreeDirty, gotCode.GoVersion)
		})
	}
}

// TestPilotGate_Live_RejectsRunWithoutProvenance, köken alanları YAZILMAMIŞ
// bir koşunun — yani Faz 2.3 öncesi 75 koşunun DB imzasının — kapıdan
// geçemediğini canlı veritabanı üzerinden kanıtlar.
//
// `pilotgate_test.go`'daki karşılığı bellekteki bir yapı üzerinde çalışıyor;
// bu test aynı iddiayı gerçek INSERT/SELECT zinciriyle sınar.
func TestPilotGate_Live_RejectsRunWithoutProvenance(t *testing.T) {
	pool := liveTestPool(t)

	scn, err := config.Load("../../configs/urban_ta.yaml")
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	scn.Simulation.Agents = 10
	scn.Simulation.DurationDays = 1

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	runID := uuid.New()
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := pool.DeleteRun(c, runID); err != nil {
			t.Logf("temizlik (run %s): %v", runID, err)
		}
	})

	configJSON, err := json.Marshal(scn)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// Eski koşuların DB imzası: git_sha='unknown', köken ve geçerlilik yok.
	if err := pool.InsertRun(ctx, postgres.RunRow{
		RunID:      runID,
		Scenario:   scn.Run.Scenario,
		Morphology: string(scn.Morphology),
		Seed:       scn.Run.Seed,
		GitSHA:     "unknown",
		ConfigJSON: configJSON,
	}); err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	if err := pool.CompleteRun(ctx, runID, 0); err != nil {
		t.Fatalf("CompleteRun: %v", err)
	}

	status, err := pool.RunStatusOf(ctx, runID)
	if err != nil {
		t.Fatalf("RunStatusOf: %v", err)
	}

	// Temel dört denetim GEÇER — açığın öncülü buydu.
	if err := validateRunCompatibility(status, scn); err != nil {
		t.Fatalf("beklenmedik: köken eksik koşu temel denetimi geçmiyor (%v) — "+
			"açığın öncülü değişmiş, testi gözden geçir", err)
	}

	// Pilot kapısı REDDETMELİ.
	err = validatePilotRunCompatibility(status, scn, testCodeID("1111111111111111111111111111111111111111"))
	if err == nil {
		t.Fatal("köken bilgisi eksik koşu pilot kapısından GEÇTİ — fail-closed değil")
	}
	t.Logf("reddedildi: %v", err)
}
