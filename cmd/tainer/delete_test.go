package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/pod"
	"github.com/cyber5-io/tainer/pkg/tainer/registry"
)

// registerPod registers a pod whose folder is a real, symlink-resolved temp
// dir holding a minimal tainer.yaml, and returns that folder.
func registerPod(t *testing.T, name string) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	yaml := "version: 2\nproject:\n  name: " + name + "\n  type: nodejs\nruntime:\n  node: 22\n  database: none\n"
	if err := os.WriteFile(filepath.Join(dir, "tainer.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(name, dir, "nodejs", name+".tainer.me"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	orig, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

func TestDeleteTargetRegistryOnly(t *testing.T) {
	dir := registerPod(t, "blog")

	t.Run("a subdirectory of a pod does not resolve", func(t *testing.T) {
		sub := filepath.Join(dir, "app")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		chdir(t, sub)
		_, err := resolveDeleteTarget(nil)
		if err == nil || errCode(err) != "project-not-found" {
			t.Fatalf("err = %v (%s), want project-not-found", err, errCode(err))
		}
		if !strings.Contains(err.Error(), "tainer delete <name>") {
			t.Errorf("message should tell the user to name the pod: %v", err)
		}
	})

	t.Run("the exact folder resolves", func(t *testing.T) {
		chdir(t, dir)
		name, err := resolveDeleteTarget(nil)
		if err != nil || name != "blog" {
			t.Fatalf("got (%q, %v)", name, err)
		}
	})

	t.Run("the exact folder resolves through a symlink", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "via-link")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		chdir(t, link)
		name, err := resolveDeleteTarget(nil)
		if err != nil || name != "blog" {
			t.Fatalf("got (%q, %v)", name, err)
		}
	})

	t.Run("a named pod resolves from anywhere", func(t *testing.T) {
		chdir(t, t.TempDir())
		name, err := resolveDeleteTarget([]string{"blog"})
		if err != nil || name != "blog" {
			t.Fatalf("got (%q, %v)", name, err)
		}
	})

	t.Run("an unregistered name is project-not-found, never a silent forget", func(t *testing.T) {
		_, err := resolveDeleteTarget([]string{"nobody"})
		if err == nil || errCode(err) != "project-not-found" {
			t.Fatalf("err = %v (%s)", err, errCode(err))
		}
	})

	t.Run("more than one name is invalid-arguments", func(t *testing.T) {
		_, err := resolveDeleteTarget([]string{"blog", "shop"})
		if err == nil || errCode(err) != "invalid-arguments" {
			t.Fatalf("err = %v (%s)", err, errCode(err))
		}
	})
}

func TestDeleteTierFlags(t *testing.T) {
	cases := []struct {
		clean, nuke bool
		want        pod.DeleteTier
	}{
		{false, false, pod.TierForget},
		{true, false, pod.TierClean},
		{false, true, pod.TierNuke},
	}
	for _, c := range cases {
		got, err := deleteTier(c.clean, c.nuke)
		if err != nil || got != c.want {
			t.Errorf("deleteTier(%v,%v) = (%v, %v), want %v", c.clean, c.nuke, got, err, c.want)
		}
	}
	if _, err := deleteTier(true, true); err == nil || errCode(err) != "flag-conflict" {
		t.Errorf("both flags: err = %v (%s), want flag-conflict", err, errCode(err))
	}

	registerPod(t, "blog")
	out, exit := failureHarness(t, true, func() { cmdDelete([]string{"blog", "--clean", "--nuke", "--yes", "--json"}) })
	if exit != 1 || !strings.Contains(string(out), `"code":"flag-conflict"`) {
		t.Errorf("out=%s exit=%d", out, exit)
	}
}

func TestDeleteFlagsMayFollowTheName(t *testing.T) {
	flags, names, err := parseDeleteArgs([]string{"blog", "--clean", "-y"})
	if err != nil || !flags.clean || !flags.yes || flags.nuke || len(names) != 1 || names[0] != "blog" {
		t.Fatalf("got %+v %v %v", flags, names, err)
	}
	flags, names, err = parseDeleteArgs([]string{"--nuke", "--yes", "blog"})
	if err != nil || !flags.nuke || !flags.yes || len(names) != 1 {
		t.Fatalf("got %+v %v %v", flags, names, err)
	}
}

func TestDeletePinnedRefused(t *testing.T) {
	registerPod(t, "blog")
	for _, args := range [][]string{
		{"control", "--json", "--yes"},
		{"control", "--nuke", "--json", "--yes"},
		{"control", "--json"},
	} {
		out, exit := failureHarness(t, true, func() { cmdDelete(args) })
		wantPinned(t, out, exit)
	}
}

func TestDeleteJSONRequiresYes(t *testing.T) {
	dir := registerPod(t, "blog")
	for _, args := range [][]string{
		{"blog", "--json"},
		{"blog", "--clean", "--json"},
		{"blog", "--nuke", "--json"},
	} {
		out, exit := failureHarness(t, true, func() { cmdDelete(args) })
		if exit != 1 || !strings.Contains(string(out), `"code":"confirmation-required"`) {
			t.Errorf("%v: out=%s exit=%d", args, out, exit)
		}
	}
	if _, ok := registry.Get("blog"); !ok {
		t.Error("the pod was removed without a confirmation")
	}
	if _, err := os.Stat(filepath.Join(dir, "tainer.yaml")); err != nil {
		t.Errorf("tainer.yaml went without a confirmation: %v", err)
	}
}

func TestDeleteNonTTYRequiresYes(t *testing.T) {
	registerPod(t, "blog")
	orig := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = orig })
	_, exit := failureHarness(t, false, func() { cmdDelete([]string{"blog", "--plain"}) })
	if exit != 1 {
		t.Errorf("exit = %d, want 1", exit)
	}
	if _, ok := registry.Get("blog"); !ok {
		t.Error("the pod was removed without a confirmation")
	}
}

func TestDeleteUnregisteredNameNeverReachesEngine(t *testing.T) {
	registerPod(t, "blog")
	out, exit := failureHarness(t, true, func() { cmdDelete([]string{"nobody", "--json", "--yes"}) })
	if exit != 1 || !strings.Contains(string(out), `"code":"project-not-found"`) {
		t.Errorf("out=%s exit=%d", out, exit)
	}
}

func TestDeleteRefusalsKeepTheirOwnCodes(t *testing.T) {
	for _, code := range []string{pod.DeleteCodeExportFailed, pod.DeleteCodeUnsafeFolder} {
		err := deleteError(&pod.DeleteRefusedError{Code: code, Msg: "nothing changed", Err: errors.New("x")})
		if got := errCode(err); got != code {
			t.Errorf("code = %q, want %q", got, code)
		}
	}
	if got := errCode(deleteError(errors.New("boom"))); got != "delete-failed" {
		t.Errorf("code = %q, want delete-failed", got)
	}
}

func TestJSONSnapshotDelete(t *testing.T) {
	assertSnapshot(t, "delete-forget", func() {
		emitDeleteJSON("blog", pod.TierForget, &pod.DeleteReport{
			Removed: []pod.DeleteItem{{Path: "/p/blog/.tainer.local.yaml"}},
			Kept:    []pod.DeleteItem{{Path: "/p/blog", Note: "left alone"}},
		}, 1500*time.Millisecond)
	})
	assertSnapshot(t, "delete-clean", func() {
		emitDeleteJSON("blog", pod.TierClean, &pod.DeleteReport{
			Removed:  []pod.DeleteItem{{Path: "/p/blog/app"}},
			Kept:     []pod.DeleteItem{{Path: "/p/blog/data", Note: "kept, with your database export inside"}},
			Export:   "/p/blog/data/blog.sql",
			Warnings: []string{"Couldn't remove /p/blog/x: busy"},
		}, 2*time.Second)
	})
	assertSnapshot(t, "delete-nuke", func() {
		emitDeleteJSON("blog", pod.TierNuke, &pod.DeleteReport{}, 300*time.Millisecond)
	})
}

func TestDeletePromptNamesPathAndLists(t *testing.T) {
	remove := []pod.DeleteItem{{Path: "/p/blog/app"}, {Path: "/p/blog/tainer.yaml"}}
	keep := []pod.DeleteItem{{Path: "/p/blog/.git", Note: "your git history — left alone"}}
	got := deletePromptText("blog", "/p/blog", pod.TierClean, remove, keep, "")
	for _, want := range []string{"/p/blog", "Goes:", "Stays:", "app", ".git", "your git history — left alone"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "/p/blog/app") {
		t.Errorf("items should read project-relative:\n%s", got)
	}
	if strings.Contains(got, "tainer.yaml") && !strings.Contains(got, "Goes:") {
		t.Errorf("lists missing:\n%s", got)
	}
}

func TestDeleteNukePromptMentionsLiveSite(t *testing.T) {
	with := deletePromptText("blog", "/p/blog", pod.TierNuke, nil, nil, "blog.example.com")
	if !strings.Contains(with, "blog.example.com") {
		t.Errorf("live site line missing:\n%s", with)
	}
	without := deletePromptText("blog", "/p/blog", pod.TierNuke, nil, nil, "")
	if strings.Contains(without, "live") {
		t.Errorf("no live domain, no live line:\n%s", without)
	}
	clean := deletePromptText("blog", "/p/blog", pod.TierClean, nil, nil, "blog.example.com")
	if strings.Contains(clean, "blog.example.com") {
		t.Errorf("only the nuke tier carries the live line:\n%s", clean)
	}
}

func TestDeleteSummaryTreatsLeftoversAsTheFeature(t *testing.T) {
	rep := &pod.DeleteReport{
		Removed: []pod.DeleteItem{{Path: "/p/blog/app"}},
		Kept:    []pod.DeleteItem{{Path: "/p/blog", Note: "yours — left alone"}},
	}
	got := deleteSummaryText("blog", "/p/blog", pod.TierNuke, rep)
	if !strings.Contains(strings.ToLower(got), "left alone") || strings.Contains(got, "/p/blog: /p/blog") {
		t.Errorf("summary should name what was left alone:\n%s", got)
	}
}
