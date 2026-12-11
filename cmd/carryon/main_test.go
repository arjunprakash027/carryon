package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI_VersionAndSchema(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"version"}, &out, &errBuf); code != 0 {
		t.Fatalf("version exit = %d, stderr = %s", code, errBuf.String())
	}
	if !strings.HasPrefix(out.String(), "carryon ") {
		t.Errorf("version output = %q, want prefix 'carryon '", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"schema"}, &out, &errBuf); code != 0 {
		t.Fatalf("schema exit = %d, stderr = %s", code, errBuf.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("schema output invalid JSON: %v", err)
	}
	if _, ok := doc["$schema"]; !ok {
		t.Error("schema output missing $schema")
	}
}

func TestCLI_Validate(t *testing.T) {
	dir := t.TempDir()
	validPath := filepath.Join(dir, "carryon.yml")
	if err := os.WriteFile(validPath, []byte("version: 1\nname: ok\nsteps:\n  - name: d\n    dir: { paths: [./out] }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"validate", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("validate valid exit = %d, stderr = %s", code, errBuf.String())
	}

	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "carryon.yml"), []byte("version: 1\nname: bad\nextra: 1\nsteps: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"validate", badDir}, &out, &errBuf); code == 0 {
		t.Fatal("validate invalid exit = 0, want non-zero")
	}
}

func TestCLI_CheckJSONAndApplyAnswers(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)

	if err := os.MkdirAll(filepath.Join(repo, "skills", "s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestYAML := `version: 1
name: cli-e2e
prompts:
  - id: agents
    type: multiselect
    message: "Agents?"
    options: [claude-code, codex]
steps:
  - name: Make dirs
    dir:
      paths: [./output]
  - name: Link skills
    link:
      source: ./skills
      targets:
        - when:
            selected:
              agents: claude-code
          path: ~/.claude/skills
`
	if err := os.WriteFile(filepath.Join(repo, "carryon.yml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	answersFile := filepath.Join(tmp, "answers.json")
	if err := os.WriteFile(answersFile, []byte(`{"agents":["claude-code"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"check", "--json", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("check --json exit = %d, stderr = %s", code, errBuf.String())
	}
	var checkDoc struct {
		Name  string `json:"name"`
		Steps []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(out.Bytes(), &checkDoc); err != nil {
		t.Fatalf("invalid check JSON: %v\n%s", err, out.String())
	}
	if checkDoc.Name != "cli-e2e" || len(checkDoc.Steps) != 2 || checkDoc.Steps[1].Status != "unknown" {
		t.Fatalf("unexpected check JSON: %+v", checkDoc)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--answers", answersFile, repo}, &out, &errBuf); code != 0 {
		t.Fatalf("apply --answers exit = %d, stderr = %s", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, "output")); err != nil {
		t.Fatalf("expected ./output dir: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "s1")); err != nil {
		t.Fatalf("expected skill symlink: %v", err)
	}
}
