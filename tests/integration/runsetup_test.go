package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/runmeta"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/inventory"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
)

// recordRunStart, entegrasyon testlerinin kurduğu koşuyu **üretimdeki koşu
// başlangıcıyla aynı hâle** getirir.
//
// # Neden gerekti
//
// Faz 2.3'te entegrasyon testleri ilk kez gerçekten koştu (daha önce
// `HTS_TEST_*` tanımsız olduğu için 29 testin 27'si SKIP'ti). Koşar koşmaz iki
// test `model_validity_recorded = WARN` ile düştü.
//
// Neden: `cmd/simulator` koşu başında üç şey yapar — envanteri yazar,
// ADR-38 geçerlilik denetimini koşturup `run_config.model_validity`'ye yazar
// ve (Faz 2.3) koşu kökenini `config_hash` / `code_identity` sütunlarına
// yazar. Test fikstürleri ise yalnızca birincisini yapıyordu. Yani hata
// üründe değil, **fikstürün üretimi taklit etmemesindeydi**: testler ADR-38
// ve migration 009 eklendikten sonra güncellenmemişti.
//
// Bu yardımcı eksik iki adımı tamamlar. Ürün kodu değişmez.
func recordRunStart(t *testing.T, pool *postgres.Pool, runID uuid.UUID,
	inv *inventory.Inventory, scn *config.Scenario) {
	t.Helper()
	ctx := context.Background()

	// ADR-38 — yayılım modeli geçerlilik raporu (migration 008).
	validity, err := inventory.CheckInventory(inv.Cells, rf.UTHeightM)
	if err != nil {
		t.Fatalf("geçerlilik denetimi: %v", err)
	}
	if scn.Radio.StrictModelValidity && !validity.OK() {
		// Üretim simülatörü burada durur; test de durmalıdır, yoksa
		// dışdeğerleme yapan bir envanter üzerinde ölçüm yapılmış olurdu.
		t.Fatalf("strict_model_validity=true iken geçerlilik ihlali: %s", validity.Summary())
	}
	if err := pool.SetModelValidity(ctx, runID, validity); err != nil {
		t.Fatalf("SetModelValidity: %v", err)
	}

	// Faz 2.3 — koşu kökeni (migration 009).
	codeID, err := codeid.CaptureAuto()
	if err != nil {
		t.Fatalf("codeid.CaptureAuto: %v", err)
	}
	if err := pool.SetRunProvenance(ctx, runID, runmeta.ConfigHashOf(scn), codeID); err != nil {
		t.Fatalf("SetRunProvenance: %v", err)
	}

	// git_sha düzeltmesi (Faz 2.5): fikstür `store.Persist`'i
	// `postgres.GitSHA()` ile çağırıyor ve o değer `go test` altında
	// "unknown" oluyor. Üretim simülatörü artık `codeID.GitHead` yazıyor;
	// fikstür de aynı değeri yazmalı, yoksa pilot kapısı açısından
	// üretimden farklı bir koşu üretmiş olur.
	if _, err := pool.Querier().Exec(ctx,
		`UPDATE run_config SET git_sha = $2 WHERE run_id = $1::uuid`,
		runID.String(), codeID.GitSHAOr(postgres.GitSHA())); err != nil {
		t.Fatalf("git_sha güncellenemedi: %v", err)
	}
}
