package driver

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/sampling"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
)

// TestCheckRecordSample_FailClosedAndLoggedOnInvalidSubscriber, boş veya geçersiz
// `pseudo_msisdn` geldiğinde üç örnekleme kipinin tamamında kaydın sıradan
// `sampled_out` sayılmadığını, hata döndürüp ERROR seviyesinde log ürettiğini doğrular.
func TestCheckRecordSample_FailClosedAndLoggedOnInvalidSubscriber(t *testing.T) {
	modes := []sampling.Config{
		{Mode: sampling.ModeFull, Seed: 42, SplitRatio: 0.80},
		{Mode: sampling.ModeValidation, Seed: 42, SplitRatio: 0.80},
		{Mode: sampling.ModeCalibration, Seed: 42, SplitRatio: 0.80, TargetEvents: 50, ExpectedTotalEvents: 500},
	}

	for _, cfg := range modes {
		sampler, err := sampling.New(cfg)
		if err != nil {
			t.Fatalf("sampling.New(%s): %v", cfg.Mode, err)
		}

		for _, badSub := range []string{"", "   ", "bad space"} {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

			rec := htswire.Record{
				RunID:        uuid.MustParse("11111111-2222-4333-8444-555555555555"),
				EventID:      uuid.MustParse("6e89a177-fb74-5d45-aa75-cd6d47b2a41f"),
				PseudoMSISDN: badSub,
			}

			inc, err := checkRecordSample(sampler, logger, rec, 2, 99)
			if err == nil {
				t.Fatalf("mod %s, abone %q: hata bekleniyordu ama nil döndü (inc=%v)", cfg.Mode, badSub, inc)
			}
			if inc {
				t.Fatalf("mod %s, abone %q: geçersiz kayıt dahil edildi", cfg.Mode, badSub)
			}
			logOut := buf.String()
			if !strings.Contains(logOut, `"level":"ERROR"`) || !strings.Contains(logOut, "fail-closed") {
				t.Errorf("mod %s, abone %q: ERROR seviyesinde fail-closed logu üretilmedi: %s",
					cfg.Mode, badSub, logOut)
			}
		}
	}
}

