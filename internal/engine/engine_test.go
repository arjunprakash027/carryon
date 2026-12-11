package engine

import (
	"bytes"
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

func TestCheckReportsUnknownForUnansweredPrompts(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	home := filepath.Join(tmp, "home")
	if err := os.MkdirAll(filepath.Join(repo, "skills", "s1"), 0o755); err != nil {
		t.Fatal(err)
	}

	m := &manifest.Manifest{
		Version: 1,
		Name:    "test-check",
		Detect: map[string]manifest.DetectRule{
			"has_claude": {Cmd: "claude"},
		},
		Prompts: []manifest.Prompt{
			{
				ID:      "agents",
				Type:    "multiselect",
				Message: "Agents?",
				Options: []string{"claude-code", "codex"},
			},
		},
		Steps: []manifest.Step{
			{
				Name: "Dirs",
				Dir:  &manifest.DirStep{Paths: []string{"./out"}},
			},
			{
				Name: "Prompt-gated run",
				When: &manifest.When{Selected: map[string]manifest.MatchValue{"agents": manifest.MatchString("codex")}},
				Run:  &manifest.RunStep{Cmd: "echo hi", Check: "true"},
			},
			{
				Name: "Link skills",
				Link: &manifest.LinkStep{
					Source: "./skills",
					Targets: []manifest.LinkTarget{
						{When: &manifest.When{Selected: map[string]manifest.MatchValue{"agents": manifest.MatchString("claude-code")}}, Path: "~/.claude/skills"},
					},
				},
			},
		},
	}

	report, err := Check(context.Background(), m, repo, Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: home,
	})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(report.Steps) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(report.Steps))
	}
	if report.Steps[0].Status != steps.StatusMissing {
		t.Errorf("step 0: got %s, want missing", report.Steps[0].Status)
	}
	if report.Steps[1].Status != steps.StatusUnknown {
		t.Errorf("step 1: got %s, want unknown", report.Steps[1].Status)
	}
	if report.Steps[2].Status != steps.StatusUnknown {
		t.Errorf("step 2: got %s, want unknown", report.Steps[2].Status)
	}
}

func TestApplyE2EIdempotencyDriftConflictAndReconfigure(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	home := filepath.Join(tmp, "home")

	for _, d := range []string{
		filepath.Join(repo, "skills", "skill-a"),
		filepath.Join(repo, "skills", "skill-b"),
		filepath.Join(home, ".claude", "skills", "unrelated"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "skills", "skill-a", "SKILL.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := &manifest.Manifest{
		Version: 1,
		Name:    "e2e-demo",
		Prompts: []manifest.Prompt{
			{
				ID:      "agents",
				Type:    "multiselect",
				Message: "Agents?",
				Options: []string{"claude-code", "codex"},
			},
		},
		Steps: []manifest.Step{
			{
				Name: "Create folders",
				Dir:  &manifest.DirStep{Paths: []string{"./output", "./kb"}},
			},
			{
				Name: "Link skills",
				Link: &manifest.LinkStep{
					Source: "./skills",
					Mode:   "symlink",
					Targets: []manifest.LinkTarget{
						{When: &manifest.When{Selected: map[string]manifest.MatchValue{"agents": manifest.MatchString("claude-code")}}, Path: "~/.claude/skills"},
						{When: &manifest.When{Selected: map[string]manifest.MatchValue{"agents": manifest.MatchString("codex")}}, Path: "~/.agents/skills"},
					},
				},
			},
		},
	}

	ctx := context.Background()
	var stdout, stderr bytes.Buffer

	// 1. First run with --answers -> applies both steps.
	rep, err := Apply(ctx, m, repo, Options{
		OS:             "linux",
		Arch:           "amd64",
		HomeDir:        home,
		NonInteractive: true,
		Answers:        map[string]any{"agents": []string{"claude-code"}},
		Stdout:         &stdout,
		Stderr:         &stderr,
	})
	if err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if rep.Applied != 2 {
		t.Fatalf("expected 2 applied steps, got %d", rep.Applied)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "unrelated")); err != nil {
		t.Fatalf("unrelated skill should be preserved: %v", err)
	}

	// 2. Second run reusing saved .carryon.state -> 0 steps applied (100% idempotent).
	rep2, err := Apply(ctx, m, repo, Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: home,
		Stdout:  &stdout,
		Stderr:  &stderr,
	})
	if err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if rep2.Applied != 0 {
		t.Fatalf("expected 0 applied steps on rerun, got %d", rep2.Applied)
	}

	// 3. Drift repair: delete symlink, source intact, rerun restores symlink.
	linkA := filepath.Join(home, ".claude", "skills", "skill-a")
	if err := os.Remove(linkA); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "skills", "skill-a", "SKILL.md")); err != nil {
		t.Fatalf("source damaged by symlink removal: %v", err)
	}
	rep3, err := Apply(ctx, m, repo, Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: home,
		Stdout:  &stdout,
		Stderr:  &stderr,
	})
	if err != nil {
		t.Fatalf("drift repair Apply: %v", err)
	}
	if rep3.Applied != 1 {
		t.Fatalf("expected 1 applied step for drift repair, got %d", rep3.Applied)
	}

	// 4. Reconfigure to codex branch -> links into ~/.agents/skills.
	rep4, err := Apply(ctx, m, repo, Options{
		OS:             "linux",
		Arch:           "amd64",
		HomeDir:        home,
		Reconfigure:    true,
		NonInteractive: true,
		Answers:        map[string]any{"agents": []string{"codex"}},
		Stdout:         &stdout,
		Stderr:         &stderr,
	})
	if err != nil {
		t.Fatalf("reconfigure Apply: %v", err)
	}
	if rep4.Applied != 1 {
		t.Fatalf("expected 1 applied step for codex branch, got %d", rep4.Applied)
	}
	if _, err := os.Lstat(filepath.Join(home, ".agents", "skills", "skill-a")); err != nil {
		t.Fatalf("expected codex skill symlink: %v", err)
	}

	// 5. Conflict fail-loud: replace symlink with real file.
	codexLink := filepath.Join(home, ".agents", "skills", "skill-a")
	if err := os.Remove(codexLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexLink, []byte("conflict"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, m, repo, Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: home,
		Stdout:  &stdout,
		Stderr:  &stderr,
	}); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected conflict error, got %v", err)
	}
}

func TestApplyInteractiveFailFastAndSkipWhenVerified(t *testing.T) {
	tmp := t.TempDir()
	m := &manifest.Manifest{
		Version: 1,
		Name:    "interactive-demo",
		Steps: []manifest.Step{
			{
				Name: "Auth check",
				Run: &manifest.RunStep{
					Cmd:         "echo login",
					Check:       "false",
					Message:     "Please log in",
					Interactive: true,
				},
			},
		},
	}

	_, err := Apply(context.Background(), m, tmp, Options{
		OS:             "linux",
		Arch:           "amd64",
		HomeDir:        tmp,
		NonInteractive: true,
		Answers:        map[string]any{},
	})
	if err == nil || !strings.Contains(err.Error(), "--answers") {
		t.Fatalf("expected fail-fast interactive error under --answers, got %v", err)
	}

	m.Steps[0].Run.Check = "true"
	rep, err := Apply(context.Background(), m, tmp, Options{
		OS:             "linux",
		Arch:           "amd64",
		HomeDir:        tmp,
		NonInteractive: true,
		Answers:        map[string]any{},
	})
	if err != nil {
		t.Fatalf("expected verified interactive step to succeed, got %v", err)
	}
	if rep.Applied != 0 || rep.Steps[0].Status != steps.StatusSatisfied {
		t.Fatalf("expected satisfied no-op, got %+v", rep)
	}
}

type stubAgentRunner struct {
	lookPaths map[string]bool
	calls     int
}

func (s *stubAgentRunner) Run(_ context.Context, _ string, _ string, _ ...string) (string, string, error) {
	s.calls++
	return `{"address":"t9z0"}`, "", nil
}

func (s *stubAgentRunner) RunShell(_ context.Context, _ string, _ string) (string, string, error) {
	return "", "", nil
}

func (s *stubAgentRunner) RunInteractive(_ context.Context, _ string, _ string, _ io.Reader, _, _ io.Writer) error {
	return nil
}

func (s *stubAgentRunner) LookPath(file string) (string, error) {
	if !s.lookPaths[file] {
		return "", errors.New("not found")
	}
	return "/usr/bin/" + file, nil
}

func TestApplyAndCheckAgentStep(t *testing.T) {
	tmp := t.TempDir()
	m := &manifest.Manifest{
		Version: 1,
		Name:    "agent-engine",
		Steps: []manifest.Step{
			{
				Name: "Launch Pi",
				Agent: &manifest.AgentStep{
					Harness: "pi",
					Prompt:  "Verify workspace",
				},
			},
		},
	}

	runner := &stubAgentRunner{lookPaths: map[string]bool{"hc": true, "pi": true}}
	var stdout bytes.Buffer

	chk, err := Check(context.Background(), m, tmp, Options{
		OS:      "darwin",
		Arch:    "arm64",
		HomeDir: tmp,
		Runner:  runner,
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if chk.Steps[0].Type != "agent" || chk.Steps[0].Status != steps.StatusMissing {
		t.Fatalf("unexpected check step: %+v", chk.Steps[0])
	}

	rep, err := Apply(context.Background(), m, tmp, Options{
		OS:      "darwin",
		Arch:    "arm64",
		HomeDir: tmp,
		Runner:  runner,
		Stdout:  &stdout,
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if rep.Applied != 1 || rep.Steps[0].Status != steps.StatusApplied || runner.calls != 1 {
		t.Fatalf("unexpected apply report=%+v calls=%d", rep, runner.calls)
	}
	if !strings.Contains(stdout.String(), "hc attach t9z0") {
		t.Fatalf("expected watch hint in stdout, got %q", stdout.String())
	}

	// Missing hc fails loudly in Apply.
	missingRunner := &stubAgentRunner{lookPaths: map[string]bool{"pi": true}}
	if _, err := Apply(context.Background(), m, tmp, Options{
		OS:      "darwin",
		Arch:    "arm64",
		HomeDir: tmp,
		Runner:  missingRunner,
	}); err == nil || !strings.Contains(err.Error(), "hc") {
		t.Fatalf("expected missing hc error, got %v", err)
	}
}
