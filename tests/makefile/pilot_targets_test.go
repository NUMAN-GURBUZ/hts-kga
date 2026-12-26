// Makefile ⟷ cmd/experiment parametre aktarım testleri — Faz 2.3 Bölüm 2.
//
// # Kapatılan açık
//
// `cmd/experiment` on yedi `HTS_*` değişkeni okuyor; Makefile bunların altısını
// hiç aktarmıyordu. Düşenlerin arasında `HTS_PILOT_MAIN_MATRIX` ve
// `HTS_CALIBRATE_ONLY` vardı — yani pilot ana matris kilitleri `make` üzerinden
// hiç devreye girmiyordu. Deney sessizce kilitler KAPALI koşuyordu: hata
// vermediği için de görünmüyordu.
//
// # Testin yöntemi
//
// Hedefler gerçek deneyi `$(PILOT_RUNNER)` üzerinden çalıştırır. Test bunu
// `scripts/dump-pilot-env.sh` ile değiştirir: aynı ortam kurulur, deney
// BAŞLATILMAZ, yalnızca aktarılan değişkenler basılır. Böylece "hangi
// değişken geçti?" sorusu veritabanına, Kafka'ya veya saatlik bir koşuya
// ihtiyaç duymadan yanıtlanır.
//
// Betik `env` dökümü almaz; yalnızca gizli olmayan açık bir ad listesini
// basar (bkz. scripts/dump-pilot-env.sh).
package makefile

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// repoRoot, testin çalıştığı dizinden iki üst seviyedir (tests/makefile → kök).
const repoRoot = "../.."

// runTarget, hedefi dry-run kipinde çalıştırır ve aktarılan değişkenleri
// ad→değer eşlemesi olarak döndürür.
func runTarget(t *testing.T, target string, args ...string) map[string]string {
	t.Helper()

	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make bulunamadı, Makefile aktarımı doğrulanamıyor: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoRoot, ".env")); err != nil {
		t.Skipf(".env yok; Makefile .env'i include ediyor ve onsuz durur: %v", err)
	}

	full := append([]string{target, "PILOT_RUNNER=scripts/dump-pilot-env.sh"}, args...)
	cmd := exec.Command("make", full...)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make %s başarısız: %v\n%s", strings.Join(full, " "), err, out)
	}

	got := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		// Betiğin çıktısı `NAME=value`; Make'in yankıladığı komut satırı
		// birden fazla atama taşır ve ayıklanmaz.
		if !strings.HasPrefix(line, "HTS_") || strings.Contains(line, " ") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		got[name] = value
	}
	if len(got) == 0 {
		t.Fatalf("make %s hiçbir HTS_* değişkeni basmadı:\n%s", target, out)
	}
	return got
}

func mustEqual(t *testing.T, got map[string]string, name, want string) {
	t.Helper()
	v, ok := got[name]
	if !ok {
		t.Errorf("%s hiç aktarılmadı (Makefile değişkeni sessizce düşürüyor)", name)
		return
	}
	if v != want {
		t.Errorf("%s = %q, beklenen %q", name, v, want)
	}
}

// TestPilotCalibrate_LocksAreOn, kalibrasyon hedefinin pilot kilitlerini
// açtığını ve VAL'e geçmediğini kanıtlar.
func TestPilotCalibrate_LocksAreOn(t *testing.T) {
	got := runTarget(t, "pilot-calibrate",
		"CONFIG=configs/urban_ta.yaml",
		"RUN_ID=11111111-1111-1111-1111-111111111111",
		"OUT=docs/results/pilot-seed42-A",
	)

	// Pilot ana matris kilidi (ADR-39 + 3GPP V19.5.0 + LTE TA + koşu kökeni).
	mustEqual(t, got, "HTS_PILOT_MAIN_MATRIX", "true")
	// Yalnız kalibrasyon: hedef manifest üretimiyle biter.
	mustEqual(t, got, "HTS_CALIBRATE_ONLY", "true")
	mustEqual(t, got, "HTS_EXPERIMENT_CALIBRATE", "true")
	// Pilot bootstrap tekrar sayısı (§8: pilot B=2000).
	mustEqual(t, got, "HTS_BOOTSTRAP_REPLICATES", "2000")
	// Çıktı öneki: mevcut ablation-* / experiment0/* dosyalarının üzerine yazılmaz.
	mustEqual(t, got, "HTS_EXPERIMENT_OUT", "docs/results/pilot-seed42-A")
	// Kalibrasyon kendi λ'sını üretir; hazır manifest almaz.
	mustEqual(t, got, "HTS_CALIBRATION_FILE", "")
}

// TestPilotEvaluate_UsesLockedManifest, VAL hedefinin kilitli manifestle
// koştuğunu ve λ'yı yeniden ayarlamadığını kanıtlar (§8 protokolü).
func TestPilotEvaluate_UsesLockedManifest(t *testing.T) {
	const manifest = "docs/results/pilot-seed42-A-calibration.json"
	got := runTarget(t, "pilot-evaluate",
		"CONFIG=configs/urban_ta.yaml",
		"RUN_ID=11111111-1111-1111-1111-111111111111",
		"OUT=docs/results/pilot-seed42-A",
		"CALIBRATION_FILE="+manifest,
	)

	mustEqual(t, got, "HTS_PILOT_MAIN_MATRIX", "true")
	// Kilitli manifest zorunlu.
	mustEqual(t, got, "HTS_CALIBRATION_FILE", manifest)
	// VAL'de λ yeniden kalibre EDİLMEZ: iki bayrak da kapalı olmalıdır.
	mustEqual(t, got, "HTS_CALIBRATE_ONLY", "")
	mustEqual(t, got, "HTS_EXPERIMENT_CALIBRATE", "")
	// En az 100 bağımsız VAL abonesi eşiği aktarılmalıdır.
	mustEqual(t, got, "HTS_MIN_VAL_SUBSCRIBERS", "100")
	mustEqual(t, got, "HTS_BOOTSTRAP_REPLICATES", "2000")
	// Küçük örneklem muafiyeti pilotta KAPALI.
	mustEqual(t, got, "HTS_ALLOW_SMALL_VAL_SAMPLE", "")
}

// TestPilotEvaluate_RequiresCalibrationFile, manifest verilmediğinde hedefin
// durduğunu sınar: VAL sonucuna bakarak λ seçmek protokol ihlalidir.
func TestPilotEvaluate_RequiresCalibrationFile(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make bulunamadı: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoRoot, ".env")); err != nil {
		t.Skipf(".env yok: %v", err)
	}

	cmd := exec.Command("make", "pilot-evaluate",
		"PILOT_RUNNER=scripts/dump-pilot-env.sh",
		"CONFIG=configs/urban_ta.yaml",
		"RUN_ID=11111111-1111-1111-1111-111111111111",
		"OUT=docs/results/pilot-seed42-A",
	)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("CALIBRATION_FILE olmadan pilot-evaluate KABUL EDİLDİ:\n%s", out)
	}
	if !strings.Contains(string(out), "CALIBRATION_FILE gerekli") {
		t.Fatalf("beklenen gerekçe basılmadı:\n%s", out)
	}
	t.Logf("reddedildi: %s", strings.TrimSpace(strings.Split(string(out), "\n")[0]))
}

// TestExperimentAblation_PassesAllReadVariables, genel ablation hedefinin
// `cmd/experiment`in okuduğu değişkenleri düşürmediğini ve pilot kilidini
// kendiliğinden AÇMADIĞINI sınar (geriye dönük uyumluluk).
func TestExperimentAblation_PassesAllReadVariables(t *testing.T) {
	got := runTarget(t, "experiment-ablation",
		"CONFIG=configs/urban_ta.yaml",
		"RUN_ID=11111111-1111-1111-1111-111111111111",
		"LIMIT=250",
		"BOOTSTRAP_B=500",
		"OUT=docs/results/ad-hoc-A",
		"MIN_VAL_SUBSCRIBERS=120",
		"ALLOW_SMALL_VAL=true",
		"BOOTSTRAP_SEED=7",
		"CALIBRATE=true",
		"LAMBDA_M2=1.5",
		"LAMBDA_M3=1.6",
		"ALLOW_CROSS_RUN=true",
		"CALIBRATION_RUN_ID=22222222-2222-2222-2222-222222222222",
	)

	// Devir raporunda düştüğü tespit edilen altı değişken artık geçiyor.
	mustEqual(t, got, "HTS_MIN_VAL_SUBSCRIBERS", "120")
	mustEqual(t, got, "HTS_ALLOW_SMALL_VAL_SAMPLE", "true")
	mustEqual(t, got, "HTS_BOOTSTRAP_SEED", "7")
	mustEqual(t, got, "HTS_EXPERIMENT_OUT", "docs/results/ad-hoc-A")
	// Pilot kilidi bu hedefte varsayılan olarak KAPALI kalır: genel hedef
	// eski teşhis koşularını da desteklemeye devam eder.
	mustEqual(t, got, "HTS_PILOT_MAIN_MATRIX", "")
	mustEqual(t, got, "HTS_CALIBRATE_ONLY", "")

	// Eskiden de aktarılanlar bozulmadı.
	mustEqual(t, got, "HTS_EXPERIMENT_LIMIT", "250")
	mustEqual(t, got, "HTS_BOOTSTRAP_REPLICATES", "500")
	mustEqual(t, got, "HTS_EXPERIMENT_CALIBRATE", "true")
	mustEqual(t, got, "HTS_EXPERIMENT_LAMBDA_M2", "1.5")
	mustEqual(t, got, "HTS_EXPERIMENT_LAMBDA_M3", "1.6")
	mustEqual(t, got, "HTS_ALLOW_CROSS_RUN_CALIBRATION", "true")
	mustEqual(t, got, "HTS_EXPECTED_CALIBRATION_RUN_ID", "22222222-2222-2222-2222-222222222222")
}

// TestMakefilePassesEveryVariableExperimentReads, `cmd/experiment/main.go`'da
// okunan her `HTS_*` adının Makefile'ın aktarım bloğunda bulunduğunu statik
// olarak sınar.
//
// Bu test asıl regresyonu kapatır: yeni bir `os.Getenv("HTS_YENI")` eklenip
// Makefile güncellenmezse burada görünür. Devir raporundaki altı eksik
// değişken tam olarak bu denetimin yokluğundan doğdu.
func TestMakefilePassesEveryVariableExperimentReads(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot, "cmd", "experiment", "main.go"))
	if err != nil {
		t.Fatalf("main.go okunamadı: %v", err)
	}
	mk, err := os.ReadFile(filepath.Join(repoRoot, "Makefile"))
	if err != nil {
		t.Fatalf("Makefile okunamadı: %v", err)
	}

	// `HTS_CONFIG` ve `HTS_RUN_ID` zaten aktarım bloğunda; eski tekil λ
	// değişkeni (`HTS_EXPERIMENT_LAMBDA`) bilinçli olarak dışarıda bırakıldı:
	// resolveCalibrationPlan onu fail-closed reddediyor (M2/M3 ayrı λ ister).
	deprecated := map[string]bool{"HTS_EXPERIMENT_LAMBDA": true}

	// Tarama `os.Getenv("...")` kalıbıyla sınırlı TUTULMAZ: main.go
	// değişkenlerin bir kısmını `envInt("HTS_...", d)` / `envOr("HTS_...", d)`
	// yardımcılarıyla okuyor. Yalnız `os.Getenv` aranırsa beş ad gözden kaçar
	// ve test eksiği örtmüş olurdu. Bu yüzden `"HTS_` ile başlayan BÜTÜN dizgi
	// sabitleri toplanır.
	// Yalnızca TAMAMI bir değişken adı olan dizgi sabitleri sayılır
	// (`^HTS_[A-Z0-9_]+$`). Hata mesajlarının içinde geçen `HTS_...`
	// parçaları ad değildir ve sayılsaydı test gürültüden başarısız olurdu.
	envNameRe := regexp.MustCompile(`"(HTS_[A-Z0-9_]+)"`)
	seen := map[string]bool{}
	for _, m := range envNameRe.FindAllStringSubmatch(string(src), -1) {
		seen[m[1]] = true
	}
	if len(seen) == 0 {
		t.Fatal("main.go içinde hiç HTS_* okuması bulunamadı — test ayrıştırıcısı bozuk")
	}

	for name := range seen {
		if deprecated[name] {
			continue
		}
		if !strings.Contains(string(mk), name+"=$(") {
			t.Errorf("%s cmd/experiment tarafından okunuyor ama Makefile aktarım bloğunda yok "+
				"— make üzerinden çağrıldığında sessizce düşer", name)
		}
	}
	t.Logf("denetlenen HTS_* okuması: %d", len(seen))
}
