package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
	"github.com/arjunprakash027/carryon/internal/steps"
)

// recordingRunner records every runner call and scripts Run/RunShell responses.
type recordingRunner struct {
	calls     []string
	shellFunc func(script string) (string, string, error)
	runFunc   func(name string, args ...string) (string, string, error)
}

func (r *recordingRunner) Run(_ context.Context, _ string, name string, args ...string) (string, string, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if r.runFunc != nil {
		return r.runFunc(name, args...)
	}
	return "", "", nil
}

func (r *recordingRunner) RunShell(_ context.Context, _ string, script string) (string, string, error) {
	r.calls = append(r.calls, "sh -c "+script)
	if r.shellFunc != nil {
		return r.shellFunc(script)
	}
	return "", "", nil
}

func (r *recordingRunner) RunInteractive(_ context.Context, _ string, _ string, _ io.Reader, _, _ io.Writer) error {
	r.calls = append(r.calls, "interactive")
	return nil
}

func (r *recordingRunner) LookPath(string) (string, error) { return "/usr/bin/git", nil }

// TestCheckIsNonMutating covers audit findings B-1/B-2 at the engine level:
// `carryon check` must neither execute manifest shell commands nor fetch.
func TestCheckIsNonMutating(t *testing.T) {
	tmp := t.TempDir()
	const repoURL = "https://example.com/repo.git"
	clone := filepath.Join(tmp, "clone")
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := &manifest.Manifest{
		Version: 1,
		Name:    "non-mutating-check",
		Steps: []manifest.Step{
			{
				Name: "needs-login",
				Run:  &manifest.RunStep{Cmd: "tool", Check: "touch /tmp/carryon-must-not-run"},
			},
			{
				Name: "repo",
				Git:  &manifest.GitStep{Repo: repoURL, Path: clone, Update: true},
			},
		},
	}

	fr := &recordingRunner{
		runFunc: func(_ string, args ...string) (string, string, error) {
			if len(args) >= 1 && args[0] == "remote" {
				return repoURL, "", nil
			}
			t.Fatalf("unexpected git invocation during check: %v", args)
			return "", "", nil
		},
	}

	report, err := Check(context.Background(), m, tmp, Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: tmp,
		Runner:  fr,
	})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(report.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(report.Steps))
	}
	if report.Steps[0].Status != steps.StatusUnknown {
		t.Errorf("run step: got %s, want unknown", report.Steps[0].Status)
	}
	if report.Steps[1].Status != steps.StatusUnknown {
		t.Errorf("git step: got %s, want unknown", report.Steps[1].Status)
	}
	for _, c := range fr.calls {
		if strings.HasPrefix(c, "sh -c") || strings.HasPrefix(c, "git fetch") || strings.HasPrefix(c, "git rev-list") {
			t.Fatalf("check issued a mutating call: %q", c)
		}
	}
}

// TestApplySurfacesGitFetchError covers audit finding B-3 at the engine level:
// apply must fail loudly with the underlying fetch error instead of a vague message.
func TestApplySurfacesGitFetchError(t *testing.T) {
	tmp := t.TempDir()
	const repoURL = "https://example.com/repo.git"
	clone := filepath.Join(tmp, "clone")
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := &manifest.Manifest{
		Version: 1,
		Name:    "fetch-failure",
		Steps: []manifest.Step{
			{
				Name: "repo",
				Git:  &manifest.GitStep{Repo: repoURL, Path: clone, Update: true},
			},
		},
	}

	fr := &recordingRunner{
		runFunc: func(_ string, args ...string) (string, string, error) {
			switch {
			case len(args) >= 1 && args[0] == "remote":
				return repoURL, "", nil
			case len(args) >= 1 && args[0] == "fetch":
				return "", "fatal: unable to access: Could not resolve host", errors.New("exit status 128")
			}
			return "", "", nil
		},
	}

	_, err := Apply(context.Background(), m, tmp, Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: tmp,
		Runner:  fr,
	})
	if err == nil {
		t.Fatal("expected Apply to fail when git fetch fails")
	}
	msg := err.Error()
	if !strings.Contains(msg, "git fetch") || !strings.Contains(msg, "Could not resolve host") {
		t.Fatalf("expected actionable error with underlying cause, got %q", msg)
	}
}