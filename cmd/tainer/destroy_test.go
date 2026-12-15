package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/registry"
)

// destroyTarget must let a registered project whose folder is gone be
// destroyed by name: the stale registration is otherwise permanent.
func TestDestroyTarget(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	t.Run("named project whose folder is gone resolves to its registered name", func(t *testing.T) {
		gone := filepath.Join(t.TempDir(), "went-away") // registered, never created
		if err := registry.Add("stale", gone, "react", "stale.tainer.me"); err != nil {
			t.Fatal(err)
		}
		name, dir, err := destroyTarget([]string{"stale"})
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if name != "stale" || dir != gone {
			t.Fatalf("got (%q, %q), want (%q, %q)", name, dir, "stale", gone)
		}
	})

	t.Run("named project with a corrupt manifest still refuses", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "tainer.yaml"), []byte(":"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := registry.Add("corrupt", dir, "react", "corrupt.tainer.me"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := destroyTarget([]string{"corrupt"}); err == nil {
			t.Fatal("err = nil, want manifest-invalid")
		}
	})

	t.Run("unknown project stays an error", func(t *testing.T) {
		if _, _, err := destroyTarget([]string{"nobody"}); err == nil {
			t.Fatal("err = nil, want project-not-found")
		}
	})
}
