package router

import (
	"strings"
	"testing"
)

func TestSSHHintUsesWrapper(t *testing.T) {
	if got := SSHHint("newnode"); got != "tainer ssh newnode" {
		t.Errorf("SSHHint = %q, want %q", got, "tainer ssh newnode")
	}
}

func TestSSHPiperImageIsPinned(t *testing.T) {
	if strings.HasSuffix(sshpiperImage, ":latest") {
		t.Fatalf("sshpiperImage must be pinned, not a moving tag: %s", sshpiperImage)
	}
	if sshpiperImage != "docker.io/farmer1992/sshpiperd:v1.5.4" {
		t.Fatalf("sshpiperImage = %s, want the v1.5.4 pin (the version validated on macOS; amd64 'latest' broke -allow-baduser-name)", sshpiperImage)
	}
}
