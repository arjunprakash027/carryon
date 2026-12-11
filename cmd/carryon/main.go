package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"carryon/internal/manifest"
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
	_ = fs.Bool("json", false, "output JSON plan")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fmt.Fprintln(stderr, "carryon check: not yet implemented")
	return 1
}

func runApply(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("carryon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	_ = fs.Bool("reconfigure", false, "re-prompt and overwrite saved choices")
	_ = fs.String("answers", "", "path to JSON file with non-interactive prompt answers")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return 0
		}
		return 2
	}
	fmt.Fprintln(stderr, "carryon: apply engine not yet implemented")
	return 1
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
