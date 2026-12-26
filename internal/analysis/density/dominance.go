// T-E09-02 — Izgara hücresi başına baskınlık haritası (ADR-37).
//
// # Düzeltilen sorun
//
// ADR-03'ün komşu kısıtı w_nbr(p) = Φ(Δ(p) / (σ_eff·√2)) her ızgara hücresinde
// hesaplanır ama komşu **kümesi** bölge başına bir kez, dilimin ağırlık
// merkezinde seçiliyordu (T-E03-07, neighbor.go). Kentselde (r_max ≈ 6 km)
// bunun etkisi küçüktür; kırsalda r_max ≈ 29 km ve bölge onlarca km yayılır:
// yakın uçtaki baskın rakip ile uzak uçtaki baskın rakip **aynı hücre
// değildir**. Kümenin yanlış seçildiği yerlerde Δ(p) olduğundan büyük çıkar ve
// kütle, başka bir hücrenin gerçekten sahip olduğu bölgeye sızar.
//
// Aynı hata ön filtrede de vardı: `Distance(regionCenter, c.Site) > c.RMaxM`
// bölgenin **kenarına** ulaşan ama merkezine ulaşamayan bir hücreyi tamamen
// eleyordu.
//
// Arama bölgesi ADR-36 ile 65°'den 180°'ye genişlediği için bu sapma
// büyüyecekti; iki karar birlikte alınmıştır.
//
// # Çözüm ve neden bu çözüm
//
// Baskınlık haritası, ızgara hücresi başına **en güçlü K hücreyi** tutar.
// Üç özelliği aynı anda sağlar:
//
//	doğruluk   Δ(p), bölgenin her noktasında gerçek en güçlü rakibe karşı
//	           hesaplanır. "top-8" bir yaklaşıklık değil, tam sonuçtur:
//	           max_n P_n(p) aranan tek şeydir ve o listenin başındadır.
//	hız        Eski yol hücre başına 8 komşu × (LOS + NLOS) = 16 yayılım
//	           modeli çağrısı yapıyordu; ADR-18 ölçümünde bu, olay başına
//	           maliyetin ~%75'i. Harita bunu bir harita aramasına indirir.
//	paylaşım   Izgara koşuya demirlidir (T-E03-05/G6): aynı fiziksel nokta her
//	           olayda aynı hücredir. Bir kez hesaplanan giriş, koşunun kalan
//	           tüm olaylarında yeniden kullanılır.
//
// # Tekrarlanabilirlik (K10)
//
// Harita bir **önbellektir**, durum değil: TopAt(a) yalnızca a'nın ve
// envanterin fonksiyonudur. Hangi olayın hangi sırada hangi hücreyi ısıttığı
// sonucu değiştirmez. Eşitlik hücre kimliğiyle kırılır, bu yüzden eşit güçlü
// iki hücrede seçim de koşudan koşuya aynıdır.
//
// # Neden yarıçap ön filtresi yok
//
// Eski filtre bölge merkezine bakıyordu ve hatanın kendisiydi. Noktanın
// kendisine bakan bir filtre doğru olurdu ama kazancı yoktur: kırsalda
// r_max (29 km) alan yarıçapından (20 km) büyük olduğu için hiçbir hücreyi
// elemez, kentselde de (6,1 km vs 5 km) elemez. Filtreyi tamamen kaldırmak
// hem daha hızlı hem de brute-force karşılaştırmasını tam eşitlik hâline
// getirir (bkz. TestDominance_MatchesBruteForce).
package density

import (
	"fmt"
	"math"
	"sync"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
)

// Ranked, bir noktadaki tek bir hücre–güç çiftidir.
type Ranked struct {
	// ID, hücre kimliğidir.
	ID uuid.UUID
	// PowerDBm, gölgelemesiz alınan güçtür (ReceivedPowerDBm).
	PowerDBm float64
}

// Dominance, ızgara hücresi başına en güçlü K hücreyi önbellekleyen haritadır.
//
// Eşzamanlı kullanımda güvenlidir. Değerler saf fonksiyondur; önbellek
// yalnızca yeniden hesabı önler.
type Dominance struct {
	inv          *params.Inventory
	grid         *Grid
	utHeightM    float64
	topK         int
	strictDomain bool

	// maxEntries, önbelleğin üst sınırıdır; 0 = sınırsız.
	maxEntries int

	mu    sync.RWMutex
	cache map[geo.Axial][]Ranked
	// misses, gerçekten hesaplanan hücre sayısıdır (tanı amaçlı).
	misses int64
	// uncached, sınır dolduğu için önbelleğe alınamayan hesap sayısıdır.
	uncached int64
}

// DefaultMaxCacheEntries, önbelleğin varsayılan üst sınırıdır.
//
// # Neden bir sınır gerekiyor
//
// Bölge, r_max yarıçapında 180°'lik bir dilimdir ve kırsalda r_max ≈ 29 km'dir.
// Koşu boyunca 327 hücrenin bölgelerinin **birleşimi** 150 m ızgarada ~1,2
// milyon hücreye ulaşabilir; giriş başına ~350 bayt ile bu ~400 MB demektir.
// Paylaşımlı bir geliştirme makinesinde bu kabul edilemez.
//
// # Sınıra ulaşınca ne olur
//
// Hesap **yapılmaya devam eder**, yalnızca önbelleğe alınmaz. Yani sonuç
// değişmez ve determinizm korunur (TopAt saf bir fonksiyondur); yalnızca o
// hücreler her olayda yeniden hesaplanır. Bozulan tek şey hızdır, doğruluk
// değil — ve `Uncached()` sayacı durumun görünür kalmasını sağlar.
//
// 250.000 giriş ≈ 90 MB: kentsel senaryonun tamamını (~180.000 hücre, 50 m)
// karşılar, kırsalda ise en sık kullanılan bölgeyi tutar.
const DefaultMaxCacheEntries = 250_000

// MinTopK, haritanın tutması gereken en küçük derinliktir.
//
// İkiden az olamaz: serving hücre listenin başındaysa **ikinci** giriş en
// güçlü rakiptir. Tek girişle o durumda rakip bulunamaz ve kısıt sessizce
// devre dışı kalırdı.
const MinTopK = 2

// NewDominance, verilen envanter ve ızgara için boş bir baskınlık haritası kurar.
func NewDominance(inv *params.Inventory, grid *Grid, utHeightM float64, topK int) (*Dominance, error) {
	return NewBoundedDominance(inv, grid, utHeightM, topK, DefaultMaxCacheEntries)
}

// NewStrictDominance, envanterdeki her hücrenin 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1
// karma (LOS+NLOS) geçerlilik sınırları içinde olduğunu doğrular ve hücrelerin kendi
// `r_max` geçerlilik bölgesi (`<= 5 km`) dışındaki uzak noktalarda sessizce LOS/NLOS
// dışdeğerlemesi yapılmasını engelleyen strict baskınlık haritası kurar (Faz 2.1 Bölüm 2).
func NewStrictDominance(inv *params.Inventory, grid *Grid, utHeightM float64, topK int) (*Dominance, error) {
	d, err := NewBoundedDominance(inv, grid, utHeightM, topK, DefaultMaxCacheEntries)
	if err != nil {
		return nil, err
	}
	for _, c := range inv.Cells() {
		link := rf.Link{
			D2DM:    c.RMaxM,
			HBSm:    c.AntHeightM,
			HUTm:    utHeightM,
			FreqMHz: c.FreqMHz,
		}
		if err := rf.CheckMixedValidity(c.Model, link); err != nil {
			return nil, fmt.Errorf("baskınlık haritası reddedildi (hücre %s, r_max=%.1f m): %w: %v",
				c.ID, c.RMaxM, ErrOutOfDomain, err)
		}
	}
	d.strictDomain = true
	return d, nil
}

// StrictDomain, haritanın strict 3GPP geçerlilik kipinde çalışıp çalışmadığını bildirir.
func (d *Dominance) StrictDomain() bool { return d.strictDomain }

// NewBoundedDominance, önbellek üst sınırı açıkça verilen bir harita kurar.
//
// maxEntries ≤ 0 ise sınır yoktur. Sınırın aşılması **sonucu değiştirmez**;
// yalnızca sınırın ötesindeki hücreler her çağrıda yeniden hesaplanır.
func NewBoundedDominance(inv *params.Inventory, grid *Grid, utHeightM float64,
	topK, maxEntries int) (*Dominance, error) {
	switch {
	case inv == nil:
		return nil, fmt.Errorf("baskınlık haritası: envanter zorunlu")
	case grid == nil:
		return nil, fmt.Errorf("baskınlık haritası: ızgara zorunlu")
	case !(utHeightM > 0):
		return nil, fmt.Errorf("baskınlık haritası: alıcı yüksekliği pozitif olmalı (%g)", utHeightM)
	case inv.Len() == 0:
		return nil, fmt.Errorf("baskınlık haritası: envanter boş")
	}
	if topK < MinTopK {
		topK = MinTopK
	}
	return &Dominance{
		inv:        inv,
		grid:       grid,
		utHeightM:  utHeightM,
		topK:       topK,
		maxEntries: maxEntries,
		cache:      make(map[geo.Axial][]Ranked),
	}, nil
}

// MaxEntries, önbelleğin üst sınırını döndürür (0 = sınırsız).
func (d *Dominance) MaxEntries() int { return d.maxEntries }

// Uncached, sınır dolduğu için önbelleğe alınamayan hesap sayısını döndürür.
//
// Sıfırdan büyükse harita doymuştur: sonuçlar hâlâ doğrudur ama o hücreler
// her olayda yeniden hesaplanıyordur. Koşu raporunda görünmelidir.
func (d *Dominance) Uncached() int64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.uncached
}

// TopK, haritanın derinliğini döndürür.
func (d *Dominance) TopK() int { return d.topK }

// Cached, önbellekteki hücre sayısını döndürür (tanı ve başarım izlemesi).
func (d *Dominance) Cached() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.cache)
}

// Computed, gerçekten hesaplanan (önbelleğe girmiş) hücre sayısını döndürür.
func (d *Dominance) Computed() int64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.misses
}

// TopAt, ızgara hücresinin merkezindeki en güçlü K hücreyi döndürür.
//
// Dönen dilim **paylaşılır ve değiştirilmemelidir**: aynı hücreyi soran her
// çağrı aynı yedeği alır. Sıcak yolda kopyalamak, haritanın var oluş nedenini
// (ayırmasız arama) ortadan kaldırırdı.
func (d *Dominance) TopAt(a geo.Axial) []Ranked {
	d.mu.RLock()
	top, ok := d.cache[a]
	d.mu.RUnlock()
	if ok {
		return top
	}

	// Hesap kilit dışında yapılır: 300+ hücrelik tarama sırasında diğer
	// goroutine'ler önbelleği okuyabilmelidir.
	top = d.computeAt(a)

	d.mu.Lock()
	if existing, raced := d.cache[a]; raced {
		// Başka bir goroutine aynı hücreyi hesapladı. Sonuç aynıdır (saf
		// fonksiyon); mevcut yedek korunur ki dilim kimliği kararlı kalsın.
		d.mu.Unlock()
		return existing
	}
	if d.maxEntries > 0 && len(d.cache) >= d.maxEntries {
		// Önbellek doydu. Tahliye YAPILMAZ: hangi girişin atılacağı bir
		// politika kararıdır ve yanlış seçim maliyeti artırır. Bunun yerine
		// hesap önbelleksiz sürdürülür — sonuç aynı, yalnızca yavaş.
		d.uncached++
		d.mu.Unlock()
		return top
	}
	d.cache[a] = top
	d.misses++
	d.mu.Unlock()
	return top
}

// computeAt, tek bir ızgara hücresi için en güçlü K hücreyi tarar.
//
// Tam sıralama yerine K uzunluğunda sıralı bir eklemeli liste kullanılır:
// K ≈ 8 iken bu, 327 elemanı sıralamaktan belirgin biçimde ucuzdur ve ayırma
// sayısı bir tanedir.
func (d *Dominance) computeAt(a geo.Axial) []Ranked {
	p := d.grid.Center(a)
	cells := d.inv.Cells()

	// Kapasite K+1: eklemeli yerleştirme önce ekler, sonra kırpar; K+1 ile
	// hiçbir çağrıda yeniden ayırma olmaz.
	top := make([]Ranked, 0, d.topK+1)
	for i := range cells {
		if d.strictDomain && geo.Distance(p, cells[i].Site) > cells[i].RMaxM {
			// Simülatör best-server seçicisi (`radio.Selector.Select`) `d_2D > RMaxM`
			// olan hücreleri aday saymaz ve strict modda TR 38.901 geçerlilik sınırı
			// (`<= 5 km`) dışındaki bağlara LOS/NLOS ağırlığı hesaplanmaz.
			continue
		}
		r := Ranked{ID: cells[i].ID, PowerDBm: ReceivedPowerDBm(cells[i], p, d.utHeightM)}
		if len(top) == d.topK && !strongerThan(r, top[len(top)-1]) {
			continue // listenin en zayıfını bile geçemiyor
		}
		top = insertRanked(top, r, d.topK)
	}
	return top
}

// strongerThan, sıralamanın tam tanımıdır: önce güç, eşitlikte hücre kimliği.
//
// Eşitliğin kimlikle kırılması zorunludur — simetrik yapılandırmalarda (aynı
// site, aynı band) iki hücre bit düzeyinde aynı gücü alabilir ve seçim koşudan
// koşuya değişirse K10 düşer.
func strongerThan(a, b Ranked) bool {
	if a.PowerDBm != b.PowerDBm {
		return a.PowerDBm > b.PowerDBm
	}
	return a.ID.String() < b.ID.String()
}

// insertRanked, azalan sıralı listeye yerleştirir ve boyu K'da tutar.
//
// Liste çağrıdan önce sıralı olduğu için tek bir kabarcık geçişi yeterlidir.
func insertRanked(list []Ranked, r Ranked, k int) []Ranked {
	list = append(list, r)
	for i := len(list) - 1; i > 0 && strongerThan(list[i], list[i-1]); i-- {
		list[i], list[i-1] = list[i-1], list[i]
	}
	if len(list) > k {
		list = list[:k]
	}
	return list
}

// MarginDB, verilen ızgara hücresindeki serving–en güçlü rakip marjıdır Δ(p).
//
// servingPowerDBm çağıran tarafından zaten hesaplanmıştır (w_rad'ın kapsama
// çarpımı onu kullanır); yeniden hesaplanmaz.
//
// Serving dışında hiçbir hücre yoksa +Inf döner ve kısıt uygulanmaz — eski
// yolun "|N| = 0 ise w_nbr = 1" kuralıyla aynı davranış.
func (d *Dominance) MarginDB(servingID uuid.UUID, servingPowerDBm float64, a geo.Axial) float64 {
	for _, r := range d.TopAt(a) {
		if r.ID != servingID {
			return servingPowerDBm - r.PowerDBm
		}
	}
	return math.Inf(1)
}

// BruteForceTopAt, önbelleğe hiç bakmadan doğrudan hesaplar.
//
// Yalnızca doğrulama içindir: harita ile brute-force arasındaki eşitlik
// TestDominance_MatchesBruteForce'ta sınanır. Üretim yolu TopAt'tır.
func (d *Dominance) BruteForceTopAt(a geo.Axial) []Ranked {
	return d.computeAt(a)
}

// NeighbourFrom, hazır bir Δ(p) marjından komşu kısıtı ağırlığını döndürür.
//
// Neighbour ile aynı formüldür; farkı marjı kendisi hesaplamamasıdır.
func NeighbourFrom(marginDB float64, cfg Config) float64 {
	if math.IsInf(marginDB, 1) {
		return 1
	}
	return NormalCDF(marginDB / (cfg.SigmaEffDB() * sqrt2))
}
