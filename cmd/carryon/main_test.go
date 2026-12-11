package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI_VersionAndSchema(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"version"}, &out, &errBuf); code != 0 {
		t.Fatalf("version exit = %d, stderr = %s", code, errBuf.String())
	}
	if !strings.HasPrefix(out.String(), "carryon ") {
		t.Errorf("version output = %q, want prefix 'carryon '", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"schema"}, &out, &errBuf); code != 0 {
		t.Fatalf("schema exit = %d, stderr = %s", code, errBuf.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("schema output invalid JSON: %v", err)
	}
	if _, ok := doc["$schema"]; !ok {
		t.Error("schema output missing $schema")
	}
}

func TestCLI_Validate(t *testing.T) {
	dir := t.TempDir()
	validPath := filepath.Join(dir, "carryon.yml")
	if err := os.WriteFile(validPath, []byte("version: 1\nname: ok\nsteps:\n  - name: d\n    dir: { paths: [./out] }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"validate", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("validate valid exit = %d, stderr = %s", code, errBuf.String())
	}

	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "carryon.yml"), []byte("version: 1\nname: bad\nextra: 1\nsteps: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"validate", badDir}, &out, &errBuf); code == 0 {
		t.Fatal("validate invalid exit = 0, want non-zero")
	}
}
