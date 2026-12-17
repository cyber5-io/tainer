package main

import (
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

func TestLogoPlanKeepsTheMacSizesAtEveryScale(t *testing.T) {
	cases := []struct {
		name               string
		pxW, pxH, h, scale int
		want               logoPlan
	}{
		// tainer: 264x60 @2x is 132x30 logical, the Mac's height 30.
		{"tainer@1", 264, 60, 30, 1, logoPlan{W: 132, H: 30, ScaleW: 132, ScaleH: 30, DevW: 132}},
		{"tainer@2", 264, 60, 30, 2, logoPlan{W: 132, H: 30, ScaleW: 264, ScaleH: 60, DevW: 264}},
		// cyber5: 155x28 @2x is 77.5x14; the half pixel becomes padding, never resampling.
		{"cyber5@1", 155, 28, 14, 1, logoPlan{W: 78, H: 14, ScaleW: 78, ScaleH: 14, DevW: 78}},
		{"cyber5@2", 155, 28, 14, 2, logoPlan{W: 78, H: 14, ScaleW: 155, ScaleH: 28, DevW: 156}},
		{"cyber5@3", 155, 28, 14, 3, logoPlan{W: 78, H: 14, ScaleW: 233, ScaleH: 42, DevW: 234}},
	}
	for _, c := range cases {
		got := planLogo(c.pxW, c.pxH, c.h, c.scale)
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		if got.DevW != got.W*c.scale || got.ScaleH != got.H*c.scale {
			t.Errorf("%s: the texture must be exactly the logical size times the scale", c.name)
		}
		if got.ScaleW > got.DevW {
			t.Errorf("%s: the drawing is wider than its texture", c.name)
		}
	}
	if !planLogo(264, 60, 30, 2).Native(264, 60) || planLogo(264, 60, 30, 1).Native(264, 60) {
		t.Error("only the 2x plan uses the @2x pixels as they are")
	}
}

func TestPadRGBAWidensWithTransparency(t *testing.T) {
	pix := []byte{1, 2, 3, 4, 5, 6, 7, 8} // 1x2 image, one pixel per row
	got := padRGBA(pix, 1, 2, 2)
	want := []byte{1, 2, 3, 4, 0, 0, 0, 0, 5, 6, 7, 8, 0, 0, 0, 0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := padRGBA(pix, 1, 2, 1); !reflect.DeepEqual(got, pix) {
		t.Fatalf("no padding must return the pixels as they are, got %v", got)
	}
}

func TestLogoRasterFollowsSchemeAndScale(t *testing.T) {
	l := logoAsset{light1x: []byte("l1"), light2x: []byte("l2"), dark1x: []byte("d1"), dark2x: []byte("d2")}
	cases := []struct {
		dark  bool
		scale int
		want  string
	}{{false, 1, "l1"}, {false, 2, "l2"}, {false, 3, "l2"}, {true, 1, "d1"}, {true, 2, "d2"}, {true, 0, "d1"}}
	for _, c := range cases {
		if got := string(l.raster(c.dark, c.scale)); got != c.want {
			t.Errorf("dark=%v scale=%d: got %s, want %s", c.dark, c.scale, got, c.want)
		}
	}
}

// The brand rasters are exact @1x/@2x renders, so at integer scales they
// are used as they are: no resampling, no padding.
func TestBrandRastersAreUsedNatively(t *testing.T) {
	for _, c := range []struct{ w, h, logical, scale int }{
		{132, 30, 30, 1}, {264, 60, 30, 2}, {78, 14, 14, 1}, {156, 28, 14, 2},
	} {
		p := planLogo(c.w, c.h, c.logical, c.scale)
		if !p.Native(c.w, c.h) || p.DevW != c.w {
			t.Errorf("%dx%d at %dx: %+v", c.w, c.h, c.scale, p)
		}
	}
}
