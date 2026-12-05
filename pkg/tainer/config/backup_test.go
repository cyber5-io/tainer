package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupIncludesGitConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "tainer.yaml"), []byte("name: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := "[remote \"origin\"]\n\turl = git@example.com:x/y.git\n"
	if err := os.WriteFile(filepath.Join(proj, ".git", "config"), []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Backup("x", proj); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(BackupProjectDir("x"), ".git", "config"))
	if err != nil || string(got) != want {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestBackupToWritesPrivateCopiesAndIsStable(t *testing.T) {
	base, proj := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{"tainer.yaml": "name: x\n", ".env": "SECRET=1\n"} {
		if err := os.WriteFile(filepath.Join(proj, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := BackupTo(base, "x", proj); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "backups", "x")
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode: %v %v", fi, err)
	}
	for _, name := range []string{"tainer.yaml", ".env", "metadata.json"} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode: %v %v", name, fi, err)
		}
	}
	meta1, _ := os.ReadFile(filepath.Join(dir, "metadata.json"))
	time.Sleep(1100 * time.Millisecond)
	if err := BackupTo(base, "x", proj); err != nil {
		t.Fatal(err)
	}
	if meta2, _ := os.ReadFile(filepath.Join(dir, "metadata.json")); string(meta2) != string(meta1) {
		t.Fatalf("unchanged project rewrote metadata:\n%s\n%s", meta1, meta2)
	}
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("SECRET=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := BackupTo(base, "x", proj); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".env")); string(got) != "SECRET=2\n" {
		t.Fatalf(".env copy %q", got)
	}
}
