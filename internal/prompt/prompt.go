package prompt

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/arjunprakash027/carryon/internal/expr"
	"github.com/arjunprakash027/carryon/internal/manifest"
	"github.com/charmbracelet/huh"
)

// AskFunc collects a single prompt answer interactively.
type AskFunc func(p manifest.Prompt, def any) (any, error)

// Options configures prompt resolution.
type Options struct {
	Answers        map[string]any
	NonInteractive bool
	Reconfigure    bool
	Ask            AskFunc
}

// LoadAnswersFile parses a JSON file of prompt answers for --answers mode.
func LoadAnswersFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read answers file %q: %w", path, err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse answers file %q: %w", path, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("answers file %q must contain a JSON object", path)
	}
	return raw, nil
}

// Resolve evaluates prompt conditions and collects answers from --answers, saved state, or huh TUI.
func Resolve(prompts []manifest.Prompt, facts map[string]any, saved map[string]any, opts Options) (map[string]any, error) {
	ask := opts.Ask
	if ask == nil {
		ask = askHuh
	}

	env := make(map[string]any, len(facts)+len(prompts))
	for k, v := range facts {
		env[k] = v
	}

	resolved := make(map[string]any, len(prompts))
	for _, p := range prompts {
		if p.When != "" {
			ok, err := expr.EvalBool(p.When, env)
			if err != nil {
				return nil, fmt.Errorf("prompt %q when: %w", p.ID, err)
			}
			if !ok {
				env[p.ID] = zeroValue(p.Type)
				continue
			}
		}

		var defVal any
		hasDef := false
		if p.Default != "" {
			rawDef, err := expr.Eval(p.Default, env)
			if err != nil {
				return nil, fmt.Errorf("prompt %q default: %w", p.ID, err)
			}
			coerced, err := coerceAnswer(p, rawDef)
			if err != nil {
				return nil, fmt.Errorf("prompt %q default: %w", p.ID, err)
			}
			defVal = coerced
			hasDef = true
		}

		var val any
		switch {
		case opts.NonInteractive:
			raw, ok := opts.Answers[p.ID]
			if ok {
				coerced, err := coerceAnswer(p, raw)
				if err != nil {
					return nil, fmt.Errorf("answers[%q]: %w", p.ID, err)
				}
				val = coerced
			} else if hasDef {
				val = defVal
			} else {
				return nil, fmt.Errorf("missing required answer for prompt %q in --answers file", p.ID)
			}
		case !opts.Reconfigure && saved != nil:
			if raw, ok := saved[p.ID]; ok {
				coerced, err := coerceAnswer(p, raw)
				if err == nil {
					val = coerced
					break
				}
			}
			ans, err := ask(p, defVal)
			if err != nil {
				return nil, fmt.Errorf("prompt %q: %w", p.ID, err)
			}
			coerced, err := coerceAnswer(p, ans)
			if err != nil {
				return nil, fmt.Errorf("prompt %q: %w", p.ID, err)
			}
			val = coerced
		default:
			ans, err := ask(p, defVal)
			if err != nil {
				return nil, fmt.Errorf("prompt %q: %w", p.ID, err)
			}
			coerced, err := coerceAnswer(p, ans)
			if err != nil {
				return nil, fmt.Errorf("prompt %q: %w", p.ID, err)
			}
			val = coerced
		}

		resolved[p.ID] = val
		env[p.ID] = val
	}

	return resolved, nil
}

func zeroValue(promptType string) any {
	switch promptType {
	case "multiselect":
		return []string{}
	case "confirm":
		return false
	default:
		return ""
	}
}

func coerceAnswer(p manifest.Prompt, raw any) (any, error) {
	switch p.Type {
	case "select":
		s, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("expected string for select, got %T", raw)
		}
		if !slices.Contains(p.Options, s) {
			return nil, fmt.Errorf("invalid option %q (allowed: %v)", s, p.Options)
		}
		return s, nil

	case "multiselect":
		var out []string
		switch v := raw.(type) {
		case []string:
			out = append([]string(nil), v...)
		case []any:
			out = make([]string, 0, len(v))
			for _, item := range v {
				s, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("expected string element in multiselect, got %T", item)
				}
				out = append(out, s)
			}
		default:
			return nil, fmt.Errorf("expected []string for multiselect, got %T", raw)
		}
		for _, s := range out {
			if !slices.Contains(p.Options, s) {
				return nil, fmt.Errorf("invalid option %q (allowed: %v)", s, p.Options)
			}
		}
		return out, nil

	case "confirm":
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("expected bool for confirm, got %T", raw)
		}
		return b, nil

	case "input":
		s, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("expected string for input, got %T", raw)
		}
		return s, nil

	default:
		return nil, fmt.Errorf("unsupported prompt type %q", p.Type)
	}
}

func askHuh(p manifest.Prompt, def any) (any, error) {
	switch p.Type {
	case "select":
		val := p.Options[0]
		if s, ok := def.(string); ok && s != "" {
			val = s
		}
		field := huh.NewSelect[string]().
			Title(p.Message).
			Options(huh.NewOptions(p.Options...)...).
			Value(&val)
		if err := huh.NewForm(huh.NewGroup(field)).Run(); err != nil {
			return nil, err
		}
		return val, nil

	case "multiselect":
		var vals []string
		if d, ok := def.([]string); ok {
			vals = append([]string(nil), d...)
		}
		field := huh.NewMultiSelect[string]().
			Title(p.Message).
			Options(huh.NewOptions(p.Options...)...).
			Value(&vals)
		if err := huh.NewForm(huh.NewGroup(field)).Run(); err != nil {
			return nil, err
		}
		if vals == nil {
			vals = []string{}
		}
		return vals, nil

	case "confirm":
		val := false
		if b, ok := def.(bool); ok {
			val = b
		}
		field := huh.NewConfirm().
			Title(p.Message).
			Value(&val)
		if err := huh.NewForm(huh.NewGroup(field)).Run(); err != nil {
			return nil, err
		}
		return val, nil

	case "input":
		val := ""
		if s, ok := def.(string); ok {
			val = s
		}
		field := huh.NewInput().
			Title(p.Message).
			Value(&val)
		if err := huh.NewForm(huh.NewGroup(field)).Run(); err != nil {
			return nil, err
		}
		return val, nil

	default:
		return nil, fmt.Errorf("unsupported prompt type %q", p.Type)
	}
}
