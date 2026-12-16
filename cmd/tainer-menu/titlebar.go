package main

import (
	"image"
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The window draws its own title bar. GNOME's compositor offers no
// server-side decorations, and Gio's stock ones look foreign next to
// GNOME apps, so the bar is tainer's: teal, a centred title, and a single
// close button the way GNOME utility windows have it (minimise means
// nothing for a window the tray opens and closes).
//
// Its corners are square, like the window: Gio clears every frame to
// opaque white and marks the surface opaque, so a rounded corner would
// show a white wedge rather than the desktop.

const (
	titleBarTitle  = "tainer menu"
	titleBarHeight = unit.Dp(34)
	closeDiameter  = unit.Dp(22)
)

// titleBarTeal is the light palette's teal, kept in both themes: the bar
// is brand, and white text reads on it (the dark palette's brighter teal
// would leave white at under 2:1).
var titleBarTeal = color.NRGBA{R: 0x08, G: 0x9E, B: 0x80, A: 0xFF}

var titleBarCloseIcon = func() *widget.Icon {
	ic, err := widget.NewIcon(icons.NavigationClose)
	if err != nil {
		panic(err)
	}
	return ic
}()

type titleBar struct {
	close widget.Clickable
}

// closeRect is where the close button sits, right-aligned and centred
// vertically, for a bar as wide as the constraints.
func (b *titleBar) closeRect(gtx layout.Context) image.Rectangle {
	h, d := gtx.Dp(titleBarHeight), gtx.Dp(closeDiameter)
	m := (h - d) / 2
	w := gtx.Constraints.Max.X
	return image.Rect(w-m-d, m, w-m, m+d)
}

// Layout draws the bar across the constraints' width. A press anywhere
// on it except the close button drags the window.
func (b *titleBar) Layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(titleBarHeight))
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, titleBarTeal, clip.Rect{Max: size}.Op())

	btn := b.closeRect(gtx)
	moveArea(gtx, image.Rect(0, 0, btn.Min.X-(size.Y-btn.Dy())/2, size.Y))

	// The title is centred on the whole bar but kept clear of the close
	// button's zone on both sides, truncating before it would run under it.
	zone := size.X - btn.Min.X
	title := gtx
	title.Constraints = layout.Exact(image.Pt(max(size.X-2*zone, 0), size.Y))
	ts := op.Offset(image.Pt(zone, 0)).Push(gtx.Ops)
	layout.Center.Layout(title, func(gtx layout.Context) layout.Dimensions {
		l := material.Label(th, crispSp(gtx.Metric, 13), titleBarTitle)
		l.Font.Weight = font.SemiBold
		l.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		l.MaxLines = 1
		return l.Layout(gtx)
	})
	ts.Pop()

	st := op.Offset(btn.Min).Push(gtx.Ops)
	bg := gtx
	bg.Constraints = layout.Exact(btn.Size())
	b.close.Layout(bg, func(gtx layout.Context) layout.Dimensions {
		d := gtx.Constraints.Min
		shade := 0.18
		if b.close.Hovered() {
			shade = 0.32
		}
		paint.FillShape(gtx.Ops, color.NRGBA{A: uint8(math.Round(255 * shade))}, clip.Ellipse{Max: d}.Op(gtx.Ops))
		cursor := clip.Rect{Max: d}.Push(gtx.Ops)
		pointer.CursorPointer.Add(gtx.Ops)
		cursor.Pop()
		return layout.UniformInset(5).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return titleBarCloseIcon.Layout(gtx, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		})
	})
	st.Pop()
	return layout.Dimensions{Size: size}
}

// contrastRatio is the WCAG contrast between two opaque colours.
func contrastRatio(a, b color.NRGBA) float64 {
	lum := func(c color.NRGBA) float64 {
		ch := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= 0.03928 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
	}
	la, lb := lum(a), lum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
