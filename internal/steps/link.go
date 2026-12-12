package steps

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arjunprakash027/carryon/internal/detect"
	"github.com/arjunprakash027/carryon/internal/manifest"
)

type linkPair struct {
	src string
	dst string
}

func resolveLinkPairs(step *manifest.LinkStep, targetPaths []string, sctx Context) ([]linkPair, error) {
	src := detect.ExpandPath(step.Source, sctx.ManifestDir, sctx.HomeDir)
	absSrc, err := filepath.Abs(src)
	if err != nil {
		return nil, fmt.Errorf("resolve link source %q: %w", step.Source, err)
	}
	srcInfo, err := os.Stat(absSrc)
	if err != nil {
		return nil, fmt.Errorf("link source %s: %w", absSrc, err)
	}

	var pairs []linkPair
	if srcInfo.IsDir() {
		entries, err := os.ReadDir(absSrc)
		if err != nil {
			return nil, fmt.Errorf("read link source directory %s: %w", absSrc, err)
		}
		for _, rawTarget := range targetPaths {
			dstDir := detect.ExpandPath(rawTarget, sctx.ManifestDir, sctx.HomeDir)
			for _, entry := range entries {
				name := entry.Name()
				if name == ".DS_Store" || strings.HasPrefix(name, "._") {
					continue
				}
				pairs = append(pairs, linkPair{
					src: filepath.Join(absSrc, name),
					dst: filepath.Join(dstDir, name),
				})
			}
		}
	} else {
		base := filepath.Base(absSrc)
		for _, rawTarget := range targetPaths {
			dstDir := detect.ExpandPath(rawTarget, sctx.ManifestDir, sctx.HomeDir)
			pairs = append(pairs, linkPair{
				src: absSrc,
				dst: filepath.Join(dstDir, base),
			})
		}
	}
	return pairs, nil
}

// CheckLink checks whether all resolved link pairs are satisfied, missing, or in conflict.
func CheckLink(step *manifest.LinkStep, targetPaths []string, sctx Context) (CheckResult, error) {
	if len(targetPaths) == 0 {
		return CheckResult{Status: StatusSkipped, Reason: "no matching link targets"}, nil
	}

	mode := step.Mode
	if mode == "" {
		mode = "symlink"
	}

	pairs, err := resolveLinkPairs(step, targetPaths, sctx)
	if err != nil {
		return CheckResult{Status: StatusFailed}, err
	}

	var missing []string
	for _, pair := range pairs {
		if mode == "symlink" {
			st, err := checkSymlinkPair(pair)
			if err != nil {
				return CheckResult{Status: st, Reason: err.Error()}, err
			}
			if st == StatusMissing {
				missing = append(missing, pair.dst)
			}
		} else {
			st, err := checkCopyPair(pair)
			if err != nil {
				return CheckResult{Status: st, Reason: err.Error()}, err
			}
			if st == StatusMissing {
				missing = append(missing, pair.dst)
			}
		}
	}

	if len(missing) > 0 {
		return CheckResult{
			Status: StatusMissing,
			Reason: fmt.Sprintf("missing %d link(s): %s", len(missing), strings.Join(missing, ", ")),
		}, nil
	}
	return CheckResult{Status: StatusSatisfied}, nil
}

// ApplyLink creates missing symlinks or copies without overwriting conflicts.
func ApplyLink(step *manifest.LinkStep, targetPaths []string, sctx Context) error {
	if len(targetPaths) == 0 {
		return nil
	}

	mode := step.Mode
	if mode == "" {
		mode = "symlink"
	}

	pairs, err := resolveLinkPairs(step, targetPaths, sctx)
	if err != nil {
		return err
	}

	for _, pair := range pairs {
		if mode == "symlink" {
			st, err := checkSymlinkPair(pair)
			if err != nil {
				return err
			}
			if st == StatusSatisfied {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(pair.dst), 0o755); err != nil {
				return fmt.Errorf("create target directory for %s: %w", pair.dst, err)
			}
			if err := os.Symlink(pair.src, pair.dst); err != nil {
				return fmt.Errorf("create symlink %s -> %s: %w", pair.dst, pair.src, err)
			}
		} else {
			st, err := checkCopyPair(pair)
			if err != nil {
				return err
			}
			if st == StatusSatisfied {
				continue
			}
			if err := copyPath(pair.src, pair.dst); err != nil {
				return fmt.Errorf("copy %s -> %s: %w", pair.src, pair.dst, err)
			}
		}
	}
	return nil
}

func checkSymlinkPair(pair linkPair) (Status, error) {
	fi, err := os.Lstat(pair.dst)
	if err != nil {
		if os.IsNotExist(err) {
			return StatusMissing, nil
		}
		return StatusFailed, fmt.Errorf("lstat %s: %w", pair.dst, err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return StatusConflict, fmt.Errorf("conflict at %s: existing file or directory", pair.dst)
	}
	dest, err := os.Readlink(pair.dst)
	if err != nil {
		return StatusFailed, fmt.Errorf("readlink %s: %w", pair.dst, err)
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(pair.dst), dest)
	}
	if sameLinkTarget(dest, pair.src) {
		return StatusSatisfied, nil
	}
	return StatusConflict, fmt.Errorf("symlink conflict at %s: points to %s, expected %s", pair.dst, dest, pair.src)
}

func sameLinkTarget(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if ca == cb {
		return true
	}
	ra, errA := filepath.EvalSymlinks(ca)
	rb, errB := filepath.EvalSymlinks(cb)
	return errA == nil && errB == nil && ra == rb
}

func checkCopyPair(pair linkPair) (Status, error) {
	dstInfo, err := os.Lstat(pair.dst)
	if err != nil {
		if os.IsNotExist(err) {
			return StatusMissing, nil
		}
		return StatusFailed, fmt.Errorf("lstat %s: %w", pair.dst, err)
	}
	if dstInfo.Mode()&os.ModeSymlink != 0 {
		return StatusConflict, fmt.Errorf("conflict at %s: existing symlink", pair.dst)
	}

	srcInfo, err := os.Stat(pair.src)
	if err != nil {
		return StatusFailed, err
	}
	if srcInfo.IsDir() != dstInfo.IsDir() {
		return StatusConflict, fmt.Errorf("conflict at %s: type mismatch with %s", pair.dst, pair.src)
	}

	if !srcInfo.IsDir() {
		same, err := filesEqual(pair.src, pair.dst)
		if err != nil {
			return StatusFailed, err
		}
		if !same {
			return StatusConflict, fmt.Errorf("conflict at %s: file content differs from %s", pair.dst, pair.src)
		}
		return StatusSatisfied, nil
	}

	var missing bool
	err = filepath.WalkDir(pair.src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(pair.src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(pair.dst, rel)
		ti, err := os.Lstat(target)
		if err != nil {
			if os.IsNotExist(err) {
				missing = true
				return nil
			}
			return err
		}
		if d.IsDir() {
			if !ti.IsDir() {
				return fmt.Errorf("conflict at %s: expected directory", target)
			}
			return nil
		}
		if ti.IsDir() || ti.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("conflict at %s: expected regular file", target)
		}
		same, err := filesEqual(path, target)
		if err != nil {
			return err
		}
		if !same {
			return fmt.Errorf("conflict at %s: file content differs from %s", target, path)
		}
		return nil
	})
	if err != nil {
		return StatusConflict, err
	}
	if missing {
		return StatusMissing, nil
	}
	return StatusSatisfied, nil
}

// filesEqual compares two files in fixed-size chunks so memory use stays
// bounded regardless of file size.
func filesEqual(a, b string) (bool, error) {
	const chunkSize = 64 * 1024
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()

	ab := make([]byte, chunkSize)
	bb := make([]byte, chunkSize)
	for {
		na, errA := io.ReadFull(fa, ab)
		nb, errB := io.ReadFull(fb, bb)
		if na > nb || (na == nb && !bytes.Equal(ab[:na], bb[:nb])) {
			return false, nil
		}
		if errA != nil {
			if errA == io.EOF || errA == io.ErrUnexpectedEOF {
				if errB == io.EOF || errB == io.ErrUnexpectedEOF {
					// Both exhausted; equal only if same bytes read.
					return na == nb, nil
				}
				if errB == nil {
					return false, nil // a ends before b: lengths differ
				}
				return false, errB
			}
			return false, errA
		}
		if errB != nil {
			return false, errB
		}
	}
}

func copyPath(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFile(src, dst, info.Mode().Perm())
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, fi.Mode().Perm())
	})
}

func copyFile(src, dst string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	// O_EXCL guarantees we only ever write a file we created ourselves: an
	// existing destination (including one that appeared between check and
	// copy) is never truncated or overwritten.
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		if os.IsExist(err) {
			in.Close()
			same, cerr := filesEqual(src, dst)
			if cerr != nil {
				return cerr
			}
			if !same {
				return fmt.Errorf("refusing to overwrite %s: content differs from %s", dst, src)
			}
			return nil // destination already matches the source
		}
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
