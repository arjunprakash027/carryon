package state

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()

	answers, exists, err := Load(dir)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if exists || answers != nil {
		t.Fatalf("expected (nil, false), got (%v, %v)", answers, exists)
	}

	want := map[string]any{
		"agents":  []string{"claude-code", "codex"},
		"editor":  "nvim",
		"install": true,
	}
	if err := Save(dir, want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, exists, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !exists {
		t.Fatal("expected exists=true")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}

	updated := map[string]any{"agents": []string{"antigravity"}}
	if err := Save(dir, updated); err != nil {
		t.Fatalf("Save overwrite: %v", err)
	}
	got2, _, err := Load(dir)
	if err != nil {
		t.Fatalf("Load overwrite: %v", err)
	}
	if !reflect.DeepEqual(got2, updated) {
		t.Fatalf("got %#v, want %#v", got2, updated)
	}
}

func TestLoadCorruptStateFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err == nil {
		t.Fatal("expected error for corrupt JSON state file")
	}
}

func TestLoadInvalidVersionFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte(`{"version":99,"answers":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err == nil {
		t.Fatal("expected error for unsupported state version")
	}
}

func TestNeedsGitIgnoreWarning(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !NeedsGitIgnoreWarning(repo) {
		t.Fatal("expected warning when .carryon.state is not in .gitignore")
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".carryon.state\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if NeedsGitIgnoreWarning(repo) {
		t.Fatal("expected no warning once .carryon.state is in .gitignore")
	}
}
