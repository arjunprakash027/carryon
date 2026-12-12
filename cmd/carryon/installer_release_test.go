package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// repoRoot returns the repository root relative to this test's package dir.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestReleaseConfig_MatchesInstallers pins the audit fix for finding A-1:
// goreleaser must emit a zip archive for Windows (install.ps1 downloads
// carryon_<ver>_windows_<arch>.zip) and tar.gz for darwin/linux
// (install.sh downloads carryon_<ver>_<os>_<arch>.tar.gz).
func TestReleaseConfig_MatchesInstallers(t *testing.T) {
	var cfg struct {
		ProjectName string `yaml:"project_name"`
		Archives    []struct {
			ID           string   `yaml:"id"`
			Formats      []string `yaml:"formats"`
			NameTemplate string   `yaml:"name_template"`
			GOOS         []string `yaml:"goos"`
		} `yaml:"archives"`
	}
	if err := yaml.Unmarshal([]byte(readRepoFile(t, ".goreleaser.yaml")), &cfg); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}

	var windowsZips, unixTarGz []string
	for _, a := range cfg.Archives {
		for _, goos := range a.GOOS {
			switch goos {
			case "windows":
				for _, f := range a.Formats {
					if f == "zip" {
						windowsZips = append(windowsZips, a.ID)
					}
				}
			case "darwin", "linux":
				for _, f := range a.Formats {
					if f == "tar.gz" {
						unixTarGz = append(unixTarGz, a.ID)
					}
				}
			}
		}
		// goreleaser appends the format extension to name_template, so the
		// template itself must not carry one; installers expect exactly
		// <project>_<version>_<os>_<arch>.<ext> with .Version stripped of "v".
		if strings.HasSuffix(a.NameTemplate, ".zip") || strings.HasSuffix(a.NameTemplate, ".tar.gz") {
			t.Errorf("archive %q name_template %q must not include the format extension (goreleaser appends it)", a.ID, a.NameTemplate)
		}
	}
	if len(windowsZips) == 0 {
		t.Error("no windows zip archive configured; install.ps1 downloads .zip and would 404")
	}
	if len(unixTarGz) == 0 {
		t.Error("no darwin/linux tar.gz archive configured; install.sh downloads .tar.gz")
	}

	// The installers' expected archive names must line up with the template.
	ps1 := readRepoFile(t, "install.ps1")
	if !strings.Contains(ps1, `carryon_${Ver}_windows_${Arch}.zip`) {
		t.Error("install.ps1 no longer expects carryon_<ver>_windows_<arch>.zip; check goreleaser name_template")
	}
	sh := readRepoFile(t, "install.sh")
	if !strings.Contains(sh, "carryon_${ver}_${os}_${arch}.tar.gz") {
		t.Error("install.sh no longer expects carryon_<ver>_<os>_<arch>.tar.gz; check goreleaser name_template")
	}
	if cfg.ProjectName != "carryon" {
		t.Errorf("project_name = %q, want carryon (installer archive names are hardcoded to carryon_*)", cfg.ProjectName)
	}
}

// TestReadme_InstallSnippetUsesBash pins the audit fix that the README's
// curl-pipe example runs install.sh with bash, not sh: the script uses
// bash-only syntax (pipefail, local), so piping into a POSIX sh (e.g. dash
// on Debian/Ubuntu) fails.
func TestReadme_InstallSnippetUsesBash(t *testing.T) {
	readme := readRepoFile(t, "README.md")
	sh := readRepoFile(t, "install.sh")

	if !strings.Contains(sh, "set -euo pipefail") {
		t.Fatal("install.sh no longer uses 'set -euo pipefail'; re-evaluate whether the README note is still needed")
	}

	found := false
	for _, line := range strings.Split(readme, "\n") {
		if !strings.Contains(line, "install.sh") || !strings.Contains(line, "|") {
			continue
		}
		found = true
		if !strings.Contains(line, "| bash") {
			t.Errorf("README curl-pipe example must run install.sh with bash, not sh: %q", strings.TrimSpace(line))
		}
	}
	if !found {
		t.Error("README no longer documents the curl-pipe install command")
	}
}