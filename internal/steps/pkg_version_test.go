package steps

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

// TestPkgVersionPin guards audit finding C-1: CheckPkg only checked package
// existence, so a differently-versioned install was reported satisfied,
// ignoring version:. A pinned package is now satisfied only when the installed
// version matches; a mismatch is a conflict and an unpinned install is left
// untouched.
func TestPkgVersionPin(t *testing.T) {
	step := &manifest.PkgStep{
		Linux: &manifest.LinuxPkg{Brew: "node", Version: "22.5.1"},
	}
	sctx := Context{OS: "linux", ManifestDir: t.TempDir()}
	ctx := context.Background()

	t.Run("matching version is satisfied", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			if name == "brew" && strings.Join(args, " ") == "list --formula --versions" {
				return "node 22.5.1\nripgrep 14.1.0\n", "", nil
			}
			return "", "", fmt.Errorf("unexpected command: %s %v", name, args)
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied, got %+v", res)
		}
		if !strings.Contains(res.Reason, "22.5.1") {
			t.Fatalf("reason should mention installed version, got %q", res.Reason)
		}
	})

	t.Run("versioned formula name matches", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "node@22.5.1 22.5.1\n", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied for versioned formula name, got %+v", res)
		}
	})

	t.Run("mismatched version is a conflict, not satisfied", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "node 20.11.0\n", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg should report conflict without an error, got err %v", err)
		}
		if res.Status != StatusConflict {
			t.Fatalf("expected conflict for wrong-version install, got %+v", res)
		}
		for _, want := range []string{"20.11.0", "22.5.1"} {
			if !strings.Contains(res.Reason, want) {
				t.Fatalf("reason should mention both versions (%q), got %q", want, res.Reason)
			}
		}
		// A conflict must never trigger an install command.
		for _, c := range fr.calls {
			if strings.Contains(c, "install") {
				t.Fatalf("check must not install anything, got call %q", c)
			}
		}
	})

	t.Run("not installed is missing", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "ripgrep 14.1.0\n", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusMissing {
			t.Fatalf("expected missing, got %+v", res)
		}
	})

	t.Run("unpinned install is still existence-only", func(t *testing.T) {
		unpinned := &manifest.PkgStep{Linux: &manifest.LinuxPkg{Brew: "node"}}
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			if name == "brew" && strings.Join(args, " ") == "list --formula node" {
				return "", "", nil
			}
			return "", "", fmt.Errorf("unexpected command: %s %v", name, args)
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, unpinned, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied for unpinned existence check, got %+v", res)
		}
	})
}

func TestPkgVersionPinApt(t *testing.T) {
	step := &manifest.PkgStep{Linux: &manifest.LinuxPkg{Apt: "ripgrep", Version: "14.1.0"}}
	sctx := Context{OS: "linux", ManifestDir: t.TempDir()}
	ctx := context.Background()

	t.Run("dpkg epoch prefix is normalized", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			if name == "dpkg-query" {
				return "1:14.1.0-1build2\n", "", nil
			}
			return "", "", fmt.Errorf("unexpected command: %s %v", name, args)
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied with epoch-normalized version, got %+v", res)
		}
	})

	t.Run("unknown package is missing", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "", "", fmt.Errorf("no packages found matching pattern %s: %w", "ripgrep", fmt.Errorf("exit status 1"))
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusMissing {
			t.Fatalf("expected missing for unknown dpkg package, got %+v", res)
		}
	})
}

func TestPkgVersionPinNpm(t *testing.T) {
	step := &manifest.PkgStep{Linux: &manifest.LinuxPkg{NPM: "@openai/codex", Version: "0.146.0"}}
	sctx := Context{OS: "linux", ManifestDir: t.TempDir()}
	ctx := context.Background()

	t.Run("matching global version is satisfied", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return `{"dependencies": {"@openai/codex": {"version": "0.146.0"}, "typescript": {"version": "5.9.0"}}}`, "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied, got %+v", res)
		}
	})

	t.Run("mismatched global version is a conflict", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return `{"dependencies": {"@openai/codex": {"version": "0.130.0"}}}`, "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusConflict {
			t.Fatalf("expected conflict, got %+v", res)
		}
	})

	t.Run("package absent from global tree is missing", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return `{"dependencies": {"typescript": {"version": "5.9.0"}}}`, "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusMissing {
			t.Fatalf("expected missing, got %+v", res)
		}
	})

	t.Run("unparseable npm output fails clearly, never satisfied", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "not json at all", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err == nil {
			t.Fatalf("expected an error for unparseable npm output, got res %+v", res)
		}
		if res.Status != StatusFailed {
			t.Fatalf("expected failed status, got %+v", res)
		}
		if !strings.Contains(err.Error(), "could not be parsed") {
			t.Fatalf("error should explain the parse failure, got %q", err)
		}
	})
}

func TestPkgVersionPinUvAndMise(t *testing.T) {
	ctx := context.Background()
	sctx := Context{OS: "linux", ManifestDir: t.TempDir()}

	t.Run("uv strips v prefix", func(t *testing.T) {
		step := &manifest.PkgStep{Linux: &manifest.LinuxPkg{UV: "ruff", Version: "0.6.9"}}
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "ruff v0.6.9\n- ruff\n- ruff-server\n", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied, got %+v", res)
		}
	})

	t.Run("mise prefers exact match among installed versions", func(t *testing.T) {
		step := &manifest.PkgStep{Linux: &manifest.LinuxPkg{Mise: "python", Version: "3.12.4"}}
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "python  3.11.9  ~/.local/share/mise/installs/python/3.11.9\npython  3.12.4  ~/.local/share/mise/installs/python/3.12.4\n", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusSatisfied {
			t.Fatalf("expected satisfied when the pin matches any installed version, got %+v", res)
		}
	})

	t.Run("mise mismatched versions conflict", func(t *testing.T) {
		step := &manifest.PkgStep{Linux: &manifest.LinuxPkg{Mise: "python", Version: "3.13.0"}}
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			return "python  3.11.9  ~/.local/share/mise/installs/python/3.11.9\n", "", nil
		}}
		sctx.Runner = fr
		res, err := CheckPkg(ctx, step, sctx)
		if err != nil {
			t.Fatalf("CheckPkg: %v", err)
		}
		if res.Status != StatusConflict {
			t.Fatalf("expected conflict, got %+v", res)
		}
	})
}

func TestPkgVersionPinUnsupportedAdaptersFailClearly(t *testing.T) {
	ctx := context.Background()

	t.Run("cask pin is rejected", func(t *testing.T) {
		step := &manifest.PkgStep{
			MacOS: &manifest.MacOSPkg{Cask: "visual-studio-code", Version: "1.90.0"},
		}
		sctx := Context{OS: "darwin", ManifestDir: t.TempDir(), Runner: &fakeRunner{}}
		res, err := CheckPkg(ctx, step, sctx)
		if err == nil {
			t.Fatalf("expected a clear error for unsupported cask version pin, got res %+v", res)
		}
		if res.Status != StatusFailed {
			t.Fatalf("expected failed status, got %+v", res)
		}
		if !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("error should say the pin is unsupported, got %q", err)
		}
	})

	t.Run("dmg pin is rejected", func(t *testing.T) {
		step := &manifest.PkgStep{
			MacOS: &manifest.MacOSPkg{DMG: "https://example.com/app.dmg", AppName: "App", Version: "1.2.3"},
		}
		fr := &fakeRunner{}
		sctx := Context{OS: "darwin", ManifestDir: t.TempDir(), Runner: fr, AppDirs: []string{t.TempDir()}}
		res, err := CheckPkg(ctx, step, sctx)
		if err == nil {
			t.Fatalf("expected a clear error for unsupported dmg version pin, got res %+v", res)
		}
		if res.Status != StatusFailed {
			t.Fatalf("expected failed status, got %+v", res)
		}
		if !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("error should say the pin is unsupported, got %q", err)
		}
		if err := ApplyPkg(ctx, step, sctx); err == nil {
			t.Fatal("expected ApplyPkg to refuse an unsupported dmg version pin")
		}
	})

	t.Run("winget pin is rejected", func(t *testing.T) {
		step := &manifest.PkgStep{
			Windows: &manifest.WindowsPkg{Winget: "Git.Git", Version: "2.45.0"},
		}
		sctx := Context{OS: "windows", ManifestDir: t.TempDir(), Runner: &fakeRunner{}}
		res, err := CheckPkg(ctx, step, sctx)
		if err == nil {
			t.Fatalf("expected a clear error for unsupported winget version pin, got res %+v", res)
		}
		if res.Status != StatusFailed {
			t.Fatalf("expected failed status, got %+v", res)
		}
		if !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("error should say the pin is unsupported, got %q", err)
		}
	})
}

func TestApplyPkgNeverReplacesWrongVersion(t *testing.T) {
	step := &manifest.PkgStep{Linux: &manifest.LinuxPkg{NPM: "@openai/codex", Version: "0.146.0"}}
	sctx := Context{OS: "linux", ManifestDir: t.TempDir()}
	ctx := context.Background()

	t.Run("mismatched install is left untouched", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			if name == "npm" && strings.Join(args, " ") == "ls -g --depth=0 --json" {
				return `{"dependencies": {"@openai/codex": {"version": "0.130.0"}}}`, "", nil
			}
			return "", "", fmt.Errorf("unexpected command: %s %v", name, args)
		}}
		sctx.Runner = fr
		err := ApplyPkg(ctx, step, sctx)
		if err == nil {
			t.Fatal("expected ApplyPkg to refuse replacing a mismatched version")
		}
		if !strings.Contains(err.Error(), "refusing to replace") {
			t.Fatalf("error should refuse replacement, got %q", err)
		}
		for _, c := range fr.calls {
			if strings.Contains(c, "install") {
				t.Fatalf("apply must not touch the existing install, got call %q", c)
			}
		}
	})

	t.Run("matching install is a no-op install of the same pin", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			if name == "npm" && strings.Join(args, " ") == "ls -g --depth=0 --json" {
				return `{"dependencies": {"@openai/codex": {"version": "0.146.0"}}}`, "", nil
			}
			if name == "npm" && strings.Join(args, " ") == "install -g @openai/codex@0.146.0" {
				return "", "", nil
			}
			return "", "", fmt.Errorf("unexpected command: %s %v", name, args)
		}}
		sctx.Runner = fr
		if err := ApplyPkg(ctx, step, sctx); err != nil {
			t.Fatalf("ApplyPkg: %v", err)
		}
	})

	t.Run("missing package installs the pinned version", func(t *testing.T) {
		fr := &fakeRunner{runFunc: func(name string, args ...string) (string, string, error) {
			if name == "npm" && strings.Join(args, " ") == "ls -g --depth=0 --json" {
				return `{"dependencies": {}}`, "", nil
			}
			if name == "npm" && strings.Join(args, " ") == "install -g @openai/codex@0.146.0" {
				return "", "", nil
			}
			return "", "", fmt.Errorf("unexpected command: %s %v", name, args)
		}}
		sctx.Runner = fr
		if err := ApplyPkg(ctx, step, sctx); err != nil {
			t.Fatalf("ApplyPkg: %v", err)
		}
		var sawInstall bool
		for _, c := range fr.calls {
			if strings.Contains(c, "install -g @openai/codex@0.146.0") {
				sawInstall = true
			}
		}
		if !sawInstall {
			t.Fatalf("expected pinned install command, got calls %+v", fr.calls)
		}
	})

	t.Run("unsupported adapter pin is refused", func(t *testing.T) {
		cask := &manifest.PkgStep{MacOS: &manifest.MacOSPkg{Cask: "visual-studio-code", Version: "1.90.0"}}
		fr := &fakeRunner{}
		sctx.Runner = fr
		if err := ApplyPkg(ctx, cask, Context{OS: "darwin", ManifestDir: t.TempDir(), Runner: fr}); err == nil {
			t.Fatal("expected ApplyPkg to refuse an unsupported cask version pin")
		}
		for _, c := range fr.calls {
			if strings.Contains(c, "install") {
				t.Fatalf("refused pin must not install anything, got call %q", c)
			}
		}
	})
}

func TestNormalizeVersion(t *testing.T) {
	cases := []struct{ in, want string }{
		{"1:14.1.0-1build2", "14.1.0-1build2"}, // dpkg epoch
		{"v0.6.9", "0.6.9"},                    // uv-style v prefix
		{"V1.2.3", "1.2.3"},
		{"22.5.1", "22.5.1"},
		{"  3.12.4  ", "3.12.4"},
		{"vitess", "vitess"}, // not a version prefix
	}
	for _, c := range cases {
		if got := normalizeVersion(c.in); got != c.want {
			t.Errorf("normalizeVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}