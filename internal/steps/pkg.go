package steps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/arjunprakash027/carryon/internal/detect"
	"github.com/arjunprakash027/carryon/internal/manifest"
)

type pkgAdapter struct {
	kind    string
	name    string
	version string
	appName string
	sha256  string
}

func resolvePkgAdapter(step *manifest.PkgStep, osName string) (*pkgAdapter, bool) {
	switch osName {
	case "darwin":
		if step.MacOS == nil {
			return nil, false
		}
		m := step.MacOS
		switch {
		case m.Brew != "":
			return &pkgAdapter{kind: "brew", name: m.Brew, version: m.Version}, true
		case m.Cask != "":
			return &pkgAdapter{kind: "cask", name: m.Cask, version: m.Version}, true
		case m.DMG != "":
			return &pkgAdapter{kind: "dmg", name: m.DMG, appName: m.AppName, sha256: m.SHA256, version: m.Version}, true
		case m.NPM != "":
			return &pkgAdapter{kind: "npm", name: m.NPM, version: m.Version}, true
		case m.UV != "":
			return &pkgAdapter{kind: "uv", name: m.UV, version: m.Version}, true
		case m.Mise != "":
			return &pkgAdapter{kind: "mise", name: m.Mise, version: m.Version}, true
		}
	case "linux":
		if step.Linux == nil {
			return nil, false
		}
		l := step.Linux
		switch {
		case l.Apt != "":
			return &pkgAdapter{kind: "apt", name: l.Apt, version: l.Version}, true
		case l.Brew != "":
			return &pkgAdapter{kind: "brew", name: l.Brew, version: l.Version}, true
		case l.NPM != "":
			return &pkgAdapter{kind: "npm", name: l.NPM, version: l.Version}, true
		case l.UV != "":
			return &pkgAdapter{kind: "uv", name: l.UV, version: l.Version}, true
		case l.Mise != "":
			return &pkgAdapter{kind: "mise", name: l.Mise, version: l.Version}, true
		}
	case "windows":
		if step.Windows == nil {
			return nil, false
		}
		w := step.Windows
		switch {
		case w.Winget != "":
			return &pkgAdapter{kind: "winget", name: w.Winget, version: w.Version}, true
		case w.NPM != "":
			return &pkgAdapter{kind: "npm", name: w.NPM, version: w.Version}, true
		case w.UV != "":
			return &pkgAdapter{kind: "uv", name: w.UV, version: w.Version}, true
		case w.Mise != "":
			return &pkgAdapter{kind: "mise", name: w.Mise, version: w.Version}, true
		}
	}
	return nil, false
}

// CheckPkg checks whether the OS-appropriate package or application is already installed.
func CheckPkg(ctx context.Context, step *manifest.PkgStep, sctx Context) (CheckResult, error) {
	adapter, ok := resolvePkgAdapter(step, sctx.OS)
	if !ok {
		return CheckResult{
			Status: StatusSkipped,
			Reason: fmt.Sprintf("not for %s", sctx.OS),
		}, nil
	}

	if adapter.kind == "dmg" {
		if adapter.version != "" {
			return checkPkgVersionUnsupported(adapter)
		}
		if detect.AppExists(adapter.appName, detect.Options{
			OS:      sctx.OS,
			Arch:    sctx.Arch,
			HomeDir: sctx.HomeDir,
			AppDirs: sctx.AppDirs,
		}) {
			return CheckResult{Status: StatusSatisfied}, nil
		}
		return CheckResult{Status: StatusMissing, Reason: fmt.Sprintf("app %s not installed", adapter.appName)}, nil
	}

	runner := sctx.runner()
	tool := adapterToolBinary(adapter.kind)
	if _, err := runner.LookPath(tool); err != nil {
		return CheckResult{
			Status: StatusMissing,
			Reason: fmt.Sprintf("package manager %s not found in PATH", tool),
		}, nil
	}

	if adapter.version != "" {
		return checkPkgVersion(ctx, runner, sctx.ManifestDir, adapter)
	}

	installed, err := isPkgInstalled(ctx, runner, sctx.ManifestDir, adapter)
	if err != nil {
		return CheckResult{Status: StatusMissing, Reason: err.Error()}, nil
	}
	if installed {
		return CheckResult{Status: StatusSatisfied}, nil
	}
	return CheckResult{
		Status: StatusMissing,
		Reason: fmt.Sprintf("%s package %s not installed", adapter.kind, adapter.name),
	}, nil
}

// versionCompareSupported reports whether carryon can reliably read the
// installed version of this adapter kind to verify a version pin.
// Adapters that cannot support reliable comparison (cask: brew installs the
// latest cask and ignores versions; winget: list output is a table that is
// not reliably parseable) must fail clearly instead of guessing.
func versionCompareSupported(kind string) bool {
	switch kind {
	case "brew", "apt", "npm", "uv", "mise":
		return true
	default:
		return false
	}
}

// checkPkgVersionUnsupported fails clearly for a version pin on an adapter
// that cannot verify versions (cask, winget, dmg), rather than reporting the
// package satisfied without checking the pin.
func checkPkgVersionUnsupported(a *pkgAdapter) (CheckResult, error) {
	msg := fmt.Sprintf("version pin %q is not supported for the %q adapter: carryon cannot reliably verify the installed version; remove the version pin or switch to an adapter with version support",
		a.version, a.kind)
	return CheckResult{Status: StatusFailed, Reason: msg}, fmt.Errorf("%s", msg)
}

// checkPkgVersion verifies a version-pinned package (audit finding C-1):
// satisfied only when the installed version matches the pin, conflict when a
// different version is installed (the existing install is left untouched),
// missing when nothing is installed. Adapters without reliable version
// support fail clearly rather than guessing.
func checkPkgVersion(ctx context.Context, runner CommandRunner, dir string, a *pkgAdapter) (CheckResult, error) {
	if !versionCompareSupported(a.kind) {
		return checkPkgVersionUnsupported(a)
	}

	installedVer, installed, err := installedPkgVersion(ctx, runner, dir, a)
	if err != nil {
		msg := fmt.Sprintf("failed to determine installed version of %s package %s: %v", a.kind, a.name, err)
		return CheckResult{Status: StatusFailed, Reason: msg}, fmt.Errorf("%s", msg)
	}

	switch {
	case !installed:
		return CheckResult{
			Status: StatusMissing,
			Reason: fmt.Sprintf("%s package %s (version %s) not installed", a.kind, a.name, a.version),
		}, nil
	case pkgVersionMatches(a.kind, installedVer, a.version):
		return CheckResult{
			Status: StatusSatisfied,
			Reason: fmt.Sprintf("%s package %s version %s installed (matches pin %s)", a.kind, a.name, installedVer, a.version),
		}, nil
	default:
		return CheckResult{
			Status: StatusConflict,
			Reason: fmt.Sprintf("%s package %s installed at version %s, but version %s is pinned; existing install left untouched",
				a.kind, a.name, installedVer, a.version),
		}, nil
	}
}

// installedPkgVersion returns the installed version of a package and whether
// any version is installed. Only adapters with reliable version reporting may
// be passed here (see versionCompareSupported). The adapter's pin is passed so
// adapters that can list multiple installed versions prefer an exact match.
func installedPkgVersion(ctx context.Context, runner CommandRunner, dir string, a *pkgAdapter) (string, bool, error) {
	switch a.kind {
	case "brew":
		stdout, _, err := runner.Run(ctx, dir, "brew", "list", "--formula", "--versions")
		if err != nil {
			return "", false, fmt.Errorf("brew list --versions failed: %w", err)
		}
		return matchInstalledVersion(stdout, a, func(fields []string) bool {
			return fields[0] == a.name || strings.HasPrefix(fields[0], a.name+"@")
		})
	case "apt":
		stdout, _, err := runner.Run(ctx, dir, "dpkg-query", "-W", "-f=${Version}", a.name)
		if err != nil {
			// dpkg-query exits non-zero when the package is unknown to dpkg.
			return "", false, nil
		}
		v := strings.TrimSpace(stdout)
		if v == "" {
			return "", false, nil
		}
		return normalizeVersion(v), true, nil
	case "npm":
		stdout, _, err := runner.Run(ctx, dir, "npm", "ls", "-g", "--depth=0", "--json")
		// npm ls exits non-zero when the package is missing but still emits
		// valid JSON, so parse the output first and only trust err when the
		// output is unusable.
		var out struct {
			Dependencies map[string]struct {
				Version string `json:"version"`
			} `json:"dependencies"`
		}
		jerr := json.Unmarshal([]byte(stdout), &out)
		if jerr == nil {
			dep, ok := out.Dependencies[a.name]
			if !ok || dep.Version == "" {
				return "", false, nil
			}
			return normalizeVersion(dep.Version), true, nil
		}
		if err != nil {
			return "", false, fmt.Errorf("npm ls -g failed: %w", err)
		}
		return "", false, fmt.Errorf("npm ls -g --json output could not be parsed: %w", jerr)
	case "uv":
		stdout, _, err := runner.Run(ctx, dir, "uv", "tool", "list")
		if err != nil {
			return "", false, nil
		}
		return matchInstalledVersion(stdout, a, func(fields []string) bool {
			return strings.EqualFold(fields[0], a.name)
		})
	case "mise":
		stdout, _, err := runner.Run(ctx, dir, "mise", "ls", a.name)
		if err != nil {
			return "", false, nil
		}
		return matchInstalledVersion(stdout, a, func(fields []string) bool {
			return fields[0] == a.name
		})
	default:
		return "", false, fmt.Errorf("no version comparison support for %q adapter", a.kind)
	}
}

// matchInstalledVersion scans manager listing output for lines whose first
// field matches the predicate, treating the second field as the version.
// An exact match against the pin wins; otherwise the first seen version is
// reported so the caller can surface the conflict.
func matchInstalledVersion(stdout string, a *pkgAdapter, matches func(fields []string) bool) (string, bool, error) {
	var seen string
	for _, line := range strings.Split(stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !matches(fields) {
			continue
		}
		v := normalizeVersion(fields[1])
		if v == normalizeVersion(a.version) {
			return v, true, nil
		}
		if seen == "" {
			seen = v
		}
	}
	if seen != "" {
		return seen, true, nil
	}
	return "", false, nil
}

// pkgVersionMatches reports whether an installed version satisfies a pin.
// Versions compare after normalization; dpkg versions additionally carry a
// Debian revision ("14.1.0-1build2"), so an apt pin without a revision
// matches any revision of that upstream version.
func pkgVersionMatches(kind, installed, pin string) bool {
	in, pn := normalizeVersion(installed), normalizeVersion(pin)
	if in == pn {
		return true
	}
	if kind == "apt" && !strings.Contains(pn, "-") && strings.HasPrefix(in, pn+"-") {
		return true
	}
	return false
}

// normalizeVersion trims display noise from a version string: dpkg epoch
// prefixes ("1:2.3.4" -> "2.3.4") and a leading "v" before a digit
// ("v1.2.3" -> "1.2.3").
func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, ":"); i > 0 && !strings.Contains(v[i+1:], ":") {
		v = v[i+1:]
	}
	if len(v) > 1 && (v[0] == 'v' || v[0] == 'V') && v[1] >= '0' && v[1] <= '9' {
		v = v[1:]
	}
	return v
}

// ApplyPkg installs the OS-appropriate package or macOS .dmg application.
func ApplyPkg(ctx context.Context, step *manifest.PkgStep, sctx Context) error {
	adapter, ok := resolvePkgAdapter(step, sctx.OS)
	if !ok {
		return nil
	}

	if adapter.kind == "dmg" {
		if adapter.version != "" {
			_, err := checkPkgVersionUnsupported(adapter)
			return err
		}
		return installDMG(ctx, adapter, sctx)
	}

	runner := sctx.runner()
	tool := adapterToolBinary(adapter.kind)
	if _, err := runner.LookPath(tool); err != nil {
		return fmt.Errorf("required package manager %q not found in PATH", tool)
	}

	// Audit finding C-1: never silently replace an existing install of a
	// different version. Fail loudly and leave the existing install in place.
	if adapter.version != "" {
		if !versionCompareSupported(adapter.kind) {
			_, err := checkPkgVersionUnsupported(adapter)
			return err
		}
		installedVer, installed, err := installedPkgVersion(ctx, runner, sctx.ManifestDir, adapter)
		if err != nil {
			return fmt.Errorf("failed to verify installed version of %s package %s before install: %w", adapter.kind, adapter.name, err)
		}
		if installed && !pkgVersionMatches(adapter.kind, installedVer, adapter.version) {
			return fmt.Errorf("refusing to replace existing %s package %s version %s with pinned version %s; uninstall it first or adjust the manifest",
				adapter.kind, adapter.name, installedVer, adapter.version)
		}
	}

	name, args := installCommand(adapter)
	_, stderr, err := runner.Run(ctx, sctx.ManifestDir, name, args...)
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("%s %s failed: %w\n%s", name, strings.Join(args, " "), err, detail)
		}
		return fmt.Errorf("%s %s failed: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func adapterToolBinary(kind string) string {
	switch kind {
	case "brew", "cask":
		return "brew"
	case "apt":
		return "apt-get"
	case "npm":
		return "npm"
	case "uv":
		return "uv"
	case "mise":
		return "mise"
	case "winget":
		return "winget"
	default:
		return kind
	}
}

func isPkgInstalled(ctx context.Context, runner CommandRunner, dir string, a *pkgAdapter) (bool, error) {
	switch a.kind {
	case "brew":
		_, _, err := runner.Run(ctx, dir, "brew", "list", "--formula", a.name)
		return err == nil, nil
	case "cask":
		_, _, err := runner.Run(ctx, dir, "brew", "list", "--cask", a.name)
		return err == nil, nil
	case "apt":
		stdout, _, err := runner.Run(ctx, dir, "dpkg-query", "-W", "-f=${Status}", a.name)
		if err != nil {
			return false, nil
		}
		return strings.Contains(stdout, "install ok installed"), nil
	case "winget":
		stdout, _, err := runner.Run(ctx, dir, "winget", "list", "--exact", "--id", a.name, "--accept-source-agreements")
		if err != nil {
			return false, nil
		}
		return strings.Contains(strings.ToLower(stdout), strings.ToLower(a.name)), nil
	case "npm":
		_, _, err := runner.Run(ctx, dir, "npm", "list", "-g", "--depth=0", a.name)
		return err == nil, nil
	case "uv":
		stdout, _, err := runner.Run(ctx, dir, "uv", "tool", "list")
		if err != nil {
			return false, nil
		}
		for _, line := range strings.Split(stdout, "\n") {
			fields := strings.Fields(line)
			if len(fields) > 0 && strings.EqualFold(fields[0], a.name) {
				return true, nil
			}
		}
		return false, nil
	case "mise":
		stdout, _, err := runner.Run(ctx, dir, "mise", "ls", a.name)
		if err != nil {
			return false, nil
		}
		return strings.TrimSpace(stdout) != "", nil
	default:
		return false, fmt.Errorf("unsupported package adapter %q", a.kind)
	}
}

func installCommand(a *pkgAdapter) (string, []string) {
	switch a.kind {
	case "brew":
		pkg := a.name
		if a.version != "" && !strings.Contains(pkg, "@") {
			pkg = pkg + "@" + a.version
		}
		return "brew", []string{"install", pkg}
	case "cask":
		return "brew", []string{"install", "--cask", a.name}
	case "apt":
		pkg := a.name
		if a.version != "" {
			pkg = pkg + "=" + a.version
		}
		return "apt-get", []string{"install", "-y", pkg}
	case "npm":
		pkg := a.name
		if a.version != "" {
			pkg = pkg + "@" + a.version
		}
		return "npm", []string{"install", "-g", pkg}
	case "uv":
		pkg := a.name
		if a.version != "" {
			pkg = pkg + "==" + a.version
		}
		return "uv", []string{"tool", "install", pkg}
	case "mise":
		pkg := a.name
		if a.version != "" {
			pkg = pkg + "@" + a.version
		}
		return "mise", []string{"use", "-g", pkg}
	case "winget":
		args := []string{"install", "--exact", "--id", a.name, "--accept-package-agreements", "--accept-source-agreements"}
		if a.version != "" {
			args = append(args, "--version", a.version)
		}
		return "winget", args
	default:
		return a.kind, []string{a.name}
	}
}

func installDMG(ctx context.Context, a *pkgAdapter, sctx Context) error {
	tmpDir, err := os.MkdirTemp("", "carryon-dmg-*")
	if err != nil {
		return fmt.Errorf("create temp dir for dmg: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	dmgPath := filepath.Join(tmpDir, "installer.dmg")
	if err := downloadFile(ctx, sctx.httpClient(), a.name, dmgPath, a.sha256); err != nil {
		return err
	}

	mountPoint := filepath.Join(tmpDir, "mnt")
	if err := os.MkdirAll(mountPoint, 0o755); err != nil {
		return fmt.Errorf("create mount point: %w", err)
	}

	runner := sctx.runner()
	if _, stderr, err := runner.Run(ctx, "", "hdiutil", "attach", "-nobrowse", "-quiet", "-mountpoint", mountPoint, dmgPath); err != nil {
		return fmt.Errorf("hdiutil attach failed: %w (%s)", err, strings.TrimSpace(stderr))
	}
	defer func() {
		_, _, _ = runner.Run(ctx, "", "hdiutil", "detach", "-quiet", mountPoint)
	}()

	srcApp := filepath.Join(mountPoint, a.appName)
	if _, err := os.Stat(srcApp); err != nil {
		return fmt.Errorf("app %q not found inside mounted dmg: %w", a.appName, err)
	}

	destDirs := sctx.AppDirs
	if len(destDirs) == 0 {
		destDirs = []string{"/Applications"}
		if sctx.HomeDir != "" {
			destDirs = append(destDirs, filepath.Join(sctx.HomeDir, "Applications"))
		}
	}

	var lastErr error
	for _, dir := range destDirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			lastErr = err
			continue
		}
		dstApp := filepath.Join(dir, a.appName)
		if _, stderr, err := runner.Run(ctx, "", "cp", "-R", srcApp, dstApp); err != nil {
			lastErr = fmt.Errorf("copy %s to %s: %w (%s)", srcApp, dstApp, err, strings.TrimSpace(stderr))
			continue
		}
		return nil
	}
	return fmt.Errorf("install %s from dmg failed: %w", a.appName, lastErr)
}

func downloadFile(ctx context.Context, client *http.Client, url, dest, expectedSHA256 string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build dmg download request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: unexpected HTTP status %d", url, resp.StatusCode)
	}

	out, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("create %s: %w", dest, err)
	}
	defer out.Close()

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hasher), resp.Body); err != nil {
		return fmt.Errorf("write %s: %w", dest, err)
	}

	if expectedSHA256 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, strings.TrimSpace(expectedSHA256)) {
			return fmt.Errorf("sha256 mismatch for %s: got %s, want %s", url, got, expectedSHA256)
		}
	}
	return nil
}
