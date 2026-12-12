package steps

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

type fakeRunner struct {
	calls     []string
	lookPaths map[string]bool
	runFunc   func(name string, args ...string) (string, string, error)
	shellFunc func(script string) (string, string, error)
}

func (f *fakeRunner) Run(_ context.Context, _ string, name string, args ...string) (string, string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.runFunc != nil {
		return f.runFunc(name, args...)
	}
	return "", "", nil
}

func (f *fakeRunner) RunShell(_ context.Context, _ string, script string) (string, string, error) {
	f.calls = append(f.calls, "sh -c "+script)
	if f.shellFunc != nil {
		return f.shellFunc(script)
	}
	return "", "", nil
}

func (f *fakeRunner) RunInteractive(_ context.Context, _ string, script string, _ io.Reader, _, _ io.Writer) error {
	f.calls = append(f.calls, "interactive "+script)
	return nil
}

func (f *fakeRunner) LookPath(file string) (string, error) {
	if f.lookPaths != nil {
		if ok := f.lookPaths[file]; !ok {
			return "", errors.New("not found")
		}
	}
	return "/usr/bin/" + file, nil
}

func TestDirCheckAndApply(t *testing.T) {
	tmp := t.TempDir()
	sctx := Context{ManifestDir: tmp, HomeDir: tmp}
	step := &manifest.DirStep{Paths: []string{"./a", "./b/c"}}

	res, err := CheckDir(step, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing, got (%v, %v)", res, err)
	}

	if err := ApplyDir(step, sctx); err != nil {
		t.Fatalf("ApplyDir: %v", err)
	}

	res, err = CheckDir(step, sctx)
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied, got (%v, %v)", res, err)
	}

	fileConflict := filepath.Join(tmp, "not_a_dir")
	if err := os.WriteFile(fileConflict, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = CheckDir(&manifest.DirStep{Paths: []string{"./not_a_dir"}}, sctx)
	if err == nil || res.Status != StatusConflict {
		t.Fatalf("expected conflict error, got (%v, %v)", res, err)
	}
}

func TestLinkSymlinkLifecycleAndConflicts(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	homeDir := filepath.Join(tmp, "home")

	for _, p := range []string{
		filepath.Join(repoDir, "skills", "skill-a"),
		filepath.Join(repoDir, "skills", "skill-b"),
		filepath.Join(homeDir, ".claude", "skills", "unrelated-skill"),
	} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "skills", "skill-a", "SKILL.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	sctx := Context{ManifestDir: repoDir, HomeDir: homeDir}
	step := &manifest.LinkStep{
		Source: "./skills",
		Mode:   "symlink",
	}
	targets := []string{"~/.claude/skills"}

	res, err := CheckLink(step, targets, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing, got (%v, %v)", res, err)
	}

	if err := ApplyLink(step, targets, sctx); err != nil {
		t.Fatalf("ApplyLink: %v", err)
	}

	// Unrelated skill must still exist.
	if _, err := os.Stat(filepath.Join(homeDir, ".claude", "skills", "unrelated-skill")); err != nil {
		t.Fatalf("unrelated skill disappeared: %v", err)
	}

	// Idempotent check.
	res, err = CheckLink(step, targets, sctx)
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied, got (%v, %v)", res, err)
	}

	// Drift repair: delete target symlink, verify source intact, re-apply restores symlink.
	linkA := filepath.Join(homeDir, ".claude", "skills", "skill-a")
	if err := os.Remove(linkA); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "skills", "skill-a", "SKILL.md")); err != nil {
		t.Fatalf("deleting target symlink harmed source: %v", err)
	}
	res, err = CheckLink(step, targets, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing after drift, got (%v, %v)", res, err)
	}
	if err := ApplyLink(step, targets, sctx); err != nil {
		t.Fatalf("drift repair ApplyLink: %v", err)
	}
	res, err = CheckLink(step, targets, sctx)
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied after drift repair, got (%v, %v)", res, err)
	}

	// Conflict: replace symlink with a real directory -> must fail loudly.
	if err := os.Remove(linkA); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(linkA, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err = CheckLink(step, targets, sctx)
	if err == nil || res.Status != StatusConflict {
		t.Fatalf("expected conflict for real directory, got (%v, %v)", res, err)
	}
	if err := ApplyLink(step, targets, sctx); err == nil {
		t.Fatal("expected ApplyLink to fail on conflict")
	}
}

func TestRunCheckAndInteractiveFailFast(t *testing.T) {
	ctx := context.Background()
	fr := &fakeRunner{
		shellFunc: func(script string) (string, string, error) {
			if script == "ok-check" {
				return "", "", nil
			}
			return "", "not logged in", errors.New("exit 1")
		},
	}

	// OS-specific skip
	res, err := CheckRun(ctx, &manifest.RunStep{MacOS: "echo hi"}, Context{OS: "linux", Runner: fr})
	if err != nil || res.Status != StatusSkipped {
		t.Fatalf("expected skipped on linux, got (%v, %v)", res, err)
	}

	// Satisfied check
	res, err = CheckRun(ctx, &manifest.RunStep{Cmd: "do-it", Check: "ok-check"}, Context{OS: "linux", Runner: fr})
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied, got (%v, %v)", res, err)
	}

	// Interactive fail-fast under --answers (NonInteractive)
	err = ApplyRun(ctx, "Login", &manifest.RunStep{
		Cmd:         "pi auth login",
		Check:       "fail-check",
		Message:     "Log in manually",
		Interactive: true,
	}, Context{OS: "linux", Runner: fr, NonInteractive: true})
	if err == nil || !strings.Contains(err.Error(), "--answers") {
		t.Fatalf("expected actionable --answers fail-fast error, got %v", err)
	}
}

func TestPkgAdaptersAndFailureModes(t *testing.T) {
	ctx := context.Background()

	// macOS-only pkg skipped on linux
	res, err := CheckPkg(ctx, &manifest.PkgStep{MacOS: &manifest.MacOSPkg{Cask: "herdr-app"}}, Context{OS: "linux"})
	if err != nil || res.Status != StatusSkipped {
		t.Fatalf("expected skipped on linux, got (%v, %v)", res, err)
	}

	// Missing package manager fails loudly on apply
	frMissing := &fakeRunner{lookPaths: map[string]bool{}}
	if err := ApplyPkg(ctx, &manifest.PkgStep{MacOS: &manifest.MacOSPkg{Brew: "jq"}}, Context{OS: "darwin", Runner: frMissing}); err == nil {
		t.Fatal("expected error when brew is missing in PATH")
	}

	// Verify all adapters issue expected install commands. Pinned adapters
	// first read the installed version (audit finding C-1) before installing.
	cases := []struct {
		name      string
		os        string
		pkg       *manifest.PkgStep
		tool      string
		wantCalls []string
	}{
		{"brew", "darwin", &manifest.PkgStep{MacOS: &manifest.MacOSPkg{Brew: "node", Version: "22"}}, "brew",
			[]string{"brew list --formula --versions", "brew install node@22"}},
		{"cask", "darwin", &manifest.PkgStep{MacOS: &manifest.MacOSPkg{Cask: "herdr-app"}}, "brew",
			[]string{"brew install --cask herdr-app"}},
		{"apt", "linux", &manifest.PkgStep{Linux: &manifest.LinuxPkg{Apt: "jq", Version: "1.7"}}, "apt-get",
			[]string{"dpkg-query -W -f=${Version} jq", "apt-get install -y jq=1.7"}},
		{"npm", "linux", &manifest.PkgStep{Linux: &manifest.LinuxPkg{NPM: "@anthropic-ai/claude-code", Version: "1.0.0"}}, "npm",
			[]string{"npm ls -g --depth=0 --json", "npm install -g @anthropic-ai/claude-code@1.0.0"}},
		{"uv", "linux", &manifest.PkgStep{Linux: &manifest.LinuxPkg{UV: "ruff", Version: "0.9.0"}}, "uv",
			[]string{"uv tool list", "uv tool install ruff==0.9.0"}},
		{"mise", "linux", &manifest.PkgStep{Linux: &manifest.LinuxPkg{Mise: "python", Version: "3.12"}}, "mise",
			[]string{"mise ls python", "mise use -g python@3.12"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fr := &fakeRunner{
				lookPaths: map[string]bool{tc.tool: true},
				runFunc: func(name string, args ...string) (string, string, error) {
					// Nothing is installed; npm must emit valid JSON like the real tool.
					if name == "npm" && len(args) > 0 && args[0] == "ls" {
						return `{"dependencies": {}}`, "", nil
					}
					return "", "", nil
				},
			}
			if err := ApplyPkg(ctx, tc.pkg, Context{OS: tc.os, Runner: fr}); err != nil {
				t.Fatalf("ApplyPkg: %v", err)
			}
			if len(fr.calls) != len(tc.wantCalls) {
				t.Fatalf("got calls %v, want %v", fr.calls, tc.wantCalls)
			}
			for i, want := range tc.wantCalls {
				if fr.calls[i] != want {
					t.Fatalf("got calls %v, want %v", fr.calls, tc.wantCalls)
				}
			}
		})
	}
}

func TestPkgDMGSHA256MismatchFails(t *testing.T) {
	payload := []byte("fake dmg content")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	badHash := hex.EncodeToString(sha256.New().Sum(nil))
	step := &manifest.PkgStep{
		MacOS: &manifest.MacOSPkg{
			DMG:     srv.URL + "/app.dmg",
			AppName: "Demo.app",
			SHA256:  badHash,
		},
	}

	err := ApplyPkg(context.Background(), step, Context{
		OS:         "darwin",
		HTTPClient: srv.Client(),
		Runner:     &fakeRunner{},
	})
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got %v", err)
	}
}

func TestNormalizeRepoURL(t *testing.T) {
	if got := NormalizeRepoURL("arjun/resume-curator"); got != "https://github.com/arjun/resume-curator.git" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeRepoURL("https://github.com/arjun/carryon.git"); got != "https://github.com/arjun/carryon.git" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeRepoURL("git@github.com:arjun/carryon.git"); got != "git@github.com:arjun/carryon.git" {
		t.Fatalf("got %q", got)
	}
}

func TestGitCloneIdempotentAndConflict(t *testing.T) {
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin.git")
	runner := ExecRunner{}
	if _, _, err := runner.Run(context.Background(), tmp, "git", "init", "--bare", origin); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}

	dst := filepath.Join(tmp, "cloned")
	step := &manifest.GitStep{Repo: origin, Path: dst}
	sctx := Context{OS: "darwin", ManifestDir: tmp, HomeDir: tmp}

	res, err := CheckGit(context.Background(), step, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing before clone, got %+v err=%v", res, err)
	}
	if err := ApplyGit(context.Background(), step, sctx); err != nil {
		t.Fatalf("ApplyGit: %v", err)
	}
	res, err = CheckGit(context.Background(), step, sctx)
	if err != nil || res.Status != StatusSatisfied {
		t.Fatalf("expected satisfied after clone, got %+v err=%v", res, err)
	}

	// Non-git non-empty directory must fail loudly with StatusConflict
	badDir := filepath.Join(tmp, "occupied")
	if err := os.MkdirAll(badDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "file.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = CheckGit(context.Background(), &manifest.GitStep{Repo: origin, Path: badDir}, sctx)
	if err == nil || res.Status != StatusConflict {
		t.Fatalf("expected conflict on non-git dir, got %+v err=%v", res, err)
	}
}

func TestPkgWindowsWingetAdapter(t *testing.T) {
	// winget list output is a table that cannot be parsed reliably, so a
	// version pin on winget fails clearly instead of being silently ignored
	// (audit finding C-1); the unpinned existence check still works.
	fr := &fakeRunner{
		lookPaths: map[string]bool{"winget": true},
		runFunc: func(name string, args ...string) (string, string, error) {
			if name == "winget" && len(args) > 0 && args[0] == "list" {
				return "", "", errors.New("not found")
			}
			return "", "", nil
		},
	}
	unpinned := &manifest.PkgStep{Windows: &manifest.WindowsPkg{Winget: "Git.Git"}}
	sctx := Context{OS: "windows", ManifestDir: t.TempDir(), Runner: fr}
	res, err := CheckPkg(context.Background(), unpinned, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing, got %+v err=%v", res, err)
	}
	if err := ApplyPkg(context.Background(), unpinned, sctx); err != nil {
		t.Fatalf("ApplyPkg: %v", err)
	}
	want := "winget install --exact --id Git.Git --accept-package-agreements --accept-source-agreements"
	found := false
	for _, c := range fr.calls {
		if c == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected call %q, got %v", want, fr.calls)
	}

	// A winget version pin is refused in both check and apply.
	pinned := &manifest.PkgStep{Windows: &manifest.WindowsPkg{Winget: "Git.Git", Version: "2.47.0"}}
	fr2 := &fakeRunner{lookPaths: map[string]bool{"winget": true}}
	sctx2 := Context{OS: "windows", ManifestDir: t.TempDir(), Runner: fr2}
	if _, err := CheckPkg(context.Background(), pinned, sctx2); err == nil {
		t.Fatal("expected a clear error for a winget version pin")
	}
	if err := ApplyPkg(context.Background(), pinned, sctx2); err == nil {
		t.Fatal("expected ApplyPkg to refuse a winget version pin")
	}
	for _, c := range fr2.calls {
		if strings.Contains(c, "install") {
			t.Fatalf("refused winget pin must not install anything, got call %q", c)
		}
	}
}

func TestLinkSkipsAppleMetadata(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "skills")
	dst := filepath.Join(tmp, "target")
	if err := os.MkdirAll(filepath.Join(src, "real-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "._real-skill"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	step := &manifest.LinkStep{Source: src}
	if err := ApplyLink(step, []string{dst}, Context{ManifestDir: tmp, HomeDir: tmp}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "real-skill")); err != nil {
		t.Fatalf("expected real-skill symlink: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, ".DS_Store")); !os.IsNotExist(err) {
		t.Fatalf("expected .DS_Store skipped")
	}
	if _, err := os.Lstat(filepath.Join(dst, "._real-skill")); !os.IsNotExist(err) {
		t.Fatalf("expected ._real-skill skipped")
	}
}

func TestAgentCheckAndApply(t *testing.T) {
	tmp := t.TempDir()
	promptFile := filepath.Join(tmp, "verify.md")
	if err := os.WriteFile(promptFile, []byte("Reply OK\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Missing hc fails CheckAgent and ApplyAgent.
	missingHC := &fakeRunner{lookPaths: map[string]bool{"pi": true}}
	res, err := CheckAgent(&manifest.AgentStep{Harness: "pi", Prompt: "hi"}, Context{ManifestDir: tmp, Runner: missingHC})
	if err != nil || res.Status != StatusFailed || !strings.Contains(res.Reason, "hc") {
		t.Fatalf("expected failed check for missing hc, got (%+v, %v)", res, err)
	}
	if err := ApplyAgent(context.Background(), "Launch Pi", &manifest.AgentStep{Harness: "pi", Prompt: "hi"}, Context{ManifestDir: tmp, Runner: missingHC}); err == nil || !strings.Contains(err.Error(), "hc") {
		t.Fatalf("expected missing hc error, got %v", err)
	}

	// Missing harness binary fails CheckAgent and ApplyAgent.
	missingHarness := &fakeRunner{lookPaths: map[string]bool{"hc": true}}
	res, err = CheckAgent(&manifest.AgentStep{Harness: "codex", Prompt: "hi"}, Context{ManifestDir: tmp, Runner: missingHarness})
	if err != nil || res.Status != StatusFailed || !strings.Contains(res.Reason, "codex") {
		t.Fatalf("expected failed check for missing harness, got (%+v, %v)", res, err)
	}
	if err := ApplyAgent(context.Background(), "Launch Codex", &manifest.AgentStep{Harness: "codex", Prompt: "hi"}, Context{ManifestDir: tmp, Runner: missingHarness}); err == nil || !strings.Contains(err.Error(), "codex") {
		t.Fatalf("expected missing harness error, got %v", err)
	}

	// Happy path: codex with prompt_file and model passes --no-daemon and --model, embeds file text, prints watch address.
	var gotName string
	var gotArgs []string
	var stdout bytes.Buffer
	fr := &fakeRunner{
		lookPaths: map[string]bool{"hc": true, "codex": true},
		runFunc: func(name string, args ...string) (string, string, error) {
			gotName = name
			gotArgs = append([]string(nil), args...)
			return `{"address":"t2z1","name":"carryon-verify-codex"}`, "", nil
		},
	}
	t.Setenv("HERDR_SPACE", "")
	sctx := Context{ManifestDir: tmp, HomeDir: tmp, Runner: fr, Stdout: &stdout}
	step := &manifest.AgentStep{
		Harness:    "codex",
		Model:      "gpt-5.3-codex",
		Cwd:        ".",
		PromptFile: "./verify.md",
	}
	res, err = CheckAgent(step, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing check when binaries exist, got (%+v, %v)", res, err)
	}
	if err := ApplyAgent(context.Background(), "Verify Codex!", step, sctx); err != nil {
		t.Fatalf("ApplyAgent failed: %v", err)
	}
	if gotName != "hc" {
		t.Fatalf("runner binary = %q, want hc", gotName)
	}
	wantSuffix := []string{"--", "codex", "--no-daemon", "--model", "gpt-5.3-codex", "Reply OK"}
	if len(gotArgs) < len(wantSuffix) || !slices.Equal(gotArgs[len(gotArgs)-len(wantSuffix):], wantSuffix) {
		t.Fatalf("hc args = %v, want suffix %v", gotArgs, wantSuffix)
	}
	if !strings.Contains(stdout.String(), "hc attach t2z1") {
		t.Fatalf("stdout = %q, want watch hint with t2z1", stdout.String())
	}

	// Missing prompt_file fails loudly.
	if err := ApplyAgent(context.Background(), "Missing File", &manifest.AgentStep{
		Harness:    "codex",
		PromptFile: "./does-not-exist.md",
	}, sctx); err == nil || !strings.Contains(err.Error(), "prompt_file") {
		t.Fatalf("expected missing prompt_file error, got %v", err)
	}

	// hc execution failure surfaces stderr.
	failRunner := &fakeRunner{
		lookPaths: map[string]bool{"hc": true, "agy": true},
		runFunc: func(name string, args ...string) (string, string, error) {
			return "", "daemon unreachable", errors.New("exit status 1")
		},
	}
	if err := ApplyAgent(context.Background(), "Agy", &manifest.AgentStep{
		Harness: "agy",
		Prompt:  "Inspect workspace",
	}, Context{ManifestDir: tmp, HomeDir: tmp, Runner: failRunner}); err == nil || !strings.Contains(err.Error(), "daemon unreachable") {
		t.Fatalf("expected hc stderr in error, got %v", err)
	}
}

func TestAgentHarnessArgsAndTerminalName(t *testing.T) {
	agyArgs, err := buildHarnessArgs("agy", "gemini-2.5", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(agyArgs, []string{"agy", "--model", "gemini-2.5", "--prompt-interactive", "hello"}) {
		t.Fatalf("agy args = %v", agyArgs)
	}

	claudeArgs, err := buildHarnessArgs("claude", "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(claudeArgs, []string{"claude", "hello"}) {
		t.Fatalf("claude args = %v", claudeArgs)
	}

	name := agentTerminalName("Launch Pi via Herdr (prompt_file) with a very long step name")
	if !strings.HasPrefix(name, "carryon-") || len(name) > 32 || strings.HasSuffix(name, "-") {
		t.Fatalf("invalid terminal name %q (len=%d)", name, len(name))
	}
	if got := agentTerminalName("!!!"); got != "carryon-agent" {
		t.Fatalf("empty slug fallback = %q, want carryon-agent", got)
	}
}
