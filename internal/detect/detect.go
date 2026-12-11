package detect

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

// Options configures machine-state detection and allows deterministic overrides in tests.
type Options struct {
	OS          string
	Arch        string
	HomeDir     string
	ManifestDir string
	AppDirs     []string
	LookPath    func(string) (string, error)
	LookupEnv   func(string) (string, bool)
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
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.LookupEnv == nil {
		o.LookupEnv = os.LookupEnv
	}
	return o
}

// ExpandPath resolves ~/ against homeDir and relative paths against manifestDir.
func ExpandPath(raw, manifestDir, homeDir string) string {
	if raw == "~" {
		return filepath.Clean(homeDir)
	}
	if strings.HasPrefix(raw, "~/") {
		return filepath.Clean(filepath.Join(homeDir, raw[2:]))
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	if manifestDir == "" {
		return filepath.Clean(raw)
	}
	return filepath.Clean(filepath.Join(manifestDir, raw))
}

// Run evaluates built-in facts (os, arch) and all manifest detect rules.
func Run(rules map[string]manifest.DetectRule, opts Options) map[string]any {
	opts = opts.withDefaults()
	facts := make(map[string]any, len(rules)+2)
	facts["os"] = opts.OS
	facts["arch"] = opts.Arch

	for k, rule := range rules {
		switch {
		case rule.Cmd != "":
			_, err := opts.LookPath(rule.Cmd)
			facts[k] = err == nil
		case rule.App != "":
			facts[k] = AppExists(rule.App, opts)
		case rule.Path != "":
			p := ExpandPath(rule.Path, opts.ManifestDir, opts.HomeDir)
			_, err := os.Stat(p)
			facts[k] = err == nil
		case rule.Env != "":
			v, ok := opts.LookupEnv(rule.Env)
			facts[k] = ok && v != ""
		}
	}
	return facts
}

// AppExists checks whether an application is installed on the target OS.
func AppExists(name string, opts Options) bool {
	opts = opts.withDefaults()
	switch opts.OS {
	case "darwin":
		return darwinAppExists(name, opts)
	case "windows":
		return windowsAppExists(name, opts)
	default:
		return linuxAppExists(name, opts)
	}
}

func windowsAppExists(name string, opts Options) bool {
	base := strings.TrimSpace(name)
	if base == "" {
		return false
	}
	if _, err := opts.LookPath(base); err == nil {
		return true
	}
	if lower := strings.ToLower(base); lower != base {
		if _, err := opts.LookPath(lower); err == nil {
			return true
		}
	}

	dirs := opts.AppDirs
	if len(dirs) == 0 {
		for _, envKey := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if v, ok := opts.LookupEnv(envKey); ok && v != "" {
				dirs = append(dirs, v)
			}
		}
		if localApp, ok := opts.LookupEnv("LOCALAPPDATA"); ok && localApp != "" {
			dirs = append(dirs, filepath.Join(localApp, "Programs"), localApp)
		}
	}

	wantExe := strings.ToLower(base)
	if !strings.HasSuffix(wantExe, ".exe") {
		wantExe += ".exe"
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			ename := strings.ToLower(entry.Name())
			if ename == strings.ToLower(base) || ename == wantExe {
				return true
			}
		}
	}
	return false
}

func darwinAppExists(name string, opts Options) bool {
	base := strings.TrimSpace(name)
	if base == "" {
		return false
	}
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, ".app") {
		base = base[:len(base)-4]
	}
	wantBundle := base + ".app"

	dirs := opts.AppDirs
	if len(dirs) == 0 {
		dirs = []string{"/Applications"}
		if opts.HomeDir != "" {
			dirs = append(dirs, filepath.Join(opts.HomeDir, "Applications"))
		}
	}

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), wantBundle) || strings.EqualFold(entry.Name(), base) {
				return true
			}
		}
	}
	return false
}

func linuxAppExists(name string, opts Options) bool {
	base := strings.TrimSpace(name)
	if base == "" {
		return false
	}
	if _, err := opts.LookPath(base); err == nil {
		return true
	}
	if lower := strings.ToLower(base); lower != base {
		if _, err := opts.LookPath(lower); err == nil {
			return true
		}
	}

	dirs := opts.AppDirs
	if len(dirs) == 0 {
		dirs = []string{
			"/usr/share/applications",
			"/usr/local/share/applications",
		}
		if opts.HomeDir != "" {
			dirs = append(dirs, filepath.Join(opts.HomeDir, ".local", "share", "applications"))
		}
	}

	wantDesktop := base + ".desktop"
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".desktop") {
				continue
			}
			if strings.EqualFold(entry.Name(), wantDesktop) {
				return true
			}
			if desktopEntryMatchesName(filepath.Join(dir, entry.Name()), base) {
				return true
			}
		}
	}
	return false
}

func desktopEntryMatchesName(path, want string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "Name=") {
			if strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "Name=")), want) {
				return true
			}
		}
	}
	return false
}
