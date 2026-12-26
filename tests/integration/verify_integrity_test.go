// T-E09-06 — `verify_integrity` denetimlerinin sözleşme testi (ADR-23, ADR-38).
//
// # Neden bu test yazıldı
//
// Phase 2 denetiminde `003_integrity_fn.sql`'deki 3. denetimin — `estimates` /
// `hts_records` oranını 4,5–5,5 arasında bekleyen denetim — ADR-14 örneklemesi
// açıkken tanım gereği tutamayacağı iddia edildi. **İddia yanlıştı**:
// `005_run_counters.sql` o denetimi zaten `CREATE OR REPLACE` ile değiştirmiş
// ve paydayı `run_config.analyzed_events` yapmıştı.
//
// Ama bunu doğrulayan bir test yoktu. Doğruluk, migration dosyalarının okunma
// sırasına bağlıydı ve 003'e bakan biri (nitekim bakıldı) yanlış sonuca
// varabiliyordu. Bu dosya sözleşmeyi **davranış düzeyinde** sabitler:
// migration'ların hangi sırayla uygulandığından bağımsız olarak, çalışan
// fonksiyonun ne yaptığını sınar.

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
)

// integrityCheck, verify_integrity'nin tek bir satırıdır.
type integrityCheck struct {
	name   string
	status string
	count  int64
}

// runVerifyIntegrity, fonksiyonu koşar ve sonuçları ada göre indeksler.
func runVerifyIntegrity(t *testing.T, pool *postgres.Pool, runID uuid.UUID) map[string]integrityCheck {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rows, err := pool.Querier().Query(ctx,
		`SELECT check_name, status, count FROM verify_integrity($1::uuid)`, runID.String())
	if err != nil {
		t.Fatalf("verify_integrity: %v", err)
	}
	defer rows.Close()

	out := map[string]integrityCheck{}
	for rows.Next() {
		var c integrityCheck
		if err := rows.Scan(&c.name, &c.status, &c.count); err != nil {
			t.Fatalf("verify_integrity satırı: %v", err)
		}
		out[c.name] = c
		t.Logf("  %-34s %-5s (%d)", c.name, c.status, c.count)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("verify_integrity: %v", err)
	}
	return out
}

// seedBareRun, yalnızca `run_config` satırı olan boş bir koşu açar.
func seedBareRun(t *testing.T, pool *postgres.Pool, scenario, morphology string) uuid.UUID {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	runID := uuid.New()
	_, err := pool.Querier().Exec(ctx, `
        INSERT INTO run_config (run_id, scenario, morphology, seed, git_sha, config_yaml)
        VALUES ($1::uuid, $2, $3, 42, 'test', '{}'::jsonb)`,
		runID.String(), scenario, morphology)
	if err != nil {
		t.Fatalf("run_config eklenemedi: %v", err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = pool.Querier().Exec(c, `DELETE FROM run_config WHERE run_id = $1::uuid`, runID.String())
	})
	return runID
}

// TestVerifyIntegrity_EstimatesCheckIsSamplingAware, 4. denetimin örnekleme
// farkındalı olduğunu doğrular (ADR-23).
//
// Sınanan sözleşme: ölçüt `estimates = 5 × analyzed_events`'tir,
// `estimates / hts_records` **değildir**. Örnekleme açıkken ikincisi tanım
// gereği tutmaz ve denetim yararsız hâle gelirdi.
func TestVerifyIntegrity_EstimatesCheckIsSamplingAware(t *testing.T) {
	pool, _ := requireInfra(t)
	runID := seedBareRun(t, pool, "A", "urban")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Sayaç yokken denetim SKIP olmalı — "bilinmiyor" ile "hatalı" ayrıdır.
	t.Log("sayaç yazılmadan:")
	checks := runVerifyIntegrity(t, pool, runID)
	got, ok := checks["estimates_per_analyzed_event"]
	if !ok {
		t.Fatal("estimates_per_analyzed_event denetimi yok — " +
			"003'ün eski oran denetimi hâlâ yürürlükte olabilir")
	}
	if got.status != "SKIP" {
		t.Errorf("sayaç yokken durum %q, SKIP bekleniyordu", got.status)
	}

	// 4 olay analiz edildi, hiç estimates yok → FAIL beklenir.
	if err := pool.SetAnalyzedEvents(ctx, runID, 4); err != nil {
		t.Fatalf("SetAnalyzedEvents: %v", err)
	}
	t.Log("analyzed_events = 4, estimates = 0:")
	checks = runVerifyIntegrity(t, pool, runID)
	if got := checks["estimates_per_analyzed_event"]; got.status != "FAIL" {
		t.Errorf("eksik estimates ile durum %q, FAIL bekleniyordu (sayı %d)", got.status, got.count)
	}

	// Eski (003) denetim adı yürürlükte olmamalı.
	if _, stale := checks["estimates_count_ratio"]; stale {
		t.Error("003'ün örnekleme-duyarsız oran denetimi hâlâ dönüyor — " +
			"005 CREATE OR REPLACE uygulanmamış olabilir")
	}
}

// TestVerifyIntegrity_ChecksAreComplete, beklenen tüm denetimlerin döndüğünü
// sınar.
//
// Denetim **adları** bir sözleşmedir: raporlar ve betikler onlara göre süzer.
// 008 fonksiyonun gövdesini yeniden yazdığı için (CREATE OR REPLACE tam gövde
// ister) bir adın kazara düşmesi ya da değişmesi mümkündü.
func TestVerifyIntegrity_ChecksAreComplete(t *testing.T) {
	pool, _ := requireInfra(t)
	runID := seedBareRun(t, pool, "B", "urban")

	checks := runVerifyIntegrity(t, pool, runID)
	for _, name := range []string{
		"hts_records_without_ground_truth",
		"ground_truth_without_hts_records",
		"published_vs_stored_records",
		"estimates_per_analyzed_event",
		"inspected_vs_published_records", // 006'dan taşındı, adı değişmemeli
		"model_validity_recorded",        // 008 (ADR-38)
	} {
		if _, ok := checks[name]; !ok {
			t.Errorf("denetim %q dönmedi — migration 008 gövdeyi eksik kopyalamış olabilir", name)
		}
	}
	if len(checks) != 6 {
		t.Errorf("%d denetim döndü, 6 bekleniyordu: %v", len(checks), checks)
	}
}

// TestVerifyIntegrity_ModelValidityCheck, ADR-38'in geçerlilik denetimini
// sınar.
//
// Üç durum ayrılır ve ayrım kararın özüdür:
//
//	NULL      → WARN   denetim koşmadı; "bilmiyoruz" ile "temiz" aynı şey değil
//	issues=[] → OK     denetlendi, tüm hücreler standardın aralığında
//	issues>0  → INFO   dışdeğerleme var ama kayıtlı ve bilinçli (kırsal RMa)
func TestVerifyIntegrity_ModelValidityCheck(t *testing.T) {
	pool, _ := requireInfra(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cases := []struct {
		name   string
		report any
		status string
		count  int64
	}{
		{
			name:   "temiz envanter",
			report: map[string]any{"checked_cells": 3, "ut_height_m": 1.5, "issues": []any{}},
			status: "OK",
			count:  0,
		},
		{
			name: "kırsal RMa dışdeğerlemesi",
			report: map[string]any{
				"checked_cells": 327, "ut_height_m": 1.5,
				"issues": []any{map[string]any{
					"model": "RMa", "parameter": "d_2D_m",
					"observed": 29097.5, "limit": 10000.0, "above": true, "cells": 327,
				}},
			},
			status: "INFO",
			count:  1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runID := seedBareRun(t, pool, "C", "rural")

			// Yazılmadan önce: WARN.
			if got := runVerifyIntegrity(t, pool, runID)["model_validity_recorded"]; got.status != "WARN" {
				t.Errorf("rapor yokken durum %q, WARN bekleniyordu", got.status)
			}

			if err := pool.SetModelValidity(ctx, runID, tc.report); err != nil {
				t.Fatalf("SetModelValidity: %v", err)
			}
			got := runVerifyIntegrity(t, pool, runID)["model_validity_recorded"]
			if got.status != tc.status {
				t.Errorf("durum %q, %q bekleniyordu", got.status, tc.status)
			}
			if got.count != tc.count {
				t.Errorf("ihlal sayısı %d, %d bekleniyordu", got.count, tc.count)
			}
		})
	}
}

// TestVerifyIntegrity_PublishedVsStored, 3. denetimin yayınlanan ve yazılan
// kayıt sayısını karşılaştırdığını sınar (ADR-23).
func TestVerifyIntegrity_PublishedVsStored(t *testing.T) {
	pool, _ := requireInfra(t)
	runID := seedBareRun(t, pool, "D", "rural")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if got := runVerifyIntegrity(t, pool, runID)["published_vs_stored_records"]; got.status != "SKIP" {
		t.Errorf("sayaç yokken durum %q, SKIP bekleniyordu", got.status)
	}

	// 7 kayıt yayınlandı, 0 yazıldı → FAIL.
	if err := pool.CompleteRun(ctx, runID, 7); err != nil {
		t.Fatalf("CompleteRun: %v", err)
	}
	if got := runVerifyIntegrity(t, pool, runID)["published_vs_stored_records"]; got.status != "FAIL" {
		t.Errorf("eksik kayıtla durum %q, FAIL bekleniyordu (sayı %d)", got.status, got.count)
	}

	// 0 kayıt yayınlandı, 0 yazıldı → OK.
	runID2 := seedBareRun(t, pool, "D", "rural")
	if err := pool.CompleteRun(ctx, runID2, 0); err != nil {
		t.Fatalf("CompleteRun: %v", err)
	}
	if got := runVerifyIntegrity(t, pool, runID2)["published_vs_stored_records"]; got.status != "OK" {
		t.Errorf("denk sayaçlarla durum %q, OK bekleniyordu", got.status)
	}
}
