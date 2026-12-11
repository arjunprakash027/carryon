package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validFullManifest = `
version: 1
name: resume-curator

detect:
  has_claude:  { cmd: claude }
  has_pi:      { cmd: pi }
  has_herdr:   { app: Herdr }
  has_egolite: { app: "ego lite" }
  has_cfg:     { path: ~/.config/carryon }
  has_token:   { env: CI }

prompts:
  - id: agents
    type: multiselect
    message: "Which coding agents do you use?"
    options: [claude-code, antigravity, codex]
    default: [claude-code]
  - id: confirm_links
    type: confirm
    message: "Link skills?"
    when:
      selected:
        agents: claude-code
    default: true

steps:
  - name: Create workspace folders
    dir:
      paths: [./output, ./job_applications]

  - name: Install Ego Lite
    when:
      os: darwin
      not: [has_egolite]
    pkg:
      macos:
        dmg: "https://cdn.ego.app/ego.dmg"
        app_name: "ego lite.app"

  - name: Install Claude Code
    when:
      selected:
        agents: claude-code
      not: [has_claude]
    pkg:
      macos: { brew: claude-code }
      linux: { npm: "@anthropic-ai/claude-code" }

  - name: Log in to Codex
    when:
      selected:
        agents: codex
    run:
      message: "Complete Codex login, then return here."
      interactive: true
      check: "pi auth check --provider openai"
      cmd: "pi auth login openai"

  - name: Link repo skills
    when:
      all: [confirm_links]
    link:
      source: ./skills
      mode: symlink
      targets:
        - when:
            selected:
              agents: claude-code
          path: ~/.claude/skills
        - when:
            selected:
              agents: [antigravity, codex]
          path: ~/.agents/skills
`

func TestParse_ValidManifest(t *testing.T) {
	m, err := Parse([]byte(validFullManifest))
	if err != nil {
		t.Fatalf("Parse valid manifest failed: %v", err)
	}
	if m.Name != "resume-curator" {
		t.Errorf("Name = %q, want resume-curator", m.Name)
	}
	if len(m.Steps) != 5 {
		t.Errorf("len(Steps) = %d, want 5", len(m.Steps))
	}
}

func TestDiscover_FilenamesAndAmbiguity(t *testing.T) {
	minimal := "version: 1\nname: test\nsteps:\n  - name: d\n    dir: { paths: [./out] }\n"

	dirYML := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirYML, FilenameYML), []byte(minimal), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(dirYML)
	if err != nil {
		t.Fatalf("Discover yml failed: %v", err)
	}
	if filepath.Base(got) != FilenameYML {
		t.Errorf("Discover yml base = %q, want %s", filepath.Base(got), FilenameYML)
	}

	dirYAML := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirYAML, FilenameYAML), []byte(minimal), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = Discover(dirYAML)
	if err != nil {
		t.Fatalf("Discover yaml failed: %v", err)
	}
	if filepath.Base(got) != FilenameYAML {
		t.Errorf("Discover yaml base = %q, want %s", filepath.Base(got), FilenameYAML)
	}

	dirBoth := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirBoth, FilenameYML), []byte(minimal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirBoth, FilenameYAML), []byte(minimal), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(dirBoth); err == nil {
		t.Fatal("Discover with both yml and yaml expected error, got nil")
	}
	if _, err := Discover(filepath.Join(dirBoth, FilenameYML)); err == nil {
		t.Fatal("Discover file path when sibling yaml exists expected error, got nil")
	}

	dirEmpty := t.TempDir()
	if _, err := Discover(dirEmpty); err == nil {
		t.Fatal("Discover empty dir expected error, got nil")
	}
}

func TestParse_InvalidManifests(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "empty",
			yaml:    "   \n",
			wantErr: "empty",
		},
		{
			name: "unknown_top_level_field",
			yaml: "version: 1\nname: bad\nunknown_key: true\nsteps:\n  - name: d\n    dir: { paths: [./x] }\n",
		},
		{
			name: "linux_dmg_mismatch",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: p\n    pkg:\n      linux:\n        dmg: https://example.com/a.dmg\n",
		},
		{
			name: "wrong_version",
			yaml: "version: 2\nname: bad\nsteps:\n  - name: d\n    dir: { paths: [./x] }\n",
		},
		{
			name: "empty_steps",
			yaml: "version: 1\nname: bad\nsteps: []\n",
		},
		{
			name: "empty_pkg",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: p\n    pkg: {}\n",
		},
		{
			name: "empty_run",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: r\n    run: {}\n",
		},
		{
			name: "run_cmd_and_macos",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: r\n    run:\n      cmd: echo hi\n      macos: echo hi\n",
		},
		{
			name: "dmg_missing_app_name",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: p\n    pkg:\n      macos:\n        dmg: https://example.com/a.dmg\n",
		},
		{
			name: "string_when_rejected",
			yaml: "version: 1\nname: bad\ndetect:\n  has_a: { cmd: sh }\nsteps:\n  - name: d\n    when: \"has_a\"\n    dir: { paths: [./x] }\n",
		},
		{
			name: "empty_when_rejected",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: d\n    when: {}\n    dir: { paths: [./x] }\n",
		},
		{
			name: "unknown_fact_in_when",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: d\n    when:\n      all: [not_declared]\n    dir: { paths: [./x] }\n",
		},
		{
			name: "invalid_os_in_when",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: d\n    when:\n      os: macos\n    dir: { paths: [./x] }\n",
		},
		{
			name: "string_expr_default_rejected_for_multiselect",
			yaml: "version: 1\nname: bad\nprompts:\n  - id: agents\n    type: multiselect\n    message: Agents?\n    options: [claude-code]\n    default: \"['claude-code']\"\nsteps:\n  - name: d\n    dir: { paths: [./x] }\n",
		},
		{
			name: "prompt_collides_with_builtin",
			yaml: "version: 1\nname: bad\nprompts:\n  - id: os\n    type: input\n    message: OS?\nsteps:\n  - name: d\n    dir: { paths: [./x] }\n",
		},
		{
			name: "step_two_primitives",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: both\n    dir: { paths: [./x] }\n    run: { cmd: echo hi }\n",
		},
		{
			name: "detect_two_probes",
			yaml: "version: 1\nname: bad\ndetect:\n  x: { cmd: sh, env: PATH }\nsteps:\n  - name: d\n    dir: { paths: [./x] }\n",
		},
		{
			name:    "agent_invalid_harness",
			yaml:    "version: 1\nname: bad\nsteps:\n  - name: a\n    agent:\n      harness: cursor\n      prompt: hi\n",
			wantErr: "unsupported harness",
		},
		{
			name:    "agent_missing_harness",
			yaml:    "version: 1\nname: bad\nsteps:\n  - name: a\n    agent:\n      prompt: hi\n",
			wantErr: "harness: required",
		},
		{
			name:    "agent_both_prompt_and_prompt_file",
			yaml:    "version: 1\nname: bad\nsteps:\n  - name: a\n    agent:\n      harness: claude\n      prompt: hi\n      prompt_file: ./p.md\n",
			wantErr: "mutually exclusive",
		},
		{
			name:    "agent_neither_prompt_nor_prompt_file",
			yaml:    "version: 1\nname: bad\nsteps:\n  - name: a\n    agent:\n      harness: pi\n",
			wantErr: "exactly one of prompt or prompt_file",
		},
		{
			name: "agent_rejects_unknown_check_field",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: a\n    agent:\n      harness: pi\n      prompt: hi\n      check: true\n",
		},
		{
			name: "agent_rejects_unknown_wait_field",
			yaml: "version: 1\nname: bad\nsteps:\n  - name: a\n    agent:\n      harness: pi\n      prompt: hi\n      wait: true\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("Parse(%s) expected error, got nil", tc.name)
			}
			if tc.wantErr != "" && !strings.Contains(strings.ToLower(err.Error()), tc.wantErr) {
				t.Errorf("Parse(%s) error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestParse_ValidAgentSteps(t *testing.T) {
	yml := `
version: 1
name: agent-demo
steps:
  - name: Claude inline
    agent:
      harness: claude
      cwd: .
      prompt: "Verify setup"
  - name: Codex file
    agent:
      harness: codex
      model: gpt-5.3-codex
      prompt_file: ./prompt.md
  - name: Pi inline
    agent:
      harness: pi
      prompt: "Hello"
  - name: Agy inline
    agent:
      harness: agy
      prompt: "Hello"
`
	m, err := Parse([]byte(yml))
	if err != nil {
		t.Fatalf("Parse valid agent manifest failed: %v", err)
	}
	if len(m.Steps) != 4 {
		t.Fatalf("len(Steps) = %d, want 4", len(m.Steps))
	}
	if m.Steps[1].Agent == nil || m.Steps[1].Agent.Harness != "codex" || m.Steps[1].Agent.PromptFile != "./prompt.md" || m.Steps[1].Agent.Model != "gpt-5.3-codex" {
		t.Errorf("unexpected codex agent step: %+v", m.Steps[1].Agent)
	}
}

func TestJSONSchema(t *testing.T) {
	raw, err := JSONSchema()
	if err != nil {
		t.Fatalf("JSONSchema failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("JSONSchema output is not valid JSON: %v", err)
	}
	if _, ok := doc["$schema"]; !ok {
		t.Error("JSONSchema missing $schema")
	}
	props, ok := doc["properties"].(map[string]any)
	if !ok {
		t.Fatal("JSONSchema missing properties map")
	}
	for _, field := range []string{"version", "name", "detect", "prompts", "steps"} {
		if _, exists := props[field]; !exists {
			t.Errorf("JSONSchema properties missing %q", field)
		}
	}
	rawStr := string(raw)
	for _, key := range []string{"agent", "prompt_file", "harness", "one_of", "all", "any", "not"} {
		if !strings.Contains(rawStr, `"`+key+`"`) {
			t.Errorf("JSONSchema missing key %q", key)
		}
	}
}
