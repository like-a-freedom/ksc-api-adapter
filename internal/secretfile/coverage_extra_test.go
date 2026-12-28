package secretfile

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateDirectoryAndWriteNew(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := ValidateDirectory(ctx, dir); err != nil {
		t.Fatalf("ValidateDirectory(tempdir): %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := ValidateDirectory(cancelled, dir); err == nil {
		t.Error("ValidateDirectory with cancelled context: want error")
	}
	if err := ValidateDirectory(ctx, filepath.Join(dir, "missing")); err == nil {
		t.Error("ValidateDirectory(missing): want error")
	}

	path := filepath.Join(dir, "secret.txt")
	contents := []byte("coverage-secret")
	if err := WriteNew(ctx, path, contents); err != nil {
		t.Fatalf("WriteNew: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(contents) {
		t.Errorf("contents = %q, want %q", got, contents)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
	if err := WriteNew(ctx, path, contents); err == nil {
		t.Error("WriteNew on existing file: want error")
	}
	if err := WriteNew(cancelled, filepath.Join(dir, "other.txt"), contents); err == nil {
		t.Error("WriteNew with cancelled context: want error")
	}
}
