//go:build linux

package main

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// The header drags the window from the gap between the logo and the
// version chip; the logo stays a link.
func TestHeaderDragsFromTheGapNotTheLogo(t *testing.T) {
	v := newPopupView(&app{}, nil, false)
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      scaledMetric(unit.Metric{PxPerDp: 1, PxPerSp: 1}),
		Constraints: layout.Exact(image.Pt(400, 200)),
	}
	gtx.Constraints.Min.Y = 0
	dims := v.brandHeader(gtx, viewState{Version: "v1.6.8"})
	var r input.Router
	r.Frame(&ops)

	mid := float32(dims.Size.Y) / 2
	if act, ok := r.ActionAt(f32.Pt(float32(dims.Size.X)/2, mid)); !ok || act != system.ActionMove {
		t.Errorf("the middle of the header should drag the window: %v %v", act, ok)
	}
	if _, ok := r.ActionAt(f32.Pt(float32(gtx.Dp(14))+5, mid)); ok {
		t.Error("a press on the logo would drag instead of opening the link")
	}
	if _, ok := r.ActionAt(f32.Pt(float32(dims.Size.X)/2, float32(dims.Size.Y)+20)); ok {
		t.Error("the drag handle leaks below the header")
	}
}
