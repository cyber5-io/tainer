package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func settingsHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return home
}

type cmdDoc struct {
	V        int `json:"v"`
	Settings struct {
		DefaultDir string `json:"defaultDir"`
	} `json:"settings"`
	Path    string `json:"path"`
	Folders []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"folders"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func runCmd(t *testing.T, fn func([]string), args ...string) (cmdDoc, string, int) {
	t.Helper()
	out, exit := failureHarness(t, false, func() { fn(args) })
	var doc cmdDoc
	_ = json.Unmarshal(out, &doc)
	return doc, string(out), exit
}

func TestSettingsShowFallsBackToHome(t *testing.T) {
	home := settingsHome(t)
	_, out, exit := runCmd(t, cmdSettings, "--plain")
	if exit != -1 || out != "New pods live in "+home+"\n" {
		t.Errorf("exit %d out %q", exit, out)
	}
	doc, raw, exit := runCmd(t, cmdSettings, "--json")
	if exit != -1 || doc.V != 1 || doc.Settings.DefaultDir != home {
		t.Errorf("exit %d %s", exit, raw)
	}
}

func TestSettingsSetRoundTrip(t *testing.T) {
	home := settingsHome(t)
	dir := filepath.Join(home, "sites")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, out, exit := runCmd(t, cmdSettings, "set", "default-dir", dir, "--plain")
	if exit != -1 || out != "Done. New pods will live in "+dir+"\n" {
		t.Fatalf("exit %d out %q", exit, out)
	}
	doc, raw, _ := runCmd(t, cmdSettings, "--json")
	if doc.Settings.DefaultDir != dir {
		t.Errorf("not remembered: %s", raw)
	}
	doc, raw, exit = runCmd(t, cmdSettings, "set", "default-dir", dir, "--json")
	if exit != -1 || doc.Settings.DefaultDir != dir {
		t.Errorf("set --json: exit %d %s", exit, raw)
	}
}

func TestSettingsSetRefusals(t *testing.T) {
	home := settingsHome(t)
	file := filepath.Join(home, "f.txt")
	_ = os.WriteFile(file, nil, 0o644)
	if err := os.MkdirAll(filepath.Join(home, ".config", "tainer", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		code string
	}{
		{[]string{"set", "colour", "x"}, "unknown-setting"},
		{[]string{"set", "default-dir"}, "invalid-arguments"},
		{[]string{"set"}, "invalid-arguments"},
		{[]string{"nope"}, "invalid-arguments"},
		{[]string{"set", "default-dir", "relative/dir"}, "invalid-folder"},
		{[]string{"set", "default-dir", file}, "invalid-folder"},
		{[]string{"set", "default-dir", filepath.Join(home, ".config", "tainer")}, "unsafe-folder"},
		{[]string{"set", "default-dir", filepath.Join(home, ".config", "tainer", "x")}, "unsafe-folder"},
	} {
		doc, raw, exit := runCmd(t, cmdSettings, append(c.args, "--json")...)
		if exit != 1 || doc.Error.Code != c.code || doc.Error.Message == "" {
			t.Errorf("%v: exit %d %s, want %s", c.args, exit, raw, c.code)
		}
	}
	if s, _ := os.ReadFile(filepath.Join(home, ".config", "tainer", "settings.json")); strings.Contains(string(s), "sites") {
		t.Error("settings written on refusal")
	}
}

func TestJSONSnapshotSettings(t *testing.T) {
	home := settingsHome(t)
	_ = home
	assertSnapshot(t, "settings", func() {
		jsonDoc(struct {
			Settings settingsView `json:"settings"`
		}{settingsView{DefaultDir: "/home/u"}})
	})
}
