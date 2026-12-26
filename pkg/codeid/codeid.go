// Package codeid, kalibrasyon manifestleri ve deney çıktıları (`meta.json`) için
// deterministik, gizli veri sızdırmayan (allowlist tabanlı) kaynak kod kimliği üretir.
//
// # Neden yalnız `git_sha` (`HEAD`) yeterli değil (Faz 1.3 Bölüm 6)
//
// Kirli çalışma ağacında (`worktree_dirty = true`) izlenen dosyalardaki
// commit'lenmemiş değişiklikler veya yeni eklenen izlenmeyen `.go` dosyaları
// aynı `git_head` özetini paylaşır. `SourceTreeSHA256`, kesin bir beyaz liste
// (allowlist) üzerinden çalışma ağacındaki tüm ilgili kaynak, konfigürasyon,
// migration, compose ve Makefile dosyalarını (izlenmeyen `.go` dosyaları dâhil)
// özetleyerek aynı `git_head` altındaki farklı kod durumlarını kesin olarak
// ayırt eder.
//
// # Güvenlik ve Sır Koruması
//
// `.env*`, `.git/`, özel anahtarlar, sertifikalar, gizli değerler, üretilmiş
// deney sonuçları (`docs/results/**`) ve ikili dosyalar hem pozitif allowlist
// hem de negatif denylist katmanıyla kesin olarak dışlanır.
package codeid

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
)

// SchemaVersion, kaynak ağacı özetleme şemasının sürümüdür.
const SchemaVersion = "hts-codeid-v1"

// Identity, bir kalibrasyon veya deney koşusunu üreten kaynak kod durumunun
// tam ve doğrulanabilir parmak izidir.
type Identity struct {
	GitHead           string `json:"git_head"`
	WorktreeDirty     bool   `json:"worktree_dirty"`
	TrackedDiffSHA256 string `json:"tracked_diff_sha256"`
	SourceTreeSHA256  string `json:"source_tree_sha256"`
	GoVersion         string `json:"go_version"`
}

// Valid, kimlik alanlarının eksiksiz ve geçerli SHA-256 özetleri taşıdığını denetler.
func (id Identity) Valid() error {
	if strings.TrimSpace(id.GitHead) == "" {
		return fmt.Errorf("code_identity: git_head boş olamaz")
	}
	if !isHexLen(id.TrackedDiffSHA256, 64) {
		return fmt.Errorf("code_identity: tracked_diff_sha256 64 karakterlik hex SHA-256 olmalı (%q)", id.TrackedDiffSHA256)
	}
	if !isHexLen(id.SourceTreeSHA256, 64) {
		return fmt.Errorf("code_identity: source_tree_sha256 64 karakterlik hex SHA-256 olmalı (%q)", id.SourceTreeSHA256)
	}
	if strings.TrimSpace(id.GoVersion) == "" {
		return fmt.Errorf("code_identity: go_version boş olamaz")
	}
	return nil
}

// GitSHAOr, `run_config.git_sha` sütununa yazılacak değeri döndürür.
//
// # Neden gerekli (Faz 2.5)
//
// `postgres.GitSHA()` `debug.ReadBuildInfo()` üzerinden `vcs.revision`
// okur. Ölçüldü: Go, `go run ./cmd/...` ile çalıştırılan programlara
// **vcs.* ayarlarını hiç gömmüyor** (`go build` ile üretilen ikiliye
// gömüyor: vcs.revision=…, vcs.modified=true). Pilot betiği
// (`scripts/run-scenario.sh`) ve `make simulate` `go run` kullandığı için
// `git_sha` sütununa `"unknown"` yazılıyordu.
//
// Sonucu şuydu: Faz 2.3'te eklenen pilot uyumluluk kapısı `git_sha` için
// `"unknown"` kabul etmiyor — yani pilot, KENDİ taze koşusunu reddedecekti.
// Geçmişteki 75 koşunun hepsinde `git_sha='unknown'` olmasının nedeni de
// budur.
//
// `Identity.GitHead` bu sorundan etkilenmez: `Capture` git'i doğrudan
// çağırır (`git rev-parse HEAD`), dolayısıyla `go run` altında da doğru
// değeri taşır. Bu yüzden kanonik kaynak odur; `buildStamp` yalnızca git'in
// hiç erişilemediği durumlar için yedektir.
func (id Identity) GitSHAOr(buildStamp string) string {
	if h := strings.TrimSpace(id.GitHead); h != "" && !strings.EqualFold(h, "unknown") {
		return h
	}
	return buildStamp
}

// CompatibleWith, manifestteki kod kimliğinin mevcut çalışma ağacıyla uyumlu
// olup olmadığını denetler. Aynı `git_head` üzerinde tek bir kaynak dosyası
// veya izlenmeyen `.go` dosyası değişmişse `source_tree_sha256` farklılaşır ve
// hata döner.
func (id Identity) CompatibleWith(expected Identity) error {
	if err := id.Valid(); err != nil {
		return err
	}
	if err := expected.Valid(); err != nil {
		return fmt.Errorf("beklenen code_identity geçersiz: %w", err)
	}
	if id.GitHead != "unknown" && expected.GitHead != "unknown" && id.GitHead != expected.GitHead {
		return fmt.Errorf("code_identity uyuşmazlığı: git_head %q != mevcut %q", id.GitHead, expected.GitHead)
	}
	if id.SourceTreeSHA256 != expected.SourceTreeSHA256 {
		return fmt.Errorf("code_identity uyuşmazlığı: source_tree_sha256 %q != mevcut %q (git_head=%s, dirty=%t->%t)",
			id.SourceTreeSHA256, expected.SourceTreeSHA256, expected.GitHead, id.WorktreeDirty, expected.WorktreeDirty)
	}
	return nil
}

// FindRepoRoot, verilen başlangıç dizininden (boşsa `os.Getwd()`) yukarı çıkarak
// `go.mod` içeren proje kök dizinini bulur.
func FindRepoRoot(startDir string) (string, error) {
	dir := startDir
	if strings.TrimSpace(dir) == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("çalışma dizini alınamadı: %w", err)
		}
		dir = wd
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	cur := abs
	for {
		modPath := filepath.Join(cur, "go.mod")
		if info, err := os.Stat(modPath); err == nil && !info.IsDir() {
			return cur, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("proje kökü (go.mod) %q üst dizinlerinde bulunamadı", abs)
		}
		cur = parent
	}
}

// CaptureAuto, mevcut çalışma dizininden proje kökünü bularak kod kimliğini üretir.
func CaptureAuto() (Identity, error) {
	root, err := FindRepoRoot("")
	if err != nil {
		return Identity{}, err
	}
	return Capture(root)
}

// Capture, verilen proje kök dizinindeki kesin allowlist dosyalarından ve Git
// durumundan deterministik `Identity` üretir.
func Capture(repoRoot string) (Identity, error) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return Identity{}, fmt.Errorf("code_identity kök yolu: %w", err)
	}
	if info, err := os.Stat(filepath.Join(root, "go.mod")); err != nil || info.IsDir() {
		return Identity{}, fmt.Errorf("code_identity: %q geçerli bir Go modül kökü değil", root)
	}

	files, err := CollectAllowlistedFiles(root)
	if err != nil {
		return Identity{}, err
	}
	if len(files) == 0 {
		return Identity{}, fmt.Errorf("code_identity: allowlist kapsamında hiçbir kaynak dosya bulunamadı (%s)", root)
	}

	treeHasher := sha256.New()
	_, _ = fmt.Fprintf(treeHasher, "%s\n", SchemaVersion)

	for _, rel := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		raw, err := os.ReadFile(full)
		if err != nil {
			return Identity{}, fmt.Errorf("code_identity dosya okunamadı (%s): %w", rel, err)
		}
		// İkili (binary) dosya sızıntısına karşı savunma: NUL bayt içeren dosyalar
		// kaynak ağacı özetine asla alınmaz.
		if bytes.IndexByte(raw, 0) >= 0 {
			continue
		}
		sum := sha256.Sum256(raw)
		_, _ = fmt.Fprintf(treeHasher, "%s\t%d\t%s\n", rel, len(raw), hex.EncodeToString(sum[:]))
	}
	sourceTreeHex := hex.EncodeToString(treeHasher.Sum(nil))

	gitHead, dirty, diffHex := captureGitState(root)

	return Identity{
		GitHead:           gitHead,
		WorktreeDirty:     dirty,
		TrackedDiffSHA256: diffHex,
		SourceTreeSHA256:  sourceTreeHex,
		GoVersion:         runtime.Version(),
	}, nil
}

// CollectAllowlistedFiles, Faz 1.3 Bölüm 6 allowlist kurallarına uyan tüm göreli
// (POSIX eğik çizgili) dosya yollarını deterministik alfabetik sırada döndürür.
func CollectAllowlistedFiles(repoRoot string) ([]string, error) {
	var collected []string

	// 1. Kök seviye tekil dosyalar: go.mod, go.sum, Makefile
	for _, top := range []string{"go.mod", "go.sum", "Makefile"} {
		p := filepath.Join(repoRoot, top)
		info, err := os.Lstat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if info.Mode().IsRegular() && IsAllowlistedRelPath(top) {
			collected = append(collected, top)
		}
	}

	// 2. Taranacak alt ağaçlar (izlenmeyen .go dosyaları dâhil)
	walkRoots := []string{
		"cmd",
		"internal",
		"pkg",
		"configs",
		"deployments/compose",
	}

	for _, sub := range walkRoots {
		absSub := filepath.Join(repoRoot, filepath.FromSlash(sub))
		if _, err := os.Stat(absSub); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(absSub, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)

			if d.IsDir() {
				if isDeniedDir(relSlash, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil // sembolik bağlar güvenlik için izlenmez
			}
			if IsAllowlistedRelPath(relSlash) {
				collected = append(collected, relSlash)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Strings(collected)
	// Tekilleştirme
	out := collected[:0]
	for _, item := range collected {
		if len(out) == 0 || out[len(out)-1] != item {
			out = append(out, item)
		}
	}
	return out, nil
}

// IsAllowlistedRelPath, göreli yolun hem negatif güvenlik filtrelerinden geçip
// hem de Faz 1.3 Bölüm 6 pozitif allowlist desenlerinden birine uyup uymadığını denetler.
func IsAllowlistedRelPath(relSlash string) bool {
	relSlash = strings.TrimPrefix(filepath.ToSlash(relSlash), "./")
	if relSlash == "" || isDeniedPath(relSlash) {
		return false
	}

	switch relSlash {
	case "go.mod", "go.sum", "Makefile":
		return true
	}

	// cmd/**/*.go, internal/**/*.go, pkg/**/*.go (izlenmeyen .go dosyaları dâhil)
	if (strings.HasPrefix(relSlash, "cmd/") ||
		strings.HasPrefix(relSlash, "internal/") ||
		strings.HasPrefix(relSlash, "pkg/")) && strings.HasSuffix(relSlash, ".go") {
		return true
	}

	// internal/storage/migrations/*.sql
	if strings.HasPrefix(relSlash, "internal/storage/migrations/") &&
		!strings.Contains(strings.TrimPrefix(relSlash, "internal/storage/migrations/"), "/") &&
		strings.HasSuffix(relSlash, ".sql") {
		return true
	}

	// configs/*.yaml
	if strings.HasPrefix(relSlash, "configs/") &&
		!strings.Contains(strings.TrimPrefix(relSlash, "configs/"), "/") &&
		strings.HasSuffix(relSlash, ".yaml") {
		return true
	}

	// deployments/compose altındaki deney ortamını etkileyen yapılandırma dosyaları
	if strings.HasPrefix(relSlash, "deployments/compose/") {
		base := filepath.Base(relSlash)
		ext := strings.ToLower(filepath.Ext(base))
		if strings.HasSuffix(base, ".Dockerfile") || strings.HasPrefix(base, "Dockerfile") {
			return true
		}
		switch ext {
		case ".yml", ".yaml", ".conf", ".json":
			return true
		}
	}

	return false
}

func isDeniedDir(relSlash, name string) bool {
	lower := strings.ToLower(name)
	if lower == ".git" || lower == "bin" || lower == ".run" || lower == "node_modules" || lower == "vendor" {
		return true
	}
	if relSlash == "docs/results" || strings.HasPrefix(relSlash, "docs/results/") {
		return true
	}
	return false
}

func isDeniedPath(relSlash string) bool {
	parts := strings.Split(relSlash, "/")
	for _, part := range parts {
		lp := strings.ToLower(part)
		if lp == ".git" || lp == "bin" || lp == ".run" {
			return true
		}
		if lp == ".env" || strings.HasPrefix(lp, ".env.") || strings.HasSuffix(lp, ".env") {
			return true
		}
	}
	if relSlash == "docs/results" || strings.HasPrefix(relSlash, "docs/results/") {
		return true
	}

	base := strings.ToLower(filepath.Base(relSlash))
	for _, secretToken := range []string{"secret", "credential", "private_key", "id_rsa", "id_ed25519"} {
		if strings.Contains(base, secretToken) {
			return true
		}
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".pem", ".key", ".crt", ".cer", ".p12", ".pfx", ".jks",
		".exe", ".test", ".out", ".so", ".dylib", ".dll", ".a", ".o",
		".csv", ".tar", ".gz", ".zip", ".patch":
		return true
	}
	return false
}

var gitTrackedAllowPaths = []string{
	"cmd",
	"internal",
	"pkg",
	"configs",
	"deployments/compose",
	"Makefile",
	"go.mod",
	"go.sum",
}

func captureGitState(repoRoot string) (gitHead string, dirty bool, trackedDiffHex string) {
	emptySum := sha256.Sum256(nil)
	trackedDiffHex = hex.EncodeToString(emptySum[:])
	gitHead = buildInfoGitSHA()

	headOut, err := exec.Command("git", "-C", repoRoot, "rev-parse", "HEAD").Output()
	if err != nil {
		return gitHead, false, trackedDiffHex
	}
	parsedHead := strings.TrimSpace(string(headOut))
	if len(parsedHead) > 40 {
		parsedHead = parsedHead[:40]
	}
	if parsedHead != "" {
		gitHead = parsedHead
	}

	diffArgs := append([]string{"-C", repoRoot, "diff", "--no-ext-diff", "--binary", "HEAD", "--"}, gitTrackedAllowPaths...)
	if diffOut, err := exec.Command("git", diffArgs...).Output(); err == nil {
		sum := sha256.Sum256(diffOut)
		trackedDiffHex = hex.EncodeToString(sum[:])
		if len(diffOut) > 0 {
			dirty = true
		}
	}

	statusArgs := append([]string{"-C", repoRoot, "status", "--porcelain", "--untracked-files=normal", "--"}, gitTrackedAllowPaths...)
	if statusOut, err := exec.Command("git", statusArgs...).Output(); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(statusOut)), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			// Porcelain çıktısında yolu ayıkla ve allowlist filtresinden geçir
			fields := strings.Fields(line)
			cand := fields[len(fields)-1]
			if IsAllowlistedRelPath(cand) || strings.HasSuffix(cand, "/") {
				dirty = true
				break
			}
		}
	}

	return gitHead, dirty, trackedDiffHex
}

func buildInfoGitSHA() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && s.Value != "" {
			if len(s.Value) > 40 {
				return s.Value[:40]
			}
			return s.Value
		}
	}
	return "unknown"
}

func isHexLen(s string, want int) bool {
	if len(s) != want {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
