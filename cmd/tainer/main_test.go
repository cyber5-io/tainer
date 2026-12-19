package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
)

func TestSSHArgsDefaultPort(t *testing.T) {
	got := sshArgs("newnode", "/keys/tainer_rsa", 22, []string{"ls", "-la"})
	want := []string{
		"-F", "/dev/null",
		"-o", "IdentitiesOnly=yes",
		"-o", "UpdateHostKeys=no",
		"-i", "/keys/tainer_rsa",
		"newnode@ssh.tainer.me",
		"ls", "-la",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestSSHArgsPort2222(t *testing.T) {
	got := sshArgs("newnode", "/k", 2222, nil)
	if got[0] != "-p" || got[1] != "2222" {
		t.Errorf("expected -p 2222 first, got %v", got)
	}
}

func TestScaffoldHint(t *testing.T) {
	kit := scaffoldHint(manifest.TypeSvelteKit)
	if !strings.Contains(kit, "sv create") {
		t.Errorf("sveltekit hint = %q, want the sv create scaffold", kit)
	}
	if !strings.Contains(kit, "tainer restart") {
		t.Errorf("sveltekit hint = %q, want the restart tail", kit)
	}
	generic := scaffoldHint(manifest.TypeNextJS)
	if !strings.Contains(generic, "create vite@latest") {
		t.Errorf("nextjs hint = %q, want the generic vite copy", generic)
	}
	if scaffoldHint(manifest.TypeNodeJS) != generic {
		t.Error("nodejs hint differs from the generic copy")
	}
}

// A status asked for a name the registry doesn't know — a just-deleted pod,
// say — is project-not-found, per the JSON contract; invalid-arguments is
// for bad usage only.
func TestStatusFocusSaysNotFoundForAnUnknownName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Chdir(home)

	got := resolveStatusFocus(false, []string{"ghost"})
	if got.errMsg == "" || !got.notFound {
		t.Errorf("unknown name: got %+v, want notFound with a message", got)
	}

	flags := resolveStatusFocus(true, []string{"ghost"})
	if flags.errMsg == "" || flags.notFound {
		t.Errorf("bad usage: got %+v, want a plain invalid-arguments message", flags)
	}
}
