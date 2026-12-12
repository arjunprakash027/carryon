package steps

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/arjunprakash027/carryon/internal/manifest"
)

// TestCopyModeNeverOverwritesExistingFiles covers audit finding D-1: copy mode
// must not truncate or overwrite existing user files, including files that
// appear between the check and the copy.
func TestCopyModeNeverOverwritesExistingFiles(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	homeDir := filepath.Join(tmp, "home")

	srcDir := filepath.Join(repoDir, "config")
	dstDir := filepath.Join(homeDir, ".config")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "app.toml"), []byte("from repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sctx := Context{ManifestDir: repoDir, HomeDir: homeDir}
	step := &manifest.LinkStep{Source: "./config", Mode: "copy"}
	targets := []string{"~/.config"}

	// Pre-existing user file with different content: must be preserved.
	userFile := filepath.Join(dstDir, "user.toml")
	userContent := []byte("my precious local edits\n")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userFile, userContent, 0o644); err != nil {
		t.Fatal(err)
	}
	// Destination file that appears between check and copy: simulate by
	// copying directly after the check said missing (O_EXCL must save it).
	lateFile := filepath.Join(dstDir, "late.toml")

	res, err := CheckLink(step, targets, sctx)
	if err != nil || res.Status != StatusMissing {
		t.Fatalf("expected missing, got (%v, %v)", res, err)
	}
	// A file appears in the destination right after the check ran.
	if err := os.WriteFile(lateFile, []byte("racer content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ApplyLink(step, targets, sctx); err != nil {
		t.Fatalf("ApplyLink: %v", err)
	}

	// Missing file was copied.
	got, err := os.ReadFile(filepath.Join(dstDir, "app.toml"))
	if err != nil || !bytes.Equal(got, []byte("from repo\n")) {
		t.Fatalf("app.toml not copied: %q, %v", got, err)
	}
	// Pre-existing user file untouched.
	got, err = os.ReadFile(userFile)
	if err != nil || !bytes.Equal(got, userContent) {
		t.Fatalf("user.toml was modified: %q, %v", got, err)
	}
	// Late-appearing file untouched too (repo has no late.toml, so this
	// checks the walker did not clobber it; the direct race test below is
	// the sharp edge).
	got, err = os.ReadFile(lateFile)
	if err != nil || !bytes.Equal(got, []byte("racer content\n")) {
		t.Fatalf("late.toml was modified: %q, %v", got, err)
	}
}

// TestCopyFileRaceWithExistingDestination exercises copyFile itself against a
// destination that exists at copy time (the check-and-copy race window).
func TestCopyFileRaceWithExistingDestination(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.txt")
	dst := filepath.Join(tmp, "dst.txt")
	if err := os.WriteFile(src, []byte("source content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("existing different content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := copyFile(src, dst, 0o644)
	if err == nil {
		t.Fatal("expected copyFile to refuse overwriting a differing destination")
	}
	got, rerr := os.ReadFile(dst)
	if rerr != nil || !bytes.Equal(got, []byte("existing different content\n")) {
		t.Fatalf("destination was modified: %q, %v", got, rerr)
	}

	// Identical destination: refused write path treats it as already satisfied.
	src2 := filepath.Join(tmp, "src2.txt")
	dst2 := filepath.Join(tmp, "dst2.txt")
	if err := os.WriteFile(src2, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst2, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src2, dst2, 0o644); err != nil {
		t.Fatalf("identical destination should be a no-op: %v", err)
	}
}

// TestCopyFileDoesNotTruncate covers the exact D-1 regression: O_TRUNC would
// have emptied the destination even on a failed/partial write.
func TestCopyFileDoesNotTruncate(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.txt")
	dst := filepath.Join(tmp, "dst.txt")
	long := bytes.Repeat([]byte("x"), 4096)
	if err := os.WriteFile(src, long, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, long, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst, 0o644); err != nil {
		t.Fatalf("identical copy: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil || info.Size() != int64(len(long)) {
		t.Fatalf("destination truncated: size=%d err=%v", info.Size(), err)
	}
}

// TestFilesEqualLargeFileChunked covers audit finding D-2: comparison must be
// correct for files larger than the fixed chunk size (and must not load them
// whole).
func TestFilesEqualLargeFileChunked(t *testing.T) {
	tmp := t.TempDir()
	// 3 MiB — well past the 64 KiB comparison chunks.
	const size = 3 * 1024 * 1024
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i * 7)
	}

	a := filepath.Join(tmp, "a.bin")
	b := filepath.Join(tmp, "b.bin")
	c := filepath.Join(tmp, "c.bin")
	if err := os.WriteFile(a, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, data, 0o644); err != nil {
		t.Fatal(err)
	}
	// Differ only in the last byte.
	diff := make([]byte, size)
	copy(diff, data)
	diff[size-1] ^= 0xFF
	if err := os.WriteFile(c, diff, 0o644); err != nil {
		t.Fatal(err)
	}

	same, err := filesEqual(a, b)
	if err != nil || !same {
		t.Fatalf("identical large files: equal=%v err=%v", same, err)
	}
	same, err = filesEqual(a, c)
	if err != nil || same {
		t.Fatalf("differing large files: equal=%v err=%v", same, err)
	}
	// Size mismatch where prefix is identical.
	d := filepath.Join(tmp, "d.bin")
	if err := os.WriteFile(d, append(append([]byte{}, data...), 0x01), 0o644); err != nil {
		t.Fatal(err)
	}
	same, err = filesEqual(a, d)
	if err != nil || same {
		t.Fatalf("size-mismatched files: equal=%v err=%v", same, err)
	}
	same, err = filesEqual(d, a)
	if err != nil || same {
		t.Fatalf("size-mismatched files (reversed): equal=%v err=%v", same, err)
	}
}

// TestFilesEqualChunkBoundary ensures equality holds exactly at chunk
// boundaries (multiples of 64 KiB).
func TestFilesEqualChunkBoundary(t *testing.T) {
	tmp := t.TempDir()
	chunk := 64 * 1024
	for _, mult := range []int{0, 1, 2} {
		size := mult * chunk
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i)
		}
		a := filepath.Join(tmp, fmt.Sprintf("a%d.bin", mult))
		b := filepath.Join(tmp, fmt.Sprintf("b%d.bin", mult))
		if err := os.WriteFile(a, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b, append(append([]byte{}, data...), 'z'), 0o644); err != nil {
			t.Fatal(err)
		}
		// a == a
		same, err := filesEqual(a, a)
		if err != nil || !same {
			t.Fatalf("size %d self-compare: equal=%v err=%v", size, same, err)
		}
		// a is a strict prefix of b -> not equal.
		same, err = filesEqual(a, b)
		if err != nil || same {
			t.Fatalf("size %d prefix compare: equal=%v err=%v", size, same, err)
		}
	}
}