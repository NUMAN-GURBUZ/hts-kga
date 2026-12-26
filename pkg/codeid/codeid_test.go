package codeid

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAllowlistAndSecretExclusion(t *testing.T) {
	allowed := []string{
		"go.mod",
		"go.sum",
		"Makefile",
		"cmd/experiment/main.go",
		"internal/analysis/core/estimate.go",
		"pkg/split/split.go",
		"configs/urban_ta.yaml",
		"internal/storage/migrations/001_init.sql",
		"deployments/compose/docker-compose.yml",
		"deployments/compose/analysis-engine.Dockerfile",
		"deployments/compose/kafka/broker_jaas.conf",
	}
	for _, p := range allowed {
		if !IsAllowlistedRelPath(p) {
			t.Errorf("allowlist içinde olması gereken yol reddedildi: %s", p)
		}
	}

	denied := []string{
		".env",
		".env.local",
		"configs/.env",
		"deployments/compose/.env",
		".git/config",
		"deployments/k8s/secret-example.yaml",
		"certs/server.key",
		"certs/ca.pem",
		"certs/tls.crt",
		"docs/results/ablation-A-meta.json",
		"docs/results/experiment0/lambda_star.json",
		"bin/simulator",
		"cmd/experiment/experiment.test",
		"configs/sub/nested.yaml",
	}
	for _, p := range denied {
		if IsAllowlistedRelPath(p) {
			t.Errorf("güvenlik/izolasyon gereği dışlanması gereken yol kabul edildi: %s", p)
		}
	}
}

func TestCapture_DistinguishesDirtyAndUntrackedGoOnSameGitHead(t *testing.T) {
	tmp := t.TempDir()

	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/test\n\ngo 1.25\n")
	mustWrite("Makefile", "experiment-ablation:\n\tgo run ./cmd/experiment\n")
	mustWrite("configs/urban_ta.yaml", "run:\n  scenario: \"A\"\n")
	mustWrite("internal/core/model.go", "package core\n\nconst Version = 1\n")

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", tmp}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}

	runGit("init")
	runGit("add", "go.mod", "Makefile", "configs/urban_ta.yaml", "internal/core/model.go")
	runGit("commit", "-m", "initial")

	idClean, err := Capture(tmp)
	if err != nil {
		t.Fatalf("Capture(clean): %v", err)
	}
	if err := idClean.Valid(); err != nil {
		t.Fatalf("idClean.Valid: %v", err)
	}
	if idClean.WorktreeDirty {
		t.Fatal("temiz depoda WorktreeDirty=true döndü")
	}

	// 1. Gizli .env ve sonuç dosyaları eklendiğinde source_tree_sha256 DEĞİŞMEMELİ!
	mustWrite(".env", "HMAC_SALT=TOP_SECRET_DO_NOT_HASH_12345678901234567890")
	mustWrite("docs/results/ablation-A-meta.json", `{"coverage": 0.90}`)
	mustWrite("tls.key", "PRIVATE KEY DATA")

	idAfterSecrets, err := Capture(tmp)
	if err != nil {
		t.Fatalf("Capture(secrets): %v", err)
	}
	if idAfterSecrets.SourceTreeSHA256 != idClean.SourceTreeSHA256 {
		t.Fatalf(".env / docs/results / .key dosyaları kaynak ağacı özetini etkiledi! %s != %s",
			idAfterSecrets.SourceTreeSHA256, idClean.SourceTreeSHA256)
	}
	if idAfterSecrets.WorktreeDirty {
		t.Fatal(".env ve docs/results kirli çalışma ağacı bayrağını tetiklememeli")
	}

	// 2. Aynı Git HEAD üzerinde İZLENMEYEN yeni bir .go dosyası eklendiğinde
	//    source_tree_sha256 DEĞİŞMELİ ve eski kimlikle uyumsuz bulunmalı!
	mustWrite("internal/core/untracked_helper.go", "package core\n\nfunc Extra() int { return 42 }\n")
	idUntrackedGo, err := Capture(tmp)
	if err != nil {
		t.Fatalf("Capture(untracked .go): %v", err)
	}
	if idUntrackedGo.GitHead != idClean.GitHead {
		t.Fatalf("commit atılmadan GitHead değişmemeliydi: %s != %s", idUntrackedGo.GitHead, idClean.GitHead)
	}
	if !idUntrackedGo.WorktreeDirty {
		t.Fatal("izlenmeyen .go dosyası eklendiğinde WorktreeDirty=true olmalıydı")
	}
	if idUntrackedGo.SourceTreeSHA256 == idClean.SourceTreeSHA256 {
		t.Fatal("izlenmeyen .go dosyası source_tree_sha256 özetine dahil edilmedi!")
	}
	if err := idClean.CompatibleWith(idUntrackedGo); err == nil {
		t.Fatal("farklı source_tree_sha256 taşıyan kimlikler uyumlu kabul edildi!")
	}

	// 3. İzlenen bir .go dosyası değiştirildiğinde hem tracked_diff_sha256 hem source_tree_sha256 değişmeli
	mustWrite("internal/core/model.go", "package core\n\nconst Version = 2\n")
	idModified, err := Capture(tmp)
	if err != nil {
		t.Fatalf("Capture(modified): %v", err)
	}
	if idModified.TrackedDiffSHA256 == idClean.TrackedDiffSHA256 {
		t.Fatal("izlenen dosya değiştiğinde tracked_diff_sha256 değişmeliydi")
	}
	if idModified.SourceTreeSHA256 == idUntrackedGo.SourceTreeSHA256 {
		t.Fatal("izlenen dosya değiştiğinde source_tree_sha256 değişmeliydi")
	}
}

func TestCaptureAuto_LiveWorkspace(t *testing.T) {
	id, err := CaptureAuto()
	if err != nil {
		t.Fatalf("CaptureAuto: %v", err)
	}
	if err := id.Valid(); err != nil {
		t.Fatalf("id.Valid: %v", err)
	}
	t.Logf("Canlı Çalışma Alanı CodeIdentity: git_head=%s dirty=%t tracked_diff=%s source_tree=%s go=%s",
		id.GitHead, id.WorktreeDirty, id.TrackedDiffSHA256, id.SourceTreeSHA256, id.GoVersion)
}


