package inventory

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
)

// probeCell, denetim için tek bir hücre kurar.
func probeCell(model config.PropagationModel, freqMHz int, antHeightM, rMaxM float64) Cell {
	return Cell{
		ID:         uuid.New(),
		RunID:      uuid.New(),
		SiteID:     uuid.New(),
		Azimuth:    0,
		BeamWidth:  65,
		FreqMHz:    freqMHz,
		EIRPdBm:    58,
		AntHeightM: antHeightM,
		TiltDeg:    6,
		RMaxM:      rMaxM,
		ModelType:  model,
	}
}

// TestCheckInventory_CleanNetworkHasNoIssues, hem LOS hem NLOS sınırları içinde
// kalan (UMa <= 5 km, karma RMa <= 5 km, UMi <= 5 km) bir envanterin hiç ihlal
// üretmediğini ve saf LOS RMa için 10 km sınırının ayrıca kabul edildiğini sınar.
func TestCheckInventory_CleanNetworkHasNoIssues(t *testing.T) {
	cells := []Cell{
		probeCell(config.ModelUMa, 2100, 25, 5000), // UMa LOS/NLOS <= 5 km
		probeCell(config.ModelRMa, 900, 45, 5000),  // RMa karma (LOS<=10 km, NLOS<=5 km) -> <= 5 km
		probeCell(config.ModelUMi, 2600, 10, 5000), // UMi LOS/NLOS <= 5 km
	}

	report, err := CheckInventory(cells, rf.UTHeightM)
	if err != nil {
		t.Fatalf("CheckInventory: %v", err)
	}
	if !report.OK() {
		for _, i := range report.Issues {
			t.Errorf("beklenmeyen ihlal: %s", i)
		}
	}
	if report.CheckedCells != 3 {
		t.Errorf("denetlenen hücre %d, 3 bekleniyordu", report.CheckedCells)
	}

	// RMa 10 km saf LOS kipinde geçerli, karma (LOS+NLOS) ve saf NLOS kiplerinde geçersizdir!
	rma10km := []Cell{probeCell(config.ModelRMa, 800, 45, 10000)}
	losRep, err := CheckInventoryMode(rma10km, rf.UTHeightM, ModeLOSOnly)
	if err != nil || !losRep.OK() {
		t.Fatalf("10 km RMa saf LOS geçerli olmalıydı: err=%v issues=%v", err, losRep.Issues)
	}
	mixedRep, err := CheckInventoryMode(rma10km, rf.UTHeightM, ModeMixedLOSNLOS)
	if err != nil || mixedRep.OK() {
		t.Fatalf("10 km RMa karma (LOS+NLOS) NLOS 5 km sınırı nedeniyle ihlal üretmeliydi")
	}
	if len(mixedRep.Issues) != 1 || mixedRep.Issues[0].Parameter != "d_2D_nlos_m" || mixedRep.Issues[0].Limit != 5000 {
		t.Fatalf("beklenen d_2D_nlos_m (5000 m) ihlali, bulunan: %+v", mixedRep.Issues)
	}
}

// TestCheckInventory_RuralDistanceViolation, 30.9 km / 29.1 km out-of-domain kırsal
// duyarlılık profilinde hem RMa LOS (10 km) hem RMa NLOS (5 km) aşımının ayrı ayrı
// yakalandığını belgeler.
func TestCheckInventory_RuralDistanceViolation(t *testing.T) {
	cells := []Cell{
		probeCell(config.ModelRMa, 800, 45, 29097.5),
		probeCell(config.ModelRMa, 900, 45, 24000),
	}

	report, err := CheckInventory(cells, rf.UTHeightM)
	if err != nil {
		t.Fatalf("CheckInventory: %v", err)
	}
	if report.OK() {
		t.Fatal("kırsal r_max = 29 km, RMa LOS (10 km) ve NLOS (5 km) sınırlarını aşıyor — ihlal bekleniyordu")
	}
	if len(report.Issues) != 2 {
		t.Fatalf("%d ihlal, 2 bekleniyordu (d_2D_los_m ve d_2D_nlos_m ayrı raporlanmalı): %v",
			len(report.Issues), report.Issues)
	}

	wantLimits := map[string]float64{"d_2D_los_m": 10000, "d_2D_nlos_m": 5000}
	for _, got := range report.Issues {
		wantLim, ok := wantLimits[got.Parameter]
		if !ok || got.Model != "RMa" || !got.Above {
			t.Errorf("beklenmeyen ihlal kaydı: %+v", got)
		}
		if got.Cells != 2 || got.Observed != 29097.5 || got.Limit != wantLim {
			t.Errorf("ihlal ayrıntısı hatalı: %+v (beklenen limit=%g)", got, wantLim)
		}
		t.Logf("%s", got)
	}
}

// TestCheckInventory_UrbanDistanceViolation, out-of-domain kentsel link bütçesinin
// (6.125,5 m) UMa 5 km LOS ve NLOS sınırlarını aştığını belgeler.
func TestCheckInventory_UrbanDistanceViolation(t *testing.T) {
	report, err := CheckInventory([]Cell{probeCell(config.ModelUMa, 2100, 25, 6125.5)}, rf.UTHeightM)
	if err != nil {
		t.Fatalf("CheckInventory: %v", err)
	}
	if report.OK() {
		t.Fatal("kentsel r_max = 6125 m, UMa sınırı 5000 m — ihlal bekleniyordu")
	}
	if len(report.Issues) != 2 {
		t.Fatalf("UMa LOS ve NLOS ihlalleri bekleniyordu, bulunan: %v", report.Issues)
	}
	for _, got := range report.Issues {
		if got.Model != "UMa" || got.Limit != 5000 {
			t.Errorf("ihlal: %+v — UMa 5000 m bekleniyordu", got)
		}
		t.Logf("%s", got)
	}
}

// TestCheckInventory_HeightAndFrequency, mesafe dışındaki koşulların da
// yakalandığını sınar.
func TestCheckInventory_HeightAndFrequency(t *testing.T) {
	cases := []struct {
		name  string
		cell  Cell
		param string
		above bool
	}{
		{"UMa anten yüksekliği (sınır tek nokta: 25 m)",
			probeCell(config.ModelUMa, 2100, 30, 4000), "h_bs_m", true},
		{"RMa anten yüksekliği üst sınır 150 m",
			probeCell(config.ModelRMa, 900, 200, 4000), "h_bs_m", true},
		{"RMa frekans alt sınırı 500 MHz",
			probeCell(config.ModelRMa, 400, 45, 4000), "freq_mhz", false},
		{"UMa frekans üst sınırı 100 GHz",
			probeCell(config.ModelUMa, 200_000, 25, 4000), "freq_mhz", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, err := CheckInventory([]Cell{tc.cell}, rf.UTHeightM)
			if err != nil {
				t.Fatalf("CheckInventory: %v", err)
			}
			found := false
			for _, i := range report.Issues {
				if i.Parameter == tc.param && i.Above == tc.above {
					found = true
					t.Logf("%s", i)
				}
			}
			if !found {
				t.Errorf("%s ihlali yakalanmadı; bulunanlar: %v", tc.param, report.Issues)
			}
		})
	}
}

// TestValidity_AgreesWithCheckValidity, raporun `rf.CheckMixedValidity` ve
// `rf.CheckValidity` kapılarıyla ayrışmadığını sınar.
func TestValidity_AgreesWithCheckValidity(t *testing.T) {
	cells := []Cell{
		probeCell(config.ModelUMa, 2100, 25, 4000),
		probeCell(config.ModelUMa, 2100, 25, 6125.5),
		probeCell(config.ModelRMa, 800, 45, 5000),
		probeCell(config.ModelRMa, 900, 45, 9000),
		probeCell(config.ModelRMa, 800, 45, 29097.5),
		probeCell(config.ModelUMi, 2600, 10, 4000),
		probeCell(config.ModelUMi, 2600, 10, 9000),
		probeCell(config.ModelRMa, 400, 200, 29000),
	}

	for i, c := range cells {
		model, err := rf.ModelFor(c.ModelType)
		if err != nil {
			t.Fatalf("ModelFor: %v", err)
		}
		gateMixed := rf.CheckMixedValidity(model, validityProbe(c, rf.UTHeightM, false)) == nil
		repMixed, err := CheckInventory([]Cell{c}, rf.UTHeightM)
		if err != nil {
			t.Fatalf("CheckInventory: %v", err)
		}
		if gateMixed != repMixed.OK() {
			t.Errorf("hücre[%d] (%s, r_max=%g): CheckMixedValidity=%v != CheckInventory.OK=%v",
				i, c.ModelType, c.RMaxM, gateMixed, repMixed.OK())
		}

		gateLOS := rf.CheckValidity(model, validityProbe(c, rf.UTHeightM, true)) == nil
		repLOS, err := CheckInventoryMode([]Cell{c}, rf.UTHeightM, ModeLOSOnly)
		if err != nil {
			t.Fatalf("CheckInventoryMode(LOS): %v", err)
		}
		if gateLOS != repLOS.OK() {
			t.Errorf("hücre[%d] LOS: CheckValidity=%v != repLOS.OK=%v", i, gateLOS, repLOS.OK())
		}

		gateNLOS := rf.CheckValidity(model, validityProbe(c, rf.UTHeightM, false)) == nil
		repNLOS, err := CheckInventoryMode([]Cell{c}, rf.UTHeightM, ModeNLOSOnly)
		if err != nil {
			t.Fatalf("CheckInventoryMode(NLOS): %v", err)
		}
		if gateNLOS != repNLOS.OK() {
			t.Errorf("hücre[%d] NLOS: CheckValidity=%v != repNLOS.OK=%v", i, gateNLOS, repNLOS.OK())
		}
	}
}

// TestBuild_StrictModelValidity_RejectsOutOfDomain, ana senaryolarda strict_model_validity=true
// iken out-of-domain yapılandırmaların (ör. RMa > 5 km karma veya UMa > 5 km) Build
// aşamasında fail-closed reddedildiğini, ayrı 30.9 km duyarlılık konfigürasyonunun ise
// korunduğunu doğrular (Faz 2.1 Bölüm 2).
func TestBuild_StrictModelValidity_RejectsOutOfDomain(t *testing.T) {
	// 1. Ana senaryolar (A, B, C, D) strict_model_validity=true ve <= 5 km ile geçmeli
	for _, file := range []string{"urban_ta.yaml", "urban_no_ta.yaml", "rural_ta.yaml", "rural_no_ta.yaml"} {
		scn, inv := mustBuild(t, file)
		if !scn.Radio.StrictModelValidity {
			t.Fatalf("%s: ana deneyde strict_model_validity=true olmalıdır", file)
		}
		if inv.MaxRMaxM() > 5000.0+1e-9 {
			t.Fatalf("%s: ana deney aday desteği 5 km sınırını aştı: %.2f m", file, inv.MaxRMaxM())
		}
		rep, err := CheckInventory(inv.Cells, rf.UTHeightM)
		if err != nil || !rep.OK() {
			t.Fatalf("%s: geçerlilik hatası: err=%v issues=%v", file, err, rep.Issues)
		}
	}

	// 2. Strict açıkken RMa 8 km (LOS<=10 km içinde ama NLOS<=5 km dışında!) reddedilmeli
	scnRural := loadScenario(t, "rural_ta.yaml")
	overNLOS := 8000.0
	scnRural.Network.RMaxM = &overNLOS
	proj := newProjector(t, scnRural)
	if _, err := Build(testRunID, scnRural, proj); err == nil {
		t.Fatal("strict_model_validity=true iken 8 km RMa karma (NLOS > 5 km) reddedilmeliydi")
	}

	// 3. Korunan 30.9 km out-of-domain kırsal duyarlılık konfigürasyonu çalışmalı
	sensScn, sensInv := mustBuild(t, "sensitivity_rural_ta_out_of_domain.yaml")
	if sensScn.Radio.StrictModelValidity {
		t.Fatal("out-of-domain duyarlılık konfigürasyonunda strict_model_validity=false olmalı")
	}
	if sensInv.MaxRMaxM() < 30000 {
		t.Fatalf("30.9 km duyarlılık konfigürasyonu korunmadı: max r_max = %.1f m", sensInv.MaxRMaxM())
	}
}

// TestValidityReport_Deterministic, aynı envanterin aynı raporu verdiğini
// sınar (K10) — ihlal sırası harita yinelemesine bağlı olmamalıdır.
func TestValidityReport_Deterministic(t *testing.T) {
	cells := []Cell{
		probeCell(config.ModelRMa, 400, 200, 29000),
		probeCell(config.ModelUMa, 2100, 30, 6125.5),
		probeCell(config.ModelUMi, 2600, 40, 9000),
	}

	first, err := CheckInventory(cells, rf.UTHeightM)
	if err != nil {
		t.Fatalf("CheckInventory: %v", err)
	}
	want, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	for i := 0; i < 20; i++ {
		got, err := CheckInventory(cells, rf.UTHeightM)
		if err != nil {
			t.Fatalf("CheckInventory: %v", err)
		}
		data, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		if string(data) != string(want) {
			t.Fatalf("%d. çağrı farklı rapor verdi:\n%s\n%s", i, data, want)
		}
	}
	t.Logf("rapor: %s", want)
}

// TestCheckInventory_Validation, girdi denetimini sınar.
func TestCheckInventory_Validation(t *testing.T) {
	if _, err := CheckInventory(nil, rf.UTHeightM); err == nil {
		t.Error("boş hücre listesi kabul edildi")
	}
	if _, err := CheckInventory([]Cell{probeCell(config.ModelUMa, 2100, 25, 4000)}, 0); err == nil {
		t.Error("sıfır alıcı yüksekliği kabul edildi")
	}
}
