package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"
)

var validOSNames = []string{"darwin", "linux", "windows"}

// StringOrSlice accepts a single YAML string or a YAML sequence of strings.
type StringOrSlice []string

// UnmarshalYAML decodes a YAML scalar string or string sequence.
func (s *StringOrSlice) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		if value.Tag != "!!str" {
			return fmt.Errorf("expected string or list of strings (got %s)", value.Tag)
		}
		var single string
		if err := value.Decode(&single); err != nil {
			return err
		}
		*s = StringOrSlice{single}
		return nil
	case yaml.SequenceNode:
		list := make([]string, 0, len(value.Content))
		for _, item := range value.Content {
			if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
				return fmt.Errorf("expected string element (got %s)", item.Tag)
			}
			var str string
			if err := item.Decode(&str); err != nil {
				return err
			}
			list = append(list, str)
		}
		*s = StringOrSlice(list)
		return nil
	default:
		return errors.New("expected string or list of strings")
	}
}

// JSONSchema returns the JSON Schema for StringOrSlice.
func (StringOrSlice) JSONSchema() *jsonschema.Schema {
	one := uint64(1)
	return &jsonschema.Schema{
		OneOf: []*jsonschema.Schema{
			{Type: "string", MinLength: &one},
			{
				Type:     "array",
				MinItems: &one,
				Items:    &jsonschema.Schema{Type: "string", MinLength: &one},
			},
		},
	}
}

// MatchValue represents a prompt value matcher in a `selected:` condition.
type MatchValue struct {
	IsBool bool
	Bool   bool
	Values []string
}

// MatchString constructs a MatchValue matching a single string.
func MatchString(s string) MatchValue {
	return MatchValue{Values: []string{s}}
}

// MatchStrings constructs a MatchValue matching any of the provided strings.
func MatchStrings(vals ...string) MatchValue {
	return MatchValue{Values: append([]string(nil), vals...)}
}

// MatchBool constructs a MatchValue matching a boolean value.
func MatchBool(b bool) MatchValue {
	return MatchValue{IsBool: true, Bool: b}
}

// UnmarshalYAML decodes a YAML boolean, string, or sequence of strings.
func (m *MatchValue) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		switch value.Tag {
		case "!!bool":
			var b bool
			if err := value.Decode(&b); err != nil {
				return err
			}
			*m = MatchValue{IsBool: true, Bool: b}
			return nil
		case "!!str":
			var s string
			if err := value.Decode(&s); err != nil {
				return err
			}
			*m = MatchValue{Values: []string{s}}
			return nil
		default:
			return fmt.Errorf("selected matcher must be a string, boolean, or list of strings (got %s)", value.Tag)
		}
	case yaml.SequenceNode:
		list := make([]string, 0, len(value.Content))
		for _, item := range value.Content {
			if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
				return fmt.Errorf("selected list elements must be strings (got %s)", item.Tag)
			}
			var s string
			if err := item.Decode(&s); err != nil {
				return err
			}
			list = append(list, s)
		}
		*m = MatchValue{Values: list}
		return nil
	default:
		return errors.New("selected matcher must be a string, boolean, or list of strings")
	}
}

// MarshalJSON encodes MatchValue as a JSON boolean, string, or string array.
func (m MatchValue) MarshalJSON() ([]byte, error) {
	if m.IsBool {
		return json.Marshal(m.Bool)
	}
	if len(m.Values) == 1 {
		return json.Marshal(m.Values[0])
	}
	return json.Marshal(m.Values)
}

// JSONSchema returns the JSON Schema for MatchValue.
func (MatchValue) JSONSchema() *jsonschema.Schema {
	one := uint64(1)
	return &jsonschema.Schema{
		OneOf: []*jsonschema.Schema{
			{Type: "string"},
			{Type: "boolean"},
			{
				Type:     "array",
				MinItems: &one,
				Items:    &jsonschema.Schema{Type: "string"},
			},
		},
	}
}

// When defines a structured boolean condition. Multiple fields are ANDed together.
type When struct {
	OS       StringOrSlice         `yaml:"os,omitempty" json:"os,omitempty"`
	All      []string              `yaml:"all,omitempty" json:"all,omitempty"`
	Any      []string              `yaml:"any,omitempty" json:"any,omitempty"`
	OneOf    []string              `yaml:"one_of,omitempty" json:"one_of,omitempty"`
	Not      []string              `yaml:"not,omitempty" json:"not,omitempty"`
	Selected map[string]MatchValue `yaml:"selected,omitempty" json:"selected,omitempty"`
}

// IsEmpty reports whether no condition fields are set.
func (w *When) IsEmpty() bool {
	return w == nil || (len(w.OS) == 0 && len(w.All) == 0 && len(w.Any) == 0 && len(w.OneOf) == 0 && len(w.Not) == 0 && len(w.Selected) == 0)
}

// UnansweredPrompts returns sorted prompt IDs referenced by w that appear in unanswered.
func (w *When) UnansweredPrompts(unanswered map[string]struct{}) []string {
	if w == nil || len(unanswered) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	for _, list := range [][]string{w.All, w.Any, w.OneOf, w.Not} {
		for _, k := range list {
			if _, ok := unanswered[k]; ok {
				seen[k] = struct{}{}
			}
		}
	}
	for k := range w.Selected {
		if _, ok := unanswered[k]; ok {
			seen[k] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Eval evaluates the structured condition against env (detect facts + prompt answers + built-ins).
func (w *When) Eval(env map[string]any) (bool, error) {
	if w == nil {
		return true, nil
	}

	if len(w.OS) > 0 {
		osVal, ok := env["os"].(string)
		if !ok {
			return false, fmt.Errorf("missing or non-string built-in fact 'os'")
		}
		if !slices.Contains(w.OS, osVal) {
			return false, nil
		}
	}

	for _, key := range w.All {
		b, err := lookupBoolFact(env, key)
		if err != nil {
			return false, fmt.Errorf("all[%q]: %w", key, err)
		}
		if !b {
			return false, nil
		}
	}

	if len(w.Any) > 0 {
		matched := false
		for _, key := range w.Any {
			b, err := lookupBoolFact(env, key)
			if err != nil {
				return false, fmt.Errorf("any[%q]: %w", key, err)
			}
			if b {
				matched = true
			}
		}
		if !matched {
			return false, nil
		}
	}

	if len(w.OneOf) > 0 {
		trueCount := 0
		for _, key := range w.OneOf {
			b, err := lookupBoolFact(env, key)
			if err != nil {
				return false, fmt.Errorf("one_of[%q]: %w", key, err)
			}
			if b {
				trueCount++
			}
		}
		if trueCount != 1 {
			return false, nil
		}
	}

	for _, key := range w.Not {
		b, err := lookupBoolFact(env, key)
		if err != nil {
			return false, fmt.Errorf("not[%q]: %w", key, err)
		}
		if b {
			return false, nil
		}
	}

	if len(w.Selected) > 0 {
		keys := make([]string, 0, len(w.Selected))
		for k := range w.Selected {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, promptID := range keys {
			want := w.Selected[promptID]
			actual, ok := env[promptID]
			if !ok {
				return false, fmt.Errorf("selected[%q]: unknown prompt", promptID)
			}
			matched, err := matchSelected(actual, want)
			if err != nil {
				return false, fmt.Errorf("selected[%q]: %w", promptID, err)
			}
			if !matched {
				return false, nil
			}
		}
	}

	return true, nil
}

func lookupBoolFact(env map[string]any, key string) (bool, error) {
	raw, ok := env[key]
	if !ok {
		return false, fmt.Errorf("unknown fact %q", key)
	}
	b, ok := raw.(bool)
	if !ok {
		return false, fmt.Errorf("fact %q is %T, want bool", key, raw)
	}
	return b, nil
}

func matchSelected(actual any, want MatchValue) (bool, error) {
	if want.IsBool {
		b, ok := actual.(bool)
		if !ok {
			return false, fmt.Errorf("expected bool answer, got %T", actual)
		}
		return b == want.Bool, nil
	}

	switch v := actual.(type) {
	case string:
		return slices.Contains(want.Values, v), nil
	case []string:
		for _, item := range v {
			if slices.Contains(want.Values, item) {
				return true, nil
			}
		}
		return false, nil
	case []any:
		for _, rawItem := range v {
			s, ok := rawItem.(string)
			if !ok {
				return false, fmt.Errorf("expected string element in answer list, got %T", rawItem)
			}
			if slices.Contains(want.Values, s) {
				return true, nil
			}
		}
		return false, nil
	default:
		return false, fmt.Errorf("expected string or []string answer, got %T", actual)
	}
}

func validateWhen(prefix string, w *When, boolFacts map[string]struct{}, prompts map[string]Prompt) []error {
	if w == nil {
		return nil
	}
	var errs []error
	if w.IsEmpty() {
		return []error{fmt.Errorf("%s: at least one condition (os, all, any, one_of, not, selected) must be set", prefix)}
	}

	for i, osName := range w.OS {
		if !slices.Contains(validOSNames, osName) {
			errs = append(errs, fmt.Errorf("%s.os[%d]: unsupported OS %q (allowed: %s)", prefix, i, osName, strings.Join(validOSNames, ", ")))
		}
	}

	checkBoolList := func(field string, keys []string) {
		for i, k := range keys {
			if _, ok := boolFacts[k]; !ok {
				errs = append(errs, fmt.Errorf("%s.%s[%d]: unknown or non-boolean fact %q", prefix, field, i, k))
			}
		}
	}
	checkBoolList("all", w.All)
	checkBoolList("any", w.Any)
	checkBoolList("one_of", w.OneOf)
	checkBoolList("not", w.Not)

	if len(w.Selected) > 0 {
		keys := make([]string, 0, len(w.Selected))
		for k := range w.Selected {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, promptID := range keys {
			want := w.Selected[promptID]
			p, ok := prompts[promptID]
			if !ok {
				errs = append(errs, fmt.Errorf("%s.selected.%s: unknown prompt %q", prefix, promptID, promptID))
				continue
			}
			switch p.Type {
			case "confirm":
				if !want.IsBool {
					errs = append(errs, fmt.Errorf("%s.selected.%s: confirm prompt requires a boolean value", prefix, promptID))
				}
			case "select", "multiselect":
				if want.IsBool || len(want.Values) == 0 {
					errs = append(errs, fmt.Errorf("%s.selected.%s: %s prompt requires a string or non-empty list of strings", prefix, promptID, p.Type))
					continue
				}
				for _, val := range want.Values {
					if !slices.Contains(p.Options, val) {
						errs = append(errs, fmt.Errorf("%s.selected.%s: unknown option %q (allowed: %v)", prefix, promptID, val, p.Options))
					}
				}
			case "input":
				if want.IsBool || len(want.Values) == 0 {
					errs = append(errs, fmt.Errorf("%s.selected.%s: input prompt requires a string or non-empty list of strings", prefix, promptID))
				}
			}
		}
	}

	return errs
}
