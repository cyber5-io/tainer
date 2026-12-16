package main

import (
	"image"
	"image/color"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

func barContext(ops *op.Ops, w, h int, scale float32) layout.Context {
	return layout.Context{
		Ops:         ops,
		Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
		Now:         time.Unix(0, 0),
		Constraints: layout.Constraints{Max: image.Pt(w, h)},
	}
}

func TestTitleBarDragsEverywhereButTheCloseButton(t *testing.T) {
	var ops op.Ops
	gtx := barContext(&ops, 400, 300, 1)
	var bar titleBar
	dims := bar.Layout(gtx, material.NewTheme())
	if dims.Size.X != 400 || dims.Size.Y != gtx.Dp(titleBarHeight) {
		t.Fatalf("bar is %v", dims.Size)
	}
	var r input.Router
	r.Frame(&ops)
	mid := float32(dims.Size.Y) / 2
	for _, x := range []float32{4, 200, 300} {
		if act, ok := r.ActionAt(f32.Pt(x, mid)); !ok || act != system.ActionMove {
			t.Errorf("x=%v should drag the window: %v %v", x, act, ok)
		}
	}
	btn := bar.closeRect(gtx)
	c := btn.Min.Add(btn.Max).Div(2)
	if _, ok := r.ActionAt(f32.Pt(float32(c.X), float32(c.Y))); ok {
		t.Error("a press on the close button would drag instead of closing")
	}
	if _, ok := r.ActionAt(f32.Pt(200, float32(dims.Size.Y)+4)); ok {
		t.Error("the drag area leaks into the window's content")
	}
}

// Screenshot-free check of the bar: teal across the top strip, a darker
// close button, white title text, nothing painted below the strip.
func TestTitleBarPaintsATealStripAndNothingElse(t *testing.T) {
	const w, h = 240, 90
	for _, scale := range []float32{1, 2} {
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Skip("no headless GPU:", err)
		}
		var ops op.Ops
		gtx := barContext(&ops, w, h, scale)
		var bar titleBar
		dims := bar.Layout(gtx, material.NewTheme())
		if err := win.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		win.Release()

		at := func(x, y int) color.RGBA { return img.RGBAAt(x, y) }
		if got := at(3, dims.Size.Y/2); got != (color.RGBA{0x08, 0x9E, 0x80, 0xFF}) {
			t.Errorf("scale %v: bar colour %v, want tainer teal", scale, got)
		}
		btn := bar.closeRect(gtx)
		if c := at(btn.Min.X+btn.Dx()/4, btn.Min.Y+btn.Dy()/2); c.G >= 0x9E || c.A != 0xFF {
			t.Errorf("scale %v: close button %v should read darker than the bar", scale, c)
		}
		white := false
		for x := w / 4; x < 3*w/4; x++ {
			if c := at(x, dims.Size.Y/2); c.R > 200 && c.G > 200 && c.B > 200 {
				white = true
			}
		}
		if !white {
			t.Errorf("scale %v: no white title text in the middle of the bar", scale)
		}
		for y := dims.Size.Y; y < h; y++ {
			for x := 0; x < w; x++ {
				if at(x, y).A != 0 {
					t.Fatalf("scale %v: the bar painted (%d,%d) below its strip", scale, x, y)
				}
			}
		}
	}
}

func TestTitleBarTextReadsOnTeal(t *testing.T) {
	if r := contrastRatio(color.NRGBA{R: 255, G: 255, B: 255, A: 255}, titleBarTeal); r < 3 {
		t.Fatalf("white on the bar is %.2f:1, below 3:1", r)
	}
}
