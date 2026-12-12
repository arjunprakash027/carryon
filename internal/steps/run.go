package steps

import (
	"context"
	"fmt"
	"strings"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

func resolveRunCommand(step *manifest.RunStep, osName string) (string, bool) {
	if step.Cmd != "" {
		return step.Cmd, true
	}
	switch osName {
	case "darwin":
		if step.MacOS != "" {
			return step.MacOS, true
		}
	case "linux":
		if step.Linux != "" {
			return step.Linux, true
		}
	case "windows":
		if step.Windows != "" {
			return step.Windows, true
		}
	}
	return "", false
}

// CheckRun evaluates whether a run step is applicable and already satisfied via its check command.
func CheckRun(ctx context.Context, step *manifest.RunStep, sctx Context) (CheckResult, error) {
	if _, ok := resolveRunCommand(step, sctx.OS); !ok {
		return CheckResult{
			Status: StatusSkipped,
			Reason: fmt.Sprintf("not for %s", sctx.OS),
		}, nil
	}
	if step.Check == "" {
		return CheckResult{
			Status: StatusMissing,
			Reason: "no check command",
		}, nil
	}
	if sctx.Inspect {
		return CheckResult{
			Status: StatusUnknown,
			Reason: "check command not run during inspection (run carryon apply to verify)",
		}, nil
	}
	_, _, err := sctx.runner().RunShell(ctx, sctx.ManifestDir, step.Check)
	if err == nil {
		return CheckResult{Status: StatusSatisfied}, nil
	}
	return CheckResult{
		Status: StatusMissing,
		Reason: "check command returned non-zero",
	}, nil
}

// ApplyRun executes a run step command (failing fast if interactive under non-interactive mode).
func ApplyRun(ctx context.Context, stepName string, step *manifest.RunStep, sctx Context) error {
	cmd, ok := resolveRunCommand(step, sctx.OS)
	if !ok {
		return nil
	}

	if step.Interactive {
		if sctx.NonInteractive {
			msg := step.Message
			if msg == "" {
				msg = cmd
			}
			return fmt.Errorf("step %q requires interactive terminal (cannot run under --answers): %s", stepName, msg)
		}
		if step.Message != "" && sctx.Stdout != nil {
			fmt.Fprintln(sctx.Stdout, step.Message)
		}
		if err := sctx.runner().RunInteractive(ctx, sctx.ManifestDir, cmd, sctx.Stdin, sctx.Stdout, sctx.Stderr); err != nil {
			return fmt.Errorf("interactive command failed: %w", err)
		}
		return nil
	}

	if step.Message != "" && sctx.Stdout != nil {
		fmt.Fprintln(sctx.Stdout, step.Message)
	}
	_, stderr, err := sctx.runner().RunShell(ctx, sctx.ManifestDir, cmd)
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("command %q failed: %w\n%s", cmd, err, detail)
		}
		return fmt.Errorf("command %q failed: %w", cmd, err)
	}
	return nil
}
