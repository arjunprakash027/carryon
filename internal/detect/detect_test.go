package detect

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

func TestRunAllDetectorsDarwin(t *testing.T) {
	tmp := t.TempDir()
	manifestDir := filepath.Join(tmp, "repo")
	homeDir := filepath.Join(tmp, "home")
	sysApps := filepath.Join(tmp, "Applications")
	userApps := filepath.Join(homeDir, "Applications")

	for _, d := range []string{
		filepath.Join(manifestDir, "existing_dir"),
		filepath.Join(sysApps, "Ego Lite.app"),
		filepath.Join(userApps, "Herdr.app"),
		filepath.Join(homeDir, ".config"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	rules := map[string]manifest.DetectRule{
		"has_git":      {Cmd: "git"},
		"has_missing":  {Cmd: "definitely-not-installed"},
		"has_egolite":  {App: "ego lite"},
		"has_herdr":    {App: "herdr.app"},
		"has_no_app":   {App: "NonExistentApp"},
		"has_rel":      {Path: "./existing_dir"},
		"has_home":     {Path: "~/.config"},
		"has_no_path":  {Path: "./missing_dir"},
		"has_token":    {Env: "MY_TOKEN"},
		"has_empty":    {Env: "EMPTY_VAR"},
		"has_unset":    {Env: "UNSET_VAR"},
	}

	facts := Run(rules, Options{
		OS:          "darwin",
		Arch:        "arm64",
		HomeDir:     homeDir,
		ManifestDir: manifestDir,
		AppDirs:     []string{sysApps, userApps},
		LookPath: func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", errors.New("not found")
		},
		LookupEnv: func(k string) (string, bool) {
			switch k {
			case "MY_TOKEN":
				return "abc", true
			case "EMPTY_VAR":
				return "", true
			default:
				return "", false
			}
		},
	})

	if facts["os"] != "darwin" || facts["arch"] != "arm64" {
		t.Fatalf("unexpected os/arch: %v / %v", facts["os"], facts["arch"])
	}

	want := map[string]bool{
		"has_git":     true,
		"has_missing": false,
		"has_egolite": true,
		"has_herdr":   true,
		"has_no_app":  false,
		"has_rel":     true,
		"has_home":    true,
		"has_no_path": false,
		"has_token":   true,
		"has_empty":   false,
		"has_unset":   false,
	}
	for k, w := range want {
		got, ok := facts[k].(bool)
		if !ok || got != w {
			t.Errorf("facts[%q] = %v, want %v", k, facts[k], w)
		}
	}
}

func TestLinuxAppDetection(t *testing.T) {
	tmp := t.TempDir()
	desktopDir := filepath.Join(tmp, "applications")
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	desktopFile := filepath.Join(desktopDir, "custom.desktop")
	if err := os.WriteFile(desktopFile, []byte("[Desktop Entry]\nName=Ego Lite\nExec=egolite\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := Options{
		OS:      "linux",
		Arch:    "amd64",
		HomeDir: tmp,
		AppDirs: []string{desktopDir},
		LookPath: func(name string) (string, error) {
			if name == "herdr" {
				return "/usr/local/bin/herdr", nil
			}
			return "", errors.New("not found")
		},
	}

	if !AppExists("Herdr", opts) {
		t.Error("expected Herdr to be detected via lowercase LookPath on linux")
	}
	if !AppExists("ego lite", opts) {
		t.Error("expected ego lite to be detected via .desktop Name= entry on linux")
	}
	if AppExists("missing-app", opts) {
		t.Error("expected missing-app to be false")
	}
}

func TestExpandPath(t *testing.T) {
	cases := []struct {
		raw, manifestDir, homeDir, want string
	}{
		{"~", "/repo", "/home/u", "/home/u"},
		{"~/.claude/skills", "/repo", "/home/u", "/home/u/.claude/skills"},
		{"./output", "/repo", "/home/u", "/repo/output"},
		{"/abs/path", "/repo", "/home/u", "/abs/path"},
	}
	for _, tc := range cases {
		got := ExpandPath(tc.raw, tc.manifestDir, tc.homeDir)
		if got != tc.want {
			t.Errorf("ExpandPath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
