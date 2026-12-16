package main

import (
	"image"

	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op/clip"
)

// moveArea makes r a handle that drags the window. A press inside it goes
// to the compositor as a move, so nothing clickable may sit inside r.
func moveArea(gtx layout.Context, r image.Rectangle) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
}
