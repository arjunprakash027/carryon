package expr

import (
	"fmt"
	"sort"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
)

// BuiltinVars lists built-in facts always present in expression environments.
var BuiltinVars = []string{"os", "arch"}

type identVisitor struct {
	seen map[string]struct{}
}

func (v *identVisitor) Visit(node *ast.Node) {
	if id, ok := (*node).(*ast.IdentifierNode); ok {
		v.seen[id.Value] = struct{}{}
	}
}

// ReferencedVars returns the sorted, deduplicated top-level identifiers referenced by source.
func ReferencedVars(source string) ([]string, error) {
	tree, err := parser.Parse(source)
	if err != nil {
		return nil, fmt.Errorf("parse expression %q: %w", source, err)
	}
	v := &identVisitor{seen: make(map[string]struct{})}
	ast.Walk(&tree.Node, v)

	vars := make([]string, 0, len(v.seen))
	for name := range v.seen {
		vars = append(vars, name)
	}
	sort.Strings(vars)
	return vars, nil
}

// ValidateBool checks that source compiles against env and evaluates to a bool.
func ValidateBool(source string, env map[string]any) error {
	if _, err := expr.Compile(source, expr.Env(env), expr.AsBool()); err != nil {
		return fmt.Errorf("invalid boolean expression %q: %w", source, err)
	}
	return nil
}

// ValidateExpr checks that source compiles against env.
func ValidateExpr(source string, env map[string]any) error {
	if _, err := expr.Compile(source, expr.Env(env)); err != nil {
		return fmt.Errorf("invalid expression %q: %w", source, err)
	}
	return nil
}

// EvalBool compiles and evaluates source as a boolean expression against env.
func EvalBool(source string, env map[string]any) (bool, error) {
	program, err := expr.Compile(source, expr.Env(env), expr.AsBool())
	if err != nil {
		return false, fmt.Errorf("compile boolean expression %q: %w", source, err)
	}
	out, err := expr.Run(program, env)
	if err != nil {
		return false, fmt.Errorf("evaluate boolean expression %q: %w", source, err)
	}
	b, ok := out.(bool)
	if !ok {
		return false, fmt.Errorf("expression %q returned %T, want bool", source, out)
	}
	return b, nil
}

// Eval compiles and evaluates source against env.
func Eval(source string, env map[string]any) (any, error) {
	program, err := expr.Compile(source, expr.Env(env))
	if err != nil {
		return nil, fmt.Errorf("compile expression %q: %w", source, err)
	}
	out, err := expr.Run(program, env)
	if err != nil {
		return nil, fmt.Errorf("evaluate expression %q: %w", source, err)
	}
	return out, nil
}
