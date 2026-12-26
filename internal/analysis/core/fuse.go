// T-E10-01 — Çok-olaylı posterior birleştirme (ADR-40).
//
// Tek bir aboneye ait birden çok HTS kaydını tek bir olasılık kütlesinde
// birleştirir. Matematiksel model Faz 3A/3A-2 deneylerinde **ölçülerek**
// seçilmiştir; burada icat edilen bir şey yoktur.
//
//	log P(p | E) = log P_öncül(p) + α(d) · Σ_{o ∈ D(E)} log L_o(p)
//
//	E     olay kümesi
//	D(E)  AYRIK gözlemler — (cell_id, ta_value) demetleri
//	d     |D(E)|, etkin gözlem sayısı
//	α(d)  bağımlılık düzeltmesi (kalibre edilir; α(1) ≡ 1)
//
// # Neden ayrık gözlem üzerinden
//
// Gölgeleme alanı konumun **deterministik** fonksiyonudur
// (internal/simulator/radio/shadowing.go): aynı blokta duran bir hedef her
// olayda birebir aynı S ve LOS değerini görür. Dolayısıyla p verildiğinde
// gözlem rastgele değildir:
//
//	P(o₁, o₂ | p) = P(o₁ | p)   eğer o₁ = o₂
//
// Naif çarpım bunun yerine L(p)² der. Experiment 0 farkı ölçtü: aynı gözlem
// oranı Δt ≤ 15 dk'da %59,8, aynı gölgeleme oranı %50,6; naif çarpımda
// nominal %90 konturunun gerçek kapsaması N=16'da **%29,8**'e düşüyor.
// Ayrık sayım bunu %48,6'ya çıkarıyor — gerekli ama tek başına yeterli değil,
// kalan artık bağımlılığı α emer.
//
// # Neden öncül burada görünmüyor
//
// `Estimate` çıktısı zaten **normalize edilmiş** bir posteriordur ve öncülü
// bölge üzerinde tekdüzedir. Tekdüze öncül altında normalize kütlelerin
// çarpımı, ham olabilirliklerin çarpımına yeniden normalizasyona kadar
// **özdeştir**:
//
//	Π mass_k = (Π L_k)·1{∩R} / Π Z_k        Π Z_k sabit → normalizasyonda düşer
//
// Bu yüzden Fuse ham olabilirliğe erişmek zorunda değildir ve `Estimate`
// hiç değişmemiştir. Bilgilendirici bir öncül eklenirse bu eşdeğerlik bozulur
// ve burası yeniden ele alınmalıdır.
//
// # Destek kesişimdir
//
// Bir hücre herhangi bir gözlemin arama bölgesinde yoksa, o gözlem oraya
// sıfır olasılık atamıştır ve çarpım sıfırdır. Sonuç: supp(fused) = ∩ supp(L_o).
// Kesişim boşalırsa **açık hata** döner — sessizce boş kütle üretilmez.

package core

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/density"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/params"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/geo"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// ─── Gözlem ───────────────────────────────────────────────────────────────────

// Observation, kütle üretimini belirleyen demettir.
//
// `Record`'un kütleyi etkileyen **alt kümesidir**: `EventID`, `Time`,
// `PseudoMSISDN` ve olay tipi `Estimate`'e hiç girmez. "İki olay aynı bilgiyi
// mi taşıyor" sorusunun kod düzeyindeki tanımı budur — aynı demet, bit
// düzeyinde aynı kütle haritası.
//
// TAValue işaretçi değil değerdir: nil ve "TA yok" ayrımı NoTA ile temsil
// edilir, böylece demet karşılaştırılabilir (comparable) kalır ve harita
// anahtarı olabilir.
type Observation struct {
	CellID     uuid.UUID
	TAValue    int
	Technology ta.Technology
}

// NoTA, kayıtta TA olmadığını belirten sentinel değerdir.
//
// −1 seçilmiştir: geçerli TA değerleri negatif olamaz (pkg/ta), dolayısıyla
// çakışma imkânsızdır.
const NoTA = -1

// ObservationOf, kayıttan gözlem demetini çıkarır.
func ObservationOf(rec Record) Observation {
	o := Observation{CellID: rec.CellID, TAValue: NoTA, Technology: rec.Technology}
	if rec.TAValue != nil {
		o.TAValue = *rec.TAValue
	}
	return o
}

// record, gözlemi motorun anlayacağı kayda çevirir.
func (o Observation) record(eventID uuid.UUID) Record {
	rec := Record{EventID: eventID, CellID: o.CellID, Technology: o.Technology}
	if o.TAValue != NoTA {
		v := o.TAValue
		rec.TAValue = &v
	}
	return rec
}

// less, kanonik sıralamadır.
//
// Permütasyon değişmezliği bununla **inşa edilir**, umut edilmez: kayan nokta
// toplaması birleşmeli olmadığı için girdi sırası korunsaydı
// Fuse(e1,e2) ≠ Fuse(e2,e1) olabilirdi.
func (o Observation) less(b Observation) bool {
	if o.CellID != b.CellID {
		return o.CellID.String() < b.CellID.String()
	}
	if o.TAValue != b.TAValue {
		return o.TAValue < b.TAValue
	}
	return o.Technology < b.Technology
}

// ─── Zaman damgalı kayıt ──────────────────────────────────────────────────────

// TimedRecord, bir kaydı gözlem penceresi için zamanıyla eşler.
//
// # Neden Record'a alan eklenmedi
//
// `core.Record` **kasten** zaman damgası taşımaz (estimate.go, İ-7): imzada
// zaman olsaydı iki sürücü (Kafka consumer ve replay) arasında ince farklar
// oluşabilir ve K10'un S3 karşılığı zayıflardı. Pencere ise yalnızca
// birleştirme katmanının derdidir.
//
// Bu yüzden zaman **sarmalayıcıda** taşınır: `Record` değişmez, `Estimate`
// hiç etkilenmez ve pencere mantığı tek bir yerde kalır.
type TimedRecord struct {
	Record
	// Time, kaydın zaman damgasıdır (hts_records.time).
	//
	// Sıfır değeri "zaman bilinmiyor" demektir; pencere istenmişse hata verir,
	// istenmemişse yok sayılır.
	Time time.Time
}

// Timed, kayıtları zamansız TimedRecord'lara sarar.
//
// Pencere kullanılmayan çağrılar için kolaylıktır.
func Timed(recs []Record) []TimedRecord {
	out := make([]TimedRecord, len(recs))
	for i, r := range recs {
		out[i] = TimedRecord{Record: r}
	}
	return out
}

// ─── α modeli ─────────────────────────────────────────────────────────────────

// AlphaModel, ayrık gözlem sayısından bağımlılık düzeltmesine eşlemedir.
//
// # α(1) ≡ 1 TANIM GEREĞİDİR, ölçüm değil
//
// α, gözlemler **arasındaki** artık bağımlılığı düzeltir. Tek gözlemde
// düzeltilecek bir bağımlılık yoktur. Tek-olay modelinin kalibrasyonu λ'nın
// işidir (ADR-02) ve o hatayı α'ya yüklemek, iki farklı düzeltmeyi tek
// katsayıda karıştırmak olurdu.
//
// Kalibrasyon α(1) ≠ 1 ölçerse bu, λ*'ın kaymış olduğunun **kanıtıdır** ve
// λ yeniden kalibre edilmelidir; α ile örtülmemelidir.
type AlphaModel struct {
	// ByDistinct[d] = α(d), d ≥ 2 için. Boş dilim "düzeltme yok" demektir
	// (α ≡ 1), yani saf ayrık-gözlem çarpımı (Experiment 0'ın `dedup` varyantı).
	ByDistinct map[int]float64
}

// At, verilen ayrık gözlem sayısı için α döndürür.
//
// d ≤ 1 → 1 (tanım gereği). Tabloda yoksa **en büyük tanımlı d**'nin değeri
// kullanılır: bağımlılık d ile artar, dolayısıyla en muhafazakâr (en küçük)
// bilinen α'ya tutunmak, tabloda olmayan bir d için 1 varsaymaktan güvenlidir.
func (a AlphaModel) At(d int) float64 {
	if d <= 1 {
		return 1
	}
	if v, ok := a.ByDistinct[d]; ok {
		return v
	}
	best, bestD := 1.0, 0
	for k, v := range a.ByDistinct {
		if k <= d && k > bestD {
			best, bestD = v, k
		}
	}
	return best
}

// Validate, α tablosunun kullanılabilir olduğunu denetler.
func (a AlphaModel) Validate() error {
	for d, v := range a.ByDistinct {
		if d < 2 {
			return fmt.Errorf("α modeli: d ≥ 2 olmalı (%d) — α(1) tanım gereği 1'dir", d)
		}
		if !(v > 0 && v <= 1) || math.IsNaN(v) {
			return fmt.Errorf("α modeli: α(%d) = %g, (0,1] aralığında olmalı", d, v)
		}
	}
	return nil
}

// ─── d_max politikası ─────────────────────────────────────────────────────────

// DMaxPolicy, ayrık gözlem sayısı sınırı aştığında ne yapılacağıdır.
type DMaxPolicy uint8

const (
	// DMaxError, sınır aşıldığında hata döndürür (varsayılan).
	//
	// Kalibrasyon d_max'ın ÖTESİNDE hiçbir α ölçmemiştir; oradaki bir sonuç
	// kalibre değildir. Sessizce üretmektense açıkça reddetmek, mevcut
	// `Normalize`'ın disiplininin ("bölgedeki hiçbir nokta kaydı açıklamıyor")
	// devamıdır.
	DMaxError DMaxPolicy = iota
	// DMaxTruncate, kanonik sırada ilk d_max gözlemi kullanır ve
	// `Result.Truncated` bayrağını kaldırır.
	DMaxTruncate
)

// ─── Seçenekler ───────────────────────────────────────────────────────────────

// FuseOptions, birleştirmenin parametreleridir.
//
// `Options` gömülüdür: birleştirme, tek-olay motorunun **üstüne** kurulur ve
// aynı λ, arama genişliği, baskınlık haritası ve w_ang ayarını kullanır.
// İki yolun ayrışması, birleşik posteriorun tek-olay posterioruyla
// karşılaştırılamaz hâle gelmesi demek olurdu.
type FuseOptions struct {
	Options

	// Alpha, bağımlılık düzeltmesidir. Sıfır değeri α ≡ 1 demektir (saf
	// ayrık-gözlem çarpımı) — Experiment 0'da ölçülen ve naif çarpımdan
	// belirgin biçimde iyi olan varyant.
	Alpha AlphaModel

	// MaxDistinct, kabul edilen en büyük ayrık gözlem sayısıdır (d_max).
	// 0 = sınırsız.
	MaxDistinct int

	// DMaxPolicy, sınır aşıldığındaki davranıştır.
	DMaxPolicy DMaxPolicy

	// Window, gözlem penceresidir. 0 = pencere uygulanmaz.
	//
	// İlk kaydın zamanından itibaren [t₀, t₀+W) aralığındaki kayıtlar alınır;
	// dışındakiler **sessizce atılmaz**, `Result.ExcludedByWindow` sayacında
	// görünür.
	//
	// Pencere durağan hedef varsayımının taşıyıcısıdır: W büyüdükçe hedefin
	// yer değiştirme olasılığı artar ve tek-konum modeli geçersizleşir.
	Window time.Duration
}

// ─── Sonuç ────────────────────────────────────────────────────────────────────

// FuseResult, birleştirmenin çıktısı ve izidir.
//
// İz alanları (ADR-40) zorunludur: bir birleşik posterior, hangi olaylardan,
// hangi λ ve α ile, hangi pencerede üretildiği bilinmeden yeniden
// üretilemez ve dolayısıyla bilimsel bir sonuç sayılamaz.
type FuseResult struct {
	// Mass, hücre başına olasılık kütlesidir; Σ = 1 ± MassTolerance.
	Mass map[geo.Axial]float64

	// EventCount, girdi kayıt sayısıdır (pencere süzgecinden ÖNCE).
	EventCount int
	// UsedEventIDs, kütleye katkı veren kayıtların kimlikleridir (kanonik sıralı).
	UsedEventIDs []uuid.UUID
	// Observations, kullanılan ayrık gözlemlerdir (kanonik sıralı).
	Observations []Observation
	// DistinctCount, |D(E)| — etkin gözlem sayısı.
	DistinctCount int

	// Alpha, uygulanan α(d) değeridir.
	Alpha float64
	// Lambda, kullanılan λ'dır (Options.Config.Lambda).
	Lambda float64
	// Window, uygulanan pencere (0 = uygulanmadı).
	Window time.Duration
	// FirstEventAt / LastEventAt, kullanılan kayıtların zaman aralığıdır.
	FirstEventAt time.Time
	LastEventAt  time.Time

	// CellCount, kesişimdeki hücre sayısıdır.
	CellCount int
	// TAUsed, en az bir gözlemde TA halkasının etkin olduğunu bildirir.
	TAUsed bool
	// SkippedCount, kütlesi üretilemeyen gözlem sayısıdır (ör. envanterde
	// olmayan hücre — enjeksiyon kural 1).
	SkippedCount int
	// ExcludedByWindow, pencere dışında kaldığı için atılan kayıt sayısıdır.
	ExcludedByWindow int
	// Truncated, d_max nedeniyle gözlem düşürüldüğünü bildirir.
	Truncated bool

	// Duration, birleştirmenin duvar saati süresidir.
	//
	// Sonucun **belirlenimciliğine dâhil değildir**: aynı girdi aynı kütleyi
	// verir, ama aynı süreyi vermez. Karşılaştırma ve golden testler kütleye
	// bakar; bu alan yalnızca gözlemlenebilirlik içindir (ADR-40).
	Duration time.Duration
}

// ─── Birleştirme ──────────────────────────────────────────────────────────────

// Fuse, aynı hedefe ait kayıtları tek bir posteriorda birleştirir.
//
// Adımlar:
//
//  1. Pencere süzgeci (varsa)
//  2. Ayrık gözlemlere indirgeme + kanonik sıralama
//  3. d_max politikası
//  4. Gözlem başına Estimate (aynı demet bir kez hesaplanır)
//  5. Kesişim üzerinde log-uzayı ağırlıklı toplam
//  6. log-sum-exp normalizasyonu
//
// Çağıranın kayıtları önceden sıralaması **gerekmez**: sonuç girdi
// permütasyonundan bağımsızdır.
func Fuse(recs []TimedRecord, inv *params.Inventory, grid *density.Grid,
	opts FuseOptions) (FuseResult, error) {

	if inv == nil || grid == nil {
		return FuseResult{}, fmt.Errorf("birleştirme: envanter ve ızgara zorunlu")
	}
	if len(recs) == 0 {
		return FuseResult{}, fmt.Errorf("birleştirme: kayıt kümesi boş")
	}
	if err := opts.Config.Validate(); err != nil {
		return FuseResult{}, fmt.Errorf("birleştirme: %w", err)
	}
	if err := opts.Alpha.Validate(); err != nil {
		return FuseResult{}, fmt.Errorf("birleştirme: %w", err)
	}
	if opts.MaxDistinct < 0 {
		return FuseResult{}, fmt.Errorf("birleştirme: d_max negatif olamaz (%d)", opts.MaxDistinct)
	}
	if opts.Window < 0 {
		return FuseResult{}, fmt.Errorf("birleştirme: pencere negatif olamaz (%s)", opts.Window)
	}

	started := time.Now()
	res := FuseResult{
		EventCount: len(recs),
		Lambda:     opts.Config.Lambda,
		Window:     opts.Window,
	}

	// 1. Pencere süzgeci
	kept, excluded, err := applyWindow(recs, opts.Window)
	if err != nil {
		return FuseResult{}, err
	}
	res.ExcludedByWindow = excluded
	if len(kept) == 0 {
		return FuseResult{}, fmt.Errorf("birleştirme: pencere (%s) hiçbir kaydı içermiyor", opts.Window)
	}

	// 2. Ayrık gözlemler — kanonik sırada
	distinct, byObs := distinctObservations(kept)

	// 3. d_max
	if opts.MaxDistinct > 0 && len(distinct) > opts.MaxDistinct {
		if opts.DMaxPolicy == DMaxError {
			return FuseResult{}, fmt.Errorf(
				"birleştirme: ayrık gözlem sayısı d = %d, d_max = %d sınırını aşıyor — "+
					"bu aralıkta α kalibre edilmemiştir (ADR-40)",
				len(distinct), opts.MaxDistinct)
		}
		distinct = distinct[:opts.MaxDistinct]
		res.Truncated = true
	}

	// 4. Gözlem başına kütle
	single := opts.Options
	masses := make([]map[geo.Axial]float64, 0, len(distinct))
	used := make([]Observation, 0, len(distinct))
	for _, o := range distinct {
		// EventID yalnızca hata iletisinde kullanılır; ilk katkı veren kaydın
		// kimliği verilir ki hata izlenebilir olsun.
		out, err := Estimate(o.record(byObs[o][0].EventID), inv, grid, single)
		if err != nil {
			// Kütlesi üretilemeyen gözlem atlanır (envanterde olmayan hücre).
			// Sessiz değildir: SkippedCount'ta görünür.
			res.SkippedCount++
			continue
		}
		masses = append(masses, out.Mass)
		used = append(used, o)
		if out.TAUsed {
			res.TAUsed = true
		}
	}
	if len(masses) == 0 {
		return FuseResult{}, fmt.Errorf(
			"birleştirme: %d gözlemin hiçbiri için kütle üretilemedi", len(distinct))
	}

	res.Observations = used
	res.DistinctCount = len(used)
	res.Alpha = opts.Alpha.At(res.DistinctCount)

	// 5–6. Log-uzayı toplam + normalizasyon
	mass, cells, err := combineLog(masses, res.Alpha)
	if err != nil {
		return FuseResult{}, err
	}
	res.Mass = mass
	res.CellCount = cells

	// İz: katkı veren kayıtlar ve zaman aralığı
	res.UsedEventIDs, res.FirstEventAt, res.LastEventAt = traceOf(used, byObs)
	res.Duration = time.Since(started)
	return res, nil
}

// applyWindow, ilk kaydın zamanından itibaren W penceresini uygular.
//
// Pencere ucu **hariçtir** ([t₀, t₀+W)) — `pkg/ta`'nın halka tanımıyla aynı
// yön. Kayıtlar önce zamana göre sıralanır, böylece "ilk kayıt" girdi
// sırasından bağımsızdır (permütasyon değişmezliği).
func applyWindow(recs []TimedRecord, window time.Duration) ([]TimedRecord, int, error) {
	if window == 0 {
		return recs, 0, nil
	}

	sorted := append([]TimedRecord(nil), recs...)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].Time.Equal(sorted[j].Time) {
			return sorted[i].Time.Before(sorted[j].Time)
		}
		return sorted[i].EventID.String() < sorted[j].EventID.String()
	})

	if sorted[0].Time.IsZero() {
		return nil, 0, fmt.Errorf("birleştirme: pencere istendi ama kayıtlarda zaman damgası yok")
	}

	limit := sorted[0].Time.Add(window)
	var kept []TimedRecord
	for _, r := range sorted {
		if r.Time.Before(limit) {
			kept = append(kept, r)
		}
	}
	return kept, len(sorted) - len(kept), nil
}

// distinctObservations, kayıtları ayrık gözlemlere indirger.
//
// Dönen dilim kanonik sıralıdır ve harita, gözlem başına katkı veren
// kayıtları taşır (iz için).
func distinctObservations(recs []TimedRecord) ([]Observation, map[Observation][]TimedRecord) {
	byObs := make(map[Observation][]TimedRecord, len(recs))
	for _, r := range recs {
		o := ObservationOf(r.Record)
		byObs[o] = append(byObs[o], r)
	}

	out := make([]Observation, 0, len(byObs))
	for o := range byObs {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].less(out[j]) })

	// Her gözlemin kayıtları da kanonik sıraya alınır.
	for o := range byObs {
		rs := byObs[o]
		sort.Slice(rs, func(i, j int) bool {
			return rs[i].EventID.String() < rs[j].EventID.String()
		})
	}
	return out, byObs
}

// combineLog, kütleleri log-uzayında ağırlıklı toplar ve normalize eder.
//
//	ℓ(p) = α · Σ_o log mass_o(p)          p ∈ ∩ supp(mass_o)
//	sonuç = exp(ℓ − max ℓ) / Σ exp(ℓ − max ℓ)
//
// # Neden log-uzayı
//
// Doğrudan çarpım underflow eder. Kuyruk hücrelerinin kütlesi Φ(−10) ≈ 8e−24
// mertebesine iner; d = 13'te (8e−24)^13 float64'ün alt sınırının (≈5e−324)
// altına düşer ve **sessizce sıfırlanır**. Sessiz sıfır, desteği daraltır ve
// %95/%99 konturlarını bozar. d ≈ 65–108'de ise toplam sıfırlanır ve
// normalizasyon hata verir. Log-uzayı ikisini de ortadan kaldırır.
//
// # Neden kanonik hücre sırası
//
// Kahan toplaması bile sıraya duyarlıdır. Hücreler (r, q) sırasına dizilir,
// böylece aynı girdi bit düzeyinde aynı çıktıyı verir (K10).
func combineLog(masses []map[geo.Axial]float64, alpha float64) (map[geo.Axial]float64, int, error) {
	if len(masses) == 0 {
		return nil, 0, fmt.Errorf("birleştirme: kütle listesi boş")
	}
	if !(alpha > 0) || math.IsNaN(alpha) || math.IsInf(alpha, 0) {
		return nil, 0, fmt.Errorf("birleştirme: α pozitif ve sonlu olmalı (%g)", alpha)
	}

	// Tek gözlem ve düzeltme yoksa kimlik: log/exp gidiş-dönüşü **atlanır**.
	//
	// exp(log x) x'e bit düzeyinde eşit değildir; bu kısayol N=1 özdeşliğini
	// yaklaşık değil **kesin** kılar (AC1) ve gereksiz hesabı da önler.
	if len(masses) == 1 && alpha == 1 {
		out := make(map[geo.Axial]float64, len(masses[0]))
		for c, v := range masses[0] {
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, 0, fmt.Errorf("birleştirme: hücre %v kütlesi geçersiz (%g)", c, v)
			}
			out[c] = v
		}
		return out, len(out), nil
	}

	// En küçük haritadan başla: kesişim ondan büyük olamaz.
	smallest := 0
	for i := range masses {
		if len(masses[i]) < len(masses[smallest]) {
			smallest = i
		}
	}

	type cellLog struct {
		cell geo.Axial
		val  float64
	}
	logs := make([]cellLog, 0, len(masses[smallest]))

	for cell := range masses[smallest] {
		sum, ok := 0.0, true
		for _, m := range masses {
			v, present := m[cell]
			if !present {
				ok = false // kesişim dışında
				break
			}
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				return nil, 0, fmt.Errorf("birleştirme: hücre %v kütlesi geçersiz (%g)", cell, v)
			}
			if v == 0 {
				ok = false // log(0) = −Inf → çarpım sıfır
				break
			}
			sum += math.Log(v)
		}
		if ok {
			logs = append(logs, cellLog{cell, alpha * sum})
		}
	}
	if len(logs) == 0 {
		return nil, 0, fmt.Errorf(
			"birleştirme: %d gözlemin ortak desteği boş — kayıtlar aynı hedefe ait "+
				"olmayabilir ya da pencere çok geniş", len(masses))
	}

	sort.Slice(logs, func(i, j int) bool {
		if logs[i].cell.R != logs[j].cell.R {
			return logs[i].cell.R < logs[j].cell.R
		}
		return logs[i].cell.Q < logs[j].cell.Q
	})

	maxLog := math.Inf(-1)
	for _, l := range logs {
		if l.val > maxLog {
			maxLog = l.val
		}
	}
	if math.IsInf(maxLog, 0) || math.IsNaN(maxLog) {
		return nil, 0, fmt.Errorf("birleştirme: log-kütle sonlu değil (%g)", maxLog)
	}

	vals := make([]float64, len(logs))
	for i, l := range logs {
		vals[i] = math.Exp(l.val - maxLog)
	}
	total := density.KahanSum(vals)
	if !(total > 0) || math.IsInf(total, 0) || math.IsNaN(total) {
		return nil, 0, fmt.Errorf("birleştirme: normalizasyon toplamı geçersiz (%g)", total)
	}

	out := make(map[geo.Axial]float64, len(logs))
	for i, l := range logs {
		out[l.cell] = vals[i] / total
	}
	return out, len(out), nil
}

// traceOf, kullanılan kayıtların kimliklerini ve zaman aralığını çıkarır.
func traceOf(used []Observation, byObs map[Observation][]TimedRecord) ([]uuid.UUID, time.Time, time.Time) {
	var ids []uuid.UUID
	var first, last time.Time

	for _, o := range used {
		for _, r := range byObs[o] {
			ids = append(ids, r.EventID)
			if r.Time.IsZero() {
				continue
			}
			if first.IsZero() || r.Time.Before(first) {
				first = r.Time
			}
			if last.IsZero() || r.Time.After(last) {
				last = r.Time
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids, first, last
}

// ─── Şekiller ─────────────────────────────────────────────────────────────────

// FusedShapes, birleşik posteriordan kontur şekillerini üretir.
//
// # B0/B1 KASTEN YOKTUR
//
// Taban çizgileri tek bir serving hücrenin geometrisidir (daire ve dilim);
// birleşik posteriorda "serving hücre" diye tek bir şey yoktur. Uydurma bir
// taban çizgisi K2/K3 karşılaştırmasını anlamsız kılardı. Bu yüzden çıktı
// yalnızca M yöntemidir ve olay başına 5 satır değişmezine (ADR-01) hiç
// dokunmaz — birleşik satırlar ayrı bir varlıktır.
func FusedShapes(res FuseResult, inv *params.Inventory, grid *density.Grid,
	levels []float64) ([]Shape, error) {

	if inv == nil || grid == nil {
		return nil, fmt.Errorf("birleşik tahmin: envanter ve ızgara zorunlu")
	}
	projector := inv.Projector()
	if projector == nil {
		return nil, fmt.Errorf("birleşik tahmin: envanterin izdüşümü yok")
	}
	if len(res.Mass) == 0 {
		return nil, fmt.Errorf("birleşik tahmin: kütle boş")
	}

	contours, err := Contours(res.Mass, grid, levels)
	if err != nil {
		return nil, fmt.Errorf("birleşik tahmin: %w", err)
	}

	shapes := make([]Shape, 0, len(contours))
	for _, c := range contours {
		mp, err := grid.Polygonize(c.Cells)
		if err != nil {
			return nil, fmt.Errorf("birleşik tahmin (%.2f): %w", c.Level, err)
		}
		shapes = append(shapes, shapeFrom(MethodM, c.Level, mp, c.Centroid, projector, res.TAUsed))
	}
	return shapes, nil
}
