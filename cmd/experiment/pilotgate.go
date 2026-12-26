// Pilot koşu uyumluluk kapısı — Faz 2.3.
//
// # Kapatılan açık
//
// `validateRunCompatibility` bir koşuyu dört alanla kabul ediyordu:
// `finished_at`, `scenario`, `morphology`, `seed`. Bu dördü, 29 Temmuz 2026
// tarihli A–D koşularında da sağlanıyor — oysa o koşular:
//
//   - `git_sha = 'unknown'` (üretici kod bilinmiyor),
//   - `model_validity IS NULL` (ADR-38 denetimi hiç koşmadı),
//   - `max_support_km` kırpması olmadan üretildi (r_max kentselde 6,1 km,
//     kırsalda 29,1 km — modelin dışdeğerleme aralığı),
//   - `search_width_deg` içermiyor (ADR-36 öncesi).
//
// `make experiment-ablation-all` bu run_id'leri `docs/results/*.run_id`
// dosyalarından okuyup hatasız kabul ediyordu. Faz 2.1'in bütün geçerlilik
// kazanımı, ölçümün bu veri üzerinde yapılmasıyla sessizce boşa çıkardı.
//
// # Karar: fail-closed, yalnız pilot kipinde
//
// `HTS_PILOT_MAIN_MATRIX=true` iken bu dosyadaki kapı çalışır ve zorunlu
// alanlardan biri NULL, `unknown` veya uyumsuzsa deney **başlamaz**. Eski
// satırlara dokunulmaz: silinmez, güncellenmez, üzerine yazılmaz. Pilot için
// geçersiz olmaları verinin kendisinden türetilir, elle kara listeden değil —
// böylece kural gelecekteki bayat koşulara da kendiliğinden uygulanır.
//
// Varsayılan (pilot olmayan) kipte davranış değişmez: eski koşular üzerinde
// teşhis ve keşif çalışmaları yapılabilmeye devam eder.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/runmeta"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/inventory"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/ta"
)

// pilotGateTolerance, km/m karşılaştırmalarının kayan nokta toleransıdır.
const pilotGateTolerance = 1e-6

// validatePilotRunCompatibility, koşunun pilot ana matrisi için uygun olduğunu
// doğrular.
//
// Önce `validateRunCompatibility`'nin dört temel denetimi (tamamlanma,
// senaryo, morfoloji, seed) uygulanır; ardından köken ve bilimsel geçerlilik
// kilitleri eklenir. İlk uyumsuzlukta hata döner — hiçbir denetim uyarıya
// indirgenmez.
//
// `expectedCode` aktif deney sürecinin kaynak kod kimliğidir; koşunun
// `code_identity` sütunu bununla `codeid.Identity.CompatibleWith` üzerinden
// karşılaştırılır.
func validatePilotRunCompatibility(
	status postgres.RunStatus,
	scn *config.Scenario,
	expectedCode codeid.Identity,
) error {
	if scn == nil {
		return fmt.Errorf("pilot uyumluluk: senaryo zorunlu")
	}
	// 1–4. Temel denetimler (tamamlanma, senaryo, morfoloji, seed).
	if err := validateRunCompatibility(status, scn); err != nil {
		return err
	}

	// 5. git_sha — "unknown" bir değer değil, bilgi yokluğudur.
	gitSHA := strings.TrimSpace(status.GitSHA)
	if gitSHA == "" || strings.EqualFold(gitSHA, "unknown") {
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): git_sha=%q — koşuyu üreten kod bilinmiyor, "+
				"pilot ana matrisi yalnızca kimliği kayıtlı koşular üzerinde ölçüm yapar",
			status.RunID, status.GitSHA)
	}

	// 6. model_validity — NULL "temiz" değil, "denetlenmedi" demektir (ADR-38).
	if len(status.ModelValidity) == 0 {
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): model_validity NULL — ADR-38 geçerlilik "+
				"denetimi bu koşuda hiç koşmadı; denetlenmemiş koşu 'geçerli' sayılamaz",
			status.RunID)
	}
	var validity inventory.ValidityReport
	if err := json.Unmarshal(status.ModelValidity, &validity); err != nil {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): model_validity JSON okunamadı: %w",
			status.RunID, err)
	}

	// 7. Geçerlilik raporunun ölçüt aldığı standart.
	if strings.TrimSpace(validity.Standard) != rf.StandardReference {
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): model_validity.standard=%q != beklenen %q",
			status.RunID, validity.Standard, rf.StandardReference)
	}

	// 8. strict_model_validity=true altında ihlal kalmamalıdır. Simülatör bunu
	// koşu başında zaten fail-closed uyguluyor; burada veriden tekrar
	// doğrulanır, çünkü kapının dayanağı veri olmalıdır.
	if !validity.OK() {
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): geçerlilik raporu %d ihlal taşıyor (%s) — "+
				"ana matris dışdeğerleme yapan koşu kabul etmez; out-of-domain duyarlılık "+
				"deneyleri ayrı config'lerle yürütülür",
			status.RunID, len(validity.Issues), validity.Summary())
	}

	// 9. config_hash — koşuyu üreten senaryo, deneyin senaryosuyla aynı mı?
	wantHash := runmeta.ConfigHashOf(scn)
	if wantHash == "" {
		return fmt.Errorf("pilot uyumluluk: aktif senaryonun config_hash'i üretilemedi")
	}
	switch {
	case status.ConfigHash == "":
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): config_hash NULL — koşu, köken yazımı "+
				"eklenmeden önce (migration 009 öncesi) üretilmiş; hangi parametrelerle "+
				"üretildiği doğrulanamıyor",
			status.RunID)
	case status.ConfigHash != wantHash:
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): config_hash uyuşmazlığı — koşu %s, "+
				"aktif senaryo %s. Veri başka bir parametre kümesiyle üretilmiş",
			status.RunID, status.ConfigHash, wantHash)
	}

	// 10. code_identity — koşuyu üreten kaynak ağacı, ölçümü yapan ağaçla uyumlu mu?
	if len(status.CodeIdentity) == 0 {
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): code_identity NULL — ADR-35 kaynak kod "+
				"kimliği yazılmamış, tekrar üretilebilirlik zinciri kopuk",
			status.RunID)
	}
	var runCode codeid.Identity
	if err := json.Unmarshal(status.CodeIdentity, &runCode); err != nil {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): code_identity JSON okunamadı: %w",
			status.RunID, err)
	}
	if err := runCode.Valid(); err != nil {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): code_identity geçersiz: %w",
			status.RunID, err)
	}
	if err := runCode.CompatibleWith(expectedCode); err != nil {
		return fmt.Errorf(
			"pilot uyumluluk reddedildi (koşu %s): koşuyu üreten kaynak ağacı ile ölçümü "+
				"yapan ağaç uyuşmuyor: %w",
			status.RunID, err)
	}

	// 11. Saklanan config_yaml, aktif senaryoyla bilimsel olarak uyumlu mu?
	//
	// config_hash zaten bu alanların çoğunu kapsıyor; buradaki açık denetimler
	// hash çakışmasına karşı değil, **okunabilir hata mesajı** içindir: "hash
	// farklı" bir araştırmacıya hangi varsayımın bozulduğunu söylemez.
	if err := validateStoredConfigForPilot(status, scn); err != nil {
		return err
	}

	return nil
}

// validateStoredConfigForPilot, `run_config.config_yaml`'dan okunan senaryonun
// pilot ana matrisi kilitlerini sağladığını ve aktif senaryoyla eşleştiğini
// denetler.
func validateStoredConfigForPilot(status postgres.RunStatus, scn *config.Scenario) error {
	if len(status.ConfigJSON) == 0 {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): config_yaml boş", status.RunID)
	}
	var stored config.Scenario
	if err := json.Unmarshal(status.ConfigJSON, &stored); err != nil {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): config_yaml okunamadı: %w",
			status.RunID, err)
	}

	gotStd, gotStrict, gotMaxSup, gotLOS, gotNLOS, gotTAEn, gotTATech, gotTARes, err := runmeta.ScenarioValidityAndTAMeta(&stored)
	if err != nil {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): saklanan config'ten geçerlilik "+
			"meta verisi türetilemedi: %w", status.RunID, err)
	}
	wantStd, wantStrict, wantMaxSup, wantLOS, wantNLOS, wantTAEn, wantTATech, wantTARes, err := runmeta.ScenarioValidityAndTAMeta(scn)
	if err != nil {
		return fmt.Errorf("pilot uyumluluk: aktif senaryodan geçerlilik meta verisi türetilemedi: %w", err)
	}

	// Standart sürümü.
	if gotStd != wantStd || gotStd != rf.StandardReference {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): model geçerlilik standardı %q != %q",
			status.RunID, gotStd, rf.StandardReference)
	}

	// strict_model_validity — pilotta zorunlu.
	if !gotStrict {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): koşu strict_model_validity=false "+
			"ile üretilmiş; ana matris fail-closed geçerlilik ister", status.RunID)
	}
	if gotStrict != wantStrict {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): strict_model_validity %t != aktif senaryo %t",
			status.RunID, gotStrict, wantStrict)
	}

	// LOS/NLOS sınırları — standardın kendi değerleriyle eşleşmeli.
	if math.Abs(gotLOS-wantLOS) > pilotGateTolerance || math.Abs(gotNLOS-wantNLOS) > pilotGateTolerance {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): LOS/NLOS geçerlilik sınırları "+
			"(LOS=%.3f km, NLOS=%.3f km) aktif senaryonun beklediği (LOS=%.3f km, NLOS=%.3f km) "+
			"değerlerle eşleşmiyor",
			status.RunID, gotLOS, gotNLOS, wantLOS, wantNLOS)
	}

	// Ortak aday desteği — karma LOS+NLOS kullanımda standardın karma sınırını aşamaz.
	rfModel, err := rf.ModelFor(scn.Profile.PropagationModel)
	if err != nil {
		return fmt.Errorf("pilot uyumluluk: yayılım modeli çözülemedi: %w", err)
	}
	maxMixedKM := rfModel.Range().MaxD2DMixedM() / 1000.0
	if !(gotMaxSup > 0 && gotMaxSup <= maxMixedKM+pilotGateTolerance) {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): max_support_km=%.3f km — "+
			"tanımsız veya 3GPP %s karma geçerlilik sınırını (%.3f km) aşıyor",
			status.RunID, gotMaxSup, rf.StandardReference, maxMixedKM)
	}
	if math.Abs(gotMaxSup-wantMaxSup) > pilotGateTolerance {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): max_support_km %.3f km != aktif senaryo %.3f km",
			status.RunID, gotMaxSup, wantMaxSup)
	}

	// TA — ana matriste ya kapalı ya LTE (78,12 m). GSM (550 m) yalnızca ayrı
	// duyarlılık deneyine aittir; kırsal/kentsel karşılaştırmada TA
	// çözünürlüğünü karıştırıcı değişkene çevirir.
	if gotTAEn != wantTAEn {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): ta_enabled %t != aktif senaryo %t",
			status.RunID, gotTAEn, wantTAEn)
	}
	if gotTAEn {
		if gotTATech != wantTATech || math.Abs(gotTARes-wantTARes) > pilotGateTolerance {
			return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): TA %s (%.2f m) != aktif senaryo %s (%.2f m)",
				status.RunID, gotTATech, gotTARes, wantTATech, wantTARes)
		}
		if gotTATech != ta.LTE.String() || math.Abs(gotTARes-ta.ResolutionLTEM) > pilotGateTolerance {
			return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): ana matriste TA açık senaryolar "+
				"yalnızca LTE (%.2f m) kullanabilir; koşu %s (%.2f m) ile üretilmiş",
				status.RunID, ta.ResolutionLTEM, gotTATech, gotTARes)
		}
	}

	// IncludeAngular — ADR-39 çift sayım kararı.
	if stored.Analysis.EffectiveIncludeAngular() {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): koşu include_angular=true ile "+
			"üretilmiş; ana matriste IncludeAngular=false zorunludur (ADR-39)", status.RunID)
	}
	if stored.Analysis.EffectiveIncludeAngular() != scn.Analysis.EffectiveIncludeAngular() {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): include_angular %t != aktif senaryo %t (ADR-39)",
			status.RunID, stored.Analysis.EffectiveIncludeAngular(), scn.Analysis.EffectiveIncludeAngular())
	}

	// Arama bölgesi — ADR-36 ana karşılaştırma genişliği.
	gotWidth := stored.Analysis.SearchWidthDeg
	if gotWidth <= 0 {
		gotWidth = config.DefaultSearchWidthDeg
	}
	wantWidth := scn.Analysis.SearchWidthDeg
	if wantWidth <= 0 {
		wantWidth = config.DefaultSearchWidthDeg
	}
	if math.Abs(gotWidth-wantWidth) > pilotGateTolerance {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): search_width_deg %.1f° != aktif senaryo %.1f° (ADR-36)",
			status.RunID, gotWidth, wantWidth)
	}

	// Izgara çözünürlüğü — M0–M3 aynı ızgarada karşılaştırılmalıdır (ADR-26, ADR-42).
	if math.Abs(stored.Analysis.GridResolutionM-scn.Analysis.GridResolutionM) > pilotGateTolerance {
		return fmt.Errorf("pilot uyumluluk reddedildi (koşu %s): grid_resolution_m %.3f m != aktif senaryo %.3f m",
			status.RunID, stored.Analysis.GridResolutionM, scn.Analysis.GridResolutionM)
	}

	return nil
}
