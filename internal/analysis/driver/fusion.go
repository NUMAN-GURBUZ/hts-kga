// T-E10-03 — çok-olaylı birleştirmenin üretim yoluna bağlanması (ADR-40).
//
// `core.Fuse` saf bir fonksiyondur: kendisine verilen kayıtları birleştirir,
// hangi kayıtların birlikte verileceğini bilmez. Bu dosya o kararı üretim
// akışında verir:
//
//	Kafka `hts.records` → gruplama (pseudo_msisdn + W) → core.Fuse → posterior
//
// # Gruplama anahtarı `pseudo_msisdn`'dir, `agent_id` DEĞİL
//
// `agent_id` yalnızca `ground_truth` içinde vardır ve o topic analiz
// principal'ine ACL ile kapalıdır (K6 kör testi, ADR-32). `pseudo_msisdn`
// üreticinin HMAC'ıdır, koşudan bağımsızdır ve `hts.records`'ta zaten
// taşınır — analiz onu görmeye yetkilidir.
//
// `event_id` ise **kimlik değil, olay numarasıdır**: her kayıt için ayrıdır
// ve gruplamaya girmez. İkisini karıştırmak, tek bir aboneyi tek bir olaya
// indirger ya da farklı aboneleri aynı gruba koyardı.
//
// # Pencere neden akış tarafında kapanır
//
// W = 1 saat, durağan hedef varsayımının taşıyıcısıdır (ADR-40). Akışta bir
// abonenin bir sonraki kaydı pencerenin dışına düştüğünde grup **kapanır** ve
// birleştirilir; kayıt yeni grubun ilk üyesi olur. Böylece bellekte abone
// başına yalnızca açık pencere durur.

package driver

import (
	"fmt"
	"sort"
	"time"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/htswire"
)

// FusionBuffer, akıştaki kayıtları abone ve pencere bazında biriktirir.
//
// Eşzamanlı kullanım için tasarlanmamıştır: tüketici döngüsü tek bir
// goroutine'den çağırır (bkz. Consumer.Run).
type FusionBuffer struct {
	window time.Duration
	open   map[string]*fusionGroup
}

// fusionGroup, tek bir abonenin açık penceresidir.
type fusionGroup struct {
	first time.Time
	recs  []htswire.Record
}

// NewFusionBuffer, verilen pencereyle bir tampon kurar.
func NewFusionBuffer(window time.Duration) (*FusionBuffer, error) {
	if window <= 0 {
		return nil, fmt.Errorf("birleştirme tamponu: pencere pozitif olmalı (%s)", window)
	}
	return &FusionBuffer{window: window, open: map[string]*fusionGroup{}}, nil
}

// Add, bir kaydı tampona koyar ve kapanan grubu döndürür.
//
// Grup, kayıt açık pencerenin DIŞINA düştüğünde kapanır. Dönen dilim nil ise
// henüz kapanan grup yoktur.
func (b *FusionBuffer) Add(rec htswire.Record) []htswire.Record {
	if rec.PseudoMSISDN == "" {
		// Abone kimliği yoksa gruplanamaz; tek-olay yolu bu kaydı zaten
		// işledi. Sessizce yutulmaz: çağıran sayacında görünür.
		return nil
	}

	g, ok := b.open[rec.PseudoMSISDN]
	if !ok {
		b.open[rec.PseudoMSISDN] = &fusionGroup{first: rec.Time, recs: []htswire.Record{rec}}
		return nil
	}

	// Pencere yarı açıktır: [t₀, t₀+W) — core.Fuse'un applyWindow'uyla aynı
	// gelenek, böylece tampon ile motor aynı kaydı farklı gruplara koymaz.
	if rec.Time.Sub(g.first) < b.window {
		g.recs = append(g.recs, rec)
		return nil
	}

	closed := g.recs
	b.open[rec.PseudoMSISDN] = &fusionGroup{first: rec.Time, recs: []htswire.Record{rec}}
	return closed
}

// Flush, kalan tüm açık grupları kapatır.
//
// Sıra abone anahtarına göre kanonikleştirilir: akış sonunda üretilen
// birleşik posteriorların sırası girdi zamanlamasına bağlı olmamalıdır (K10).
func (b *FusionBuffer) Flush() [][]htswire.Record {
	keys := make([]string, 0, len(b.open))
	for k := range b.open {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([][]htswire.Record, 0, len(keys))
	for _, k := range keys {
		if g := b.open[k]; len(g.recs) > 0 {
			out = append(out, g.recs)
		}
	}
	b.open = map[string]*fusionGroup{}
	return out
}

// Open, açık grup sayısıdır (bellek izlemesi).
func (b *FusionBuffer) Open() int { return len(b.open) }

// ─── Motor tarafı ─────────────────────────────────────────────────────────────

// FuseGroup, bir abonenin kayıt grubunu tek posteriorda birleştirir.
//
// Tek-olay `Process` yolunu hiç etkilemez: aynı envanter, ızgara ve
// `core.Options` kullanılır, üstüne yalnızca ADR-40 parametreleri eklenir.
func (e *Engine) FuseGroup(recs []htswire.Record) (core.FuseResult, error) {
	if !e.fusionEnabled {
		return core.FuseResult{}, fmt.Errorf("sürücü: birleştirme yapılandırılmamış")
	}
	if len(recs) == 0 {
		return core.FuseResult{}, fmt.Errorf("sürücü: birleştirme grubu boş")
	}

	timed := make([]core.TimedRecord, 0, len(recs))
	for _, r := range recs {
		var taValue *int
		if e.taEnabled {
			taValue = r.TAValue
		}
		timed = append(timed, core.TimedRecord{
			Record: core.Record{
				EventID:    r.EventID,
				CellID:     r.CellID,
				TAValue:    taValue,
				Technology: e.tech,
			},
			Time: r.Time,
		})
	}

	opts := e.fusion
	opts.Options = e.options // tek-olay motoruyla AYNI λ, genişlik, harita, w_ang
	return core.Fuse(timed, e.inventory, e.grid, opts)
}

// FusionWindow, yapılandırılmış gözlem penceresidir (0 = birleştirme kapalı).
func (e *Engine) FusionWindow() time.Duration {
	if !e.fusionEnabled {
		return 0
	}
	return e.fusion.Window
}

// FusionEnabled, birleştirmenin yapılandırılıp yapılandırılmadığıdır.
func (e *Engine) FusionEnabled() bool { return e.fusionEnabled }
