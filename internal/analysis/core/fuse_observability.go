// T-E10-02 — birleştirmenin gözlemlenebilirliği (ADR-40 §Observability).
//
// Bir birleşik posterior, hangi olaylardan, kaç ayrık gözlemden, hangi λ ve
// α ile ve hangi pencerede üretildiği bilinmeden **yeniden üretilemez**.
// Bu dosya o izi tek bir yapılandırılmış log değerine indirger.
//
// # Neden burada, driver'da değil
//
// `Fuse` henüz üretim ardışık düzeninde çağrılmıyor (consumer tek-olay
// `Estimate` yolunu kullanır). Kullanılmayan bir yola OTel sayacı takmak,
// hep sıfır kalan bir metrik ve ölü kod üretirdi. Onun yerine iz, motorun
// **kendi çıktısında** taşınır: çağıran ister log'lar, ister sayaca yazar.
// Ardışık düzene bağlandığında `internal/analysis/driver/metrics.go`'daki
// desen aynen uygulanır.
//
// # PII kuralı
//
// Bu değer **hiçbir kimlik taşımaz**: abone (pseudo_msisdn), olay kimliği,
// hücre kimliği ve TA değeri dışarıda bırakılır. Yalnızca sayılar,
// parametreler ve süre yazılır. Kural testle sabitlenmiştir
// (TestFuseResult_LogValueCarriesNoIdentifiers).
//
// Kimlikler `FuseResult` alanlarında zaten mevcuttur (UsedEventIDs,
// Observations) — orada denetim izi için dururlar; log'a yazılmazlar.

package core

import (
	"log/slog"
)

// LogValue, birleştirme sonucunun log gösterimidir.
//
// `slog.LogValuer` uygulanır: `slog.Any("fusion", res)` demek yeterlidir,
// çağıran alan alan yazmak zorunda kalmaz ve iz her yerde aynı şekilde çıkar.
func (r FuseResult) LogValue() slog.Value {
	attrs := []slog.Attr{
		slog.Int("events", r.EventCount),
		slog.Int("excluded_by_window", r.ExcludedByWindow),
		slog.Int("distinct", r.DistinctCount),
		slog.Int("skipped", r.SkippedCount),
		slog.Bool("truncated", r.Truncated),
		slog.Float64("alpha", r.Alpha),
		slog.Float64("lambda", r.Lambda),
		slog.Int("cells", r.CellCount),
		slog.Bool("ta_used", r.TAUsed),
		slog.Duration("elapsed", r.Duration),
	}
	if r.Window > 0 {
		attrs = append(attrs, slog.Duration("window", r.Window))
	}
	// Zaman aralığı süre olarak yazılır, mutlak zaman olarak değil: bir
	// aboneyi takvimde konumlandıran bilgi log'a düşmez.
	if !r.FirstEventAt.IsZero() && !r.LastEventAt.IsZero() {
		attrs = append(attrs, slog.Duration("span", r.LastEventAt.Sub(r.FirstEventAt)))
	}
	return slog.GroupValue(attrs...)
}
