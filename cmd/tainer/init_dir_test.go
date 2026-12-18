package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/registry"
)

func TestInitDirRegistersAbsolutePathFromRelative(t *testing.T) {
	home := settingsHome(t)
	t.Chdir(home)
	doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", "sites/blog", "--json")
	if exit != -1 {
		t.Fatalf("exit %d %s", exit, raw)
	}
	_ = doc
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
	home := settingsHome(t)
	_, raw, exit := runCmd(t, cmdInit, "wp", "--dir="+filepath.Join(home, "shop"), "--json")
	if exit != -1 || !strings.Contains(raw, `"projectName": "shop"`) {
		t.Fatalf("exit %d %s", exit, raw)
	}
}

func TestInitDirRefusesFile(t *testing.T) {
	home := settingsHome(t)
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
	home := settingsHome(t)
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
	settingsHome(t)
	doc, raw, exit := runCmd(t, cmdInit, "wp", "--dir", "--json")
	if exit != 1 || doc.Error.Code == "" {
		t.Fatalf("exit %d %s", exit, raw)
	}
}
