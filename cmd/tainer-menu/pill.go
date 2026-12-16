package main

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// pillRadius is the capsule radius for size: half the shorter side. A
// stroked rounded rectangle whose radius is larger than that doesn't
// clamp in Gio; the stroker throws long spokes across the window.
func pillRadius(size image.Point) int {
	return min(size.X, size.Y) / 2
}

// pill fills and outlines a capsule over the constraints' minimum, for use
// as a layout.Background.
func pill(fill, stroke color.NRGBA, width unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Min
		r := pillRadius(size)
		box := image.Rectangle{Max: size}
		paint.FillShape(gtx.Ops, fill, clip.UniformRRect(box, r).Op(gtx.Ops))
		if w := float32(gtx.Dp(width)); w > 0 && size.X > 0 && size.Y > 0 {
			// Stroke inside the edge, so the outline stays within the box.
			inner := image.Rectangle{Max: size}.Inset(int(w+1) / 2)
			paint.FillShape(gtx.Ops, stroke, clip.Stroke{Path: clip.UniformRRect(inner, pillRadius(inner.Size())).Path(gtx.Ops), Width: w}.Op())
		}
		return layout.Dimensions{Size: size}
	}
}
