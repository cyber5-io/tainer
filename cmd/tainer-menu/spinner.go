package main

import (
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// tainer's own busy indicator, after the Mac's BrandSpinner: the bar mark
// with its equals bars pulsing out of step. It is drawn from filled
// rectangles only, inside a clip of its own box, so nothing it paints can
// reach past that box.

const spinnerPeriod = 1100 * time.Millisecond

// The mark on the Mac's 45x36 grid (BrandMarkGeometry).
var (
	spinnerGrid     = image.Pt(45, 36)
	spinnerBrackets = [][4]float64{
		{1.5, 1, 4, 34}, {1.5, 1, 13.5, 3}, {1.5, 32, 13.5, 3},
		{39.5, 1, 4, 34}, {30, 1, 13.5, 3}, {30, 32, 13.5, 3},
	}
	spinnerBars = [][4]float64{{12, 11.5, 21, 4}, {12, 20.5, 21, 4}}
)

// spinnerPhase is where in its cycle the spinner is at t, in [0, 1).
func spinnerPhase(t time.Time) float64 {
	p := math.Mod(float64(t.UnixNano()), float64(spinnerPeriod)) / float64(spinnerPeriod)
	if p < 0 {
		p++
	}
	return p
}

// barOpacities: each bar swings between 0.25 and 1, half a cycle apart, so
// one bar is always bright.
func barOpacities(phase float64) (top, bottom float64) {
	swing := func(p float64) float64 { return 0.625 + 0.375*math.Cos(2*math.Pi*p) }
	return swing(phase), swing(phase + 0.5)
}

type spinnerShape struct {
	height         int
	brackets, bars []image.Rectangle
}

// spinnerGeometry is the mark scaled to width pixels, on whole pixels so
// edges stay crisp, never thinner than one pixel.
func spinnerGeometry(width int) spinnerShape {
	h := int(math.Round(float64(width) * float64(spinnerGrid.Y) / float64(spinnerGrid.X)))
	sx := float64(width) / float64(spinnerGrid.X)
	sy := float64(h) / float64(spinnerGrid.Y)
	scale := func(r [4]float64) image.Rectangle {
		out := image.Rect(int(math.Round(r[0]*sx)), int(math.Round(r[1]*sy)),
			int(math.Round((r[0]+r[2])*sx)), int(math.Round((r[1]+r[3])*sy)))
		if out.Dx() == 0 {
			out.Max.X++
		}
		if out.Dy() == 0 {
			out.Max.Y++
		}
		return out
	}
	g := spinnerShape{height: h}
	for _, r := range spinnerBrackets {
		g.brackets = append(g.brackets, scale(r))
	}
	for _, r := range spinnerBars {
		g.bars = append(g.bars, scale(r))
	}
	return g
}

// brandSpinner draws the spinner width wide, centred in the constraints,
// and asks for the next frame at the Mac's 30 fps.
func brandSpinner(gtx layout.Context, tint color.NRGBA, width unit.Dp) layout.Dimensions {
	size := gtx.Constraints.Min
	g := spinnerGeometry(gtx.Dp(width))
	w := gtx.Dp(width)
	if size.X < w {
		size.X = w
	}
	if size.Y < g.height {
		size.Y = g.height
	}
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	defer op.Offset(image.Pt((size.X-w)/2, (size.Y-g.height)/2)).Push(gtx.Ops).Pop()

	for _, r := range g.brackets {
		paint.FillShape(gtx.Ops, fade(tint, 0.55), clip.Rect(r).Op())
	}
	top, bottom := barOpacities(spinnerPhase(gtx.Now))
	for i, o := range []float64{top, bottom} {
		r := g.bars[i]
		paint.FillShape(gtx.Ops, fade(tint, o), clip.UniformRRect(r, r.Dy()/2).Op(gtx.Ops))
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second / 30)})
	return layout.Dimensions{Size: size}
}

// fade scales c's alpha by f.
func fade(c color.NRGBA, f float64) color.NRGBA {
	c.A = uint8(math.Round(float64(c.A) * f))
	return c
}
