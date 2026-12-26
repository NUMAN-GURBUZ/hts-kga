// T-E02-01 — Senaryo YAML şeması ve yükleyici (ADR-17, O-01).
//
// Yükleme sırası:
//  1. YAML strict decode (bilinmeyen alan → hata; sessiz yazım hatası olmaz)
//  2. morphology → MorphologyProfile factory (ADR-17)
//  3. YAML'daki override alanları profile uygulanır
//  4. Bütünsel doğrulama (profil + senaryo)
package config

import (
	"bytes"
	"fmt"
	"math"
	"os"

	"gopkg.in/yaml.v3"
)

// ─── YAML şeması ──────────────────────────────────────────────────────────────

// RunSection, koşu kimliği ve determinizm ayarları (ADR-05, K10).
type RunSection struct {
	Scenario string `yaml:"scenario"` // A/B/C/D — run_config.scenario kısıtı
	Name     string `yaml:"name"`
	Seed     int64  `yaml:"seed"` // deterministik tekrarlanabilirlik
}

// AreaSection, kapsama alanı tanımı (ADR-08).
type AreaSection struct {
	OriginLat float64 `yaml:"origin_lat"`
	OriginLon float64 `yaml:"origin_lon"`
	RadiusKM  float64 `yaml:"radius_km"` // profil AreaRadiusKM'yi ezer
}

// SimulationSection, ajan ve zaman ayarları.
type SimulationSection struct {
	Agents       int `yaml:"agents"`
	DurationDays int `yaml:"duration_days"`
	TickMinutes  int `yaml:"tick_minutes"`
}

// NetworkSection, şebeke envanteri ayarları.
//
// İşaretçi alanlar opsiyonel profil override'larıdır (ADR-17): YAML'da yoksa
// MorphologyProfile varsayılanı geçerlidir.
type NetworkSection struct {
	SitesMin int `yaml:"sites_min"`
	SitesMax int `yaml:"sites_max"`

	// RxSensitivityDBm (`rx_sensitivity_dbm`), HTS-KGA simülasyon ve analiz
	// motorunda **etkin kapsama / bağlantı edinim eşiği** (effective link-acquisition
	// threshold) olarak kullanılır; 20 MHz tam taşıyıcı ısıl gürültü tabanı
	// (`P_REFSENS ≈ -94 dBm`, 3GPP TS 36.101 Tablo 7.3.1-1) ile özdeş DEĞİLDİR
	// (bkz. Faz 2.1 Bölüm 3). İsteğe bağlı `effective_coverage_threshold_dbm`
	// alanı aynı eşiği açık adıyla tanımlamak için eşdeğer olarak desteklenir.
	RxSensitivityDBm              float64  `yaml:"rx_sensitivity_dbm"`
	EffectiveCoverageThresholdDBm *float64 `yaml:"effective_coverage_threshold_dbm"`

	// ── Opsiyonel profil override'ları ──
	InterSiteDistanceM *float64   `yaml:"inter_site_distance_m"`
	AntHeightM         *float64   `yaml:"ant_height_m"`
	PropagationModel   *string    `yaml:"propagation_model"`
	FreqBands          []FreqBand `yaml:"freq_bands"`
	BeamWidthDeg       *float64   `yaml:"beam_width_deg"`
	TiltDeg            *float64   `yaml:"tilt_deg"`
	EIRPdBm            *float64   `yaml:"eirp_dbm"`
	RMaxM              *float64   `yaml:"r_max_m"` // T-E02-05: açık r_max override'ı
}

// EffectiveRxThresholdDBm, etkin kapsama/edinim eşiğini döndürür.
func (n NetworkSection) EffectiveRxThresholdDBm() float64 {
	if n.EffectiveCoverageThresholdDBm != nil {
		return *n.EffectiveCoverageThresholdDBm
	}
	return n.RxSensitivityDBm
}

// RadioSection, yayılım, gölgeleme ve 3GPP model geçerlilik (validity) ayarları.
type RadioSection struct {
	ShadowingSigmaDB float64 `yaml:"shadowing_sigma_db"` // σ_nominal; σ_eff = λ·σ_nominal
	DMaxKM           float64 `yaml:"d_max_km"`           // profil LOS DMaxKM'yi ezer
	DMaxNLOSKM       float64 `yaml:"d_max_nlos_km"`      // opsiyonel; profil NLOS DMaxNLOSKM'yi ezer

	// MaxSupportKM, link bütçesinden çözülen `r_max` yarıçapına uygulanacak
	// açık model-içi aday destek üst sınırıdır (km, örn. karma RMa/UMa için 5 km).
	// 0 ise link bütçesi çözümü kırpılmaz (out-of-domain duyarlılık modu).
	MaxSupportKM float64 `yaml:"max_support_km"`

	// StrictModelValidity, etkinleştirildiğinde (`true`) hem envanter üretiminde
	// hem analiz/deney katmanında 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1 LOS ve NLOS
	// geçerlilik sınırlarını aşan hücre veya aday bağlara sessizce dışdeğerleme
	// yapılmasını engeller (fail-closed, Faz 2.1 Bölüm 2).
	StrictModelValidity bool `yaml:"strict_model_validity"`
}

// TimingAdvanceSection, TA ayarları (senaryo A/C açık, B/D kapalı).
type TimingAdvanceSection struct {
	Enabled    bool   `yaml:"enabled"`
	Technology string `yaml:"technology"` // LTE | GSM
}

// SampleSection, kalibrasyon/doğrulama örneklem büyüklükleri (ADR-14).
type SampleSection struct {
	CalibrationEvents int `yaml:"calibration_events"`
	ValidationEvents  int `yaml:"validation_events"` // 0 = 'V' kümesinin tamamı
}

// AnalysisSection, analiz motoru ayarları (ADR-07, ADR-03, ADR-14, ADR-36).
type AnalysisSection struct {
	GridResolutionM  float64       `yaml:"grid_resolution_m"` // hex merkez-merkez (ADR-07)
	ContourLevels    []float64     `yaml:"contour_levels"`
	NeighborMaxCount int           `yaml:"neighbor_max_count"`
	Sample           SampleSection `yaml:"sample"`

	// SearchWidthDeg, analiz **arama bölgesinin** açıklığıdır (derece, ADR-36).
	//
	// Sektörün fiziksel 3 dB hüzme genişliği DEĞİLDİR ve onunla
	// karıştırılmamalıdır. Hüzme genişliği anten desenini (w_ang) ve B1 taban
	// çizgisini tanımlar; bu alan yalnızca "hangi ızgara hücreleri aday olarak
	// değerlendirilecek" sorusunu yanıtlar.
	//
	// # Neden 65° yanlıştı
	//
	// Bir sitedeki üç sektör aynı konumu, anten yüksekliğini, eğimi, EIRP'yi,
	// LOS durumunu ve gölgelemeyi paylaşır (T-E02-11: ortam site düzeyinde
	// çözülür). Aralarındaki tek fark anten deseni ve frekanstır, dolayısıyla
	// site içi best-server kararı azimuta düşer ve her sektör **120°**'lik bir
	// dilime hizmet eder (Σ = 360°). Arama bölgesi 65° iken kapsamanın üst
	// sınırı 3·65/360 = %54,2'dir — ölçülen B1 kapsaması %57,7–60,4 ile bu
	// tavanı doğruluyor. λ bu açığı kapatamaz (ADR-25).
	//
	// Varsayılan 180°, 120°'lik dilimi ve frekans asimetrisi payını (en kötü
	// hâlde ~64,7° yarı açıklık) tamamen kapsar. Sert kesim yerine kütlenin
	// şeklini w_nbr verir: başka bir hücrenin baskın olduğu bölge zaten
	// bastırılır.
	//
	// 0 veya belirtilmemiş ise DefaultSearchWidthDeg uygulanır.
	SearchWidthDeg float64 `yaml:"search_width_deg"`

	// IncludeAngular, açısal anten ağırlığının (`w_ang`) olasılık çarpımına
	// katılıp katılmayacağını belirleyen **tek doğruluk kaynağıdır** (ADR-39).
	//
	// Nil/belirtilmemiş ise ADR-39 üretim kararı olan `DefaultIncludeAngular`
	// (`false`) uygulanır: anten hüzme zayıflaması `P_s(p)` ve `Δ(p)` içinde
	// zaten yer aldığından üçüncü kez çarpılmaz. Kontrollü karşılaştırma
	// deneyleri YAML'da açıkça `include_angular: true` veya `false` verebilir.
	IncludeAngular *bool `yaml:"include_angular"`
}

// EffectiveIncludeAngular, aktif deney/kalibrasyon yapılandırmasındaki kanonik
// `IncludeAngular` değerini döndürür (varsayılan: `false`, ADR-39).
func (a AnalysisSection) EffectiveIncludeAngular() bool {
	if a.IncludeAngular != nil {
		return *a.IncludeAngular
	}
	return DefaultIncludeAngular
}

// CalibrationSection, λ kalibrasyonu ayarları (ADR-02, Faz 1.3).
type CalibrationSection struct {
	SplitRatio     float64 `yaml:"split_ratio"` // abone bazlı C/V ayrımı oranı
	LambdaMin      float64 `yaml:"lambda_min"`
	LambdaMax      float64 `yaml:"lambda_max"`
	TargetCoverage float64 `yaml:"target_coverage"`
	Tolerance      float64 `yaml:"tolerance"`
	EpsilonLambda  float64 `yaml:"epsilon_lambda"` // λ aralık yakınsama hassasiyeti (0 ise DefaultEpsilonLambda)
	MaxIterations  int     `yaml:"max_iterations"`
}

// IntegritySection, manipülasyon enjeksiyonu ve tespit ayarları (ADR-09).
type IntegritySection struct {
	MaxVelocityKMH float64          `yaml:"max_velocity_kmh"`
	InjectionRate  float64          `yaml:"injection_rate"`
	RuleWeights    map[int]float64  `yaml:"rule_weights"`
	Detection      DetectionSection `yaml:"detection"`
}

// DetectionSection, tespit tarafının parametreleridir (ADR-27..31, Sprint 6).
//
// Enjeksiyon tarafından ayrıdır: `max_velocity_kmh` ve `rule_weights` hem
// üreteci hem dedektörü ilgilendirir, buradaki alanlar yalnızca dedektörü.
//
// # Neden bu kadar az parametre var
//
// ADR-29 kural 2'nin atıf mekanizmasını **katı eşitsizlikle** tanımlar:
// ayarlanacak bir tolerans yoktur. Kural 1, 3 ve 5'in eşiği hiç yoktur.
// Parametre azlığı tasarımın sonucudur — ayarlanabilir yüzey ne kadar küçükse
// etiketli veriye aşırı uydurma imkânı da o kadar küçüktür (ADR-29 beyanı).
type DetectionSection struct {
	// VelocityMarginCap, `margin` alanının üst sınırıdır (ADR-31).
	//
	// Δt = 0 ve mesafe > 0 durumunda ima edilen hız sonsuzdur; Go'nun
	// json.Marshal'ı +Inf için hata döner ve bulgu hiç yazılmazdı.
	VelocityMarginCap float64 `yaml:"velocity_margin_cap"`

	// TimeBackstepToleranceS, kural 3'ün geriye gidiş toleransıdır (saniye).
	//
	// Varsayılan 0: tick içi eşit damgalar ihlal değildir (karşılaştırma katı
	// küçüktür), ama bir saniyelik geri gidiş bile ihlaldir. Pozitif bir
	// tolerans, kaydırılmış damgaları görmezden gelmeye başlar.
	TimeBackstepToleranceS float64 `yaml:"time_backstep_tolerance_s"`

	// ActivityMinSupport, kural 5'in modal IMEI referansı için gereken asgari
	// kayıt sayısıdır.
	//
	// Referans IMEI bu kadar kayıtla desteklenmiyorsa abone için karar
	// verilmez: tek kayıtlı bir abonede "modal" IMEI kavramı boştur.
	ActivityMinSupport int `yaml:"activity_min_support"`

	// MinFindingsForThreshold, K7 eşiğinin uygulanabilmesi için gereken
	// asgari kanonik bulgu sayısıdır (ADR-31, ölçülebilirlik kuralı).
	//
	// Altında kalan kurallar Wilson %95 aralığıyla ve "istatistiksel olarak
	// yetersiz" etiketiyle raporlanır; eşiği geçmiş sayılmazlar.
	MinFindingsForThreshold int `yaml:"min_findings_for_threshold"`
}

// Tespit varsayılanları (ADR-29, ADR-31). Sıfır bırakılan alanlara uygulanır.
const (
	// DefaultVelocityMarginCap, ADR-31'in `margin` CHECK üst sınırıyla aynıdır.
	DefaultVelocityMarginCap = 1e6
	// DefaultActivityMinSupport, modal IMEI için asgari destektir.
	DefaultActivityMinSupport = 2
	// DefaultMinFindingsForThreshold, ADR-31'in ölçülebilirlik eşiğidir.
	DefaultMinFindingsForThreshold = 30
)

// DefaultSearchWidthDeg, analiz arama bölgesinin varsayılan açıklığıdır (ADR-36).
//
// 180°, site içi best-server diliminin (tam 120°) ve frekans asimetrisinden
// gelen en kötü hâl yarı açıklığının (~64,7°, yani 129,4° tam genişlik)
// üstündedir. Daha dar bir bölge, üretici modelin gerçekten ürettiği konumların
// bir kısmını yapısal olarak dışlar.
const DefaultSearchWidthDeg = 180.0

// DefaultIncludeAngular, ADR-39 kararı uyarınca açısal ağırlık (`w_ang`) çifte
// sayımını kapatan kanonik varsayılandır (`false`).
const DefaultIncludeAngular = false

// DefaultEpsilonLambda, parantezli ikili aramada (bisection) λ aralığının
// daraltılacağı varsayılan hassasiyet eşiğidir (`hi - lo <= EpsilonLambda`).
const DefaultEpsilonLambda = 0.01

// PrivacySection, mahremiyet ayarları (ADR-15, Faz 1.3).
type PrivacySection struct {
	KAnonymity        int    `yaml:"k_anonymity"`
	HMACSaltEnv       string `yaml:"hmac_salt_env"`        // .env'den okunur; config'de değer tutulmaz
	HMACKeyVersionEnv string `yaml:"hmac_key_version_env"` // gizli olmayan anahtar sürüm etiketi ortam değişkeni
}

// APISection, S5 gateway sınırları (ADR-13).
type APISection struct {
	MaxGeometriesPerRequest int `yaml:"max_geometries_per_request"`
}

// Scenario, tam senaryo yapılandırmasıdır.
//
// Profile alanı YAML'dan okunmaz; Load sırasında morphology anahtarından
// türetilir ve override'lar uygulanır (ADR-17).
type Scenario struct {
	Run           RunSection           `yaml:"run"`
	Morphology    Morphology           `yaml:"morphology"`
	Area          AreaSection          `yaml:"area"`
	Simulation    SimulationSection    `yaml:"simulation"`
	Network       NetworkSection       `yaml:"network"`
	Radio         RadioSection         `yaml:"radio"`
	TimingAdvance TimingAdvanceSection `yaml:"timing_advance"`
	Analysis      AnalysisSection      `yaml:"analysis"`
	Calibration   CalibrationSection   `yaml:"calibration"`
	Integrity     IntegritySection     `yaml:"integrity"`
	Privacy       PrivacySection       `yaml:"privacy"`
	API           APISection           `yaml:"api"`

	// Profile, çözümlenmiş morfoloji profilidir (ADR-17 factory çıktısı).
	Profile MorphologyProfile `yaml:"-"`
}

// ─── Yükleme ──────────────────────────────────────────────────────────────────

// Load, senaryo YAML dosyasını okur, profili çözümler ve doğrular.
// Doğrulamadan geçmeyen config ile koşu başlatılmaz (fail-fast, ADR-08).
func Load(path string) (*Scenario, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("senaryo config okunamadı (%s): %w", path, err)
	}
	return Parse(data)
}

// Parse, YAML içeriğini çözümler. Load'un dosyasız karşılığıdır (test edilebilirlik).
func Parse(data []byte) (*Scenario, error) {
	var s Scenario

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // bilinmeyen/yanlış yazılmış alan → hata
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("senaryo YAML çözümlenemedi: %w", err)
	}

	if err := s.resolveProfile(); err != nil {
		return nil, err
	}
	s.applyDetectionDefaults()
	s.applyAnalysisDefaults()
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// applyDetectionDefaults, tespit bölümünde boş bırakılan alanlara varsayılan
// atar (ADR-29, ADR-31).
//
// Varsayılan uygulanması diğer bölümlerin fail-fast disiplininden bir sapma
// değildir: bu alanlar Sprint 6'da eklendi ve değerleri ADR'lerde dondurulmuş
// sabitlerdir. Config'de yazılmaları belgeleme amaçlıdır, seçim amaçlı değil —
// yanlış bir değer yine reddedilir (Validate).
func (s *Scenario) applyDetectionDefaults() {
	d := &s.Integrity.Detection
	if d.VelocityMarginCap == 0 {
		d.VelocityMarginCap = DefaultVelocityMarginCap
	}
	if d.ActivityMinSupport == 0 {
		d.ActivityMinSupport = DefaultActivityMinSupport
	}
	if d.MinFindingsForThreshold == 0 {
		d.MinFindingsForThreshold = DefaultMinFindingsForThreshold
	}
	// TimeBackstepToleranceS'in varsayılanı zaten 0'dır (ADR-29: katı karşılaştırma).
}

// applyAnalysisDefaults, analiz ve kalibrasyon bölümlerinin kanonik ADR
// varsayılanlarını atar (ADR-36, ADR-39, Faz 1.3).
//
// `search_width_deg`, `include_angular` ve `epsilon_lambda` mevcut senaryo
// dosyalarını kırmadan tek doğruluk kaynağı üzerinden çözümlenir.
func (s *Scenario) applyAnalysisDefaults() {
	if s.Analysis.SearchWidthDeg == 0 {
		s.Analysis.SearchWidthDeg = DefaultSearchWidthDeg
	}
	if s.Analysis.IncludeAngular == nil {
		def := DefaultIncludeAngular
		s.Analysis.IncludeAngular = &def
	}
	if s.Calibration.EpsilonLambda == 0 {
		s.Calibration.EpsilonLambda = DefaultEpsilonLambda
	}
	if s.Privacy.HMACKeyVersionEnv == "" {
		s.Privacy.HMACKeyVersionEnv = "HMAC_KEY_VERSION"
	}
}

// resolveProfile, ADR-17 factory'sini çalıştırır ve YAML override'larını uygular.
func (s *Scenario) resolveProfile() error {
	p, err := ProfileFor(s.Morphology)
	if err != nil {
		return err
	}

	// Zorunlu YAML alanları — her senaryo dosyasında bulunur, profili ezer.
	if s.Area.RadiusKM > 0 {
		p.AreaRadiusKM = s.Area.RadiusKM
	}
	if s.Radio.DMaxKM > 0 {
		p.DMaxKM = s.Radio.DMaxKM
	}
	if s.Radio.DMaxNLOSKM > 0 {
		p.DMaxNLOSKM = s.Radio.DMaxNLOSKM
	}
	if s.Network.EffectiveCoverageThresholdDBm != nil && s.Network.RxSensitivityDBm == 0 {
		s.Network.RxSensitivityDBm = *s.Network.EffectiveCoverageThresholdDBm
	}

	// Opsiyonel override'lar.
	if v := s.Network.InterSiteDistanceM; v != nil {
		p.InterSiteDistanceM = *v
	}
	if v := s.Network.AntHeightM; v != nil {
		p.AntHeightM = *v
	}
	if v := s.Network.PropagationModel; v != nil {
		p.PropagationModel = PropagationModel(*v)
	}
	if len(s.Network.FreqBands) > 0 {
		p.FreqDistribution = s.Network.FreqBands
	}
	if v := s.Network.BeamWidthDeg; v != nil {
		p.BeamWidthDeg = *v
	}
	if v := s.Network.TiltDeg; v != nil {
		p.TiltDeg = *v
	}
	if v := s.Network.EIRPdBm; v != nil {
		p.EIRPdBm = *v
	}
	if v := s.Network.RMaxM; v != nil {
		p.RMaxM = *v
	}

	s.Profile = p
	return nil
}

// ─── Doğrulama ────────────────────────────────────────────────────────────────

// validScenarios, run_config.scenario CHECK kısıtının koddaki karşılığı.
var validScenarios = map[string]bool{"A": true, "B": true, "C": true, "D": true}

// validTATechnologies, desteklenen TA teknolojileri.
var validTATechnologies = map[string]bool{"LTE": true, "GSM": true}

// Validate, senaryonun ve çözümlenmiş profilin tutarlılığını denetler.
func (s *Scenario) Validate() error {
	if !validScenarios[s.Run.Scenario] {
		return fmt.Errorf("run.scenario A/B/C/D olmalı (bulunan: %q)", s.Run.Scenario)
	}
	if s.Run.Name == "" {
		return fmt.Errorf("run.name boş olamaz")
	}

	if err := s.Profile.Validate(); err != nil {
		return err
	}

	// Alan (ADR-08)
	if s.Area.OriginLat < -90 || s.Area.OriginLat > 90 {
		return fmt.Errorf("area.origin_lat [-90,90] aralığında olmalı (%g)", s.Area.OriginLat)
	}
	if s.Area.OriginLon < -180 || s.Area.OriginLon > 180 {
		return fmt.Errorf("area.origin_lon [-180,180] aralığında olmalı (%g)", s.Area.OriginLon)
	}

	// Simülasyon
	if s.Simulation.Agents <= 0 {
		return fmt.Errorf("simulation.agents pozitif olmalı (%d)", s.Simulation.Agents)
	}
	if s.Simulation.DurationDays <= 0 {
		return fmt.Errorf("simulation.duration_days pozitif olmalı (%d)", s.Simulation.DurationDays)
	}
	if s.Simulation.TickMinutes <= 0 {
		return fmt.Errorf("simulation.tick_minutes pozitif olmalı (%d)", s.Simulation.TickMinutes)
	}

	// Şebeke
	if s.Network.SitesMin <= 0 {
		return fmt.Errorf("network.sites_min pozitif olmalı (%d)", s.Network.SitesMin)
	}
	if s.Network.SitesMax < s.Network.SitesMin {
		return fmt.Errorf("network.sites_max ≥ sites_min olmalı (%d < %d)",
			s.Network.SitesMax, s.Network.SitesMin)
	}
	if s.Network.EffectiveCoverageThresholdDBm != nil && s.Network.RxSensitivityDBm != *s.Network.EffectiveCoverageThresholdDBm {
		return fmt.Errorf("network.rx_sensitivity_dbm (%g) ile effective_coverage_threshold_dbm (%g) çelişiyor",
			s.Network.RxSensitivityDBm, *s.Network.EffectiveCoverageThresholdDBm)
	}
	if s.Network.RxSensitivityDBm >= 0 {
		return fmt.Errorf("network.rx_sensitivity_dbm negatif olmalı (%g)", s.Network.RxSensitivityDBm)
	}

	// Radyo
	if s.Radio.ShadowingSigmaDB <= 0 {
		return fmt.Errorf("radio.shadowing_sigma_db pozitif olmalı (%g)", s.Radio.ShadowingSigmaDB)
	}
	if s.Radio.MaxSupportKM < 0 || math.IsNaN(s.Radio.MaxSupportKM) || math.IsInf(s.Radio.MaxSupportKM, 0) {
		return fmt.Errorf("radio.max_support_km negatif olmayan sonlu bir değer olmalı (%g)", s.Radio.MaxSupportKM)
	}

	// TA
	if s.TimingAdvance.Enabled && !validTATechnologies[s.TimingAdvance.Technology] {
		return fmt.Errorf("timing_advance.technology LTE veya GSM olmalı (bulunan: %q)",
			s.TimingAdvance.Technology)
	}

	// Analiz (ADR-07, ADR-03)
	if s.Analysis.GridResolutionM <= 0 {
		return fmt.Errorf("analysis.grid_resolution_m pozitif olmalı (%g)", s.Analysis.GridResolutionM)
	}
	if len(s.Analysis.ContourLevels) == 0 {
		return fmt.Errorf("analysis.contour_levels boş olamaz")
	}
	for _, c := range s.Analysis.ContourLevels {
		if c <= 0 || c >= 1 {
			return fmt.Errorf("analysis.contour_levels (0,1) aralığında olmalı (%g)", c)
		}
	}
	if s.Analysis.NeighborMaxCount <= 0 {
		return fmt.Errorf("analysis.neighbor_max_count pozitif olmalı (%d)", s.Analysis.NeighborMaxCount)
	}
	if !(s.Analysis.SearchWidthDeg > 0 && s.Analysis.SearchWidthDeg <= 360) {
		return fmt.Errorf("analysis.search_width_deg (0,360] aralığında olmalı (%g)",
			s.Analysis.SearchWidthDeg)
	}
	if s.Analysis.Sample.CalibrationEvents <= 0 {
		return fmt.Errorf("analysis.sample.calibration_events pozitif olmalı (%d)",
			s.Analysis.Sample.CalibrationEvents)
	}
	if s.Analysis.Sample.ValidationEvents < 0 {
		return fmt.Errorf("analysis.sample.validation_events negatif olamaz (%d)",
			s.Analysis.Sample.ValidationEvents)
	}

	// Kalibrasyon (ADR-02)
	if s.Calibration.SplitRatio <= 0 || s.Calibration.SplitRatio >= 1 {
		return fmt.Errorf("calibration.split_ratio (0,1) aralığında olmalı (%g)", s.Calibration.SplitRatio)
	}
	if s.Calibration.LambdaMin <= 0 || s.Calibration.LambdaMax <= s.Calibration.LambdaMin {
		return fmt.Errorf("calibration: 0 < lambda_min < lambda_max olmalı (%g, %g)",
			s.Calibration.LambdaMin, s.Calibration.LambdaMax)
	}
	if s.Calibration.TargetCoverage <= 0 || s.Calibration.TargetCoverage >= 1 {
		return fmt.Errorf("calibration.target_coverage (0,1) aralığında olmalı (%g)",
			s.Calibration.TargetCoverage)
	}
	if s.Calibration.Tolerance <= 0 {
		return fmt.Errorf("calibration.tolerance pozitif olmalı (%g)", s.Calibration.Tolerance)
	}
	if s.Calibration.EpsilonLambda < 0 || s.Calibration.EpsilonLambda >= (s.Calibration.LambdaMax-s.Calibration.LambdaMin) {
		return fmt.Errorf("calibration.epsilon_lambda (0, lambda_max-lambda_min) aralığında olmalı (%g)",
			s.Calibration.EpsilonLambda)
	}
	if s.Calibration.MaxIterations <= 0 {
		return fmt.Errorf("calibration.max_iterations pozitif olmalı (%d)", s.Calibration.MaxIterations)
	}

	// Bütünlük (ADR-09)
	if s.Integrity.MaxVelocityKMH <= 0 {
		return fmt.Errorf("integrity.max_velocity_kmh pozitif olmalı (%g)", s.Integrity.MaxVelocityKMH)
	}
	if s.Integrity.InjectionRate < 0 || s.Integrity.InjectionRate >= 1 {
		return fmt.Errorf("integrity.injection_rate [0,1) aralığında olmalı (%g)", s.Integrity.InjectionRate)
	}
	if err := validateRuleWeights(s.Integrity.RuleWeights); err != nil {
		return err
	}
	if err := validateDetection(s.Integrity.Detection); err != nil {
		return err
	}

	// Mahremiyet (ADR-15)
	if s.Privacy.KAnonymity < 1 {
		return fmt.Errorf("privacy.k_anonymity ≥ 1 olmalı (%d)", s.Privacy.KAnonymity)
	}
	if s.Privacy.HMACSaltEnv == "" {
		return fmt.Errorf("privacy.hmac_salt_env boş olamaz")
	}

	// API (ADR-13)
	if s.API.MaxGeometriesPerRequest <= 0 {
		return fmt.Errorf("api.max_geometries_per_request pozitif olmalı (%d)",
			s.API.MaxGeometriesPerRequest)
	}

	return nil
}

// validateRuleWeights, 5 bütünlük kuralının ağırlıklarını denetler (ADR-09).
func validateRuleWeights(w map[int]float64) error {
	if len(w) != 5 {
		return fmt.Errorf("integrity.rule_weights 5 kural içermeli (bulunan: %d)", len(w))
	}
	var sum float64
	for id, weight := range w {
		// integrity_findings.rule_id CHECK kısıtı: 1..5
		if id < 1 || id > 5 {
			return fmt.Errorf("integrity.rule_weights: kural id 1..5 olmalı (bulunan: %d)", id)
		}
		if weight < 0 {
			return fmt.Errorf("integrity.rule_weights[%d]: ağırlık negatif olamaz (%g)", id, weight)
		}
		sum += weight
	}
	if sum <= 0 {
		return fmt.Errorf("integrity.rule_weights toplamı pozitif olmalı (%g)", sum)
	}
	return nil
}

// validateDetection, tespit parametrelerini denetler (ADR-27..31).
func validateDetection(d DetectionSection) error {
	// Üst sınır 1'in altında olsaydı margin CHECK kısıtı (>= 1.0) ile
	// çelişirdi ve her kapılan bulgu veritabanı tarafından reddedilirdi.
	if d.VelocityMarginCap < 1 {
		return fmt.Errorf("integrity.detection.velocity_margin_cap ≥ 1 olmalı (%g)",
			d.VelocityMarginCap)
	}
	if d.TimeBackstepToleranceS < 0 {
		return fmt.Errorf("integrity.detection.time_backstep_tolerance_s negatif olamaz (%g)",
			d.TimeBackstepToleranceS)
	}
	if d.ActivityMinSupport < 1 {
		return fmt.Errorf("integrity.detection.activity_min_support ≥ 1 olmalı (%d)",
			d.ActivityMinSupport)
	}
	if d.MinFindingsForThreshold < 1 {
		return fmt.Errorf("integrity.detection.min_findings_for_threshold ≥ 1 olmalı (%d)",
			d.MinFindingsForThreshold)
	}
	return nil
}
