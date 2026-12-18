package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFoldersListsSortedVisibleDirs(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	for _, d := range []string{"zeta", "alpha", ".hidden", "Mid"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(root, "file.txt"), nil, 0o644)
	target := filepath.Join(root, "alpha")
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(root, "file.txt"), filepath.Join(root, "filelink"))

	doc, raw, exit := runCmd(t, cmdFolders, root, "--json")
	if exit != -1 || doc.V != 1 || doc.Path != root {
		t.Fatalf("exit %d %s", exit, raw)
	}
	var names []string
	for _, f := range doc.Folders {
		names = append(names, f.Name)
		if f.Path != filepath.Join(root, f.Name) {
			t.Errorf("path %q", f.Path)
		}
	}
	want := []string{"Mid", "alpha", "link", "zeta"}
	if len(names) != len(want) {
		t.Fatalf("names %v want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names %v want %v", names, want)
		}
	}
	_, out, _ := runCmd(t, cmdFolders, root, "--plain")
	if out != "Mid\nalpha\nlink\nzeta\n" {
		t.Errorf("plain %q", out)
	}
}

func TestFoldersEmptyIsAnEmptyList(t *testing.T) {
	root := t.TempDir()
	_, raw, exit := runCmd(t, cmdFolders, root, "--json")
	if exit != -1 || !contains(raw, `"folders": []`) {
		t.Errorf("exit %d %s", exit, raw)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func TestFoldersErrors(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "f")
	_ = os.WriteFile(file, nil, 0o644)
	locked := filepath.Join(root, "locked")
	_ = os.Mkdir(locked, 0o755)
	_ = os.Chmod(locked, 0)
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	for _, c := range []struct {
		args []string
		code string
	}{
		{nil, "folder-required"},
		{[]string{file}, "not-a-folder"},
		{[]string{filepath.Join(root, "missing")}, "not-a-folder"},
	} {
		doc, raw, exit := runCmd(t, cmdFolders, append(c.args, "--json")...)
		if exit != 1 || doc.Error.Code != c.code || doc.Error.Message == "" {
			t.Errorf("%v: exit %d %s, want %s", c.args, exit, raw, c.code)
		}
	}
	if os.Geteuid() != 0 {
		doc, raw, exit := runCmd(t, cmdFolders, locked, "--json")
		if exit != 1 || doc.Error.Code != "folder-unreadable" {
			t.Errorf("locked: exit %d %s", exit, raw)
		}
	}
}

func TestJSONSnapshotFolders(t *testing.T) {
	assertSnapshot(t, "folders", func() {
		jsonDoc(foldersDoc{Path: "/home/u/sites", Folders: []folderEntry{{"blog", "/home/u/sites/blog"}, {"shop", "/home/u/sites/shop"}}})
	})
}
