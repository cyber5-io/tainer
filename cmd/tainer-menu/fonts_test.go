package main

import (
	"strings"
	"testing"
)

func TestPopupFacePrefersTheDesktopAndKeepsAFallback(t *testing.T) {
	faces := strings.Split(string(popupFace), ",")
	if strings.TrimSpace(faces[0]) != "Noto Sans" {
		t.Errorf("first choice %q", faces[0])
	}
	if strings.TrimSpace(faces[len(faces)-1]) != "Go" {
		t.Errorf("the bundled Go face must stay the last resort: %q", popupFace)
	}
}

func TestPopupShaperIsBuiltOnce(t *testing.T) {
	a, b := popupShaper(), popupShaper()
	if a == nil || a != b {
		t.Fatal("each popup must reuse the one shaper")
	}
}
