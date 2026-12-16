package main

import (
	"image"
	"image/color"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// strayPixels renders w in a box x box square at (off, off) of a size x size
// window, at several moments and two scales, and counts painted pixels
// outside the box. A spinner must never draw outside its own square.
func strayPixels(t *testing.T, box int, w layout.Widget) int {
	t.Helper()
	const size, off = 160, 64
	stray, painted := 0, 0
	for _, scale := range []float32{1, 1.25, 2} {
		win, err := headless.NewWindow(size, size)
		if err != nil {
			t.Skip("no headless GPU:", err)
		}
		for _, ms := range []int{0, 90, 233, 410, 555, 777, 901} {
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
				Now:         time.Unix(0, 0).Add(time.Duration(ms) * time.Millisecond),
				Constraints: layout.Exact(image.Pt(size, size)),
			}
			px := int(float32(box) * scale)
			st := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
			gtx.Constraints = layout.Exact(image.Pt(px, px))
			w(gtx)
			st.Pop()
			if err := win.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			img := image.NewRGBA(image.Rect(0, 0, size, size))
			if err := win.Screenshot(img); err != nil {
				t.Fatal(err)
			}
			inside := image.Rect(off-1, off-1, off+px+1, off+px+1)
			for y := 0; y < size; y++ {
				for x := 0; x < size; x++ {
					if image.Pt(x, y).In(inside) {
						if img.RGBAAt(x, y).A > 8 {
							painted++
						}
						continue
					}
					if img.RGBAAt(x, y).A > 8 {
						stray++
					}
				}
			}
		}
		win.Release()
	}
	if painted == 0 {
		t.Fatal("nothing was drawn inside the box: the probe is blind")
	}
	return stray
}

func TestBrandSpinnerStaysInItsBox(t *testing.T) {
	tint := color.NRGBA{R: 0, G: 0xd4, B: 0xaa, A: 255}
	for _, box := range []int{16, 24} {
		n := strayPixels(t, box, func(gtx layout.Context) layout.Dimensions {
			return brandSpinner(gtx, tint, unit.Dp(box))
		})
		if n != 0 {
			t.Errorf("%ddp spinner painted %d pixels outside its box", box, n)
		}
	}
}
