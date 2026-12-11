package expr

import (
	"reflect"
	"testing"
)

func sampleEnv() map[string]any {
	return map[string]any{
		"os":         "darwin",
		"arch":       "arm64",
		"has_claude": true,
		"has_pi":     false,
		"agents":     []string{"claude-code", "codex"},
		"mode":       "auth",
		"confirm_ok": true,
	}
}

func TestEvalBool_HappyPath(t *testing.T) {
	env := sampleEnv()
	cases := []struct {
		src  string
		want bool
	}{
		{"os == 'darwin' && !has_pi", true},
		{"os == 'linux'", false},
		{"'claude-code' in agents && has_claude", true},
		{"'antigravity' in agents || 'codex' in agents", true},
		{"mode == 'auth' && confirm_ok", true},
	}

	for _, tc := range cases {
		got, err := EvalBool(tc.src, env)
		if err != nil {
			t.Fatalf("EvalBool(%q) unexpected error: %v", tc.src, err)
		}
		if got != tc.want {
			t.Errorf("EvalBool(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestEval_DefaultExpressions(t *testing.T) {
	env := sampleEnv()
	got, err := Eval("has_claude ? ['claude-code'] : []", env)
	if err != nil {
		t.Fatalf("Eval ternary failed: %v", err)
	}
	want := []any{"claude-code"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Eval ternary = %#v, want %#v", got, want)
	}
}

func TestValidateBool_InvalidAndFailureModes(t *testing.T) {
	env := sampleEnv()
	invalid := []struct {
		name string
		src  string
	}{
		{"empty", ""},
		{"syntax_error", "os == 'darwin' &&"},
		{"undefined_var", "nonexistent_flag == true"},
		{"non_bool_return", "os"},
		{"type_mismatch", "has_claude + 1"},
	}

	for _, tc := range invalid {
		if err := ValidateBool(tc.src, env); err == nil {
			t.Errorf("ValidateBool(%s: %q) expected error, got nil", tc.name, tc.src)
		}
	}
}

func TestReferencedVars(t *testing.T) {
	vars, err := ReferencedVars("('antigravity' in agents || 'codex' in agents) && !has_pi && os == 'darwin'")
	if err != nil {
		t.Fatalf("ReferencedVars failed: %v", err)
	}
	want := []string{"agents", "has_pi", "os"}
	if !reflect.DeepEqual(vars, want) {
		t.Errorf("ReferencedVars = %v, want %v", vars, want)
	}

	if _, err := ReferencedVars("a == "); err == nil {
		t.Error("ReferencedVars on invalid syntax expected error, got nil")
	}
}
