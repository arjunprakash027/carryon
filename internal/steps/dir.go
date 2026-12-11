package steps

import (
	"fmt"
	"os"
	"strings"

	"github.com/arjunprakash027/carryon/internal/detect"
	"github.com/arjunprakash027/carryon/internal/manifest"
)

// CheckDir checks whether all target directories exist.
func CheckDir(step *manifest.DirStep, sctx Context) (CheckResult, error) {
	var missing []string
	for _, raw := range step.Paths {
		p := detect.ExpandPath(raw, sctx.ManifestDir, sctx.HomeDir)
		info, err := os.Stat(p)
		if err != nil {
			if os.IsNotExist(err) {
				missing = append(missing, p)
				continue
			}
			return CheckResult{Status: StatusFailed}, fmt.Errorf("stat directory %s: %w", p, err)
		}
		if !info.IsDir() {
			return CheckResult{
				Status: StatusConflict,
				Reason: fmt.Sprintf("%s exists and is not a directory", p),
			}, fmt.Errorf("path %s exists and is not a directory", p)
		}
	}
	if len(missing) > 0 {
		return CheckResult{
			Status: StatusMissing,
			Reason: fmt.Sprintf("missing %d directory(s): %s", len(missing), strings.Join(missing, ", ")),
		}, nil
	}
	return CheckResult{Status: StatusSatisfied}, nil
}

// ApplyDir creates all missing directories.
func ApplyDir(step *manifest.DirStep, sctx Context) error {
	for _, raw := range step.Paths {
		p := detect.ExpandPath(raw, sctx.ManifestDir, sctx.HomeDir)
		if err := os.MkdirAll(p, 0o755); err != nil {
			return fmt.Errorf("create directory %s: %w", p, err)
		}
	}
	return nil
}
