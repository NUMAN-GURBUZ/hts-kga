package integration

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/redis"
)

// Redis namespace izolasyonu — Faz 2.4 Bölüm 3.5.
//
// Redis tarafında iki ayrı koruma var ve ikisi de ölçülür:
//
//  1. Anahtarlar KOŞU KAPSAMLIDIR: `hts:<run_id>:*`. run_id bir UUID
//     olduğundan iki koşu aynı anahtara yazamaz ve `DeleteRunKeys` yalnızca
//     o deseni siler. Bu, en baştan beri yapısal bir korumaydı.
//  2. Entegrasyon testleri AYRI logical DB index'inde koşar
//     (`HTS_REDIS_DB=1`). Birincisi çakışmayı engelliyordu ama izolasyon bir
//     adlandırma sözleşmesine dayanıyordu; index ayrımı onu fiziksel hâle
//     getirir.
//
// `FLUSHALL` / `FLUSHDB` kod tabanında hiç kullanılmaz; bu da ayrıca sınanır.

// TestRedisIsolation_SeparateLogicalDB, testlerin geliştirme servislerinden
// ayrı bir logical DB'de koştuğunu doğrular.
func TestRedisIsolation_SeparateLogicalDB(t *testing.T) {
	addr := os.Getenv(envRedisAddr)
	if addr == "" {
		t.Skipf("redis testi atlandı: %s tanımlı değil", envRedisAddr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rdb, err := redis.NewClient(ctx, addr)
	if err != nil {
		t.Fatalf("redis.NewClient: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })

	if got := rdb.DBIndex(); got == 0 {
		t.Errorf("entegrasyon testleri logical DB 0'da koşuyor — geliştirme servisleriyle "+
			"aynı namespace. `make test-integration` %s=1 vermelidir (şu an %q)",
			redis.EnvDBIndex, os.Getenv(redis.EnvDBIndex))
	} else {
		t.Logf("redis logical DB index: %d (geliştirme: 0)", got)
	}
}

// TestRedisIsolation_KeysAreRunScoped, yazılan anahtarların koşu kimliğini
// taşıdığını ve temizliğin yalnızca o koşuyu sildiğini sınar.
//
// İki koşu kurulur; birinin silinmesi diğerine DOKUNMAMALIDIR.
func TestRedisIsolation_KeysAreRunScoped(t *testing.T) {
	addr := os.Getenv(envRedisAddr)
	if addr == "" {
		t.Skipf("redis testi atlandı: %s tanımlı değil", envRedisAddr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rdb, err := redis.NewClient(ctx, addr)
	if err != nil {
		t.Fatalf("redis.NewClient: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })

	runA, runB := uuid.New(), uuid.New()
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = rdb.DeleteRunKeys(c, runA)
		_, _ = rdb.DeleteRunKeys(c, runB)
	})

	// Anahtar adları koşu kimliğini taşımalı.
	cellID := uuid.New()
	for _, tc := range []struct {
		name string
		key  string
		run  uuid.UUID
	}{
		{"CellKey", redis.CellKey(runA, cellID), runA},
		{"SiteIndexKey", redis.SiteIndexKey(runA), runA},
		{"RunMetaKey", redis.RunMetaKey(runA), runA},
	} {
		if !strings.Contains(tc.key, tc.run.String()) {
			t.Errorf("%s koşu kimliğini taşımıyor: %q", tc.name, tc.key)
		}
		if !strings.HasPrefix(tc.key, "hts:") {
			t.Errorf("%s beklenen `hts:` önekini taşımıyor: %q", tc.name, tc.key)
		}
	}

	// İki koşu için envanter yaz.
	writeInventory := func(run uuid.UUID) {
		t.Helper()
		cells := []redis.CellParams{{
			CellID: uuid.New(), SiteID: uuid.New(),
			Azimuth: 0, BeamWidth: 65, FreqMHz: 1800, EIRPdBm: 60,
			AntHeightM: 25, TiltDeg: 6, RMaxM: 5000,
			Morphology: "urban", ModelType: "UMa",
			Lat: 38.6748, Lon: 39.2225,
		}}
		if err := rdb.BulkLoadCells(ctx, run, cells); err != nil {
			t.Fatalf("BulkLoadCells(%s): %v", run, err)
		}
	}
	writeInventory(runA)
	writeInventory(runB)

	// A'yı sil; B etkilenmemeli.
	deleted, err := rdb.DeleteRunKeys(ctx, runA)
	if err != nil {
		t.Fatalf("DeleteRunKeys(A): %v", err)
	}
	if deleted == 0 {
		t.Error("A koşusundan hiç anahtar silinmedi — temizlik deseni yanlış olabilir")
	}

	remaining, err := rdb.ScanCells(ctx, runB)
	if err != nil {
		t.Fatalf("ScanCells(B): %v", err)
	}
	if len(remaining) == 0 {
		t.Error("A'nın temizliği B koşusunun anahtarlarını da sildi — temizlik koşu kapsamlı değil")
	}
	// A silindikten sonra tarama BOŞ DÖNMEZ, HATA döner: `ScanCells` hücre
	// bulamadığında hata üretir (envantersiz bir koşu üzerinde analiz
	// yapılmasını engelleyen bilinçli davranış). Hatanın kendisi A'nın
	// gittiğinin kanıtıdır; boş dilim beklemek API'yi yanlış okumak olurdu.
	goneA, err := rdb.ScanCells(ctx, runA)
	switch {
	case err == nil && len(goneA) > 0:
		t.Errorf("A koşusunun %d hücresi silinmedi", len(goneA))
	case err == nil:
		t.Error("A koşusu için tarama hata vermedi ve boş döndü — beklenen davranış hata")
	default:
		t.Logf("A koşusu gitti (tarama reddedildi: %v)", err)
	}
	t.Logf("A silindi (%d anahtar), B korundu (%d hücre)", deleted, len(remaining))
}

// TestRedisIsolation_NoGlobalFlush, kod tabanında global Redis temizliği
// bulunmadığını sınar.
//
// `FLUSHALL` tek bir çağrıyla paylaşılan cache'in tamamını siler. Böyle bir
// çağrı testlerde "temizlik" niyetiyle eklenirse geliştirme ortamını
// sessizce boşaltır; bu test onu eklendiği anda görünür kılar.
func TestRedisIsolation_NoGlobalFlush(t *testing.T) {
	roots := []string{"../../internal", "../../cmd", "../../pkg", "../../tests"}
	forbidden := []string{"FlushAll", "FlushDB", "FLUSHALL", "FLUSHDB"}

	var hits []string
	for _, root := range roots {
		err := walkGoFiles(root, func(path string, content string) {
			for _, bad := range forbidden {
				if strings.Contains(content, bad) {
					hits = append(hits, path+" → "+bad)
				}
			}
		})
		if err != nil {
			t.Fatalf("%s taranamadı: %v", root, err)
		}
	}
	// Bu dosyanın kendisi yasaklı adları yazıyor (liste olarak); onu ayıkla.
	var real []string
	for _, h := range hits {
		if !strings.Contains(h, "redis_namespace_test.go") {
			real = append(real, h)
		}
	}
	if len(real) > 0 {
		t.Errorf("global Redis temizliği bulundu:\n  %s", strings.Join(real, "\n  "))
	}
}

// walkGoFiles, kökün altındaki `.go` dosyalarını okur.
func walkGoFiles(root string, fn func(path, content string)) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fn(path, string(raw))
		return nil
	})
}
