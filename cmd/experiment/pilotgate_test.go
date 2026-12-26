package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/NUMAN-GURBUZ/hts-kga/internal/config"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/rf"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/runmeta"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/simulator/inventory"
	"github.com/NUMAN-GURBUZ/hts-kga/internal/storage/postgres"
	"github.com/NUMAN-GURBUZ/hts-kga/pkg/codeid"
)

// pilotGateFixture, pilot kapısı için **geçerli** bir başlangıç durumu kurar.
//
// Her test bu geçerli durumdan tek bir alanı bozar. Böylece bir testin
// başarısız olması "şu alan reddi tetikliyor" bilgisini doğrudan verir; aynı
// anda iki şeyi bozan kurulumda red nedeni belirsiz kalırdı.
func pilotGateFixture(t *testing.T, configPath string) (postgres.RunStatus, *config.Scenario, codeid.Identity) {
	t.Helper()

	scn, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("config.Load(%s): %v", configPath, err)
	}

	cid := testCodeID("1111111111111111111111111111111111111111")

	// Simülatörün koşu başında yazdığı geçerlilik raporunun eşdeğeri:
	// ihlal yok ve ölçüt aktif standart.
	validity := inventory.ValidityReport{
		Standard:     rf.StandardReference,
		CheckedCells: 327,
		UTHeightM:    rf.UTHeightM,
	}
	validityJSON, err := json.Marshal(validity)
	if err != nil {
		t.Fatalf("validity marshal: %v", err)
	}

	configJSON, err := json.Marshal(scn)
	if err != nil {
		t.Fatalf("config marshal: %v", err)
	}
	codeJSON, err := json.Marshal(cid)
	if err != nil {
		t.Fatalf("code identity marshal: %v", err)
	}

	finished := time.Now()
	status := postgres.RunStatus{
		RunID:         uuid.New(),
		Scenario:      scn.Run.Scenario,
		Morphology:    string(scn.Morphology),
		Seed:          scn.Run.Seed,
		StartedAt:     finished.Add(-time.Hour),
		FinishedAt:    &finished,
		GitSHA:        cid.GitHead,
		ModelValidity: validityJSON,
		ConfigJSON:    configJSON,
		ConfigHash:    runmeta.ConfigHashOf(scn),
		CodeIdentity:  codeJSON,
	}
	return status, scn, cid
}

// TestPilotGate_AcceptsCompliantRun, Faz 2.3 sonrası üretilmiş uyumlu bir
// koşunun kabul edildiğini sınar.
//
// Bu testin önemi reddetme testlerinden az değildir: hepsi reddeden bir kapı
// pilotu imkânsız kılar ve "güvenli" görünürken aslında kullanılamaz olur.
func TestPilotGate_AcceptsCompliantRun(t *testing.T) {
	for _, cfg := range []string{
		"../../configs/urban_ta.yaml",
		"../../configs/urban_no_ta.yaml",
		"../../configs/rural_ta.yaml",
		"../../configs/rural_no_ta.yaml",
	} {
		t.Run(cfg, func(t *testing.T) {
			status, scn, cid := pilotGateFixture(t, cfg)
			if err := validatePilotRunCompatibility(status, scn, cid); err != nil {
				t.Fatalf("uyumlu koşu reddedildi: %v", err)
			}
		})
	}
}

// TestPilotGate_RejectsNonCompliantRuns, zorunlu alanların her birinin tek tek
// bozulduğunda deneyin başlamadığını sınar.
func TestPilotGate_RejectsNonCompliantRuns(t *testing.T) {
	cases := []struct {
		name string
		// corrupt, geçerli durumu tek noktadan bozar.
		corrupt func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario)
		// wantSubstr, hata mesajının taşıması gereken ayırt edici parçadır.
		wantSubstr string
	}{
		{
			name: "git_sha=unknown (eski 29 Temmuz 2026 koşuları)",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.GitSHA = "unknown"
			},
			wantSubstr: "git_sha",
		},
		{
			name: "git_sha boş",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.GitSHA = ""
			},
			wantSubstr: "git_sha",
		},
		{
			name: "model_validity NULL (migration 008 öncesi koşu)",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.ModelValidity = nil
			},
			wantSubstr: "model_validity NULL",
		},
		{
			name: "model_validity yanlış standart sürümü",
			corrupt: func(t *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				raw, err := json.Marshal(inventory.ValidityReport{
					Standard:     "3GPP-TR-38.901-V16.1.0-Release-16",
					CheckedCells: 327,
					UTHeightM:    rf.UTHeightM,
				})
				if err != nil {
					t.Fatal(err)
				}
				s.ModelValidity = raw
			},
			wantSubstr: "standard",
		},
		{
			name: "model_validity ihlal taşıyor (out-of-domain koşu)",
			corrupt: func(t *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				raw, err := json.Marshal(inventory.ValidityReport{
					Standard:     rf.StandardReference,
					CheckedCells: 327,
					UTHeightM:    rf.UTHeightM,
					Issues: []inventory.ValidityIssue{{
						Model: "RMa", Parameter: "d_2D_NLOS",
						Observed: 29098, Limit: 5000, Above: true, Cells: 327,
					}},
				})
				if err != nil {
					t.Fatal(err)
				}
				s.ModelValidity = raw
			},
			wantSubstr: "ihlal",
		},
		{
			name: "config_hash NULL (migration 009 öncesi koşu)",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.ConfigHash = ""
			},
			wantSubstr: "config_hash NULL",
		},
		{
			name: "config_hash uyuşmazlığı",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.ConfigHash = strings.Repeat("0", 64)
			},
			wantSubstr: "config_hash uyuşmazlığı",
		},
		{
			name: "code_identity NULL",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.CodeIdentity = nil
			},
			wantSubstr: "code_identity NULL",
		},
		{
			name: "code_identity farklı kaynak ağacı",
			corrupt: func(t *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				other := testCodeID("2222222222222222222222222222222222222222")
				other.SourceTreeSHA256 = strings.Repeat("b", 64)
				raw, err := json.Marshal(other)
				if err != nil {
					t.Fatal(err)
				}
				s.CodeIdentity = raw
			},
			wantSubstr: "kaynak ağacı",
		},
		{
			name: "seed uyuşmazlığı",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.Seed += 1
			},
			wantSubstr: "seed",
		},
		{
			name: "senaryo uyuşmazlığı",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.Scenario = "D"
			},
			wantSubstr: "senaryo",
		},
		{
			name: "morfoloji uyuşmazlığı",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.Morphology = "rural"
			},
			wantSubstr: "morfoloji",
		},
		{
			name: "koşu tamamlanmamış",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.FinishedAt = nil
			},
			wantSubstr: "tamamlanmamış",
		},
		{
			name: "saklanan config strict_model_validity=false",
			corrupt: func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario) {
				stored := *scn
				stored.Radio.StrictModelValidity = false
				s.ConfigJSON = mustJSON(t, stored)
				// Hash'i de tutarlı yap: aksi hâlde config_hash denetimi
				// önce tetiklenir ve strict denetimi hiç sınanmazdı.
				s.ConfigHash = runmeta.ConfigHashOf(&stored)
				scn.Radio.StrictModelValidity = false
			},
			wantSubstr: "strict_model_validity=false",
		},
		{
			name: "saklanan config TA teknolojisi GSM (550 m)",
			corrupt: func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario) {
				stored := *scn
				stored.TimingAdvance.Enabled = true
				stored.TimingAdvance.Technology = "GSM"
				s.ConfigJSON = mustJSON(t, stored)
				s.ConfigHash = runmeta.ConfigHashOf(&stored)
				scn.TimingAdvance.Enabled = true
				scn.TimingAdvance.Technology = "GSM"
			},
			wantSubstr: "yalnızca LTE",
		},
		{
			name: "saklanan config include_angular=true (ADR-39)",
			corrupt: func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario) {
				on := true
				stored := *scn
				stored.Analysis.IncludeAngular = &on
				s.ConfigJSON = mustJSON(t, stored)
				s.ConfigHash = runmeta.ConfigHashOf(&stored)
				scn.Analysis.IncludeAngular = &on
			},
			wantSubstr: "include_angular=true",
		},
		{
			name: "saklanan config max_support_km karma sınırı aşıyor",
			corrupt: func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario) {
				stored := *scn
				stored.Radio.MaxSupportKM = 30.9
				s.ConfigJSON = mustJSON(t, stored)
				s.ConfigHash = runmeta.ConfigHashOf(&stored)
				scn.Radio.MaxSupportKM = 30.9
			},
			wantSubstr: "max_support_km",
		},
		{
			name: "saklanan config search_width_deg 65° (ADR-36 ihlali)",
			// Hash aktif senaryoyla EŞLEŞİR; sürüklenen şey saklanan
			// config_yaml'ın kendisidir. Böylece hash denetiminin arkasındaki
			// okunabilir ADR-36 denetimi sınanır: araştırmacıya "hash farklı"
			// demek hangi varsayımın bozulduğunu söylemez.
			corrupt: func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario) {
				stored := *scn
				stored.Analysis.SearchWidthDeg = 65
				s.ConfigJSON = mustJSON(t, stored)
				s.ConfigHash = runmeta.ConfigHashOf(scn)
			},
			wantSubstr: "search_width_deg",
		},
		{
			name: "saklanan config ızgara çözünürlüğü farklı",
			corrupt: func(t *testing.T, s *postgres.RunStatus, scn *config.Scenario) {
				stored := *scn
				stored.Analysis.GridResolutionM = 250
				s.ConfigJSON = mustJSON(t, stored)
				s.ConfigHash = runmeta.ConfigHashOf(scn)
			},
			wantSubstr: "grid_resolution_m",
		},
		{
			name: "config_yaml boş",
			corrupt: func(_ *testing.T, s *postgres.RunStatus, _ *config.Scenario) {
				s.ConfigJSON = nil
			},
			wantSubstr: "config_yaml",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, scn, cid := pilotGateFixture(t, "../../configs/urban_ta.yaml")
			tc.corrupt(t, &status, scn)

			err := validatePilotRunCompatibility(status, scn, cid)
			if err == nil {
				t.Fatalf("uyumsuz koşu KABUL EDİLDİ — pilot kapısı açık")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("red nedeni %q içermiyor; alınan: %v", tc.wantSubstr, err)
			}
			t.Logf("reddedildi: %v", err)
		})
	}
}

// TestPilotGate_RejectsLegacyJulyRuns, devir raporunda tespit edilen dört eski
// A–D koşusunun gerçek DB imzasını (git_sha='unknown', model_validity NULL,
// config_hash NULL, code_identity NULL) yeniden kurar ve dördünün de pilot
// için reddedildiğini kanıtlar.
//
// Satırlar silinmez veya değiştirilmez; test yalnızca pilot kipinde
// kullanılamaz olduklarını gösterir.
func TestPilotGate_RejectsLegacyJulyRuns(t *testing.T) {
	legacy := []struct {
		runID  string
		cfg    string
		seedOK bool
	}{
		{"edb59965-3ff6-4353-a3aa-8565e5b591d4", "../../configs/urban_ta.yaml", true},
		{"27803a98-b1e3-45f4-a6eb-278b387f5ff2", "../../configs/urban_no_ta.yaml", true},
		{"2d4e1292-86c2-4761-888a-91dbdf84b699", "../../configs/rural_ta.yaml", true},
		{"4ba66e23-50b7-433c-bc37-d07d79ebc91e", "../../configs/rural_no_ta.yaml", true},
	}

	for _, l := range legacy {
		t.Run(l.runID, func(t *testing.T) {
			status, scn, cid := pilotGateFixture(t, l.cfg)

			// Eski satırların DB'de gözlenen gerçek durumu.
			status.RunID = uuid.MustParse(l.runID)
			status.GitSHA = "unknown"
			status.ModelValidity = nil
			status.ConfigHash = ""
			status.CodeIdentity = nil

			// Temel dört denetim (tamamlanma/senaryo/morfoloji/seed) eski
			// koşularda da SAĞLANIYOR — açığın kaynağı buydu.
			if err := validateRunCompatibility(status, scn); err != nil {
				t.Fatalf("beklenmedik: eski koşu temel denetimi geçmiyordu (%v) — "+
					"açığın öncülü değişmiş, testi gözden geçir", err)
			}

			// Pilot kapısı yine de reddetmelidir.
			err := validatePilotRunCompatibility(status, scn, cid)
			if err == nil {
				t.Fatalf("eski koşu %s pilot için KABUL EDİLDİ — açık kapanmamış", l.runID)
			}
			t.Logf("eski koşu reddedildi: %v", err)
		})
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}
