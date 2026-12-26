// Package runmeta, bir senaryo konfigürasyonunun deneyi tanımlayan
// parametrelerinden deterministik bir parmak izi üretir.
//
// # Neden ayrı bir paket
//
// `ConfigHashOf` eskiden `internal/validation/calibration` içindeydi. O paket
// bağımlılık kapanışı olarak analiz motorunun tamamını (`analysis/core`,
// `density`, `sampling`, `baseline`) ve Redis'i çeker. Hash'i koşu başında
// `run_config.config_hash` sütununa yazması gereken taraf ise **simülatördür**
// (Faz 2.3, migration 009) — ve simülatörün analiz kestiricisini ikilisine
// bağlaması mimari olarak yanlış olurdu: ADR-20'nin ayırdığı iki taraf aynı
// binary'de buluşurdu.
//
// Parmak izi aslında konfigürasyonun bir özelliğidir, kalibrasyonun değil.
// Bu paket yalnızca `config`, `rf` ve `ta`'ya bağlıdır; hem simülatör hem
// kalibrasyon katmanı güvenle kullanabilir.
//
// # Değer değişmedi
//
// Kanonik dize biçimi (`hts-calib-cfg-v4|...`) taşıma sırasında bit düzeyinde
// korunmuştur. Aynı senaryo taşımadan önce ve sonra aynı hash'i verir; aksi
// hâlde mevcut kalibrasyon manifestleri sessizce geçersizleşirdi.
package runmeta

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// SelectionRuleSmallestAtLeastTarget, λ* seçim kuralının kanonik etiketidir.
// Parmak izinin parçasıdır: seçim kuralı değişirse hash de değişmelidir.
const SelectionRuleSmallestAtLeastTarget = "smallest_lambda_at_least_target"

// ScenarioValidityAndTAMeta, senaryodan 3GPP V19.5.0 geçerlilik ve TA
// çözünürlük meta verisini türetir.
//
// Dönen `dMaxLOSKM` / `dMaxNLOSKM` değerleri **standardın** sınırlarıdır
// (`rf.PathLossModel.Range()`), senaryo config'inin `d_max_km` alanı değil:
// config bir denetimi gevşetemez (ADR-38).
func ScenarioValidityAndTAMeta(scn *config.Scenario) (
	std string, strict bool, maxSupKM, dMaxLOSKM, dMaxNLOSKM float64,
	taEnabled bool, taTech string, taResM float64, err error,
) {
	if scn == nil {
		return "", false, 0, 0, 0, false, "", 0, fmt.Errorf("senaryo zorunlu")
	}
	std = rf.StandardReference
	strict = scn.Radio.StrictModelValidity
	maxSupKM = scn.Radio.MaxSupportKM

	if rfModel, mErr := rf.ModelFor(scn.Profile.PropagationModel); mErr == nil {
		dMaxLOSKM = rfModel.Range().MaxD2DFor(true) / 1000.0
		dMaxNLOSKM = rfModel.Range().MaxD2DFor(false) / 1000.0
	} else {
		return "", false, 0, 0, 0, false, "", 0, mErr
	}

	if scn.TimingAdvance.Enabled {
		tech, tErr := ta.Parse(scn.TimingAdvance.Technology)
		if tErr != nil {
			return "", false, 0, 0, 0, false, "", 0, tErr
		}
		taEnabled = true
		taTech = tech.String()
		taResM = tech.ResolutionM()
	}
	return std, strict, maxSupKM, dMaxLOSKM, dMaxNLOSKM, taEnabled, taTech, taResM, nil
}

// ConfigHashOf, aktif senaryonun fiziksel, 3GPP V19.5.0 geçerlilik, TA
// çözünürlük, analiz ve kalibrasyon parametrelerinden deterministik bir
// SHA-256 parmak izi üretir.
//
// `IncludeAngular` için tek doğruluk kaynağı `scn.Analysis.EffectiveIncludeAngular()`
// (açık override verilmemişse) kullanılır.
func ConfigHashOf(scn *config.Scenario, includeAngularOverride ...bool) string {
	if scn == nil {
		return ""
	}
	width := scn.Analysis.SearchWidthDeg
	if width <= 0 {
		width = config.DefaultSearchWidthDeg
	}
	incAng := scn.Analysis.EffectiveIncludeAngular()
	if len(includeAngularOverride) > 0 {
		incAng = includeAngularOverride[0]
	}
	epsLam := scn.Calibration.EpsilonLambda
	if epsLam <= 0 {
		epsLam = config.DefaultEpsilonLambda
	}
	std, strict, maxSupKM, dMaxLOSKM, dMaxNLOSKM, taEnabled, taTech, taResM, err := ScenarioValidityAndTAMeta(scn)
	if err != nil {
		std = rf.StandardReference
		strict = scn.Radio.StrictModelValidity
		maxSupKM = scn.Radio.MaxSupportKM
		dMaxLOSKM = scn.Profile.DMaxKM
		dMaxNLOSKM = scn.Profile.DMaxNLOSKM
		if dMaxNLOSKM <= 0 {
			dMaxNLOSKM = dMaxLOSKM
		}
		taEnabled = scn.TimingAdvance.Enabled
		if taEnabled {
			taTech = scn.TimingAdvance.Technology
		}
	}
	if !taEnabled {
		taTech = "NONE"
	}
	canonical := fmt.Sprintf(
		"hts-calib-cfg-v4|std=%s|scenario=%s|morph=%s|prop=%s|rxsens=%.6f|sigma=%.6f|dlos=%.3f|dnlos=%.3f|maxsup=%.3f|strict=%t|grid=%.6f|width=%.6f|nbr=%d|ang=%t|ta=%t|tech=%s|tares=%.4f|eps=%.6f|rule=%s",
		std,
		scn.Run.Scenario,
		string(scn.Morphology),
		string(scn.Profile.PropagationModel),
		scn.Network.EffectiveRxThresholdDBm(),
		scn.Radio.ShadowingSigmaDB,
		dMaxLOSKM,
		dMaxNLOSKM,
		maxSupKM,
		strict,
		scn.Analysis.GridResolutionM,
		width,
		scn.Analysis.NeighborMaxCount,
		incAng,
		taEnabled,
		taTech,
		taResM,
		epsLam,
		SelectionRuleSmallestAtLeastTarget,
	)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}
