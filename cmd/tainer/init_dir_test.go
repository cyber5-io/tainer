package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/registry"
)

// initHome isolates HOME and runs the test from a throwaway working folder,
// failing if anything leaves a literal ~ entry behind in it.
func initHome(t *testing.T) string {
	t.Helper()
	home := settingsHome(t)
	work := t.TempDir()
	t.Chdir(work)
	t.Cleanup(func() {
		if _, err := os.Lstat(filepath.Join(work, "~")); err == nil {
			t.Error("a literal ~ folder was created in the working folder")
		}
	})
	return home
}

func TestInitDirExpandsTilde(t *testing.T) {
	home := initHome(t)
	_, raw, exit := runCmd(t, cmdInit, "wp", "--dir", "~/sites/blog", "--json")
	if exit != -1 {
		t.Fatalf("exit %d %s", exit, raw)
	}
	if _, err := os.Stat(filepath.Join(home, "~")); err == nil {
		t.Error("literal ~ folder created")
	}
	want := filepath.Join(home, "sites", "blog")
	if _, err := os.Stat(filepath.Join(want, "tainer.yaml")); err != nil {
		t.Fatalf("missing manifest: %v", err)
	}
	p, ok := registry.Get("blog")
	if !ok || p.Path != want {
		t.Errorf("registry path = %q (found %v), want %q", p.Path, ok, want)
	}
}

func TestInitDirNameDefaultsToTargetBasename(t *testing.T) {
	home := initHome(t)
	_, raw, exit := runCmd(t, cmdInit, "wp", "--dir="+filepath.Join(home, "shop"), "--json")
	if exit != -1 || !strings.Contains(raw, `"projectName": "shop"`) {
		t.Fatalf("exit %d %s", exit, raw)
	}
}

func TestInitDirRefusesFile(t *testing.T) {
	home := initHome(t)
	f := filepath.Join(home, "afile")
	_ = os.WriteFile(f, nil, 0o644)
	doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", f, "--json")
	if exit != 1 || doc.Error.Code != "not-a-folder" {
		t.Fatalf("exit %d %s", exit, raw)
	}
	if st, _ := os.Stat(f); st == nil || st.IsDir() {
		t.Error("file was replaced")
	}
}

func TestInitRefusesUnsafeFolders(t *testing.T) {
	home := initHome(t)
	child := filepath.Join(home, "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Run("cwd is home", func(t *testing.T) {
		t.Chdir(home)
		doc, raw, exit := runCmd(t, cmdInit, "wp", "--json")
		if exit != 1 || doc.Error.Code != "unsafe-folder" {
			t.Fatalf("exit %d %s", exit, raw)
		}
		if !strings.Contains(doc.Error.Message, "--dir") {
			t.Errorf("copy should point at --dir: %s", doc.Error.Message)
		}
	})
	t.Run("dir is home", func(t *testing.T) {
		doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", home, "--json")
		if exit != 1 || doc.Error.Code != "unsafe-folder" {
			t.Fatalf("exit %d %s", exit, raw)
		}
	})
	t.Run("child of home works", func(t *testing.T) {
		_, raw, exit := runCmd(t, cmdInit, "wp", "--dir", child, "--json")
		if exit != -1 {
			t.Fatalf("exit %d %s", exit, raw)
		}
	})
}

func TestInitDirMissingValue(t *testing.T) {
	initHome(t)
	doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", "--json")
	if exit != 1 || doc.Error.Code == "" {
		t.Fatalf("exit %d %s", exit, raw)
	}
}

func TestInitDirTildeAloneIsHome(t *testing.T) {
	initHome(t)
	doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", "~", "--json")
	if exit != 1 || doc.Error.Code != "unsafe-folder" {
		t.Fatalf("exit %d %s", exit, raw)
	}
}

func TestInitDirRefusesRelativeAndOtherUsers(t *testing.T) {
	home := initHome(t)
	t.Chdir(home)
	for _, d := range []string{"rel/path", "./x", "~bob/x"} {
		doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", d, "--json")
		if exit != 1 || doc.Error.Code != "invalid-folder" || !strings.Contains(doc.Error.Message, "full path") {
			t.Errorf("%s: exit %d %s", d, exit, raw)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "rel")); err == nil {
		t.Error("relative folder created")
	}
}

func TestInitDirWithoutTypeIsRefused(t *testing.T) {
	home := initHome(t)
	target := filepath.Join(home, "sites", "blog")
	doc, raw, exit := runCmd(t, cmdInit, "--dir", target, "--json")
	if exit != 1 || doc.Error.Code != "invalid-arguments" {
		t.Fatalf("exit %d %s", exit, raw)
	}
	if !strings.Contains(doc.Error.Message, "tainer init wordpress --dir") {
		t.Errorf("copy should show the working form: %s", doc.Error.Message)
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("folder created")
	}
}

func TestInitDirLeavesNoFolderWhenTheNameIsRefused(t *testing.T) {
	home := initHome(t)
	target := filepath.Join(home, "sites", "control")
	doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", target, "--json")
	if exit != 1 || doc.Error.Code != "invalid-arguments" {
		t.Fatalf("exit %d %s", exit, raw)
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("stray folder left behind")
	}
	bad := filepath.Join(home, "sites", "fresh")
	_, raw, exit = runCmd(t, cmdInit, "wp", "Not A Name!", "--dir", bad, "--json")
	if exit != 1 {
		t.Fatalf("exit %d %s", exit, raw)
	}
	if _, err := os.Stat(bad); err == nil {
		t.Error("stray folder left behind for an invalid name")
	}
}
