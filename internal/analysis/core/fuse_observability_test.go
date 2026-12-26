package core

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// TestFuseResult_LogValueCarriesNoIdentifiers, PII/kimlik kuralını sabitler.
//
// Log satırında ne abone, ne olay kimliği, ne hücre kimliği görünmemelidir.
// Kural yorumla değil testle korunur: `FuseResult`'a ileride eklenecek bir
// kimlik alanı LogValue'ya sızarsa burası kırılır.
func TestFuseResult_LogValueCarriesNoIdentifiers(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	recs := []Record{
		obsRecord(inv, 0, nil),
		obsRecord(inv, 1, nil),
	}
	res, err := Fuse(Timed(recs), inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}
	if len(res.UsedEventIDs) == 0 {
		t.Fatal("iz boş — testin denetleyeceği kimlik yok")
	}

	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	log.Info("birleştirme", slog.Any("fusion", res))
	line := buf.String()

	// Kimlikler: olay kimlikleri ve gözlemlerin hücre kimlikleri
	for _, id := range res.UsedEventIDs {
		if strings.Contains(line, id.String()) {
			t.Errorf("olay kimliği %s log satırına sızdı", id)
		}
	}
	for _, o := range res.Observations {
		if strings.Contains(line, o.CellID.String()) {
			t.Errorf("hücre kimliği %s log satırına sızdı", o.CellID)
		}
	}

	// Zaman damgası mutlak olarak yazılmamalı (aboneyi takvimde konumlandırır)
	if !res.FirstEventAt.IsZero() &&
		strings.Contains(line, res.FirstEventAt.Format(time.RFC3339)) {
		t.Error("mutlak olay zamanı log satırına sızdı")
	}

	// İz alanları yine de VAR olmalı — kural "hiçbir şey yazma" değil
	var parsed struct {
		Fusion map[string]any `json:"fusion"`
	}
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("log satırı JSON değil: %v", err)
	}
	for _, key := range []string{
		"events", "distinct", "skipped", "truncated",
		"alpha", "lambda", "cells", "ta_used", "elapsed", "excluded_by_window",
	} {
		if _, ok := parsed.Fusion[key]; !ok {
			t.Errorf("iz alanı %q log'da yok", key)
		}
	}
	if got := parsed.Fusion["distinct"]; got != float64(res.DistinctCount) {
		t.Errorf("distinct = %v, beklenen %d", got, res.DistinctCount)
	}
	if got := parsed.Fusion["alpha"]; got != res.Alpha {
		t.Errorf("alpha = %v, beklenen %g", got, res.Alpha)
	}
}

// TestFuseResult_DurationMeasured, süre alanının doldurulduğunu sınar.
func TestFuseResult_DurationMeasured(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	res, err := Fuse(Timed([]Record{obsRecord(inv, 0, nil)}), inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}
	if res.Duration <= 0 {
		t.Errorf("Duration = %s, pozitif olmalı", res.Duration)
	}
	if res.Duration > time.Minute {
		t.Errorf("Duration = %s — ölçüm makul değil", res.Duration)
	}
}

// TestFuseResult_WindowLoggedOnlyWhenApplied, pencere alanının yalnızca
// uygulandığında yazıldığını sınar.
func TestFuseResult_WindowLoggedOnlyWhenApplied(t *testing.T) {
	inv, grid, opts := fuseFixture(t)

	res, err := Fuse(Timed([]Record{obsRecord(inv, 0, nil)}), inv, grid, opts)
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}

	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("f", slog.Any("fusion", res))
	if strings.Contains(buf.String(), `"window"`) {
		t.Error("pencere uygulanmadığı hâlde log'da görünüyor")
	}
}
