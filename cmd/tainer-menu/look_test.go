package main

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestPillColorsDifferPerToneAndScheme(t *testing.T) {
	seen := map[rgba]string{}
	for _, dark := range []bool{false, true} {
		for _, tone := range allTones {
			fg, fill, stroke := pillColors(tone, dark)
			if fill.A >= 1 || stroke.A >= 1 {
				t.Errorf("tone %v dark=%v: fill and stroke are tints, got %v / %v", tone, dark, fill, stroke)
			}
			if prev, ok := seen[fg]; ok {
				t.Errorf("tone %v dark=%v reuses the foreground of %s", tone, dark, prev)
			}
			seen[fg] = toneClass(tone)
		}
	}
}

func TestToneClassesAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, tone := range allTones {
		c := toneClass(tone)
		if seen[c] {
			t.Fatalf("class %q used twice", c)
		}
		seen[c] = true
	}
}

func TestStyleCSSCoversEveryToneInBothSchemes(t *testing.T) {
	light, dark := styleCSS(false), styleCSS(true)
	if light == dark {
		t.Fatal("the two colour schemes produced the same stylesheet")
	}
	for _, css := range []string{light, dark} {
		for _, tone := range allTones {
			if !strings.Contains(css, ".tm-pill."+toneClass(tone)+" {") {
				t.Errorf("no rule for %s", toneClass(tone))
			}
		}
		for _, class := range []string{".tm-teal", ".tm-link", ".tm-chip", ".tm-dot", ".tm-item", ".tm-pod", ".tm-act", ".tm-logo"} {
			if !strings.Contains(css, class) {
				t.Errorf("no rule for %s", class)
			}
		}
		if strings.Count(css, "{") != strings.Count(css, "}") {
			t.Error("unbalanced braces")
		}
	}
	if !strings.Contains(light, lightBrand.teal.css()) || !strings.Contains(dark, darkBrand.teal.css()) {
		t.Error("each scheme must carry its own teal")
	}
}

func TestRGBACSS(t *testing.T) {
	if got := hex(0x089E80).css(); got != "#089E80" {
		t.Errorf("got %q", got)
	}
	if got := hex(0xFF453A).alpha(0.14).css(); got != "rgba(255,69,58,0.14)" {
		t.Errorf("got %q", got)
	}
}

func TestEveryActionAndSymbolHasAnIcon(t *testing.T) {
	seen := map[string]podAction{}
	for _, a := range []podAction{actOpen, actRestart, actStop, actStart, actManage, actUpdate} {
		ic := actionIcon(a)
		if !strings.HasSuffix(ic, "-symbolic") {
			t.Errorf("action %v: %q is not a symbolic icon", a, ic)
		}
		if prev, ok := seen[ic]; ok {
			t.Errorf("actions %v and %v share the icon %q", prev, a, ic)
		}
		seen[ic] = a
	}
	for _, s := range []rowSymbol{symbolPulse, symbolCheck, symbolWarning, symbolSync, symbolDownload} {
		if ic := symbolIcon(s); !strings.HasSuffix(ic, "-symbolic") {
			t.Errorf("symbol %v: %q is not a symbolic icon", s, ic)
		}
	}
}

func TestActionTintsFollowTheMac(t *testing.T) {
	want := map[podAction]string{actUpdate: "tm-link", actStart: "tm-teal", actManage: "tm-teal", actOpen: "", actRestart: "", actStop: ""}
	for a, c := range want {
		if got := actionClass(a); got != c {
			t.Errorf("action %v: got %q, want %q", a, got, c)
		}
	}
}

func TestCountsMarkupBoldsNumbersAndEscapes(t *testing.T) {
	if got := countsMarkup("1 of 12 pods running"); got != "<b>1</b> of <b>12</b> pods running" {
		t.Errorf("got %q", got)
	}
	if got := countsMarkup("No pods yet"); got != "No pods yet" {
		t.Errorf("got %q", got)
	}
	if got := countsMarkup("a<b & c"); got != "a&lt;b &amp; c" {
		t.Errorf("got %q", got)
	}
}

// rgbaImage is a w×h transparent image with padding past each row.
func rgbaImage(w, h, pad int) ([]byte, int) {
	stride := w*4 + pad
	return make([]byte, stride*h), stride
}

func TestInkBoundsFindsTheOpaqueBox(t *testing.T) {
	pix, stride := rgbaImage(10, 8, 3)
	if _, ok := inkBounds(pix, 10, 8, stride); ok {
		t.Fatal("a transparent image has no ink")
	}
	for _, p := range [][2]int{{2, 3}, {7, 5}, {4, 1}} {
		pix[p[1]*stride+p[0]*4+3] = 10
	}
	b, ok := inkBounds(pix, 10, 8, stride)
	if !ok || b != (box{X0: 2, Y0: 1, X1: 8, Y1: 6}) {
		t.Fatalf("got %+v %v", b, ok)
	}
}

func TestCropRGBAPacksTheBox(t *testing.T) {
	pix, stride := rgbaImage(4, 3, 2)
	for i := range pix {
		pix[i] = byte(i)
	}
	got := cropRGBA(pix, stride, box{X0: 1, Y0: 1, X1: 3, Y1: 3})
	var want []byte
	for y := 1; y < 3; y++ {
		want = append(want, pix[y*stride+4:y*stride+12]...)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRenderHeightScalesTheInkToTarget(t *testing.T) {
	// The tainer SVG's ink is 68 of its 80 units tall plus stroke.
	if got := renderHeight(60, 0.85); got != 71 {
		t.Errorf("got %d", got)
	}
	if got := renderHeight(30, 0); got != 30 {
		t.Errorf("no ink fraction must fall back to the target, got %d", got)
	}
}

// The window embeds copies of the brand SVGs; they must not drift.
func TestLogoSVGsMatchTheBrandSources(t *testing.T) {
	for _, v := range []string{"dark", "light"} {
		ours, err := os.ReadFile("assets/logo-tainer-" + v + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile("../../packaging/brand/tainer-logo-outlined-" + v + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(ours, src) {
			t.Errorf("assets/logo-tainer-%s.svg differs from packaging/brand; copy it again", v)
		}
	}
}
