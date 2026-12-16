package main

import (
	"image"
	"image/color"
	"testing"

	"gioui.org/layout"
)

func TestPillRadiusNeverPassesHalfItsHeight(t *testing.T) {
	cases := []struct {
		size image.Point
		want int
	}{
		{image.Pt(80, 20), 10},
		{image.Pt(80, 21), 10},
		{image.Pt(10, 40), 5}, // taller than wide: half the width
		{image.Pt(0, 0), 0},
	}
	for _, c := range cases {
		if got := pillRadius(c.size); got != c.want {
			t.Errorf("%v: radius %d, want %d", c.size, got, c.want)
		}
	}
}

// A capsule border stroked with a radius larger than the shape sprays
// long spokes across the window (seen live on the status pill). The pill
// must paint nothing outside its own box.
func TestPillBorderStaysInItsBox(t *testing.T) {
	fill, stroke := color.NRGBA{R: 30, G: 200, B: 140, A: 60}, color.NRGBA{R: 30, G: 200, B: 140, A: 255}
	n := strayPixels(t, 16, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y/2))
		return pill(fill, stroke, 1)(gtx)
	})
	if n != 0 {
		t.Errorf("the pill painted %d pixels outside its box", n)
	}
}
