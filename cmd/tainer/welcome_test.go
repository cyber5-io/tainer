package main

import (
	"strings"
	"testing"
)

func TestWelcomeMentionsFreeAccount(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	out := string(captureStdout(t, cmdWelcome))

	want := "Optional: a free account adds the dashboard, settings backup, and pushing sites live — tainer signup"
	if !strings.Contains(out, want) {
		t.Fatalf("welcome screen missing account line\nwant substring: %q\ngot:\n%s", want, out)
	}
}
