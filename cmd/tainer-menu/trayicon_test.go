package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func decodeIcon(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// stats: the strongest alpha, and whether any solid pixel is saturated
// colour (not black, not grey) or red.
func iconStats(img image.Image) (maxAlpha uint8, colourful, red bool) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A > maxAlpha {
				maxAlpha = c.A
			}
			if c.A < 100 {
				continue
			}
			hi := max(c.R, c.G, c.B)
			lo := min(c.R, c.G, c.B)
			if hi-lo > 80 {
				colourful = true
			}
			if c.R > 180 && c.G < 120 && c.B < 120 {
				red = true
			}
		}
	}
	return
}

func allLinuxIcons(set iconSet) map[string]trayIcon {
	m := map[string]trayIcon{"active": set.active, "idle": set.idle, "failed": set.failed}
	for i, f := range set.recover_ {
		m["recover"+string(rune('0'+i))] = f
	}
	return m
}

func TestLinuxTrayIconsAreSquareColourAtEverySize(t *testing.T) {
	set := buildTrayIcons("linux", "")
	if set.activeTemplate || set.idleTemplate || set.failedTemplate || set.spinnerTemplate {
		t.Fatal("Linux must never serve a template (black) mark")
	}
	if len(set.recover_) < 2 {
		t.Fatalf("spinner frames: %d", len(set.recover_))
	}
	for name, icon := range allLinuxIcons(set) {
		if len(icon) != len(linuxTraySizes) {
			t.Fatalf("%s: %d sizes, want %d", name, len(icon), len(linuxTraySizes))
		}
		for i, b := range icon {
			img := decodeIcon(t, b)
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			if w != h || w != linuxTraySizes[i] {
				t.Errorf("%s[%d]: %dx%d, want %dx%d", name, i, w, h, linuxTraySizes[i], linuxTraySizes[i])
			}
			_, colourful, _ := iconStats(img)
			if name != "failed" && !colourful {
				t.Errorf("%s at %dpx has no colour: it would vanish on a dark bar", name, w)
			}
		}
	}
}

func TestLinuxTrayIconStatesDiffer(t *testing.T) {
	set := buildTrayIcons("linux", "")
	last := len(linuxTraySizes) - 1
	activeA, _, _ := iconStats(decodeIcon(t, set.active[last]))
	idleA, _, _ := iconStats(decodeIcon(t, set.idle[last]))
	if idleA >= activeA {
		t.Errorf("idle alpha %d should be below active %d", idleA, activeA)
	}
	if _, _, red := iconStats(decodeIcon(t, set.failed[last])); !red {
		t.Error("failed has no red ✗")
	}
	if bytes.Equal(set.recover_[0][last], set.recover_[1][last]) {
		t.Error("spinner frames don't move")
	}
}

func TestMacStylesStayAsTheyWere(t *testing.T) {
	set := buildTrayIcons("darwin", "")
	if len(set.active) != 1 || !set.activeTemplate {
		t.Fatalf("darwin default is one template mark: %d sizes, template=%v", len(set.active), set.activeTemplate)
	}
	if !bytes.Equal(set.active[0], markPNG) {
		t.Error("darwin template mark changed")
	}
}
