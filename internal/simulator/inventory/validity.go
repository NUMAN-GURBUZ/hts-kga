// T-E09-05 — Yayılım modeli geçerlilik denetimi (ADR-38).
//
// # Düzeltilen sorun
//
// `warnModelValidity` (rmax.go) yalnızca **bir** koşulu denetliyordu:
// r_max > profil.d_max_km. İki zayıflığı vardı.
//
// Birincisi, referansı yanlıştı: `d_max_km` bir **senaryo config alanıdır**,
// TR 38.901'in kendi geçerlilik sınırı değil. Config'de 50 yazan biri uyarıyı
// sessizce kapatabilirdi — model hâlâ geçersiz aralıkta çalışırken.
//
// İkincisi, tek boyutluydu: TR 38.901 dört koşul tanımlar (d_2D, f_c, h_BS,
// h_UT) ve `rf.CheckValidity` dördünü de biliyordu, ama sıcak yol maliyeti
// yüzünden hiçbir yerden çağrılmıyordu.
//
// # Karar
//
// Denetim koşu başında **bir kez**, envanterin tamamı üzerinde koşar.
// Ölçüt `rf.PathLossModel.Range()`, yani standardın kendi sınırlarıdır;
// senaryo config'i denetimi gevşetemez.
//
// # Sonucun koşuya etkisi — iki kip (Faz 2.1 ile güncellendi)
//
// Bu dosya ihlali **ölçer ve raporlar**; koşuyu durdurma kararı çağıranın ve
// senaryo config'inin elindedir. İki kip vardır:
//
//	strict_model_validity: true   → `cmd/simulator` ihlal bulursa koşuyu
//	                                 BAŞLATMAZ (fail-closed). Dört ana
//	                                 senaryo (A–D) bu kiptedir.
//	strict_model_validity: false  → koşu uyarıyla sürer; yalnızca
//	                                 `configs/sensitivity_*_out_of_domain.yaml`
//	                                 duyarlılık referansları bu kiptedir.
//
// Ana senaryolarda ihlalin hiç oluşmaması `radio.max_support_km: 5` ile
// sağlanır: link bütçesinden çözülen r_max, karma LOS+NLOS geçerlilik sınırına
// kırpılır. Ölçülen sonuç `r_max_min_m = r_max_max_m = 5000` ve
// `domain_capped_cells = <tüm hücreler>`'dir.
//
// # Bu bölüm neden değişti
//
// Önceki hâli "sonuç koşuyu **durdurmaz**" diyor ve kırsalda r_max ≈ 29 km'yi
// kabul edilmiş teknik borç olarak anlatıyordu. O tespit Sprint 1–9 için
// doğruydu; Faz 2.1'de `max_support_km` kırpması ve strict fail-closed kapısı
// eklenince geçersizleşti ama yorum güncellenmedi. Yorumla kod arasındaki bu
// fark, Faz 2.3 devir denetiminde tespit edildi.
//
// Eski out-of-domain koşullar (kentsel 6,6 km / kırsal 30,9 km) silinmedi:
// ayrı duyarlılık config'lerinde `strict_model_validity: false` ile korunuyor,
// böylece kırpmanın etkisi ölçülebilir kalıyor.
//
// # Modelin çıktısı değişmez
//
// Bu dosya hiçbir yol kaybı hesabını değiştirmez. Kırpma burada değil,
// envanter üretiminde (`rmax.go`) yapılır ve açık bir config alanıyla
// yönetilir. Uyarı almamak için modeli değiştirmek, ölçümü kanıt olmaktan
// çıkarırdı.
package inventory

import (
	"fmt"
	"sort"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
)

// ValidityIssue, tek bir (model, parametre) ihlalinin toplulaştırılmış
// kaydıdır.
//
// Hücre başına satır tutulmaz: 327 hücrenin 327'si aynı nedenden ihlal eder
// ve tek tek listelemek raporu okunamaz kılardı. Bunun yerine ihlal eden
// hücre sayısı ve **en uç** gözlenen değer taşınır.
type ValidityIssue struct {
	// Model, ihlalin gözlendiği yayılım modelidir (UMa/UMi/RMa).
	Model string `json:"model"`
	// Parameter, TR 38.901 geçerlilik koşuludur.
	Parameter string `json:"parameter"`
	// Observed, sınırdan en çok sapan gözlenen değerdir.
	Observed float64 `json:"observed"`
	// Limit, standardın sınırıdır.
	Limit float64 `json:"limit"`
	// Above, ihlalin üst sınırda mı (true) alt sınırda mı (false) olduğudur.
	Above bool `json:"above"`
	// Cells, ihlal eden hücre sayısıdır.
	Cells int `json:"cells"`
}

// String, tek satırlık okunabilir gösterimdir.
func (i ValidityIssue) String() string {
	rel := "alt sınırın altında"
	if i.Above {
		rel = "üst sınırın üstünde"
	}
	return fmt.Sprintf("%s · %s = %g, sınır %g (%s) · %d hücre",
		i.Model, i.Parameter, i.Observed, i.Limit, rel, i.Cells)
}

// ValidityReport, koşu başındaki geçerlilik denetiminin sonucudur.
//
// JSON olarak `run_config.model_validity` sütununa yazılır (migration 008).
type ValidityReport struct {
	// Standard, denetimin ölçüt aldığı yayılım standardının sürüm etiketidir
	// (`rf.StandardReference`).
	//
	// Faz 2.3'te eklendi. Sütunun kendisi (migration 008) raporun yazıldığını
	// kanıtlıyordu ama **hangi standarda göre** denetlendiğini söylemiyordu;
	// pilot uyumluluk kapısı bu bilgiyi veriden okumak zorundadır, yoksa
	// "standart doğru" iddiası koda değil varsayıma dayanırdı. Boş string =
	// Faz 2.3 öncesi rapor → pilot kipinde fail-closed red.
	Standard string `json:"standard"`
	// CheckedCells, denetlenen hücre sayısıdır.
	CheckedCells int `json:"checked_cells"`
	// UTHeightM, denetimde kullanılan alıcı yüksekliğidir.
	UTHeightM float64 `json:"ut_height_m"`
	// Issues, toplulaştırılmış ihlallerdir; boşsa koşu tamamen geçerli
	// aralıktadır.
	Issues []ValidityIssue `json:"issues"`
}

// OK, hiçbir ihlal bulunmadığını bildirir.
func (r ValidityReport) OK() bool { return len(r.Issues) == 0 }

// Summary, günlük ve rapor için tek satırlık özettir.
func (r ValidityReport) Summary() string {
	if r.OK() {
		return fmt.Sprintf("%d hücre TR 38.901 geçerlilik aralığında", r.CheckedCells)
	}
	return fmt.Sprintf("%d hücrede %d geçerlilik ihlali (model dışdeğerleme yapıyor)",
		r.CheckedCells, len(r.Issues))
}

// PropagationUseMode, envanter geçerlilik denetiminde hangi görüş hattı
// bileşenlerinin kullanıldığını belirtir (3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1).
type PropagationUseMode int

const (
	// ModeMixedLOSNLOS, LOS ve NLOS bileşenlerinin birlikte kullanıldığı üretim/ana deney kipidir.
	// Hem LOS (RMa: 10 km, UMa: 5 km) hem NLOS (RMa: 5 km, UMa: 5 km) sınırları ayrı ayrı denetlenir.
	ModeMixedLOSNLOS PropagationUseMode = iota
	// ModeLOSOnly, yalnızca saf LOS bileşeninin değerlendirildiği denetim kipidir.
	ModeLOSOnly
	// ModeNLOSOnly, yalnızca saf NLOS bileşeninin değerlendirildiği denetim kipidir.
	ModeNLOSOnly
)

// validityProbe, tek bir hücrenin denetleneceği en zorlu bağdır.
func validityProbe(c Cell, utHeightM float64, los bool) rf.Link {
	return rf.Link{
		D2DM:    c.RMaxM,
		HBSm:    c.AntHeightM,
		HUTm:    utHeightM,
		FreqMHz: c.FreqMHz,
		LOS:     los,
	}
}

// CheckInventory, envanterdeki her hücrenin yayılım modelini hem LOS hem NLOS
// bileşenleri için (`ModeMixedLOSNLOS`) 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1
// geçerlilik aralığına karşı denetler.
//
// Tek bir genel `MaxD2D = 10 km` kontrolü RMa NLOS (5 km) kullanımını güvence
// altına almadığından, karma kullanımda her iki bileşen ayrı ayrı doğrulanır.
func CheckInventory(cells []Cell, utHeightM float64) (ValidityReport, error) {
	return CheckInventoryMode(cells, utHeightM, ModeMixedLOSNLOS)
}

// CheckInventoryMode, belirtilen görüş hattı kullanım kipine göre envanterdeki
// her hücreyi 3GPP TR 38.901 V19.5.0 Release 19 (ETSI Eylül 2026) Tablo 7.4.1-1 sınırlarına karşı denetler.
func CheckInventoryMode(cells []Cell, utHeightM float64, mode PropagationUseMode) (ValidityReport, error) {
	if len(cells) == 0 {
		return ValidityReport{}, fmt.Errorf("geçerlilik denetimi: hücre listesi boş")
	}
	if !(utHeightM > 0) {
		return ValidityReport{}, fmt.Errorf("geçerlilik denetimi: h_UT pozitif olmalı (%g)", utHeightM)
	}

	type key struct {
		model string
		param string
		above bool
	}
	agg := make(map[key]*ValidityIssue)

	note := func(k key, observed, limit float64) {
		issue, ok := agg[k]
		if !ok {
			agg[k] = &ValidityIssue{
				Model: k.model, Parameter: k.param, Above: k.above,
				Observed: observed, Limit: limit, Cells: 1,
			}
			return
		}
		issue.Cells++
		if (k.above && observed > issue.Observed) || (!k.above && observed < issue.Observed) {
			issue.Observed = observed
		}
	}

	for i, c := range cells {
		model, err := rf.ModelFor(c.ModelType)
		if err != nil {
			return ValidityReport{}, fmt.Errorf("geçerlilik denetimi: hücre[%d] (%s): %w", i, c.ID, err)
		}
		name := string(model.Name())
		rg := model.Range()
		losLink := validityProbe(c, utHeightM, true)
		nlosLink := validityProbe(c, utHeightM, false)

		var gateErr error
		switch mode {
		case ModeLOSOnly:
			gateErr = rf.CheckValidity(model, losLink)
		case ModeNLOSOnly:
			gateErr = rf.CheckValidity(model, nlosLink)
		default:
			gateErr = rf.CheckMixedValidity(model, losLink)
		}
		if gateErr == nil {
			continue
		}

		maxLOS := rg.MaxD2DFor(true)
		maxNLOS := rg.MaxD2DFor(false)

		switch mode {
		case ModeLOSOnly:
			if losLink.D2DM > maxLOS {
				note(key{name, "d_2D_los_m", true}, losLink.D2DM, maxLOS)
			}
		case ModeNLOSOnly:
			if nlosLink.D2DM > maxNLOS {
				note(key{name, "d_2D_nlos_m", true}, nlosLink.D2DM, maxNLOS)
			}
		default:
			if losLink.D2DM > maxLOS {
				note(key{name, "d_2D_los_m", true}, losLink.D2DM, maxLOS)
			}
			if nlosLink.D2DM > maxNLOS {
				note(key{name, "d_2D_nlos_m", true}, nlosLink.D2DM, maxNLOS)
			}
		}

		if losLink.FreqMHz > rg.MaxFreqMHz {
			note(key{name, "freq_mhz", true}, float64(losLink.FreqMHz), float64(rg.MaxFreqMHz))
		}
		if losLink.FreqMHz < rg.MinFreqMHz {
			note(key{name, "freq_mhz", false}, float64(losLink.FreqMHz), float64(rg.MinFreqMHz))
		}
		if losLink.HBSm > rg.MaxHBSm {
			note(key{name, "h_bs_m", true}, losLink.HBSm, rg.MaxHBSm)
		}
		if losLink.HBSm < rg.MinHBSm {
			note(key{name, "h_bs_m", false}, losLink.HBSm, rg.MinHBSm)
		}
		if losLink.HUTm > rg.MaxHUTm {
			note(key{name, "h_ut_m", true}, losLink.HUTm, rg.MaxHUTm)
		}
		if losLink.HUTm < rg.MinHUTm {
			note(key{name, "h_ut_m", false}, losLink.HUTm, rg.MinHUTm)
		}
	}

	// Issues BOŞ DİLİM olarak başlar, nil olarak değil.
	//
	// nil dilim JSON'a `null` serileşir; `jsonb_array_length(null)` ise
	// PostgreSQL'de "cannot get array length of a scalar" hatası verir ve
	// verify_integrity'nin 6. denetimini düşürür. Kusur bugüne dek
	// görünmedi çünkü strict kırpma öncesi HER koşu en az bir ihlal
	// taşıyordu; ilk TEMİZ koşu (yani pilotun ilk koşusu) onu tetiklerdi.
	report := ValidityReport{
		Standard:     rf.StandardReference,
		CheckedCells: len(cells),
		UTHeightM:    utHeightM,
		Issues:       []ValidityIssue{},
	}
	for _, issue := range agg {
		report.Issues = append(report.Issues, *issue)
	}
	sort.Slice(report.Issues, func(i, j int) bool {
		a, b := report.Issues[i], report.Issues[j]
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		if a.Parameter != b.Parameter {
			return a.Parameter < b.Parameter
		}
		return !a.Above && b.Above
	})
	return report, nil
}
