package steps

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arjunprakash027/carryon/internal/detect"
	"github.com/arjunprakash027/carryon/internal/manifest"
)

const (
	agentNamePrefix = "carryon-"
	maxAgentNameLen = 32
)

type hcRunOutput struct {
	Address string `json:"address"`
}

// CheckAgent verifies hc and the target harness binary are on PATH.
// Agent steps have no idempotency check and always launch on apply.
func CheckAgent(step *manifest.AgentStep, sctx Context) (CheckResult, error) {
	if _, err := sctx.runner().LookPath("hc"); err != nil {
		return CheckResult{
			Status: StatusFailed,
			Reason: "hc not found on PATH (required for agent step)",
		}, nil
	}
	if _, err := sctx.runner().LookPath(step.Harness); err != nil {
		return CheckResult{
			Status: StatusFailed,
			Reason: fmt.Sprintf("agent harness %q not found on PATH", step.Harness),
		}, nil
	}
	return CheckResult{
		Status: StatusMissing,
		Reason: fmt.Sprintf("launches %s via hc", step.Harness),
	}, nil
}

// ApplyAgent launches the configured coding agent in a background Herdr session via hc.
func ApplyAgent(ctx context.Context, stepName string, step *manifest.AgentStep, sctx Context) error {
	if _, err := sctx.runner().LookPath("hc"); err != nil {
		return fmt.Errorf("hc not found on PATH (required for agent step): %w", err)
	}
	if _, err := sctx.runner().LookPath(step.Harness); err != nil {
		return fmt.Errorf("agent harness %q not found on PATH: %w", step.Harness, err)
	}

	promptText, err := resolveAgentPrompt(step, sctx)
	if err != nil {
		return err
	}

	absCwd, err := resolveAgentCwd(step.Cwd, sctx)
	if err != nil {
		return err
	}

	termName := agentTerminalName(stepName)
	args := []string{
		"run",
		"--bg",
		"--outlive-parent",
		"--json",
		"--name", termName,
		"--cwd", absCwd,
	}
	if space := strings.TrimSpace(os.Getenv("HERDR_SPACE")); space != "" {
		args = append(args, "--label", "herdr.space="+space)
	}
	args = append(args, "--")
	harnessArgv, err := buildHarnessArgs(step.Harness, step.Model, promptText)
	if err != nil {
		return err
	}
	args = append(args, harnessArgv...)

	stdout, stderr, err := sctx.runner().Run(ctx, absCwd, "hc", args...)
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		if detail != "" {
			return fmt.Errorf("hc run failed: %w\n%s", err, detail)
		}
		return fmt.Errorf("hc run failed: %w", err)
	}

	if sctx.Stdout != nil {
		var out hcRunOutput
		if json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out) == nil && out.Address != "" {
			fmt.Fprintf(sctx.Stdout, "started %s (%s) — watch: hc attach %s\n", termName, step.Harness, out.Address)
		} else {
			fmt.Fprintf(sctx.Stdout, "started %s (%s)\n", termName, step.Harness)
		}
	}
	return nil
}

func resolveAgentPrompt(step *manifest.AgentStep, sctx Context) (string, error) {
	if strings.TrimSpace(step.PromptFile) != "" {
		p := detect.ExpandPath(step.PromptFile, sctx.ManifestDir, sctx.HomeDir)
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("read prompt_file %q: %w", p, err)
		}
		text := strings.TrimSpace(string(data))
		if text == "" {
			return "", fmt.Errorf("prompt_file %q is empty", p)
		}
		return text, nil
	}
	text := strings.TrimSpace(step.Prompt)
	if text == "" {
		return "", fmt.Errorf("agent prompt is empty")
	}
	return text, nil
}

func resolveAgentCwd(raw string, sctx Context) (string, error) {
	target := sctx.ManifestDir
	if strings.TrimSpace(raw) != "" {
		target = detect.ExpandPath(raw, sctx.ManifestDir, sctx.HomeDir)
	}
	if strings.TrimSpace(target) == "" {
		target = "."
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve agent cwd %q: %w", target, err)
	}
	return abs, nil
}

func buildHarnessArgs(harness, model, prompt string) ([]string, error) {
	model = strings.TrimSpace(model)
	switch harness {
	case "claude", "pi":
		args := []string{harness}
		if model != "" {
			args = append(args, "--model", model)
		}
		return append(args, prompt), nil
	case "codex":
		args := []string{"codex", "--no-daemon"}
		if model != "" {
			args = append(args, "--model", model)
		}
		return append(args, prompt), nil
	case "agy":
		args := []string{"agy"}
		if model != "" {
			args = append(args, "--model", model)
		}
		return append(args, "--prompt-interactive", prompt), nil
	default:
		return nil, fmt.Errorf("unsupported agent harness %q", harness)
	}
}

func agentTerminalName(stepName string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(stepName) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "agent"
	}
	maxSlugLen := maxAgentNameLen - len(agentNamePrefix)
	if len(slug) > maxSlugLen {
		slug = strings.TrimRight(slug[:maxSlugLen], "-")
		if slug == "" {
			slug = "agent"
		}
	}
	return agentNamePrefix + slug
}
