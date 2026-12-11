package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"

	"github.com/arjunprakash027/carryon/internal/detect"
	"github.com/arjunprakash027/carryon/internal/expr"
	"github.com/arjunprakash027/carryon/internal/manifest"
	"github.com/arjunprakash027/carryon/internal/prompt"
	"github.com/arjunprakash027/carryon/internal/state"
	"github.com/arjunprakash027/carryon/internal/steps"
)

// Options configures Check and Apply execution.
type Options struct {
	OS             string
	Arch           string
	HomeDir        string
	AppDirs        []string
	LookPath       func(string) (string, error)
	LookupEnv      func(string) (string, bool)
	Runner         steps.CommandRunner
	Answers        map[string]any
	NonInteractive bool
	Reconfigure    bool
	Ask            prompt.AskFunc
	Stdin          io.Reader
	Stdout         io.Writer
	Stderr         io.Writer
}

func (o Options) withDefaults() Options {
	if o.OS == "" {
		o.OS = runtime.GOOS
	}
	if o.Arch == "" {
		o.Arch = runtime.GOARCH
	}
	if o.HomeDir == "" {
		if h := os.Getenv("HOME"); h != "" {
			o.HomeDir = h
		} else if h, err := os.UserHomeDir(); err == nil {
			o.HomeDir = h
		}
	}
	if o.Runner == nil {
		o.Runner = steps.ExecRunner{}
	}
	if o.Stdin == nil {
		o.Stdin = os.Stdin
	}
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	return o
}

// StepReport describes the check or apply outcome of one step.
type StepReport struct {
	Name   string       `json:"name"`
	Type   string       `json:"type"`
	Status steps.Status `json:"status"`
	Reason string       `json:"reason,omitempty"`
}

// CheckReport is the structured output of `carryon check`.
type CheckReport struct {
	Name    string         `json:"name"`
	OS      string         `json:"os"`
	Arch    string         `json:"arch"`
	Facts   map[string]any `json:"facts"`
	Answers map[string]any `json:"answers,omitempty"`
	Steps   []StepReport   `json:"steps"`
}

// ApplyReport summarizes an `apply` run.
type ApplyReport struct {
	Name    string         `json:"name"`
	OS      string         `json:"os"`
	Arch    string         `json:"arch"`
	Facts   map[string]any `json:"facts"`
	Answers map[string]any `json:"answers,omitempty"`
	Steps   []StepReport   `json:"steps"`
	Applied int            `json:"applied"`
}

// Check evaluates machine state and every step non-interactively without mutating the system.
func Check(ctx context.Context, m *manifest.Manifest, manifestDir string, opts Options) (*CheckReport, error) {
	opts = opts.withDefaults()

	facts := detect.Run(m.Detect, detect.Options{
		OS:          opts.OS,
		Arch:        opts.Arch,
		HomeDir:     opts.HomeDir,
		ManifestDir: manifestDir,
		AppDirs:     opts.AppDirs,
		LookPath:    opts.LookPath,
		LookupEnv:   opts.LookupEnv,
	})

	saved, _, err := state.Load(manifestDir)
	if err != nil {
		return nil, err
	}

	env := make(map[string]any, len(facts)+len(saved))
	for k, v := range facts {
		env[k] = v
	}
	for k, v := range saved {
		env[k] = v
	}

	unanswered := make(map[string]struct{}, len(m.Prompts))
	for _, p := range m.Prompts {
		if saved == nil {
			unanswered[p.ID] = struct{}{}
			continue
		}
		if _, ok := saved[p.ID]; !ok {
			unanswered[p.ID] = struct{}{}
		}
	}

	sctx := steps.Context{
		OS:             opts.OS,
		Arch:           opts.Arch,
		HomeDir:        opts.HomeDir,
		ManifestDir:    manifestDir,
		AppDirs:        opts.AppDirs,
		Runner:         opts.Runner,
		NonInteractive: true,
		Stdin:          opts.Stdin,
		Stdout:         opts.Stdout,
		Stderr:         opts.Stderr,
	}

	report := &CheckReport{
		Name:    m.Name,
		OS:      opts.OS,
		Arch:    opts.Arch,
		Facts:   facts,
		Answers: saved,
		Steps:   make([]StepReport, 0, len(m.Steps)),
	}

	for _, step := range m.Steps {
		sr := StepReport{
			Name: step.Name,
			Type: stepType(&step),
		}

		if step.When != "" {
			if missingVars := unansweredInExpr(step.When, unanswered); len(missingVars) > 0 {
				sr.Status = steps.StatusUnknown
				sr.Reason = fmt.Sprintf("depends on unanswered prompt(s): %s", strings.Join(missingVars, ", "))
				report.Steps = append(report.Steps, sr)
				continue
			}
			ok, err := expr.EvalBool(step.When, env)
			if err != nil {
				return nil, fmt.Errorf("step %q when: %w", step.Name, err)
			}
			if !ok {
				sr.Status = steps.StatusSkipped
				sr.Reason = "condition false"
				report.Steps = append(report.Steps, sr)
				continue
			}
		}

		res, checkErr := checkStep(ctx, &step, env, unanswered, sctx)
		sr.Status = res.Status
		sr.Reason = res.Reason
		if checkErr != nil && sr.Reason == "" {
			sr.Reason = checkErr.Error()
		}
		report.Steps = append(report.Steps, sr)
	}

	return report, nil
}

// Apply runs detect -> prompt -> sequential (check -> apply -> verify).
func Apply(ctx context.Context, m *manifest.Manifest, manifestDir string, opts Options) (*ApplyReport, error) {
	opts = opts.withDefaults()

	facts := detect.Run(m.Detect, detect.Options{
		OS:          opts.OS,
		Arch:        opts.Arch,
		HomeDir:     opts.HomeDir,
		ManifestDir: manifestDir,
		AppDirs:     opts.AppDirs,
		LookPath:    opts.LookPath,
		LookupEnv:   opts.LookupEnv,
	})

	var saved map[string]any
	if !opts.NonInteractive && !opts.Reconfigure {
		var err error
		saved, _, err = state.Load(manifestDir)
		if err != nil {
			return nil, err
		}
	}

	var answers map[string]any
	if len(m.Prompts) > 0 {
		var err error
		answers, err = prompt.Resolve(m.Prompts, facts, saved, prompt.Options{
			Answers:        opts.Answers,
			NonInteractive: opts.NonInteractive,
			Reconfigure:    opts.Reconfigure,
			Ask:            opts.Ask,
		})
		if err != nil {
			return nil, err
		}
		if err := state.Save(manifestDir, answers); err != nil {
			return nil, err
		}
		if state.NeedsGitIgnoreWarning(manifestDir) && opts.Stderr != nil {
			fmt.Fprintf(opts.Stderr, "warning: %s is not listed in .gitignore\n", state.Filename)
		}
	}

	env := make(map[string]any, len(facts)+len(answers))
	for k, v := range facts {
		env[k] = v
	}
	for k, v := range answers {
		env[k] = v
	}

	sctx := steps.Context{
		OS:             opts.OS,
		Arch:           opts.Arch,
		HomeDir:        opts.HomeDir,
		ManifestDir:    manifestDir,
		AppDirs:        opts.AppDirs,
		Runner:         opts.Runner,
		NonInteractive: opts.NonInteractive,
		Stdin:          opts.Stdin,
		Stdout:         opts.Stdout,
		Stderr:         opts.Stderr,
	}

	report := &ApplyReport{
		Name:    m.Name,
		OS:      opts.OS,
		Arch:    opts.Arch,
		Facts:   facts,
		Answers: answers,
		Steps:   make([]StepReport, 0, len(m.Steps)),
	}

	for _, step := range m.Steps {
		sr := StepReport{
			Name: step.Name,
			Type: stepType(&step),
		}

		if step.When != "" {
			ok, err := expr.EvalBool(step.When, env)
			if err != nil {
				return report, fmt.Errorf("step %q when: %w", step.Name, err)
			}
			if !ok {
				sr.Status = steps.StatusSkipped
				sr.Reason = "condition false"
				report.Steps = append(report.Steps, sr)
				continue
			}
		}

		res, err := checkStep(ctx, &step, env, nil, sctx)
		if err != nil {
			sr.Status = steps.StatusFailed
			sr.Reason = err.Error()
			report.Steps = append(report.Steps, sr)
			return report, fmt.Errorf("step %q: %w", step.Name, err)
		}

		switch res.Status {
		case steps.StatusSatisfied, steps.StatusSkipped:
			sr.Status = res.Status
			sr.Reason = res.Reason
			report.Steps = append(report.Steps, sr)
			continue
		case steps.StatusConflict, steps.StatusFailed:
			sr.Status = res.Status
			sr.Reason = res.Reason
			report.Steps = append(report.Steps, sr)
			return report, fmt.Errorf("step %q: %s", step.Name, res.Reason)
		}

		if err := applyStep(ctx, &step, env, sctx); err != nil {
			sr.Status = steps.StatusFailed
			sr.Reason = err.Error()
			report.Steps = append(report.Steps, sr)
			return report, fmt.Errorf("step %q: %w", step.Name, err)
		}

		// Verify after apply (skip re-check only for run steps without a check command).
		if step.Run == nil || step.Run.Check != "" {
			vRes, vErr := checkStep(ctx, &step, env, nil, sctx)
			if vErr != nil {
				sr.Status = steps.StatusFailed
				sr.Reason = vErr.Error()
				report.Steps = append(report.Steps, sr)
				return report, fmt.Errorf("step %q verify: %w", step.Name, vErr)
			}
			if vRes.Status != steps.StatusSatisfied && vRes.Status != steps.StatusSkipped {
				sr.Status = steps.StatusFailed
				sr.Reason = fmt.Sprintf("verification failed after apply (status=%s: %s)", vRes.Status, vRes.Reason)
				report.Steps = append(report.Steps, sr)
				return report, fmt.Errorf("step %q: %s", step.Name, sr.Reason)
			}
		}

		sr.Status = steps.StatusApplied
		report.Applied++
		report.Steps = append(report.Steps, sr)
	}

	return report, nil
}

// FormatCheckTable writes a human-readable summary of CheckReport.
func FormatCheckTable(w io.Writer, r *CheckReport) {
	fmt.Fprintf(w, "carryon check: %s (%s/%s)\n", r.Name, r.OS, r.Arch)
	for _, s := range r.Steps {
		if s.Reason != "" {
			fmt.Fprintf(w, "  [%-9s] %s (%s)\n", strings.ToUpper(string(s.Status)), s.Name, s.Reason)
		} else {
			fmt.Fprintf(w, "  [%-9s] %s\n", strings.ToUpper(string(s.Status)), s.Name)
		}
	}
}

// FormatApplySummary writes a human-readable summary of ApplyReport.
func FormatApplySummary(w io.Writer, r *ApplyReport) {
	fmt.Fprintf(w, "carryon: %s (%s/%s)\n", r.Name, r.OS, r.Arch)
	for _, s := range r.Steps {
		if s.Reason != "" {
			fmt.Fprintf(w, "  [%-9s] %s (%s)\n", strings.ToUpper(string(s.Status)), s.Name, s.Reason)
		} else {
			fmt.Fprintf(w, "  [%-9s] %s\n", strings.ToUpper(string(s.Status)), s.Name)
		}
	}
}

func checkStep(ctx context.Context, step *manifest.Step, env map[string]any, unanswered map[string]struct{}, sctx steps.Context) (steps.CheckResult, error) {
	switch {
	case step.Dir != nil:
		return steps.CheckDir(step.Dir, sctx)
	case step.Link != nil:
		targetPaths, missingVars, err := resolveLinkTargets(step.Link, env, unanswered)
		if err != nil {
			return steps.CheckResult{Status: steps.StatusFailed}, err
		}
		if len(missingVars) > 0 {
			return steps.CheckResult{
				Status: steps.StatusUnknown,
				Reason: fmt.Sprintf("target condition depends on unanswered prompt(s): %s", strings.Join(missingVars, ", ")),
			}, nil
		}
		return steps.CheckLink(step.Link, targetPaths, sctx)
	case step.Pkg != nil:
		return steps.CheckPkg(ctx, step.Pkg, sctx)
	case step.Run != nil:
		return steps.CheckRun(ctx, step.Run, sctx)
	case step.Git != nil:
		return steps.CheckGit(ctx, step.Git, sctx)
	default:
		return steps.CheckResult{Status: steps.StatusFailed}, fmt.Errorf("step %q has no action", step.Name)
	}
}

func applyStep(ctx context.Context, step *manifest.Step, env map[string]any, sctx steps.Context) error {
	switch {
	case step.Dir != nil:
		return steps.ApplyDir(step.Dir, sctx)
	case step.Link != nil:
		targetPaths, _, err := resolveLinkTargets(step.Link, env, nil)
		if err != nil {
			return err
		}
		return steps.ApplyLink(step.Link, targetPaths, sctx)
	case step.Pkg != nil:
		return steps.ApplyPkg(ctx, step.Pkg, sctx)
	case step.Run != nil:
		return steps.ApplyRun(ctx, step.Name, step.Run, sctx)
	case step.Git != nil:
		return steps.ApplyGit(ctx, step.Git, sctx)
	default:
		return fmt.Errorf("step %q has no action", step.Name)
	}
}

func resolveLinkTargets(link *manifest.LinkStep, env map[string]any, unanswered map[string]struct{}) ([]string, []string, error) {
	var paths []string
	missingSet := make(map[string]struct{})

	for _, t := range link.Targets {
		if t.When != "" {
			if len(unanswered) > 0 {
				if mv := unansweredInExpr(t.When, unanswered); len(mv) > 0 {
					for _, v := range mv {
						missingSet[v] = struct{}{}
					}
					continue
				}
			}
			ok, err := expr.EvalBool(t.When, env)
			if err != nil {
				return nil, nil, fmt.Errorf("link target %q when: %w", t.Path, err)
			}
			if !ok {
				continue
			}
		}
		paths = append(paths, t.Path)
	}

	if len(missingSet) > 0 {
		missing := make([]string, 0, len(missingSet))
		for k := range missingSet {
			missing = append(missing, k)
		}
		sort.Strings(missing)
		return nil, missing, nil
	}
	return paths, nil, nil
}

func unansweredInExpr(source string, unanswered map[string]struct{}) []string {
	if len(unanswered) == 0 {
		return nil
	}
	vars, err := expr.ReferencedVars(source)
	if err != nil {
		return nil
	}
	var missing []string
	for _, v := range vars {
		if _, ok := unanswered[v]; ok {
			missing = append(missing, v)
		}
	}
	return missing
}

func stepType(s *manifest.Step) string {
	switch {
	case s.Dir != nil:
		return "dir"
	case s.Link != nil:
		return "link"
	case s.Pkg != nil:
		return "pkg"
	case s.Run != nil:
		return "run"
	default:
		return "unknown"
	}
}
