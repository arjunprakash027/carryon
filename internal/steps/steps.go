package steps

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os/exec"
	"runtime"
)

// Status represents the outcome or state of a step check/execution.
type Status string

const (
	StatusSatisfied Status = "satisfied"
	StatusMissing   Status = "missing"
	StatusApplied   Status = "applied"
	StatusSkipped   Status = "skipped"
	StatusUnknown   Status = "unknown"
	StatusConflict  Status = "conflict"
	StatusFailed    Status = "failed"
)

// CheckResult is returned by step check functions.
type CheckResult struct {
	Status Status
	Reason string
}

// CommandRunner abstracts process execution for deterministic unit tests.
type CommandRunner interface {
	Run(ctx context.Context, dir string, name string, args ...string) (stdout, stderr string, err error)
	RunShell(ctx context.Context, dir string, script string) (stdout, stderr string, err error)
	RunInteractive(ctx context.Context, dir string, script string, stdin io.Reader, stdout, stderr io.Writer) error
	LookPath(file string) (string, error)
}

// ExecRunner is the production CommandRunner backed by os/exec.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func shellCommand(ctx context.Context, script string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	}
	return exec.CommandContext(ctx, "sh", "-c", script)
}

func (ExecRunner) RunShell(ctx context.Context, dir string, script string) (string, string, error) {
	cmd := shellCommand(ctx, script)
	if dir != "" {
		cmd.Dir = dir
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func (ExecRunner) RunInteractive(ctx context.Context, dir string, script string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := shellCommand(ctx, script)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func (ExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

// Context carries runtime paths, OS info, and I/O handles for step execution.
type Context struct {
	OS             string
	Arch           string
	HomeDir        string
	ManifestDir    string
	AppDirs        []string
	Runner         CommandRunner
	HTTPClient     *http.Client
	NonInteractive bool
	// Inspect marks a check-only run (carryon check): steps must not execute
	// manifest-provided shell commands or fetch from the network.
	Inspect bool
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
}

func (c Context) runner() CommandRunner {
	if c.Runner != nil {
		return c.Runner
	}
	return ExecRunner{}
}

func (c Context) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}
