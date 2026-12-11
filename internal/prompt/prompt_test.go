package prompt

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

func TestResolveNonInteractiveAnswers(t *testing.T) {
	prompts := []manifest.Prompt{
		{
			ID:      "agents",
			Type:    "multiselect",
			Message: "Agents?",
			Options: []string{"claude-code", "antigravity", "codex"},
			Default: []string{"claude-code"},
		},
		{
			ID:      "editor",
			Type:    "select",
			Message: "Editor?",
			Options: []string{"nvim", "vscode"},
		},
		{
			ID:      "install_extras",
			Type:    "confirm",
			Message: "Extras?",
			Default: true,
		},
		{
			ID:      "extra_note",
			Type:    "input",
			Message: "Note?",
			When:    &manifest.When{All: []string{"install_extras"}},
		},
	}

	facts := map[string]any{"os": "darwin", "arch": "arm64", "has_claude": true}
	got, err := Resolve(prompts, facts, nil, Options{
		NonInteractive: true,
		Answers: map[string]any{
			"agents":     []any{"claude-code", "codex"},
			"editor":     "nvim",
			"extra_note": "hello",
		},
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	want := map[string]any{
		"agents":         []string{"claude-code", "codex"},
		"editor":         "nvim",
		"install_extras": true,
		"extra_note":     "hello",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestResolveValidationFailures(t *testing.T) {
	prompts := []manifest.Prompt{
		{ID: "editor", Type: "select", Message: "Editor?", Options: []string{"nvim", "vscode"}},
	}
	facts := map[string]any{"os": "linux", "arch": "amd64"}

	if _, err := Resolve(prompts, facts, nil, Options{
		NonInteractive: true,
		Answers:        map[string]any{},
	}); err == nil {
		t.Fatal("expected error for missing required answer with no default")
	}

	if _, err := Resolve(prompts, facts, nil, Options{
		NonInteractive: true,
		Answers:        map[string]any{"editor": "emacs"},
	}); err == nil {
		t.Fatal("expected error for invalid option")
	}

	if _, err := Resolve(prompts, facts, nil, Options{
		NonInteractive: true,
		Answers:        map[string]any{"editor": 42},
	}); err == nil {
		t.Fatal("expected error for wrong type")
	}
}

func TestResolveSavedAndReconfigure(t *testing.T) {
	prompts := []manifest.Prompt{
		{ID: "editor", Type: "select", Message: "Editor?", Options: []string{"nvim", "vscode"}},
	}
	facts := map[string]any{"os": "linux", "arch": "amd64"}
	saved := map[string]any{"editor": "nvim"}

	asked := false
	askFn := func(p manifest.Prompt, def any) (any, error) {
		asked = true
		return "vscode", nil
	}

	got, err := Resolve(prompts, facts, saved, Options{Ask: askFn})
	if err != nil {
		t.Fatalf("Resolve saved: %v", err)
	}
	if asked {
		t.Fatal("expected saved answer to be reused without asking")
	}
	if got["editor"] != "nvim" {
		t.Fatalf("got %v, want nvim", got["editor"])
	}

	got2, err := Resolve(prompts, facts, saved, Options{Reconfigure: true, Ask: askFn})
	if err != nil {
		t.Fatalf("Resolve reconfigure: %v", err)
	}
	if !asked {
		t.Fatal("expected reconfigure to invoke ask function")
	}
	if got2["editor"] != "vscode" {
		t.Fatalf("got %v, want vscode", got2["editor"])
	}
}

func TestLoadAnswersFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "answers.json")
	if err := os.WriteFile(good, []byte(`{"agents":["claude-code"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadAnswersFile(good)
	if err != nil {
		t.Fatalf("LoadAnswersFile: %v", err)
	}
	if _, ok := got["agents"]; !ok {
		t.Fatalf("expected agents key, got %v", got)
	}

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{invalid`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAnswersFile(bad); err == nil {
		t.Fatal("expected error for invalid JSON answers file")
	}
}
