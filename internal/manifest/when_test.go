package manifest

import (
	"reflect"
	"testing"
)

func TestWhen_Eval(t *testing.T) {
	env := map[string]any{
		"os":        "darwin",
		"has_a":     true,
		"has_b":     false,
		"has_c":     true,
		"agents":    []string{"claude-code", "codex"},
		"editor":    "nvim",
		"confirmed": true,
		"note":      "hello",
	}

	cases := []struct {
		name string
		when *When
		want bool
	}{
		{
			name: "nil_when_is_true",
			when: nil,
			want: true,
		},
		{
			name: "os_single_match",
			when: &When{OS: StringOrSlice{"darwin"}},
			want: true,
		},
		{
			name: "os_single_mismatch",
			when: &When{OS: StringOrSlice{"windows"}},
			want: false,
		},
		{
			name: "os_list_match",
			when: &When{OS: StringOrSlice{"linux", "darwin"}},
			want: true,
		},
		{
			name: "all_true",
			when: &When{All: []string{"has_a", "has_c"}},
			want: true,
		},
		{
			name: "all_false",
			when: &When{All: []string{"has_a", "has_b"}},
			want: false,
		},
		{
			name: "any_true",
			when: &When{Any: []string{"has_b", "has_a"}},
			want: true,
		},
		{
			name: "any_false",
			when: &When{Any: []string{"has_b"}},
			want: false,
		},
		{
			name: "one_of_zero_true",
			when: &When{OneOf: []string{"has_b"}},
			want: false,
		},
		{
			name: "one_of_exactly_one_true",
			when: &When{OneOf: []string{"has_a", "has_b"}},
			want: true,
		},
		{
			name: "one_of_two_true_is_false",
			when: &When{OneOf: []string{"has_a", "has_c"}},
			want: false,
		},
		{
			name: "not_all_false_is_true",
			when: &When{Not: []string{"has_b"}},
			want: true,
		},
		{
			name: "not_one_true_is_false",
			when: &When{Not: []string{"has_b", "has_a"}},
			want: false,
		},
		{
			name: "selected_multiselect_single_match",
			when: &When{Selected: map[string]MatchValue{"agents": MatchString("claude-code")}},
			want: true,
		},
		{
			name: "selected_multiselect_list_match_any",
			when: &When{Selected: map[string]MatchValue{"agents": MatchStrings("antigravity", "codex")}},
			want: true,
		},
		{
			name: "selected_multiselect_mismatch",
			when: &When{Selected: map[string]MatchValue{"agents": MatchString("antigravity")}},
			want: false,
		},
		{
			name: "selected_select_match",
			when: &When{Selected: map[string]MatchValue{"editor": MatchString("nvim")}},
			want: true,
		},
		{
			name: "selected_select_list_match",
			when: &When{Selected: map[string]MatchValue{"editor": MatchStrings("vscode", "nvim")}},
			want: true,
		},
		{
			name: "selected_confirm_match",
			when: &When{Selected: map[string]MatchValue{"confirmed": MatchBool(true)}},
			want: true,
		},
		{
			name: "selected_confirm_mismatch",
			when: &When{Selected: map[string]MatchValue{"confirmed": MatchBool(false)}},
			want: false,
		},
		{
			name: "selected_input_match",
			when: &When{Selected: map[string]MatchValue{"note": MatchString("hello")}},
			want: true,
		},
		{
			name: "combined_clauses_all_true",
			when: &When{
				OS:       StringOrSlice{"darwin"},
				All:      []string{"has_a"},
				Any:      []string{"has_b", "has_c"},
				OneOf:    []string{"has_a", "has_b"},
				Not:      []string{"has_b"},
				Selected: map[string]MatchValue{"agents": MatchString("claude-code")},
			},
			want: true,
		},
		{
			name: "combined_clauses_one_false",
			when: &When{
				OS:    StringOrSlice{"darwin"},
				All:   []string{"has_a"},
				OneOf: []string{"has_a", "has_c"},
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.when.Eval(env)
			if err != nil {
				t.Fatalf("Eval() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("Eval() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWhen_EvalErrors(t *testing.T) {
	cases := []struct {
		name string
		when *When
		env  map[string]any
	}{
		{
			name: "missing_os",
			when: &When{OS: StringOrSlice{"darwin"}},
			env:  map[string]any{},
		},
		{
			name: "unknown_fact",
			when: &When{All: []string{"missing"}},
			env:  map[string]any{},
		},
		{
			name: "non_bool_fact",
			when: &When{Not: []string{"editor"}},
			env:  map[string]any{"editor": "nvim"},
		},
		{
			name: "unknown_selected_prompt",
			when: &When{Selected: map[string]MatchValue{"missing": MatchString("a")}},
			env:  map[string]any{},
		},
		{
			name: "selected_type_mismatch",
			when: &When{Selected: map[string]MatchValue{"confirmed": MatchBool(true)}},
			env:  map[string]any{"confirmed": "yes"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.when.Eval(tc.env); err == nil {
				t.Fatalf("Eval(%s) expected error, got nil", tc.name)
			}
		})
	}
}

func TestWhen_UnansweredPrompts(t *testing.T) {
	w := &When{
		All:      []string{"has_a", "confirm_b"},
		Selected: map[string]MatchValue{"agents": MatchString("claude-code")},
	}
	unanswered := map[string]struct{}{
		"agents":    {},
		"confirm_b": {},
		"unused":    {},
	}
	got := w.UnansweredPrompts(unanswered)
	want := []string{"agents", "confirm_b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("UnansweredPrompts() = %v, want %v", got, want)
	}
}
