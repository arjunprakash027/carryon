package steps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

// gitFixture is a real local git origin plus a helper for running git commands
// against real repositories (no fakes: these exercise actual branch/tag state).
type gitFixture struct {
	ctx    context.Context
	tmp    string
	origin string
}

func (f *gitFixture) git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, stderr, err := ExecRunner{}.Run(f.ctx, dir, "git", args...)
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, stderr)
	}
	return strings.TrimSpace(out)
}

// newGitFixture builds a bare origin containing: main (one commit, tagged v1.0)
// and a feature branch one commit ahead.
func newGitFixture(t *testing.T) *gitFixture {
	t.Helper()
	ctx := context.Background()
	tmp := t.TempDir()
	f := &gitFixture{ctx: ctx, tmp: tmp, origin: filepath.Join(tmp, "origin.git")}

	f.git(t, tmp, "init", "--bare", "--initial-branch=main", f.origin)

	src := filepath.Join(tmp, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	f.git(t, src, "init", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(src, "README.md"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.git(t, src, "-c", "user.name=test", "-c", "user.email=test@example.com", "add", ".")
	f.git(t, src, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "initial")
	f.git(t, src, "tag", "v1.0")
	f.git(t, src, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(src, "feature.txt"), []byte("f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.git(t, src, "-c", "user.name=test", "-c", "user.email=test@example.com", "add", ".")
	f.git(t, src, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "feature")
	f.git(t, src, "remote", "add", "origin", f.origin)
	f.git(t, src, "push", "origin", "main", "feature", "v1.0")

	// Point the bare repo's HEAD at main so clones check out main by default.
	f.git(t, f.origin, "symbolic-ref", "HEAD", "refs/heads/main")
	return f
}

func (f *gitFixture) clone(t *testing.T, dst string) {
	t.Helper()
	f.git(t, f.tmp, "clone", "--quiet", f.origin, dst)
}

func (f *gitFixture) headBranch(t *testing.T, repo string) string {
	t.Helper()
	return f.git(t, repo, "symbolic-ref", "--short", "HEAD")
}

func TestCheckGitRefSatisfiedOnMatchingBranch(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "main"}
	res, err := CheckGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied when on matching branch, got %+v err=%v", res, err)
	}
}

func TestCheckGitRefSatisfiedAtTagCommit(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	// v1.0 points at main's commit, which is exactly where the clone sits.
	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "v1.0"}
	res, err := CheckGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied at tag commit, got %+v err=%v", res, err)
	}
}

func TestCheckGitRefConflictPreservesCheckout(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "feature"}
	res, err := CheckGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err == nil || res.Status != StatusConflict {
		t.Fatalf("expected conflict on wrong ref, got %+v err=%v", res, err)
	}
	if !strings.Contains(res.Reason, "feature") {
		t.Fatalf("conflict reason should name the expected ref, got %q", res.Reason)
	}
	// The checkout must be left exactly as it was.
	if got := f.headBranch(t, dst); got != "main" {
		t.Fatalf("checkout was mutated: HEAD is on %q, want main", got)
	}
}

func TestCheckGitRefConflictDuringInspection(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	// Ref verification is read-only, so carryon check (Inspect) can still
	// detect a wrong-ref conflict without fetching.
	sctx := Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp, Inspect: true}
	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "feature", Update: true}
	res, err := CheckGit(f.ctx, step, sctx)
	if err == nil || res.Status != StatusConflict {
		t.Fatalf("expected conflict during inspection, got %+v err=%v", res, err)
	}
}

func TestCheckGitRefUnknownWhenUnresolvable(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "no-such-ref"}
	res, err := CheckGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err != nil || res.Status != StatusUnknown {
		t.Fatalf("expected unknown for unresolvable ref, got %+v err=%v", res, err)
	}
}

func TestApplyGitRefConflictFailsLoudly(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "feature", Update: true}
	err := ApplyGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err == nil {
		t.Fatal("expected ApplyGit to fail on ref conflict")
	}
	if !strings.Contains(err.Error(), "ref conflict") {
		t.Fatalf("expected ref-conflict error, got: %v", err)
	}
	// Checkout preserved: still on main, no pull happened.
	if got := f.headBranch(t, dst); got != "main" {
		t.Fatalf("checkout was mutated: HEAD is on %q, want main", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "feature.txt")); !os.IsNotExist(err) {
		t.Fatalf("pull must not have run; feature.txt exists (stat err=%v)", err)
	}
}

func TestApplyGitClonesRequestedBranch(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned-feature")

	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "feature"}
	if err := ApplyGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp}); err != nil {
		t.Fatalf("ApplyGit: %v", err)
	}
	if got := f.headBranch(t, dst); got != "feature" {
		t.Fatalf("clone checked out %q, want feature", got)
	}
	// And a subsequent check on the same ref is satisfied.
	res, err := CheckGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied after cloning requested branch, got %+v err=%v", res, err)
	}
}

func TestApplyGitRefUnknownFailsLoudly(t *testing.T) {
	f := newGitFixture(t)
	dst := filepath.Join(f.tmp, "cloned")
	f.clone(t, dst)

	step := &manifest.GitStep{Repo: f.origin, Path: dst, Ref: "no-such-ref", Update: true}
	err := ApplyGit(f.ctx, step, Context{OS: "darwin", ManifestDir: f.tmp, HomeDir: f.tmp})
	if err == nil || !strings.Contains(err.Error(), "cannot resolve ref") {
		t.Fatalf("expected loud cannot-resolve error, got: %v", err)
	}
	if got := f.headBranch(t, dst); got != "main" {
		t.Fatalf("checkout was mutated: HEAD is on %q, want main", got)
	}
}