package main

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
)

func TestMoveAreaStartsAWindowMoveOnlyInsideIt(t *testing.T) {
	var ops op.Ops
	gtx := layout.Context{Ops: &ops}
	moveArea(gtx, image.Rect(40, -8, 200, 30))
	var r input.Router
	r.Frame(&ops)
	if act, ok := r.ActionAt(f32.Pt(100, 10)); !ok || act != system.ActionMove {
		t.Errorf("inside: %v %v", act, ok)
	}
	if act, ok := r.ActionAt(f32.Pt(100, -4)); !ok || act != system.ActionMove {
		t.Errorf("in the top padding: %v %v", act, ok)
	}
	for _, p := range []f32.Point{{X: 20, Y: 10}, {X: 100, Y: 60}} {
		if _, ok := r.ActionAt(p); ok {
			t.Errorf("%v is outside the area but would move the window", p)
		}
	}
}
