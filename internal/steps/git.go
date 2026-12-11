package steps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arjunprakash027/carryon/internal/detect"
	"github.com/arjunprakash027/carryon/internal/manifest"
)

// NormalizeRepoURL expands GitHub "owner/repo" shorthand to an HTTPS GitHub URL.
func NormalizeRepoURL(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "://") || strings.HasPrefix(s, "git@") || filepath.IsAbs(s) || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
		return s
	}
	parts := strings.Split(s, "/")
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		repo := strings.TrimSuffix(parts[1], ".git")
		return fmt.Sprintf("https://github.com/%s/%s.git", parts[0], repo)
	}
	return s
}

func sameRepoURL(a, b string) bool {
	norm := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.TrimSuffix(s, "/")
		s = strings.TrimSuffix(s, ".git")
		return strings.ToLower(s)
	}
	return norm(a) == norm(b)
}

// CheckGit checks whether the target directory already contains the expected git repository.
func CheckGit(ctx context.Context, step *manifest.GitStep, sctx Context) (CheckResult, error) {
	dst := detect.ExpandPath(step.Path, sctx.ManifestDir, sctx.HomeDir)
	repoURL := NormalizeRepoURL(step.Repo)

	info, err := os.Stat(dst)
	if err != nil {
		if os.IsNotExist(err) {
			return CheckResult{Status: StatusMissing, Reason: fmt.Sprintf("repo %s not cloned at %s", step.Repo, dst)}, nil
		}
		return CheckResult{Status: StatusFailed}, fmt.Errorf("stat %s: %w", dst, err)
	}
	if !info.IsDir() {
		return CheckResult{Status: StatusConflict, Reason: fmt.Sprintf("conflict at %s: existing file", dst)}, fmt.Errorf("conflict at %s: existing file", dst)
	}

	gitDir := filepath.Join(dst, ".git")
	if _, err := os.Stat(gitDir); err != nil {
		entries, readErr := os.ReadDir(dst)
		if readErr == nil && len(entries) == 0 {
			return CheckResult{Status: StatusMissing, Reason: fmt.Sprintf("empty directory at %s", dst)}, nil
		}
		return CheckResult{Status: StatusConflict, Reason: fmt.Sprintf("conflict at %s: non-empty directory is not a git repo", dst)}, fmt.Errorf("conflict at %s: non-empty directory is not a git repo", dst)
	}

	runner := sctx.runner()
	if _, err := runner.LookPath("git"); err != nil {
		return CheckResult{Status: StatusMissing, Reason: "git not found in PATH"}, nil
	}

	stdout, stderr, err := runner.Run(ctx, dst, "git", "remote", "get-url", "origin")
	if err != nil {
		return CheckResult{Status: StatusConflict}, fmt.Errorf("read git origin at %s: %w (%s)", dst, err, strings.TrimSpace(stderr))
	}
	if !sameRepoURL(stdout, repoURL) {
		return CheckResult{Status: StatusConflict}, fmt.Errorf("git conflict at %s: origin is %q, expected %q", dst, strings.TrimSpace(stdout), repoURL)
	}

	if !step.Update {
		return CheckResult{Status: StatusSatisfied}, nil
	}

	if _, _, err := runner.Run(ctx, dst, "git", "fetch", "--quiet"); err != nil {
		return CheckResult{Status: StatusMissing, Reason: "git fetch needed"}, nil
	}
	behind, _, err := runner.Run(ctx, dst, "git", "rev-list", "--count", "HEAD..@{u}")
	if err == nil && strings.TrimSpace(behind) == "0" {
		return CheckResult{Status: StatusSatisfied}, nil
	}
	return CheckResult{Status: StatusMissing, Reason: fmt.Sprintf("repo at %s has upstream updates", dst)}, nil
}

// ApplyGit clones a missing repository or fast-forward updates an existing one.
func ApplyGit(ctx context.Context, step *manifest.GitStep, sctx Context) error {
	dst := detect.ExpandPath(step.Path, sctx.ManifestDir, sctx.HomeDir)
	repoURL := NormalizeRepoURL(step.Repo)

	runner := sctx.runner()
	if _, err := runner.LookPath("git"); err != nil {
		return fmt.Errorf("required tool %q not found in PATH", "git")
	}

	gitDir := filepath.Join(dst, ".git")
	if _, err := os.Stat(gitDir); err == nil {
		if !step.Update {
			return nil
		}
		_, stderr, err := runner.Run(ctx, dst, "git", "pull", "--ff-only")
		if err != nil {
			detail := strings.TrimSpace(stderr)
			if detail != "" {
				return fmt.Errorf("git pull --ff-only in %s failed: %w\n%s", dst, err, detail)
			}
			return fmt.Errorf("git pull --ff-only in %s failed: %w", dst, err)
		}
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create parent directory for %s: %w", dst, err)
	}

	args := []string{"clone"}
	if strings.TrimSpace(step.Ref) != "" {
		args = append(args, "--branch", strings.TrimSpace(step.Ref))
	}
	args = append(args, repoURL, dst)

	_, stderr, err := runner.Run(ctx, sctx.ManifestDir, "git", args...)
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("git clone %s failed: %w\n%s", repoURL, err, detail)
		}
		return fmt.Errorf("git clone %s failed: %w", repoURL, err)
	}
	return nil
}
