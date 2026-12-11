package state

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const Filename = ".carryon.state"

type fileFormat struct {
	Version int            `json:"version"`
	Answers map[string]any `json:"answers"`
}

// Path returns the state file path for manifestDir.
func Path(manifestDir string) string {
	return filepath.Join(manifestDir, Filename)
}

// Load reads persisted prompt answers from .carryon.state.
// If the file does not exist, it returns (nil, false, nil).
func Load(manifestDir string) (map[string]any, bool, error) {
	p := Path(manifestDir)
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read %s: %w", p, err)
	}

	var f fileFormat
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, false, fmt.Errorf("corrupt state file %s: %w", p, err)
	}
	if f.Version != 1 || f.Answers == nil {
		return nil, false, fmt.Errorf("invalid state file %s: expected version 1 with answers map", p)
	}

	normalized := make(map[string]any, len(f.Answers))
	for k, v := range f.Answers {
		normalized[k] = normalizeValue(v)
	}
	return normalized, true, nil
}

// Save atomically persists prompt answers to .carryon.state.
func Save(manifestDir string, answers map[string]any) error {
	if answers == nil {
		answers = map[string]any{}
	}
	payload := fileFormat{
		Version: 1,
		Answers: answers,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(manifestDir, ".carryon.state.*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpPath, Path(manifestDir)); err != nil {
		return fmt.Errorf("commit state file: %w", err)
	}
	cleanup = false
	return nil
}

// NeedsGitIgnoreWarning reports true when manifestDir is inside a git repo
// and no .gitignore up to the repo root lists .carryon.state.
func NeedsGitIgnoreWarning(manifestDir string) bool {
	abs, err := filepath.Abs(manifestDir)
	if err != nil {
		return false
	}

	inGitRepo := false
	ignored := false
	dir := abs
	for {
		if gitignoreHasEntry(filepath.Join(dir, ".gitignore"), Filename) {
			ignored = true
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			inGitRepo = true
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return inGitRepo && !ignored
}

func gitignoreHasEntry(path, entry string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "/")
		if line == entry {
			return true
		}
	}
	return false
}

func normalizeValue(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return v
		}
		out = append(out, s)
	}
	return out
}
