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

// checkoutRefMatch reports whether an existing checkout satisfies the requested ref.
// It is purely local and read-only: it never fetches, checks out, or mutates anything.
// match is true when the current branch is named ref, or HEAD sits at ref's commit
// (e.g. a detached checkout on a tag). resolvable is false when ref cannot be
// resolved locally, meaning the ref could not be verified. current describes what
// the checkout is on, for error messages.
func checkoutRefMatch(ctx context.Context, runner CommandRunner, dst, ref string) (match, resolvable bool, current string) {
	branchOut, _, branchErr := runner.Run(ctx, dst, "git", "symbolic-ref", "--short", "HEAD")
	if branchErr == nil {
		current = strings.TrimSpace(branchOut)
	} else {
		current = "detached HEAD"
	}
	if current == ref {
		return true, true, current
	}
	revParse := func(rev string) (string, bool) {
		out, _, err := runner.Run(ctx, dst, "git", "rev-parse", "--verify", "--quiet", rev+"^{commit}")
		if err != nil {
			return "", false
		}
		if sha := strings.TrimSpace(out); sha != "" {
			return sha, true
		}
		return "", false
	}
	headSHA, headOK := revParse("HEAD")
	refSHA, refOK := revParse(ref)
	if !refOK {
		// Fall back to the remote-tracking branch (a branch that exists on origin
		// but is not checked out locally).
		if _, ok := revParse("origin/" + ref); !ok {
			return false, false, current
		}
	}
	if headOK && refSHA == headSHA {
		return true, true, current
	}
	return false, true, current
}

// verifyExistingCheckoutRef fails loudly when an existing checkout is on the wrong
// branch or tag, leaving the checkout untouched (never switches or pulls).
func verifyExistingCheckoutRef(ctx context.Context, runner CommandRunner, dst, ref string) error {
	if strings.TrimSpace(ref) == "" {
		return nil
	}
	ref = strings.TrimSpace(ref)
	match, resolvable, current := checkoutRefMatch(ctx, runner, dst, ref)
	if !resolvable {
		return fmt.Errorf("cannot resolve ref %q in %s (no local branch, tag, or origin/%s); refusing to guess", ref, dst, ref)
	}
	if !match {
		return fmt.Errorf("git ref conflict at %s: checkout is on %q, expected ref %q; checkout left unchanged", dst, current, ref)
	}
	return nil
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

	// Verify the requested branch/tag ref before reporting satisfied. This is
	// read-only (symbolic-ref/rev-parse), so it is safe during inspection too.
	if ref := strings.TrimSpace(step.Ref); ref != "" {
		match, resolvable, current := checkoutRefMatch(ctx, runner, dst, ref)
		if !resolvable {
			return CheckResult{
				Status: StatusUnknown,
				Reason: fmt.Sprintf("cannot verify ref %q at %s: no local branch, tag, or origin/%s matches (run carryon apply to fetch)", ref, dst, ref),
			}, nil
		}
		if !match {
			reason := fmt.Sprintf("git ref conflict at %s: checkout is on %q, expected ref %q", dst, current, ref)
			return CheckResult{Status: StatusConflict, Reason: reason}, fmt.Errorf("%s; checkout left unchanged", reason)
		}
	}

	if !step.Update {
		return CheckResult{Status: StatusSatisfied}, nil
	}

	if sctx.Inspect {
		return CheckResult{
			Status: StatusUnknown,
			Reason: "git fetch not run during inspection (update status unverified; run carryon apply to update)",
		}, nil
	}

	if _, stderr, err := runner.Run(ctx, dst, "git", "fetch", "--quiet"); err != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return CheckResult{Status: StatusFailed}, fmt.Errorf("git fetch in %s failed: %w\n%s", dst, err, detail)
		}
		return CheckResult{Status: StatusFailed}, fmt.Errorf("git fetch in %s failed: %w", dst, err)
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
		// Verify the ref before pulling; a mismatch is a conflict, not something
		// to fix by switching branches or pulling over the user's checkout.
		if ref := strings.TrimSpace(step.Ref); ref != "" {
			ref = strings.TrimSpace(ref)
			if match, resolvable, current := checkoutRefMatch(ctx, runner, dst, ref); !match {
				if resolvable {
					return fmt.Errorf("git ref conflict at %s: checkout is on %q, expected ref %q; checkout left unchanged", dst, current, ref)
				}
				// Ref not resolvable locally; fetch once (apply is allowed to
				// mutate) and verify again before deciding.
				if _, stderr, ferr := runner.Run(ctx, dst, "git", "fetch", "--quiet", "origin"); ferr != nil {
					detail := strings.TrimSpace(stderr)
					if detail != "" {
						return fmt.Errorf("git fetch in %s failed: %w\n%s", dst, ferr, detail)
					}
					return fmt.Errorf("git fetch in %s failed: %w", dst, ferr)
				}
				if match2, resolvable2, current2 := checkoutRefMatch(ctx, runner, dst, ref); !match2 {
					if !resolvable2 {
						return fmt.Errorf("cannot resolve ref %q in %s after fetch (no branch, tag, or origin/%s); refusing to guess", ref, dst, ref)
					}
					return fmt.Errorf("git ref conflict at %s: checkout is on %q, expected ref %q; checkout left unchanged", dst, current2, ref)
				}
			}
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
