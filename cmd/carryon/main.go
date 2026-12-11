package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arjunprakash027/carryon/internal/engine"
	"github.com/arjunprakash027/carryon/internal/manifest"
	"github.com/arjunprakash027/carryon/internal/prompt"
)

var version = "0.1.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "version", "--version", "-v":
			fmt.Fprintf(stdout, "carryon %s\n", version)
			return 0
		case "schema":
			return runSchema(args[1:], stdout, stderr)
		case "validate":
			return runValidate(args[1:], stdout, stderr)
		case "check":
			return runCheck(args[1:], stdout, stderr)
		case "help", "-h", "--help":
			printUsage(stdout)
			return 0
		}
	}
	return runApply(args, stdout, stderr)
}

func runSchema(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintf(stderr, "carryon schema: unexpected arguments: %v\n", args)
		return 2
	}
	raw, err := manifest.JSONSchema()
	if err != nil {
		fmt.Fprintf(stderr, "carryon schema: %v\n", err)
		return 1
	}
	if _, err := stdout.Write(raw); err != nil {
		fmt.Fprintf(stderr, "carryon schema: write output: %v\n", err)
		return 1
	}
	return 0
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(stderr, "carryon validate: expected at most one path, got %d\n", fs.NArg())
		return 2
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}
	m, path, err := manifest.Load(target)
	if err != nil {
		fmt.Fprintf(stderr, "carryon validate: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "valid: %s (%s, %d steps)\n", path, m.Name, len(m.Steps))
	return 0
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output JSON plan")
	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(stderr, "carryon check: expected at most one path, got %d\n", fs.NArg())
		return 2
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}

	m, manifestPath, err := manifest.Load(target)
	if err != nil {
		fmt.Fprintf(stderr, "carryon check: %v\n", err)
		return 1
	}

	report, err := engine.Check(context.Background(), m, filepath.Dir(manifestPath), engine.Options{
		Stdout: stdout,
		Stderr: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "carryon check: %v\n", err)
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "carryon check: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	engine.FormatCheckTable(stdout, report)
	return 0
}

func runApply(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("carryon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reconfigure := fs.Bool("reconfigure", false, "re-prompt and overwrite saved choices")
	answersPath := fs.String("answers", "", "path to JSON file with non-interactive prompt answers")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"answers": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return 0
		}
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(stderr, "carryon: expected at most one path, got %d\n", fs.NArg())
		return 2
	}
	target := "."
	if fs.NArg() == 1 {
		target = fs.Arg(0)
	}

	m, manifestPath, err := manifest.Load(target)
	if err != nil {
		fmt.Fprintf(stderr, "carryon: %v\n", err)
		return 1
	}

	opts := engine.Options{
		Reconfigure: *reconfigure,
		Stdin:       os.Stdin,
		Stdout:      stdout,
		Stderr:      stderr,
	}

	if *answersPath != "" {
		ans, err := prompt.LoadAnswersFile(*answersPath)
		if err != nil {
			fmt.Fprintf(stderr, "carryon: %v\n", err)
			return 1
		}
		opts.Answers = ans
		opts.NonInteractive = true
	}

	report, err := engine.Apply(context.Background(), m, filepath.Dir(manifestPath), opts)
	if report != nil {
		engine.FormatApplySummary(stdout, report)
	}
	if err != nil {
		fmt.Fprintf(stderr, "carryon: %v\n", err)
		return 1
	}
	return 0
}

// reorderFlags moves flags ahead of positional arguments so both
// `carryon check --json dir` and `carryon check dir --json` work.
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			name := strings.TrimLeft(arg, "-")
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, arg)
	}
	return append(flags, pos...)
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `carryon - idempotent repository setup runner

Usage:
  carryon [--reconfigure] [--answers file.json] [path]
  carryon check [--json] [path]
  carryon validate [path]
  carryon schema
  carryon version
`)
}
