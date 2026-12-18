package workflow

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadBundleExcludesRepositorySecretsAndRejectsSymlinks(t *testing.T) {
	dir := t.TempDir()
	bundle := testBundle()
	write := func(path, body string) {
		t.Helper()
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("workflow.yaml", bundle.YAML)
	for path, body := range bundle.Files {
		write(path, body)
	}
	write(".env", "SECRET=test-only")
	write("unrelated/private.txt", "must not be collected")
	got, err := ReadBundle(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != len(bundle.Files) {
		t.Fatalf("collected unrelated files: %v", got.Files)
	}
	if err = os.Symlink(filepath.Join(dir, ".env"), filepath.Join(dir, "skills", "secret")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err = ReadBundle(dir); err == nil {
		t.Fatal("followed a secret symlink")
	}
}
