package calibration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/analysis/core"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/event"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/split"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

const rangeEps = 1e-9

// Manifest, belirli bir kalibrasyon veri kümesi (`CalibrationRunID`, `CalibrationSeed`),
// senaryo, morfoloji ve kaynak kod kimliği (`CodeIdentity`) için radyo kullanan
// varyantların (M2 ve M3) doğrulanabilir kalibrasyon kayıtlarını tutar.
//
// M0 ve M1 radyo λ parametresi kullanmadığından bu manifestte yer almaz.
type Manifest struct {
	ManifestSHA256   string                       `json:"manifest_sha256"`
	CalibrationRunID uuid.UUID                    `json:"calibration_run_id"`
	// RunID, geriye dönük uyumluluk için CalibrationRunID ile aynı değeri taşır.
	RunID           uuid.UUID                    `json:"run_id,omitempty"`
	CalibrationSeed       int64                        `json:"calibration_seed"`
	Seed                  int64                        `json:"seed"`
	Scenario              string                       `json:"scenario"`
	Morphology            string                       `json:"morphology"`
	RadioModel            string                       `json:"radio_model"`
	SplitVersion          string                       `json:"split_version"`
	SplitMode             string                       `json:"split_mode"`
	HMACKeyVersion        string                       `json:"hmac_key_version"`
	ModelValidityStandard string                       `json:"model_validity_standard"`
	StrictModelValidity   bool                         `json:"strict_model_validity"`
	MaxSupportKM          float64                      `json:"max_support_km"`
	DMaxLOSKM             float64                      `json:"d_max_los_km"`
	DMaxNLOSKM            float64                      `json:"d_max_nlos_km"`
	TAEnabled             bool                         `json:"ta_enabled"`
	TATechnology          string                       `json:"ta_technology,omitempty"`
	TAResolutionM         float64                      `json:"ta_resolution_m,omitempty"`
	SearchWidthDeg        float64                      `json:"search_width_deg"`
	IncludeAngular        bool                         `json:"include_angular"`
	EpsilonLambda         float64                      `json:"epsilon_lambda"`
	SelectionRule         string                       `json:"selection_rule"`
	ConfigHash            string                       `json:"config_hash"`
	GitSHA                string                       `json:"git_sha"`
	CodeIdentity          codeid.Identity              `json:"code_identity"`
	GeneratedAt           time.Time                    `json:"generated_at"`
	Models                map[core.ModelVariant]Result `json:"models"`
}

// EffectiveCalibrationRunID, manifestin kanonik kalibrasyon veri kümesi kimliğini döndürür.
func (m Manifest) EffectiveCalibrationRunID() uuid.UUID {
	if m.CalibrationRunID != uuid.Nil {
		return m.CalibrationRunID
	}
	return m.RunID
}

// EffectiveCalibrationSeed, manifestin kanonik kalibrasyon tohumunu döndürür.
func (m Manifest) EffectiveCalibrationSeed() int64 {
	if m.CalibrationSeed != 0 {
		return m.CalibrationSeed
	}
	return m.Seed
}

// ComputeSHA256, manifest içeriğinin (`ManifestSHA256` alanı sıfırlanarak) deterministik
// SHA-256 özetini hesaplar.
func (m Manifest) ComputeSHA256() (string, error) {
	cp := m
	cp.ManifestSHA256 = ""
	raw, err := json.Marshal(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ValidationContext, manifest ve kalibrasyon kayıtlarının deney başlamadan önce
// karşılaştırılacağı zorunlu bağlamdır (Faz 1.3 Bölüm 1, 2, 3, 6).
type ValidationContext struct {
	Scenario *config.Scenario
	// IncludeAngular, nil bırakılırsa tek doğruluk kaynağı olan
	// `Scenario.Analysis.EffectiveIncludeAngular()` kullanılır (ADR-39).
	IncludeAngular *bool

	// ExperimentRunID ve ExperimentSeed, değerlendirilecek ('V') koşusunun kimliğidir.
	ExperimentRunID uuid.UUID
	ExperimentSeed  *int64

	// ExpectedCalibrationRunID (veya geriye dönük ExpectedRunID), kalibrasyon
	// veri kümesinin beklenen koşu kimliğidir.
	ExpectedCalibrationRunID uuid.UUID
	ExpectedRunID            uuid.UUID
	ExpectedCalibrationSeed  *int64
	ExpectedSeed             *int64

	// AllowCrossRun, true olduğunda çok-tohumlu (multi-seed) deneylerde farklı bir
	// koşudan (`CalibrationRunID != ExperimentRunID`) üretilmiş manifestin
	// kullanılmasına izin verir; ANCAK yanlışlıkla alakasız bir veri kümesinin
	// yüklenmesini engellemek için `ExpectedCalibrationRunID` belirtilmiş olmalıdır.
	AllowCrossRun bool

	ExpectedGitSHA         string
	ExpectedCodeIdentity   *codeid.Identity
	ExpectedHMACKeyVersion string

	// RequirePilotMainMatrix, true olduğunda ana deney/pilot kilitlerini ek olarak
	// zorlar: V19.5.0 strict model-validity (`<= 5 km`), `IncludeAngular=false` ve
	// TA açıkken yalnızca `LTE` (`78.12 m`) kabul edilir (GSM veya out-of-domain reddedilir).
	RequirePilotMainMatrix bool
}

func (ctx ValidationContext) effectiveIncludeAngular() bool {
	if ctx.IncludeAngular != nil {
		return *ctx.IncludeAngular
	}
	if ctx.Scenario != nil {
		return ctx.Scenario.Analysis.EffectiveIncludeAngular()
	}
	return config.DefaultIncludeAngular
}

func (ctx ValidationContext) effectiveExpectedCalibRunID() uuid.UUID {
	if ctx.ExpectedCalibrationRunID != uuid.Nil {
		return ctx.ExpectedCalibrationRunID
	}
	return ctx.ExpectedRunID
}

// NewManifest, M2 ve M3 kalibrasyon sonuçlarından tam doğrulanmış bir manifest
// oluşturur; zorunlu alanlardan biri eksik, uyumsuz veya yakınsamamışsa hata döner.
func NewManifest(scn *config.Scenario, calibrationRunID uuid.UUID, includeAngular bool, gitSHA string,
	results ...Result) (Manifest, error) {

	return NewManifestWithIdentity(scn, calibrationRunID, &includeAngular, gitSHA, nil, "", results...)
}

// NewManifestFromConfig, aktif senaryo konfigürasyonunu (`EffectiveIncludeAngular`,
// `EpsilonLambda`, `CodeIdentity`, `HMACKeyVersion`) tek doğruluk kaynağı olarak
// kullanarak doğrulanmış manifest üretir.
func NewManifestFromConfig(scn *config.Scenario, calibrationRunID uuid.UUID,
	codeID *codeid.Identity, hmacKeyVersion string, results ...Result) (Manifest, error) {

	return NewManifestWithIdentity(scn, calibrationRunID, nil, "", codeID, hmacKeyVersion, results...)
}

// NewManifestWithIdentity, tam kod kimliği ve açık anahtar sürümüyle manifest üretir.
func NewManifestWithIdentity(scn *config.Scenario, calibrationRunID uuid.UUID, includeAngular *bool,
	gitSHA string, codeID *codeid.Identity, hmacKeyVersion string, results ...Result) (Manifest, error) {

	if scn == nil {
		return Manifest{}, fmt.Errorf("kalibrasyon manifesti: senaryo zorunlu")
	}
	if calibrationRunID == uuid.Nil {
		return Manifest{}, fmt.Errorf("kalibrasyon manifesti: calibration_run_id zorunlu (boş UUID olamaz)")
	}

	incAng := scn.Analysis.EffectiveIncludeAngular()
	if includeAngular != nil {
		incAng = *includeAngular
	}

	var cid codeid.Identity
	if codeID != nil {
		cid = *codeID
	} else if len(results) > 0 && results[0].CodeIdentity.Valid() == nil {
		cid = results[0].CodeIdentity
	} else {
		captured, err := codeid.CaptureAuto()
		if err != nil {
			return Manifest{}, fmt.Errorf("kalibrasyon manifesti code_identity üretilemedi: %w", err)
		}
		cid = captured
	}

	gitSHA = strings.TrimSpace(gitSHA)
	if gitSHA == "" {
		gitSHA = cid.GitHead
	}
	if gitSHA == "" {
		return Manifest{}, fmt.Errorf("kalibrasyon manifesti: git_sha zorunlu")
	}
	if cid.GitHead == "" || cid.GitHead == "unknown" {
		cid.GitHead = gitSHA
	}

	if hmacKeyVersion == "" {
		if len(results) > 0 && results[0].HMACKeyVersion != "" {
			hmacKeyVersion = results[0].HMACKeyVersion
		} else if kv, err := event.ResolveKeyVersionFromEnv(nil); err == nil {
			hmacKeyVersion = kv
		} else {
			hmacKeyVersion = event.DefaultKeyVersion
		}
	}

	width := scn.Analysis.SearchWidthDeg
	if width <= 0 {
		width = config.DefaultSearchWidthDeg
	}
	epsLam := scn.Calibration.EpsilonLambda
	if len(results) > 0 && results[0].EpsilonLambda > 0 {
		epsLam = results[0].EpsilonLambda
	}
	if epsLam <= 0 {
		epsLam = config.DefaultEpsilonLambda
	}

	scnForHash := *scn
	scnForHash.Calibration.EpsilonLambda = epsLam
	std, strict, maxSupKM, dMaxLOSKM, dMaxNLOSKM, taEnabled, taTech, taResM, metaErr := scenarioValidityAndTAMeta(&scnForHash)
	if metaErr != nil {
		return Manifest{}, fmt.Errorf("kalibrasyon manifesti senaryo meta verisi geçersiz: %w", metaErr)
	}
	cfgHash := ConfigHashOf(&scnForHash, incAng)

	m := Manifest{
		CalibrationRunID:      calibrationRunID,
		RunID:                 calibrationRunID,
		CalibrationSeed:       scn.Run.Seed,
		Seed:                  scn.Run.Seed,
		Scenario:              scn.Run.Scenario,
		Morphology:            string(scn.Morphology),
		RadioModel:            string(scn.Profile.PropagationModel),
		SplitVersion:          split.Version,
		SplitMode:             split.ModeSubscriber,
		HMACKeyVersion:        hmacKeyVersion,
		ModelValidityStandard: std,
		StrictModelValidity:   strict,
		MaxSupportKM:          maxSupKM,
		DMaxLOSKM:             dMaxLOSKM,
		DMaxNLOSKM:            dMaxNLOSKM,
		TAEnabled:             taEnabled,
		TATechnology:          taTech,
		TAResolutionM:         taResM,
		SearchWidthDeg:        width,
		IncludeAngular:        incAng,
		EpsilonLambda:         epsLam,
		SelectionRule:         SelectionRuleSmallestAtLeastTarget,
		ConfigHash:            cfgHash,
		GitSHA:                gitSHA,
		CodeIdentity:          cid,
		GeneratedAt:           time.Now().UTC(),
		Models:                make(map[core.ModelVariant]Result, len(results)),
	}

	for _, r := range results {
		if !NeedsRadioCalibration(r.Model) {
			return Manifest{}, fmt.Errorf(
				"kalibrasyon manifesti: %s varyantı radyo λ kullanmaz; manifeste eklenemez", r.Model)
		}
		if r.CalibrationRunID == uuid.Nil {
			r.CalibrationRunID = r.RunID
		}
		if r.RunID == uuid.Nil {
			r.RunID = r.CalibrationRunID
		}
		if r.CalibrationSeed == 0 && r.Seed != 0 {
			r.CalibrationSeed = r.Seed
		}
		if r.SelectedLambda == 0 && r.Lambda > 0 {
			r.SelectedLambda = r.Lambda
		}
		if r.CoverageAtSelectedLambda == 0 && r.Coverage > 0 {
			r.CoverageAtSelectedLambda = r.Coverage
		}
		if r.EpsilonLambda <= 0 {
			r.EpsilonLambda = epsLam
		}
		if r.SelectionRule == "" {
			r.SelectionRule = SelectionRuleSmallestAtLeastTarget
		}
		if r.HMACKeyVersion == "" {
			r.HMACKeyVersion = hmacKeyVersion
		}
		if r.ModelValidityStandard == "" {
			r.ModelValidityStandard = std
			r.StrictModelValidity = strict
			r.MaxSupportKM = maxSupKM
			r.DMaxLOSKM = dMaxLOSKM
			r.DMaxNLOSKM = dMaxNLOSKM
			r.TAEnabled = taEnabled
			r.TATechnology = taTech
			r.TAResolutionM = taResM
		}
		if r.GitSHA == "" {
			r.GitSHA = gitSHA
		}
		if r.CodeIdentity.Valid() != nil {
			r.CodeIdentity = cid
		}
		m.Models[r.Model] = r
	}

	digest, err := m.ComputeSHA256()
	if err != nil {
		return Manifest{}, fmt.Errorf("manifest özeti hesaplanamadı: %w", err)
	}
	m.ManifestSHA256 = digest

	seed := scn.Run.Seed
	if _, err := ValidateManifestForContext(m, ValidationContext{
		Scenario:                 &scnForHash,
		IncludeAngular:           &incAng,
		ExperimentRunID:          calibrationRunID,
		ExperimentSeed:           &seed,
		ExpectedCalibrationRunID: calibrationRunID,
		ExpectedCalibrationSeed:  &seed,
		ExpectedGitSHA:           gitSHA,
		ExpectedCodeIdentity:     &cid,
		ExpectedHMACKeyVersion:   hmacKeyVersion,
	}); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ValidateResultForScenario, senaryonun kanonik yapılandırmasıyla tek bir kalibrasyon
// kaydını doğrular.
func ValidateResultForScenario(r Result, scn *config.Scenario, includeAngular ...bool) error {
	var incPtr *bool
	if len(includeAngular) > 0 {
		v := includeAngular[0]
		incPtr = &v
	}
	return ValidateResultForContext(r, ValidationContext{
		Scenario:       scn,
		IncludeAngular: incPtr,
	})
}

// ValidateResultForContext, tek bir kalibrasyon kaydının tüm bilimsel, fiziksel,
// yakınsama ve kod kimliği kriterlerini doğrular (fail-closed).
func ValidateResultForContext(r Result, ctx ValidationContext) error {
	scn := ctx.Scenario
	if scn == nil {
		return fmt.Errorf("kalibrasyon doğrulaması: senaryo nil olamaz")
	}

	// 1. Model
	if !NeedsRadioCalibration(r.Model) {
		return fmt.Errorf("kalibrasyon doğrulaması: %s radyo kalibrasyonu desteklemez (yalnızca M2/M3)", r.Model)
	}

	// 2. Scenario
	if r.Scenario != scn.Run.Scenario {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): kayıt senaryosu %q != hedef senaryo %q",
			r.Model, r.Scenario, scn.Run.Scenario)
	}

	// 3. Morphology
	if r.Morphology != string(scn.Morphology) {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): kayıt morfolojisi %q != hedef morfoloji %q",
			r.Model, r.Morphology, scn.Morphology)
	}

	// 4. RadioModel
	if r.RadioModel != string(scn.Profile.PropagationModel) {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): radyo modeli %q != hedef %q",
			r.Model, r.RadioModel, scn.Profile.PropagationModel)
	}

	// 5 & 6. LambdaMin / LambdaMax, EpsilonLambda ve SelectedLambda aralık uyumu
	cal := scn.Calibration
	if math.IsNaN(r.InitialRange.Min) || math.IsNaN(r.InitialRange.Max) ||
		math.Abs(r.InitialRange.Min-cal.LambdaMin) > rangeEps ||
		math.Abs(r.InitialRange.Max-cal.LambdaMax) > rangeEps {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): başlangıç λ aralığı [%g, %g] != senaryo [%g, %g]",
			r.Model, r.InitialRange.Min, r.InitialRange.Max, cal.LambdaMin, cal.LambdaMax)
	}
	if math.IsNaN(r.FinalRange.Min) || math.IsNaN(r.FinalRange.Max) ||
		r.FinalRange.Min > r.FinalRange.Max+rangeEps ||
		r.FinalRange.Min < cal.LambdaMin-rangeEps ||
		r.FinalRange.Max > cal.LambdaMax+rangeEps {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): geçersiz bitiş λ aralığı [%g, %g]",
			r.Model, r.FinalRange.Min, r.FinalRange.Max)
	}

	lam := r.Lambda
	if r.SelectedLambda != 0 && math.Abs(r.SelectedLambda-r.Lambda) > rangeEps {
		return fmt.Errorf("kalibrasyon tutarsızlığı (%s): selected_lambda (%g) != lambda (%g)",
			r.Model, r.SelectedLambda, r.Lambda)
	}
	if math.IsNaN(lam) || math.IsInf(lam, 0) || lam <= 0 ||
		lam < cal.LambdaMin-rangeEps || lam > cal.LambdaMax+rangeEps ||
		lam < r.FinalRange.Min-rangeEps || lam > r.FinalRange.Max+rangeEps {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): λ=%g izin verilen [%g, %g] (bitiş [%g, %g]) aralığı dışında",
			r.Model, lam, cal.LambdaMin, cal.LambdaMax, r.FinalRange.Min, r.FinalRange.Max)
	}

	epsLam := r.EpsilonLambda
	if epsLam <= 0 {
		epsLam = cal.EpsilonLambda
	}
	if epsLam <= 0 {
		epsLam = config.DefaultEpsilonLambda
	}
	if (r.FinalRange.Max - r.FinalRange.Min) > epsLam+1e-6 {
		return fmt.Errorf("kalibrasyon reddedildi (%s): bitiş λ aralığı [%.6f, %.6f] genişliği %.6f > ε_λ=%.6f",
			r.Model, r.FinalRange.Min, r.FinalRange.Max, r.FinalRange.Max-r.FinalRange.Min, epsLam)
	}

	// 7. Parantezleme, Arama Yakınsaması, Hedef Alt Sınırı ve Önceden Tanımlı Kabul Kuralı (`AcceptableForExperiment`)
	if !r.Bracketed || !r.SearchConverged || !r.AcceptableForExperiment || !r.Converged {
		return fmt.Errorf(
			"kalibrasyon deney kabul kontrolünden geçemedi (%s): acceptable_for_experiment=%t, "+
				"reason=%q, target_met=%t, discrete_straddle=%t, search_converged=%t, bracketed=%t, "+
				"λ=%g, kapsama=%.4f, overshoot=%+.4f, bracket_jump=%.4f",
			r.Model, r.AcceptableForExperiment, r.AcceptanceReason,
			r.TargetMet, r.DiscreteStraddle, r.SearchConverged, r.Bracketed,
			lam, r.CoverageAtSelectedLambda, r.CoverageOvershoot, r.BracketJump)
	}
	covAtSel := r.CoverageAtSelectedLambda
	if covAtSel == 0 && r.Coverage > 0 {
		covAtSel = r.Coverage
	}
	targetCov := r.Target
	if targetCov <= 0 {
		targetCov = cal.TargetCoverage
	}
	if covAtSel < targetCov-1e-9 {
		return fmt.Errorf("kalibrasyon reddedildi (%s): seçilen λ=%g kapsaması (%.4f) hedefin (%.4f) altında kalamaz",
			r.Model, lam, covAtSel, targetCov)
	}
	if r.SelectionRule != "" && r.SelectionRule != SelectionRuleSmallestAtLeastTarget {
		return fmt.Errorf("kalibrasyon reddedildi (%s): geçersiz λ seçim kuralı %q != %q",
			r.Model, r.SelectionRule, SelectionRuleSmallestAtLeastTarget)
	}

	// 8. SearchWidthDeg
	expectedWidth := scn.Analysis.SearchWidthDeg
	if expectedWidth <= 0 {
		expectedWidth = config.DefaultSearchWidthDeg
	}
	if math.Abs(r.SearchWidthDeg-expectedWidth) > 1e-6 {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): arama açısı %.2f° != hedef %.2f°",
			r.Model, r.SearchWidthDeg, expectedWidth)
	}

	// 9. IncludeAngular — aktif senaryo konfigürasyonuna karşı doğrulanır (ADR-39)
	wantIncAng := ctx.effectiveIncludeAngular()
	if ctx.RequirePilotMainMatrix && (wantIncAng || r.IncludeAngular) {
		return fmt.Errorf("kalibrasyon reddedildi (%s): pilot ana matrisinde IncludeAngular=false zorunludur (ADR-39)",
			r.Model)
	}
	if r.IncludeAngular != wantIncAng {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): include_angular=%t != aktif senaryo konfigürasyonu %t (ADR-39)",
			r.Model, r.IncludeAngular, wantIncAng)
	}

	// 9b. Faz 2.2 §3: 3GPP V19.5.0 Model Geçerlilik Kuralları ve LTE TA (78.12 m) Doğrulaması
	if err := validateValidityAndTAFields(
		fmt.Sprintf("kalibrasyon (%s)", r.Model),
		scn, ctx.RequirePilotMainMatrix,
		r.ModelValidityStandard, r.StrictModelValidity, r.MaxSupportKM, r.DMaxLOSKM, r.DMaxNLOSKM,
		r.TAEnabled, r.TATechnology, r.TAResolutionM,
	); err != nil {
		return err
	}

	// 10. ConfigHash
	scnForHash := *scn
	if scnForHash.Calibration.EpsilonLambda <= 0 {
		scnForHash.Calibration.EpsilonLambda = epsLam
	}
	wantHash := ConfigHashOf(&scnForHash, wantIncAng)
	if r.ConfigHash == "" || r.ConfigHash != wantHash {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): config_hash %q != %q",
			r.Model, r.ConfigHash, wantHash)
	}

	// 11. SplitVersion
	if r.SplitVersion != split.Version {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): split_version %q != %q",
			r.Model, r.SplitVersion, split.Version)
	}

	// 12. SplitMode
	if r.SplitMode != split.ModeSubscriber {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): split_mode %q != %q",
			r.Model, r.SplitMode, split.ModeSubscriber)
	}

	// 13 & 14. CalibrationRunID ve CalibrationSeed doğrulaması (Bölüm 2)
	recCalibRunID := r.EffectiveRunID()
	if recCalibRunID == uuid.Nil {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): calibration_run_id boş olamaz", r.Model)
	}
	if r.CalibrationRunID != uuid.Nil && r.RunID != uuid.Nil && r.CalibrationRunID != r.RunID {
		return fmt.Errorf("kalibrasyon tutarsızlığı (%s): calibration_run_id (%s) != run_id (%s)",
			r.Model, r.CalibrationRunID, r.RunID)
	}

	wantCalibRunID := ctx.effectiveExpectedCalibRunID()
	if wantCalibRunID != uuid.Nil && recCalibRunID != wantCalibRunID {
		return fmt.Errorf("kalibrasyon veri kümesi uyuşmazlığı (%s): calibration_run_id %s != beklenen %s",
			r.Model, recCalibRunID, wantCalibRunID)
	}
	if !ctx.AllowCrossRun && ctx.ExperimentRunID != uuid.Nil && recCalibRunID != ctx.ExperimentRunID {
		return fmt.Errorf(
			"kalibrasyon koşu uyuşmazlığı (%s): calibration_run_id (%s) != experiment_run_id (%s); "+
				"çapraz koşu kullanımı açıkça etkinleştirilmedikçe reddedilir",
			r.Model, recCalibRunID, ctx.ExperimentRunID)
	}

	recSeed := r.EffectiveSeed()
	if ctx.ExpectedCalibrationSeed != nil {
		if recSeed != *ctx.ExpectedCalibrationSeed {
			return fmt.Errorf("kalibrasyon tohum uyuşmazlığı (%s): calibration_seed %d != beklenen %d",
				r.Model, recSeed, *ctx.ExpectedCalibrationSeed)
		}
	} else if !ctx.AllowCrossRun || (ctx.ExperimentRunID != uuid.Nil && recCalibRunID == ctx.ExperimentRunID) {
		expSeed := scn.Run.Seed
		if ctx.ExperimentSeed != nil {
			expSeed = *ctx.ExperimentSeed
		} else if ctx.ExpectedSeed != nil {
			expSeed = *ctx.ExpectedSeed
		}
		if recSeed != expSeed {
			return fmt.Errorf("kalibrasyon tohum uyuşmazlığı (%s): calibration_seed %d != beklenen %d",
				r.Model, recSeed, expSeed)
		}
	}

	// 15. GitSHA ve CodeIdentity
	gitSHA := strings.TrimSpace(r.GitSHA)
	if gitSHA == "" {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): git_sha boş olamaz", r.Model)
	}
	wantSHA := strings.TrimSpace(ctx.ExpectedGitSHA)
	if wantSHA != "" && wantSHA != "unknown" && gitSHA != wantSHA {
		return fmt.Errorf("kalibrasyon uyuşmazlığı (%s): git_sha %q != mevcut ikili %q",
			r.Model, gitSHA, wantSHA)
	}
	if err := r.CodeIdentity.Valid(); err != nil {
		return fmt.Errorf("kalibrasyon (%s): %w", r.Model, err)
	}
	if ctx.ExpectedCodeIdentity != nil {
		if err := r.CodeIdentity.CompatibleWith(*ctx.ExpectedCodeIdentity); err != nil {
			return fmt.Errorf("kalibrasyon (%s): %w", r.Model, err)
		}
	}
	if ctx.ExpectedHMACKeyVersion != "" && r.HMACKeyVersion != "" && r.HMACKeyVersion != ctx.ExpectedHMACKeyVersion {
		return fmt.Errorf("kalibrasyon (%s): hmac_key_version %q != beklenen %q",
			r.Model, r.HMACKeyVersion, ctx.ExpectedHMACKeyVersion)
	}

	return nil
}

// ValidateManifestForExperiment, aktif senaryo konfigürasyonuyla manifesti doğrular.
func ValidateManifestForExperiment(m Manifest, scn *config.Scenario, includeAngular ...bool) (map[core.ModelVariant]float64, error) {
	var incPtr *bool
	if len(includeAngular) > 0 {
		v := includeAngular[0]
		incPtr = &v
	}
	return ValidateManifestForContext(m, ValidationContext{
		Scenario:       scn,
		IncludeAngular: incPtr,
	})
}

// ValidateManifestForContext, ablation deneyine başlamadan önce manifestin bütünlüğünü,
// CalibrationRunID/ExperimentRunID ilişkisini, CodeIdentity kaynağını ve M2/M3
// kayıtlarının tüm kriterlerini doğrular.
func ValidateManifestForContext(m Manifest, ctx ValidationContext) (map[core.ModelVariant]float64, error) {
	scn := ctx.Scenario
	if scn == nil {
		return nil, fmt.Errorf("kalibrasyon manifest doğrulaması: senaryo zorunlu")
	}

	if m.ManifestSHA256 != "" {
		computed, err := m.ComputeSHA256()
		if err != nil {
			return nil, fmt.Errorf("manifest bütünlük özeti hesaplanamadı: %w", err)
		}
		if m.ManifestSHA256 != computed {
			return nil, fmt.Errorf("manifest bütünlük hatası: manifest_sha256 (%s) != hesaplanan (%s) — dosya sonradan değiştirilmiş",
				m.ManifestSHA256, computed)
		}
	}

	calibRunID := m.EffectiveCalibrationRunID()
	if calibRunID == uuid.Nil {
		return nil, fmt.Errorf("manifest doğrulaması: calibration_run_id boş olamaz")
	}
	if m.CalibrationRunID != uuid.Nil && m.RunID != uuid.Nil && m.CalibrationRunID != m.RunID {
		return nil, fmt.Errorf("manifest tutarsızlığı: calibration_run_id (%s) != run_id (%s)",
			m.CalibrationRunID, m.RunID)
	}

	wantCalibRunID := ctx.effectiveExpectedCalibRunID()
	if wantCalibRunID != uuid.Nil && calibRunID != wantCalibRunID {
		return nil, fmt.Errorf("manifest calibration_run_id uyuşmazlığı: %s != beklenen %s",
			calibRunID, wantCalibRunID)
	}

	if ctx.AllowCrossRun {
		// Çapraz koşu (multi-seed) modunda yanlışlıkla alakasız bir manifestin
		// yüklenmesini engellemek için beklenen CalibrationRunID açıkça doğrulanmalıdır.
		if ctx.ExperimentRunID != uuid.Nil && calibRunID != ctx.ExperimentRunID && wantCalibRunID == uuid.Nil {
			return nil, fmt.Errorf(
				"çapraz koşu kalibrasyonu reddedildi: calibration_run_id (%s) != experiment_run_id (%s) " +
					"iken beklenen kalibrasyon koşu kimliği (ExpectedCalibrationRunID) açıkça belirtilmelidir",
				calibRunID, ctx.ExperimentRunID)
		}
	} else if ctx.ExperimentRunID != uuid.Nil && calibRunID != ctx.ExperimentRunID {
		return nil, fmt.Errorf(
			"manifest koşu uyuşmazlığı: calibration_run_id (%s) != experiment_run_id (%s)",
			calibRunID, ctx.ExperimentRunID)
	}

	calibSeed := m.EffectiveCalibrationSeed()
	expSeed := scn.Run.Seed
	if ctx.ExperimentSeed != nil {
		expSeed = *ctx.ExperimentSeed
	} else if ctx.ExpectedSeed != nil {
		expSeed = *ctx.ExpectedSeed
	}
	if ctx.ExpectedCalibrationSeed != nil {
		if calibSeed != *ctx.ExpectedCalibrationSeed {
			return nil, fmt.Errorf("manifest calibration_seed uyuşmazlığı: %d != beklenen %d",
				calibSeed, *ctx.ExpectedCalibrationSeed)
		}
	} else if !ctx.AllowCrossRun || (ctx.ExperimentRunID != uuid.Nil && calibRunID == ctx.ExperimentRunID) {
		if calibSeed != expSeed {
			return nil, fmt.Errorf("manifest seed uyuşmazlığı: calibration_seed %d != beklenen %d",
				calibSeed, expSeed)
		}
	}

	expectedWidth := scn.Analysis.SearchWidthDeg
	if expectedWidth <= 0 {
		expectedWidth = config.DefaultSearchWidthDeg
	}
	wantIncAng := ctx.effectiveIncludeAngular()

	epsLam := m.EpsilonLambda
	if epsLam <= 0 {
		epsLam = scn.Calibration.EpsilonLambda
	}
	if epsLam <= 0 {
		epsLam = config.DefaultEpsilonLambda
	}
	scnForHash := *scn
	scnForHash.Calibration.EpsilonLambda = epsLam
	wantHash := ConfigHashOf(&scnForHash, wantIncAng)

	if m.Scenario != scn.Run.Scenario {
		return nil, fmt.Errorf("manifest senaryo uyuşmazlığı: %q != %q", m.Scenario, scn.Run.Scenario)
	}
	if m.Morphology != string(scn.Morphology) || m.RadioModel != string(scn.Profile.PropagationModel) {
		return nil, fmt.Errorf("manifest morfoloji/radyo uyuşmazlığı: %s/%s != %s/%s",
			m.Morphology, m.RadioModel, scn.Morphology, scn.Profile.PropagationModel)
	}
	if m.SplitVersion != split.Version {
		return nil, fmt.Errorf("manifest split_version uyuşmazlığı: %q != %q", m.SplitVersion, split.Version)
	}
	if m.SplitMode != split.ModeSubscriber {
		return nil, fmt.Errorf("manifest split_mode uyuşmazlığı: %q != %q", m.SplitMode, split.ModeSubscriber)
	}
	if math.Abs(m.SearchWidthDeg-expectedWidth) > 1e-6 {
		return nil, fmt.Errorf("manifest search_width_deg uyuşmazlığı: %.2f° != %.2f°",
			m.SearchWidthDeg, expectedWidth)
	}
	if m.IncludeAngular != wantIncAng {
		return nil, fmt.Errorf("manifest include_angular uyuşmazlığı: %t != aktif senaryo %t (ADR-39)",
			m.IncludeAngular, wantIncAng)
	}
	if ctx.RequirePilotMainMatrix && (wantIncAng || m.IncludeAngular) {
		return nil, fmt.Errorf("manifest reddedildi: pilot ana matrisinde IncludeAngular=false zorunludur (ADR-39)")
	}
	if err := validateValidityAndTAFields(
		"manifest",
		scn, ctx.RequirePilotMainMatrix,
		m.ModelValidityStandard, m.StrictModelValidity, m.MaxSupportKM, m.DMaxLOSKM, m.DMaxNLOSKM,
		m.TAEnabled, m.TATechnology, m.TAResolutionM,
	); err != nil {
		return nil, err
	}
	if m.SelectionRule != "" && m.SelectionRule != SelectionRuleSmallestAtLeastTarget {
		return nil, fmt.Errorf("manifest selection_rule uyuşmazlığı: %q != %q",
			m.SelectionRule, SelectionRuleSmallestAtLeastTarget)
	}
	if m.ConfigHash == "" || m.ConfigHash != wantHash {
		return nil, fmt.Errorf("manifest config_hash uyuşmazlığı: %q != %q", m.ConfigHash, wantHash)
	}

	mGit := strings.TrimSpace(m.GitSHA)
	if mGit == "" {
		return nil, fmt.Errorf("manifest doğrulaması: git_sha boş olamaz")
	}
	wantSHA := strings.TrimSpace(ctx.ExpectedGitSHA)
	if wantSHA != "" && wantSHA != "unknown" && mGit != wantSHA {
		return nil, fmt.Errorf("manifest git_sha uyuşmazlığı: %q != mevcut ikili %q", mGit, wantSHA)
	}
	if err := m.CodeIdentity.Valid(); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if ctx.ExpectedCodeIdentity != nil {
		if err := m.CodeIdentity.CompatibleWith(*ctx.ExpectedCodeIdentity); err != nil {
			return nil, fmt.Errorf("manifest kaynak kod kimliği uyuşmazlığı: %w", err)
		}
	}
	if ctx.ExpectedHMACKeyVersion != "" && m.HMACKeyVersion != "" && m.HMACKeyVersion != ctx.ExpectedHMACKeyVersion {
		return nil, fmt.Errorf("manifest hmac_key_version uyuşmazlığı: %q != beklenen %q",
			m.HMACKeyVersion, ctx.ExpectedHMACKeyVersion)
	}

	for k := range m.Models {
		if !NeedsRadioCalibration(k) {
			return nil, fmt.Errorf("manifestte radyo λ kullanmayan model (%s) bulunuyor", k)
		}
	}

	childCtx := ctx
	childCtx.Scenario = &scnForHash
	childCtx.IncludeAngular = &wantIncAng
	childCtx.ExpectedCalibrationRunID = calibRunID
	childCtx.ExpectedCalibrationSeed = &calibSeed

	out := make(map[core.ModelVariant]float64, 2)
	for _, reqModel := range []core.ModelVariant{core.ModelM2, core.ModelM3} {
		rec, ok := m.Models[reqModel]
		if !ok {
			return nil, fmt.Errorf("manifest eksik: %s modeli için kalibrasyon kaydı bulunamadı", reqModel)
		}
		if rec.Model != reqModel {
			return nil, fmt.Errorf("manifest tutarsız: %s anahtarında %s kaydı var", reqModel, rec.Model)
		}
		if strings.TrimSpace(rec.GitSHA) != mGit {
			return nil, fmt.Errorf("manifest tutarsız (%s): kayıt git_sha %q != manifest git_sha %q",
				reqModel, rec.GitSHA, mGit)
		}
		if rec.CodeIdentity.SourceTreeSHA256 != m.CodeIdentity.SourceTreeSHA256 {
			return nil, fmt.Errorf("manifest tutarsız (%s): kayıt source_tree_sha256 != manifest source_tree_sha256", reqModel)
		}
		if err := ValidateResultForContext(rec, childCtx); err != nil {
			return nil, err
		}
		out[reqModel] = rec.Lambda
	}

	if !scn.TimingAdvance.Enabled && math.Abs(out[core.ModelM2]-out[core.ModelM3]) > rangeEps {
		return nil, fmt.Errorf("TA kapalı senaryoda (%s) M2 ve M3 λ değerleri ayrışamaz (%.6f != %.6f)",
			scn.Run.Scenario, out[core.ModelM2], out[core.ModelM3])
	}

	return out, nil
}

func validateValidityAndTAFields(
	prefix string,
	scn *config.Scenario,
	requirePilotMain bool,
	gotStd string,
	gotStrict bool,
	gotMaxSupKM, gotDMaxLOSKM, gotDMaxNLOSKM float64,
	gotTAEnabled bool,
	gotTATech string,
	gotTAResM float64,
) error {
	wantStd, wantStrict, wantMaxSupKM, wantDMaxLOSKM, wantDMaxNLOSKM, wantTAEnabled, wantTATech, wantTAResM, err := scenarioValidityAndTAMeta(scn)
	if err != nil {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	rfModel, err := rf.ModelFor(scn.Profile.PropagationModel)
	if err != nil {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	maxMixedKM := rfModel.Range().MaxD2DMixedM() / 1000.0

	if strings.TrimSpace(gotStd) != wantStd {
		return fmt.Errorf("%s model_validity_standard uyuşmazlığı: %q != %q", prefix, gotStd, wantStd)
	}
	if gotStrict != wantStrict {
		return fmt.Errorf("%s strict_model_validity uyuşmazlığı: %t != senaryo %t", prefix, gotStrict, wantStrict)
	}
	if math.Abs(gotMaxSupKM-wantMaxSupKM) > 1e-6 {
		return fmt.Errorf("%s max_support_km uyuşmazlığı: %.3f km != senaryo %.3f km", prefix, gotMaxSupKM, wantMaxSupKM)
	}
	if math.Abs(gotDMaxLOSKM-wantDMaxLOSKM) > 1e-6 || math.Abs(gotDMaxNLOSKM-wantDMaxNLOSKM) > 1e-6 {
		return fmt.Errorf("%s 3GPP V19.5.0 LOS/NLOS sınır uyuşmazlığı: (LOS=%.3f, NLOS=%.3f) != beklenen (LOS=%.3f, NLOS=%.3f)",
			prefix, gotDMaxLOSKM, gotDMaxNLOSKM, wantDMaxLOSKM, wantDMaxNLOSKM)
	}

	if wantStrict || requirePilotMain {
		if !gotStrict || !wantStrict {
			return fmt.Errorf("%s reddedildi: strict_model_validity=true zorunludur (3GPP TR 38.901 V19.5.0)", prefix)
		}
		if !(gotMaxSupKM > 0 && gotMaxSupKM <= maxMixedKM+1e-9) {
			return fmt.Errorf("%s reddedildi: max_support_km (%.3f km) 3GPP V19.5.0 karma geçerlilik sınırını (%.3f km) aşıyor veya tanımsız",
				prefix, gotMaxSupKM, maxMixedKM)
		}
	}

	if gotTAEnabled != wantTAEnabled {
		return fmt.Errorf("%s ta_enabled uyuşmazlığı: %t != senaryo %t", prefix, gotTAEnabled, wantTAEnabled)
	}
	if wantTAEnabled {
		if gotTATech != wantTATech {
			return fmt.Errorf("%s ta_technology uyuşmazlığı: %q != senaryo %q", prefix, gotTATech, wantTATech)
		}
		if math.Abs(gotTAResM-wantTAResM) > 1e-6 {
			return fmt.Errorf("%s ta_resolution_m uyuşmazlığı: %.4f m != beklenen %.4f m (%s)",
				prefix, gotTAResM, wantTAResM, wantTATech)
		}
		if requirePilotMain && (gotTATech != ta.LTE.String() || math.Abs(gotTAResM-ta.ResolutionLTEM) > 1e-6) {
			return fmt.Errorf("%s reddedildi: pilot ana matrisinde TA açık senaryolar yalnızca LTE (%.2f m) kullanabilir; alınan %s (%.2f m)",
				prefix, ta.ResolutionLTEM, gotTATech, gotTAResM)
		}
	} else if gotTATech != "" || math.Abs(gotTAResM) > 1e-6 {
		return fmt.Errorf("%s tutarsızlığı: ta_enabled=false iken ta_technology=%q / ta_resolution_m=%.4f boş olmalıdır",
			prefix, gotTATech, gotTAResM)
	}

	return nil
}

// SaveManifest, kalibrasyon manifestini (güncel SHA-256 bütünlük özetiyle) JSON olarak diske yazar.
func SaveManifest(path string, m Manifest) error {
	if m.ManifestSHA256 == "" {
		sum, err := m.ComputeSHA256()
		if err != nil {
			return err
		}
		m.ManifestSHA256 = sum
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// LoadManifest, kalibrasyon manifestini JSON dosyasından okur.
func LoadManifest(path string) (Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("kalibrasyon dosyası okunamadı (%s): %w", path, err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("kalibrasyon JSON çözümlenemedi (%s): %w", path, err)
	}
	return m, nil
}

// SaveResultJSON, tekil bir kalibrasyon sonucunu JSON dosyasına yazar.
func SaveResultJSON(path string, r Result) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}
