package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	FilenameYML  = "carryon.yml"
	FilenameYAML = "carryon.yaml"
)

// BuiltinVars lists built-in fact names reserved by carryon.
var BuiltinVars = []string{"os", "arch"}

var identPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// Manifest represents a carryon v1 setup manifest.
type Manifest struct {
	Version int                   `yaml:"version" json:"version" jsonschema:"required,enum=1"`
	Name    string                `yaml:"name" json:"name" jsonschema:"required,minLength=1"`
	Detect  map[string]DetectRule `yaml:"detect,omitempty" json:"detect,omitempty"`
	Prompts []Prompt              `yaml:"prompts,omitempty" json:"prompts,omitempty"`
	Steps   []Step                `yaml:"steps" json:"steps" jsonschema:"required,minItems=1"`
}

// DetectRule defines one machine-state probe.
type DetectRule struct {
	Cmd  string `yaml:"cmd,omitempty" json:"cmd,omitempty"`
	App  string `yaml:"app,omitempty" json:"app,omitempty"`
	Path string `yaml:"path,omitempty" json:"path,omitempty"`
	Env  string `yaml:"env,omitempty" json:"env,omitempty"`
}

// Prompt defines one interactive user choice.
type Prompt struct {
	ID      string   `yaml:"id" json:"id" jsonschema:"required,minLength=1"`
	Type    string   `yaml:"type" json:"type" jsonschema:"required,enum=select,enum=multiselect,enum=confirm,enum=input"`
	Message string   `yaml:"message" json:"message" jsonschema:"required,minLength=1"`
	Options []string `yaml:"options,omitempty" json:"options,omitempty"`
	Default any      `yaml:"default,omitempty" json:"default,omitempty"`
	When    *When    `yaml:"when,omitempty" json:"when,omitempty"`
}

// Step defines one idempotent setup action.
type Step struct {
	Name  string     `yaml:"name" json:"name" jsonschema:"required,minLength=1"`
	When  *When      `yaml:"when,omitempty" json:"when,omitempty"`
	Dir   *DirStep   `yaml:"dir,omitempty" json:"dir,omitempty"`
	Link  *LinkStep  `yaml:"link,omitempty" json:"link,omitempty"`
	Pkg   *PkgStep   `yaml:"pkg,omitempty" json:"pkg,omitempty"`
	Run   *RunStep   `yaml:"run,omitempty" json:"run,omitempty"`
	Git   *GitStep   `yaml:"git,omitempty" json:"git,omitempty"`
	Agent *AgentStep `yaml:"agent,omitempty" json:"agent,omitempty"`
}

// AgentStep launches a Herdr-managed coding agent session.
type AgentStep struct {
	Harness    string `yaml:"harness" json:"harness" jsonschema:"required,enum=claude,enum=pi,enum=codex,enum=agy"`
	Model      string `yaml:"model,omitempty" json:"model,omitempty"`
	Cwd        string `yaml:"cwd,omitempty" json:"cwd,omitempty"`
	Prompt     string `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	PromptFile string `yaml:"prompt_file,omitempty" json:"prompt_file,omitempty"`
}

// GitStep clones (and optionally fast-forward updates) a Git / GitHub repository.
type GitStep struct {
	Repo   string `yaml:"repo" json:"repo" jsonschema:"required,minLength=1"`
	Path   string `yaml:"path" json:"path" jsonschema:"required,minLength=1"`
	Ref    string `yaml:"ref,omitempty" json:"ref,omitempty"`
	Update bool   `yaml:"update,omitempty" json:"update,omitempty"`
}

// DirStep ensures one or more directories exist.
type DirStep struct {
	Paths []string `yaml:"paths" json:"paths" jsonschema:"required,minItems=1"`
}

// LinkStep symlinks or copies source files/directories into one or more target directories.
type LinkStep struct {
	Source  string       `yaml:"source" json:"source" jsonschema:"required,minLength=1"`
	Mode    string       `yaml:"mode,omitempty" json:"mode,omitempty" jsonschema:"enum=symlink,enum=copy"`
	Targets []LinkTarget `yaml:"targets" json:"targets" jsonschema:"required,minItems=1"`
}

// LinkTarget specifies a destination directory and an optional condition.
type LinkTarget struct {
	When *When  `yaml:"when,omitempty" json:"when,omitempty"`
	Path string `yaml:"path" json:"path" jsonschema:"required,minLength=1"`
}

// PkgStep installs a package or application using an OS-appropriate adapter.
type PkgStep struct {
	MacOS   *MacOSPkg   `yaml:"macos,omitempty" json:"macos,omitempty"`
	Linux   *LinuxPkg   `yaml:"linux,omitempty" json:"linux,omitempty"`
	Windows *WindowsPkg `yaml:"windows,omitempty" json:"windows,omitempty"`
}

// MacOSPkg defines macOS-only package adapters.
type MacOSPkg struct {
	Brew    string `yaml:"brew,omitempty" json:"brew,omitempty"`
	Cask    string `yaml:"cask,omitempty" json:"cask,omitempty"`
	DMG     string `yaml:"dmg,omitempty" json:"dmg,omitempty"`
	AppName string `yaml:"app_name,omitempty" json:"app_name,omitempty"`
	SHA256  string `yaml:"sha256,omitempty" json:"sha256,omitempty"`
	NPM     string `yaml:"npm,omitempty" json:"npm,omitempty"`
	UV      string `yaml:"uv,omitempty" json:"uv,omitempty"`
	Mise    string `yaml:"mise,omitempty" json:"mise,omitempty"`
	Version string `yaml:"version,omitempty" json:"version,omitempty"`
}

// LinuxPkg defines Linux/WSL package adapters.
type LinuxPkg struct {
	Apt     string `yaml:"apt,omitempty" json:"apt,omitempty"`
	Brew    string `yaml:"brew,omitempty" json:"brew,omitempty"`
	NPM     string `yaml:"npm,omitempty" json:"npm,omitempty"`
	UV      string `yaml:"uv,omitempty" json:"uv,omitempty"`
	Mise    string `yaml:"mise,omitempty" json:"mise,omitempty"`
	Version string `yaml:"version,omitempty" json:"version,omitempty"`
}

// WindowsPkg defines native Windows package adapters.
type WindowsPkg struct {
	Winget  string `yaml:"winget,omitempty" json:"winget,omitempty"`
	NPM     string `yaml:"npm,omitempty" json:"npm,omitempty"`
	UV      string `yaml:"uv,omitempty" json:"uv,omitempty"`
	Mise    string `yaml:"mise,omitempty" json:"mise,omitempty"`
	Version string `yaml:"version,omitempty" json:"version,omitempty"`
}

// RunStep executes a shell command with optional idempotency check and interactive handoff.
type RunStep struct {
	Cmd         string `yaml:"cmd,omitempty" json:"cmd,omitempty"`
	MacOS       string `yaml:"macos,omitempty" json:"macos,omitempty"`
	Linux       string `yaml:"linux,omitempty" json:"linux,omitempty"`
	Windows     string `yaml:"windows,omitempty" json:"windows,omitempty"`
	Check       string `yaml:"check,omitempty" json:"check,omitempty"`
	Message     string `yaml:"message,omitempty" json:"message,omitempty"`
	Interactive bool   `yaml:"interactive,omitempty" json:"interactive,omitempty"`
}

// Discover resolves a directory or file path to an absolute manifest path.
// It fails if both carryon.yml and carryon.yaml exist in the same directory.
func Discover(path string) (string, error) {
	if path == "" {
		path = "."
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", path, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("stat %q: %w", path, err)
	}

	if info.IsDir() {
		ymlPath := filepath.Join(abs, FilenameYML)
		yamlPath := filepath.Join(abs, FilenameYAML)
		hasYML := fileExists(ymlPath)
		hasYAML := fileExists(yamlPath)
		if hasYML && hasYAML {
			return "", fmt.Errorf("ambiguous manifest: both %s and %s exist in %s", FilenameYML, FilenameYAML, abs)
		}
		if hasYML {
			return ymlPath, nil
		}
		if hasYAML {
			return yamlPath, nil
		}
		return "", fmt.Errorf("no %s or %s found in %s", FilenameYML, FilenameYAML, abs)
	}

	base := filepath.Base(abs)
	if base == FilenameYML || base == FilenameYAML {
		dir := filepath.Dir(abs)
		if fileExists(filepath.Join(dir, FilenameYML)) && fileExists(filepath.Join(dir, FilenameYAML)) {
			return "", fmt.Errorf("ambiguous manifest: both %s and %s exist in %s", FilenameYML, FilenameYAML, dir)
		}
	}
	return abs, nil
}

// Load discovers, parses, and validates a manifest from a file or directory path.
func Load(path string) (*Manifest, string, error) {
	manifestPath, err := Discover(path)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, "", fmt.Errorf("read %s: %w", manifestPath, err)
	}
	m, err := Parse(data)
	if err != nil {
		return nil, manifestPath, err
	}
	return m, manifestPath, nil
}

// Parse strictly decodes YAML bytes into a Manifest and validates it.
func Parse(data []byte) (*Manifest, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("manifest is empty")
	}

	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("decode manifest YAML: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("manifest must contain a single YAML document")
	}

	if err := Validate(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks structural invariants, OS/adapter constraints, and static condition validity.
func Validate(m *Manifest) error {
	var errs []error

	if m.Version != 1 {
		errs = append(errs, fmt.Errorf("version must be 1, got %d", m.Version))
	}
	if strings.TrimSpace(m.Name) == "" {
		errs = append(errs, errors.New("name is required"))
	}

	boolFacts := make(map[string]struct{}, len(m.Detect))

	detectKeys := make([]string, 0, len(m.Detect))
	for k := range m.Detect {
		detectKeys = append(detectKeys, k)
	}
	sort.Strings(detectKeys)

	for _, k := range detectKeys {
		rule := m.Detect[k]
		if !isValidIdent(k) {
			errs = append(errs, fmt.Errorf("detect.%s: invalid identifier", k))
		} else if isBuiltin(k) {
			errs = append(errs, fmt.Errorf("detect.%s: collides with built-in variable", k))
		} else {
			boolFacts[k] = struct{}{}
		}

		setCount := countNonEmpty(rule.Cmd, rule.App, rule.Path, rule.Env)
		if setCount != 1 {
			errs = append(errs, fmt.Errorf("detect.%s: exactly one of cmd, app, path, or env must be set (got %d)", k, setCount))
		}
	}

	definedPrompts := make(map[string]Prompt, len(m.Prompts))
	for i, p := range m.Prompts {
		prefix := fmt.Sprintf("prompts[%d]", i)
		idValid := false
		if !isValidIdent(p.ID) {
			errs = append(errs, fmt.Errorf("%s.id: invalid identifier %q", prefix, p.ID))
		} else if isBuiltin(p.ID) {
			errs = append(errs, fmt.Errorf("%s.id: %q collides with built-in variable", prefix, p.ID))
		} else if _, inDetect := m.Detect[p.ID]; inDetect {
			errs = append(errs, fmt.Errorf("%s.id: %q collides with detect key", prefix, p.ID))
		} else if _, dup := definedPrompts[p.ID]; dup {
			errs = append(errs, fmt.Errorf("%s.id: duplicate prompt id %q", prefix, p.ID))
		} else {
			idValid = true
		}

		if strings.TrimSpace(p.Message) == "" {
			errs = append(errs, fmt.Errorf("%s.message: required", prefix))
		}

		if p.When != nil {
			errs = append(errs, validateWhen(prefix+".when", p.When, boolFacts, definedPrompts)...)
		}

		switch p.Type {
		case "select", "multiselect":
			if len(p.Options) == 0 {
				errs = append(errs, fmt.Errorf("%s.options: required for type %q", prefix, p.Type))
			}
			optSeen := make(map[string]struct{}, len(p.Options))
			for j, opt := range p.Options {
				if strings.TrimSpace(opt) == "" {
					errs = append(errs, fmt.Errorf("%s.options[%d]: must be non-empty", prefix, j))
				}
				if _, dup := optSeen[opt]; dup {
					errs = append(errs, fmt.Errorf("%s.options[%d]: duplicate option %q", prefix, j, opt))
				}
				optSeen[opt] = struct{}{}
			}
		case "confirm", "input":
			if len(p.Options) > 0 {
				errs = append(errs, fmt.Errorf("%s.options: not allowed for type %q", prefix, p.Type))
			}
		default:
			errs = append(errs, fmt.Errorf("%s.type: unsupported prompt type %q", prefix, p.Type))
		}

		if p.Default != nil {
			errs = append(errs, validatePromptDefault(prefix+".default", p)...)
		}

		if idValid {
			definedPrompts[p.ID] = p
			if p.Type == "confirm" {
				boolFacts[p.ID] = struct{}{}
			}
		}
	}

	if len(m.Steps) == 0 {
		errs = append(errs, errors.New("steps: at least one step is required"))
	}

	for i, s := range m.Steps {
		prefix := fmt.Sprintf("steps[%d]", i)
		if strings.TrimSpace(s.Name) == "" {
			errs = append(errs, fmt.Errorf("%s.name: required", prefix))
		}
		if s.When != nil {
			errs = append(errs, validateWhen(prefix+".when", s.When, boolFacts, definedPrompts)...)
		}

		actionCount := 0
		if s.Dir != nil {
			actionCount++
		}
		if s.Link != nil {
			actionCount++
		}
		if s.Pkg != nil {
			actionCount++
		}
		if s.Run != nil {
			actionCount++
		}
		if s.Git != nil {
			actionCount++
		}
		if s.Agent != nil {
			actionCount++
		}
		if actionCount != 1 {
			errs = append(errs, fmt.Errorf("%s: exactly one of dir, link, pkg, run, git, or agent must be set (got %d)", prefix, actionCount))
			continue
		}

		if s.Dir != nil {
			errs = append(errs, validateDir(prefix+".dir", s.Dir)...)
		}
		if s.Link != nil {
			errs = append(errs, validateLink(prefix+".link", s.Link, boolFacts, definedPrompts)...)
		}
		if s.Pkg != nil {
			errs = append(errs, validatePkg(prefix+".pkg", s.Pkg)...)
		}
		if s.Run != nil {
			errs = append(errs, validateRun(prefix+".run", s.Run)...)
		}
		if s.Git != nil {
			errs = append(errs, validateGit(prefix+".git", s.Git)...)
		}
		if s.Agent != nil {
			errs = append(errs, validateAgent(prefix+".agent", s.Agent)...)
		}
	}

	return errors.Join(errs...)
}

func validatePromptDefault(prefix string, p Prompt) []error {
	switch p.Type {
	case "select":
		s, ok := p.Default.(string)
		if !ok {
			return []error{fmt.Errorf("%s: select default must be a string, got %T", prefix, p.Default)}
		}
		if len(p.Options) > 0 && !slices.Contains(p.Options, s) {
			return []error{fmt.Errorf("%s: invalid default option %q (allowed: %v)", prefix, s, p.Options)}
		}
	case "multiselect":
		var items []string
		switch v := p.Default.(type) {
		case []string:
			items = v
		case []any:
			items = make([]string, 0, len(v))
			for idx, raw := range v {
				s, ok := raw.(string)
				if !ok {
					return []error{fmt.Errorf("%s[%d]: multiselect default element must be a string, got %T", prefix, idx, raw)}
				}
				items = append(items, s)
			}
		default:
			return []error{fmt.Errorf("%s: multiselect default must be a list of strings, got %T", prefix, p.Default)}
		}
		var errs []error
		for idx, s := range items {
			if len(p.Options) > 0 && !slices.Contains(p.Options, s) {
				errs = append(errs, fmt.Errorf("%s[%d]: invalid default option %q (allowed: %v)", prefix, idx, s, p.Options))
			}
		}
		return errs
	case "confirm":
		if _, ok := p.Default.(bool); !ok {
			return []error{fmt.Errorf("%s: confirm default must be a boolean, got %T", prefix, p.Default)}
		}
	case "input":
		if _, ok := p.Default.(string); !ok {
			return []error{fmt.Errorf("%s: input default must be a string, got %T", prefix, p.Default)}
		}
	}
	return nil
}

func validateDir(prefix string, d *DirStep) []error {
	var errs []error
	if len(d.Paths) == 0 {
		errs = append(errs, fmt.Errorf("%s.paths: at least one path is required", prefix))
	}
	for i, p := range d.Paths {
		if strings.TrimSpace(p) == "" {
			errs = append(errs, fmt.Errorf("%s.paths[%d]: must be non-empty", prefix, i))
		}
	}
	return errs
}

func validateLink(prefix string, l *LinkStep, boolFacts map[string]struct{}, prompts map[string]Prompt) []error {
	var errs []error
	if strings.TrimSpace(l.Source) == "" {
		errs = append(errs, fmt.Errorf("%s.source: required", prefix))
	}
	if l.Mode != "" && l.Mode != "symlink" && l.Mode != "copy" {
		errs = append(errs, fmt.Errorf("%s.mode: must be symlink or copy, got %q", prefix, l.Mode))
	}
	if len(l.Targets) == 0 {
		errs = append(errs, fmt.Errorf("%s.targets: at least one target is required", prefix))
	}
	for i, t := range l.Targets {
		tPrefix := fmt.Sprintf("%s.targets[%d]", prefix, i)
		if strings.TrimSpace(t.Path) == "" {
			errs = append(errs, fmt.Errorf("%s.path: required", tPrefix))
		}
		if t.When != nil {
			errs = append(errs, validateWhen(tPrefix+".when", t.When, boolFacts, prompts)...)
		}
	}
	return errs
}

func validatePkg(prefix string, p *PkgStep) []error {
	var errs []error
	if p.MacOS == nil && p.Linux == nil && p.Windows == nil {
		errs = append(errs, fmt.Errorf("%s: at least one of macos, linux, or windows must be set", prefix))
		return errs
	}
	if p.MacOS != nil {
		m := p.MacOS
		adapters := countNonEmpty(m.Brew, m.Cask, m.DMG, m.NPM, m.UV, m.Mise)
		if adapters != 1 {
			errs = append(errs, fmt.Errorf("%s.macos: exactly one of brew, cask, dmg, npm, uv, or mise must be set (got %d)", prefix, adapters))
		}
		if m.DMG != "" && strings.TrimSpace(m.AppName) == "" {
			errs = append(errs, fmt.Errorf("%s.macos.app_name: required when dmg is set", prefix))
		}
		if m.DMG == "" && (m.AppName != "" || m.SHA256 != "") {
			errs = append(errs, fmt.Errorf("%s.macos: app_name and sha256 are only valid with dmg", prefix))
		}
	}
	if p.Linux != nil {
		l := p.Linux
		adapters := countNonEmpty(l.Apt, l.Brew, l.NPM, l.UV, l.Mise)
		if adapters != 1 {
			errs = append(errs, fmt.Errorf("%s.linux: exactly one of apt, brew, npm, uv, or mise must be set (got %d)", prefix, adapters))
		}
	}
	if p.Windows != nil {
		w := p.Windows
		adapters := countNonEmpty(w.Winget, w.NPM, w.UV, w.Mise)
		if adapters != 1 {
			errs = append(errs, fmt.Errorf("%s.windows: exactly one of winget, npm, uv, or mise must be set (got %d)", prefix, adapters))
		}
	}
	return errs
}

func validateRun(prefix string, r *RunStep) []error {
	var errs []error
	hasCmd := strings.TrimSpace(r.Cmd) != ""
	hasMacOS := strings.TrimSpace(r.MacOS) != ""
	hasLinux := strings.TrimSpace(r.Linux) != ""
	hasWindows := strings.TrimSpace(r.Windows) != ""

	if !hasCmd && !hasMacOS && !hasLinux && !hasWindows {
		errs = append(errs, fmt.Errorf("%s: at least one of cmd, macos, linux, or windows must be set", prefix))
	}
	if hasCmd && (hasMacOS || hasLinux || hasWindows) {
		errs = append(errs, fmt.Errorf("%s: cmd cannot be combined with macos, linux, or windows", prefix))
	}
	return errs
}

func validateGit(prefix string, g *GitStep) []error {
	var errs []error
	if strings.TrimSpace(g.Repo) == "" {
		errs = append(errs, fmt.Errorf("%s.repo: required", prefix))
	}
	if strings.TrimSpace(g.Path) == "" {
		errs = append(errs, fmt.Errorf("%s.path: required", prefix))
	}
	return errs
}

var allowedAgentHarnesses = []string{"claude", "pi", "codex", "agy"}

func validateAgent(prefix string, a *AgentStep) []error {
	var errs []error
	if strings.TrimSpace(a.Harness) == "" {
		errs = append(errs, fmt.Errorf("%s.harness: required", prefix))
	} else if !slices.Contains(allowedAgentHarnesses, a.Harness) {
		errs = append(errs, fmt.Errorf("%s.harness: unsupported harness %q (allowed: %s)", prefix, a.Harness, strings.Join(allowedAgentHarnesses, ", ")))
	}

	hasPrompt := strings.TrimSpace(a.Prompt) != ""
	hasPromptFile := strings.TrimSpace(a.PromptFile) != ""
	switch {
	case hasPrompt && hasPromptFile:
		errs = append(errs, fmt.Errorf("%s: prompt and prompt_file are mutually exclusive", prefix))
	case !hasPrompt && !hasPromptFile:
		errs = append(errs, fmt.Errorf("%s: exactly one of prompt or prompt_file must be set", prefix))
	}
	return errs
}

func countNonEmpty(values ...string) int {
	n := 0
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			n++
		}
	}
	return n
}

func isValidIdent(s string) bool {
	return identPattern.MatchString(s)
}

func isBuiltin(s string) bool {
	return slices.Contains(BuiltinVars, s)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
