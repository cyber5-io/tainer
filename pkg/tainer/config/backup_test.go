package config

import (
	"os"
	"path/filepath"
	"testing"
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
