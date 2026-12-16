//go:build linux

package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"

	"fyne.io/systray"
	gioapp "gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// Layout of the popup, element for element after the Mac menu's
// MenuContent, StatusHeader, PodRow and Theme. Sizes are the Mac's points
// as dp; colours are Theme.swift's hex values.

var (
	//go:embed assets/logo-tainer-dark@2x.png
	logoTainerDark []byte
	//go:embed assets/logo-tainer-light@2x.png
	logoTainerLight []byte
	//go:embed assets/logo-cyber5-dark@2x.png
	logoCyber5Dark []byte
	//go:embed assets/logo-cyber5-light@2x.png
	logoCyber5Light []byte
)

// The list shows this many rows before it scrolls (the Mac's page size).
const (
	visibleRows = 10
	rowHeight   = unit.Dp(30)
)

type palette struct {
	background, text, secondaryText, tertiaryText, countsText color.NRGBA
	icon, iconHover, hoverFill, divider, chipFill, chipText   color.NRGBA
	menuItemText, teal, link, stoppedIcon                     color.NRGBA
	dark                                                      bool
}

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xFF}
}

func alpha(c color.NRGBA, o float64) color.NRGBA {
	c.A = uint8(math.Round(float64(c.A) * o))
	return c
}

var (
	white = rgb(0xFFFFFF)
	black = rgb(0x000000)

	darkPalette = palette{
		background: rgb(0x1D222B), text: rgb(0xF2F5F9), secondaryText: rgb(0x8A94A6),
		tertiaryText: rgb(0x6B7686), countsText: rgb(0xB9C2CF), icon: rgb(0x8A94A6),
		iconHover: rgb(0xF2F5F9), hoverFill: alpha(white, 0.06), divider: rgb(0x2A3140),
		chipFill: alpha(white, 0.07), chipText: rgb(0x8A94A6), menuItemText: rgb(0xD7DEE8),
		teal: rgb(0x00D4AA), link: rgb(0x4E9EF4), stoppedIcon: rgb(0x55606E), dark: true,
	}
	lightPalette = palette{
		background: rgb(0xF4F5F7), text: rgb(0x1B2430), secondaryText: rgb(0x707D90),
		tertiaryText: rgb(0x8A94A6), countsText: rgb(0x445061), icon: rgb(0x5E6B7E),
		iconHover: rgb(0x1B2430), hoverFill: alpha(black, 0.05), divider: rgb(0xE2E5EA),
		chipFill: alpha(black, 0.06), chipText: rgb(0x5E6B7E), menuItemText: rgb(0x2A3442),
		teal: rgb(0x089E80), link: rgb(0x2563EB), stoppedIcon: rgb(0x8A94A6),
	}
)

// tone is the status pill's foreground, fill and stroke.
func (p palette) tone(t pillTone) (fg, fill, stroke color.NRGBA) {
	switch t {
	case toneHealthy:
		if p.dark {
			return p.teal, alpha(rgb(0x00D4AA), 0.14), alpha(rgb(0x00D4AA), 0.3)
		}
		return rgb(0x067A64), alpha(rgb(0x00B894), 0.13), alpha(rgb(0x00B894), 0.35)
	case toneUnreachable:
		fg = rgb(0xC0302A)
		if p.dark {
			fg = rgb(0xFF6A5F)
		}
		return fg, alpha(rgb(0xFF453A), 0.14), alpha(rgb(0xFF453A), 0.35)
	default:
		fg = rgb(0xC2410C)
		if p.dark {
			fg = rgb(0xFF6B35)
		}
		return fg, alpha(rgb(0xFF6B35), 0.14), alpha(rgb(0xFF6B35), 0.35)
	}
}

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return ic
}

var (
	iconOpen      = mustIcon(icons.ActionOpenInNew)
	iconRestart   = mustIcon(icons.NavigationRefresh)
	iconStop      = mustIcon(icons.AVStop)
	iconStart     = mustIcon(icons.AVPlayArrow)
	iconManage    = mustIcon(icons.ImageTune)
	iconPod       = mustIcon(icons.ContentArchive)
	iconDashboard = mustIcon(icons.NavigationApps)
	iconNewPod    = mustIcon(icons.ContentAddCircleOutline)
	iconPulse     = mustIcon(icons.ActionTimeline)
	iconCheck     = mustIcon(icons.ActionCheckCircle)
	iconWarning   = mustIcon(icons.AlertWarning)
	iconQuit      = mustIcon(icons.ActionPowerSettingsNew)
	iconSync      = mustIcon(icons.NotificationSync)
	iconDownload  = mustIcon(icons.ActionSystemUpdateAlt)
	iconFolder    = mustIcon(icons.FileFolder)
	iconClose     = mustIcon(icons.NavigationClose)
)

func actionIcon(a podAction) *widget.Icon {
	switch a {
	case actOpen:
		return iconOpen
	case actRestart:
		return iconRestart
	case actStop:
		return iconStop
	case actStart:
		return iconStart
	case actUpdate:
		return iconDownload
	default:
		return iconManage
	}
}

func symbolIcon(s rowSymbol) *widget.Icon {
	switch s {
	case symbolCheck:
		return iconCheck
	case symbolWarning:
		return iconWarning
	case symbolSync:
		return iconSync
	case symbolDownload:
		return iconDownload
	default:
		return iconPulse
	}
}

func decodeLogo(b []byte) paint.ImageOp {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	return paint.NewImageOp(img)
}

type rowWidgets struct {
	hover   widget.Clickable
	buttons [actUpdate + 1]widget.Clickable
}

type popupView struct {
	a      *app
	w      *gioapp.Window
	pal    palette
	th     *material.Theme
	tainer paint.ImageOp
	cyber5 paint.ImageOp

	header, footer, newPod, dashboard, doctor, quit widget.Clickable
	check, bulk, confirmOK, confirmCancel           widget.Clickable
	openProject                                     widget.Clickable
	list                                            widget.List
	rows                                            map[string]*rowWidgets
	height                                          unit.Dp // last height asked of the window
}

func newPopupView(a *app, w *gioapp.Window, dark bool) *popupView {
	th := material.NewTheme()
	th.Shaper = popupShaper()
	th.Face = popupFace
	v := &popupView{a: a, w: w, th: th, pal: lightPalette, rows: map[string]*rowWidgets{}}
	v.tainer, v.cyber5 = decodeLogo(logoTainerLight), decodeLogo(logoCyber5Light)
	if dark {
		v.pal = darkPalette
		v.tainer, v.cyber5 = decodeLogo(logoTainerDark), decodeLogo(logoCyber5Dark)
	}
	v.list.Axis = layout.Vertical
	return v
}

func (v *popupView) layout(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			v.w.Perform(system.ActionClose)
		}
	}
	vs := buildView(v.a.snapshot())
	v.handleClicks(gtx, vs)

	paint.Fill(gtx.Ops, v.pal.background)
	gtx.Constraints.Min = image.Point{X: gtx.Constraints.Max.X}
	gtx.Constraints.Max.Y = math.MaxInt32 / 2
	dims := layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.brandHeader(gtx, vs) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.statusHeader(gtx, vs) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.updateRows(gtx, vs) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				c := vs.Check
				return v.menuItem(gtx, &v.check, symbolIcon(c.Symbol), c.Title, v.pal.menuItemText, font.Medium, c.Busy, c.Enabled)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.divider(gtx, 4) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.label(gtx, "PODS", 10, font.Bold, v.pal.tertiaryText)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.podList(gtx, vs) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.divider(gtx, 6) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.newPod, iconNewPod, "New Pod", v.pal.menuItemText, font.Medium, false, vs.DashboardHelp == "")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.openProject, iconFolder, openProjectItem, v.pal.menuItemText, font.Medium, false, true)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.dashboard, iconDashboard, "Open Control Dashboard", v.pal.teal, font.SemiBold, false, vs.DashboardHelp == "")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d := vs.Doctor
				return v.menuItem(gtx, &v.doctor, symbolIcon(d.Symbol), d.Title, v.pal.menuItemText, font.Medium, d.Busy, d.Enabled)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.quit, iconQuit, "Quit Tainer Menu", v.pal.secondaryText, font.Medium, false, true)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.divider(gtx, 4) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return v.footerMark(gtx) }),
		)
	})
	// Fit the window to its content; the list scrolls past visibleRows.
	if h := windowDp(dims.Size.Y, gtx.Metric); h != v.height {
		v.height = h
		v.w.Option(gioapp.Size(windowWidth, h))
	}
}

func (v *popupView) handleClicks(gtx layout.Context, vs viewState) {
	for v.header.Clicked(gtx) {
		openURL(linkTainer)
	}
	for v.footer.Clicked(gtx) {
		openURL(linkCyber5)
	}
	for v.newPod.Clicked(gtx) {
		if vs.DashboardHelp == "" {
			openURL(linkNewPod)
		}
	}
	for v.dashboard.Clicked(gtx) {
		if vs.DashboardHelp == "" {
			openURL(linkDashboard)
		}
	}
	for v.openProject.Clicked(gtx) {
		go v.a.openExistingProject()
	}
	for v.check.Clicked(gtx) {
		if vs.Check.Enabled {
			go v.a.checkNow()
		}
	}
	for v.bulk.Clicked(gtx) {
		if vs.Bulk != nil && vs.Bulk.Enabled {
			v.a.updateAllPods()
		}
	}
	for v.confirmOK.Clicked(gtx) {
		v.a.answerConfirm(true)
	}
	for v.confirmCancel.Clicked(gtx) {
		v.a.answerConfirm(false)
	}
	for v.doctor.Clicked(gtx) {
		if vs.Doctor.Enabled {
			v.a.runDoctor()
		}
	}
	for v.quit.Clicked(gtx) {
		systray.Quit()
	}
	live := map[string]bool{}
	for _, r := range vs.Rows {
		live[r.Name] = true
		rw := v.row(r.Name)
		for _, act := range r.Actions {
			for rw.buttons[act].Clicked(gtx) {
				v.a.perform(act, r.Name)
			}
		}
	}
	for name := range v.rows {
		if !live[name] {
			delete(v.rows, name)
		}
	}
}

func (v *popupView) row(name string) *rowWidgets {
	rw := v.rows[name]
	if rw == nil {
		rw = &rowWidgets{}
		v.rows[name] = rw
	}
	return rw
}

func (v *popupView) label(gtx layout.Context, txt string, size unit.Sp, weight font.Weight, c color.NRGBA) layout.Dimensions {
	l := material.Label(v.th, crispSp(gtx.Metric, size), txt)
	l.Font.Weight = weight
	l.Color = c
	l.MaxLines = 1
	return l.Layout(gtx)
}

// rounded fills the area under the current constraints' minimum.
func rounded(c color.NRGBA, radius unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		r := gtx.Dp(radius)
		if half := gtx.Constraints.Min.Y / 2; r > half {
			r = half
		}
		paint.FillShape(gtx.Ops, c, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, r).Op(gtx.Ops))
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
}

func capsule(c color.NRGBA) layout.Widget { return rounded(c, 1000) }

// pointerCursor shows the link hand over the given size.
func pointerCursor(gtx layout.Context, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	pointer.CursorPointer.Add(gtx.Ops)
}

func logo(gtx layout.Context, src paint.ImageOp) layout.Dimensions {
	// The assets are @2x: half a dp per pixel lands them at the Mac's height.
	return widget.Image{Src: src, Scale: 0.5}.Layout(gtx)
}

// brandHeader is the logo (a link), the version chip, and between them the
// handle that drags the window, reaching up and down into the padding.
func (v *popupView) brandHeader(gtx layout.Context, vs viewState) layout.Dimensions {
	const top, bottom = 8, 10
	return layout.Inset{Left: 14, Right: 14, Top: top, Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// Flex lays the rigid children out first, so the row's height is
		// known by the time the gap between them is laid out.
		rowH := 0
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := v.header.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return logo(gtx, v.tainer) })
				pointerCursor(gtx, dims.Size)
				rowH = max(rowH, dims.Size.Y)
				return dims
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Constraints.Min.X, rowH)
				moveArea(gtx, image.Rect(0, -gtx.Dp(top), size.X, size.Y+gtx.Dp(bottom)))
				return layout.Dimensions{Size: size}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := layout.Background{}.Layout(gtx, capsule(v.pal.chipFill), func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 8, Right: 8, Top: 2, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return v.label(gtx, vs.Version, 10.5, font.SemiBold, v.pal.chipText)
					})
				})
				rowH = max(rowH, dims.Size.Y)
				return dims
			}),
		)
	})
}

func (v *popupView) statusHeader(gtx layout.Context, vs viewState) layout.Dimensions {
	fg, fill, stroke := v.pal.tone(vs.Tone)
	return layout.Inset{Left: 14, Right: 14, Top: 2, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				pill := func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 9, Right: 9, Top: 2.5, Bottom: 2.5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								s := gtx.Dp(6)
								paint.FillShape(gtx.Ops, fg, clip.Ellipse{Max: image.Pt(s, s)}.Op(gtx.Ops))
								return layout.Dimensions{Size: image.Pt(s, s)}
							}),
							layout.Rigid(layout.Spacer{Width: 5}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return v.label(gtx, vs.Pill, 10, font.Bold, fg)
							}),
						)
					})
				}
				return layout.Background{}.Layout(gtx, capsule(fill), func(gtx layout.Context) layout.Dimensions {
					return widget.Border{Color: stroke, CornerRadius: 1000, Width: 1}.Layout(gtx, pill)
				})
			}),
			layout.Rigid(layout.Spacer{Width: 9}.Layout),
		}
		for _, seg := range countSegments(vs.Counts) {
			weight, c := font.Normal, v.pal.countsText
			if seg.Emphasised {
				weight, c = font.Bold, v.pal.text
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.label(gtx, seg.Text, 12.5, weight, c)
			}))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (v *popupView) divider(gtx layout.Context, vertical unit.Dp) layout.Dimensions {
	return layout.Inset{Left: 10, Right: 10, Top: vertical, Bottom: vertical}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))
		paint.FillShape(gtx.Ops, v.pal.divider, clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	})
}

func (v *popupView) podList(gtx layout.Context, vs viewState) layout.Dimensions {
	if len(vs.Rows) == 0 {
		return layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return v.label(gtx, vs.Empty, 12, font.Normal, v.pal.tertiaryText)
		})
	}
	list := func(gtx layout.Context) layout.Dimensions {
		n := min(len(vs.Rows), visibleRows)
		gtx.Constraints.Max.Y = gtx.Dp(rowHeight) * n
		gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
		return material.List(v.th, &v.list).Layout(gtx, len(vs.Rows), func(gtx layout.Context, i int) layout.Dimensions {
			return v.podRow(gtx, vs.Rows[i])
		})
	}
	if vs.Bulk == nil {
		return list(gtx)
	}
	b := *vs.Bulk
	tint := v.pal.link
	if b.Muted {
		tint = v.pal.secondaryText
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(list),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.bulk, symbolIcon(b.Symbol), b.Title, tint, font.Medium, b.Busy, b.Enabled)
			})
		}),
	)
}

// updateRows sit under the status header: the passive note about a newer
// tainer (it updates with its package), then the restart question while an
// update waits for an answer.
func (v *popupView) updateRows(gtx layout.Context, vs viewState) layout.Dimensions {
	var children []layout.FlexChild
	if vs.TainerNote != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.iconLine(gtx, iconDownload, vs.TainerNote, 13, font.SemiBold, v.pal.link)
				})
			})
		}))
	}
	if vs.Confirm != "" {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 14, Right: 14, Top: 6, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l := material.Label(v.th, crispSp(gtx.Metric, 12.5), vs.Confirm)
					l.Font.Weight = font.SemiBold
					l.Color = v.pal.text
					return l.Layout(gtx)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.confirmOK, iconDownload, "Update", v.pal.link, font.SemiBold, false, true)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.menuItem(gtx, &v.confirmCancel, iconClose, "Cancel", v.pal.secondaryText, font.Medium, false, true)
			}),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// iconLine is a menu item's icon and title without the button.
func (v *popupView) iconLine(gtx layout.Context, ic *widget.Icon, title string, size unit.Sp, weight font.Weight,
	tint color.NRGBA) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(16), gtx.Dp(16)))
			return layout.UniformInset(2).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return ic.Layout(gtx, tint)
			})
		}),
		layout.Rigid(layout.Spacer{Width: 10}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return v.label(gtx, title, size, weight, tint)
		}),
	)
}

func (v *popupView) podRow(gtx layout.Context, r podRow) layout.Dimensions {
	rw := v.row(r.Name)
	if !r.Running {
		defer paint.PushOpacity(gtx.Ops, 0.75).Pop()
	}
	gtx.Constraints.Min.Y = gtx.Dp(rowHeight)
	gtx.Constraints.Max.Y = gtx.Constraints.Min.Y
	return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := v.pal.hoverFill
		if !rw.hover.Hovered() {
			bg = color.NRGBA{}
		}
		return rw.hover.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Background{}.Layout(gtx, rounded(bg, 8), func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 8, Right: 8, Top: 3, Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return v.podRowContent(gtx, r, rw)
				})
			})
		})
	})
}

func (v *popupView) podRowContent(gtx layout.Context, r podRow, rw *rowWidgets) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	iconColor, titleColor := v.pal.stoppedIcon, v.pal.countsText
	if r.Running {
		iconColor, titleColor = v.pal.teal, v.pal.text
	}
	if r.HasUpdate {
		titleColor = v.pal.link
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(14), gtx.Dp(14)))
			return iconPod.Layout(gtx, iconColor)
		}),
		layout.Rigid(layout.Spacer{Width: 10}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(v.th, crispSp(gtx.Metric, 12.5), r.Title)
			l.Font.Weight = font.SemiBold
			l.Color = titleColor
			l.MaxLines = 1
			return l.Layout(gtx)
		}),
		layout.Rigid(layout.Spacer{Width: 4}.Layout),
	}
	if r.Busy {
		if r.Note != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.label(gtx, r.Note, 11, font.Normal, v.pal.secondaryText)
			}))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(24), gtx.Dp(24)))
			semantic.LabelOp(r.Working).Add(gtx.Ops)
			return brandSpinner(gtx, v.pal.teal, 24)
		}))
	} else {
		for _, act := range r.Actions {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.iconButton(gtx, &rw.buttons[act], actionIcon(act), v.actionTint(act))
			}))
		}
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// actionTint is the action icon's fixed colour; transparent for the
// default icon colours.
func (v *popupView) actionTint(a podAction) color.NRGBA {
	switch {
	case a == actUpdate:
		return v.pal.link
	case a.teal():
		return v.pal.teal
	}
	return color.NRGBA{}
}

func (v *popupView) iconButton(gtx layout.Context, c *widget.Clickable, ic *widget.Icon, fixed color.NRGBA) layout.Dimensions {
	tint := v.pal.icon
	bg := color.NRGBA{}
	if c.Hovered() {
		tint = v.pal.iconHover
		bg = alpha(v.pal.hoverFill, 2)
	}
	if fixed.A != 0 {
		tint = fixed
	}
	gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(24), gtx.Dp(24)))
	return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, rounded(bg, 6), func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(6).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return ic.Layout(gtx, tint)
			})
		})
	})
}

func (v *popupView) menuItem(gtx layout.Context, c *widget.Clickable, ic *widget.Icon, title string, tint color.NRGBA,
	weight font.Weight, busy, enabled bool) layout.Dimensions {
	if !enabled {
		defer paint.PushOpacity(gtx.Ops, 0.5).Pop()
	}
	return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		content := func(gtx layout.Context) layout.Dimensions {
			bg := color.NRGBA{}
			if enabled && c.Hovered() {
				bg = v.pal.hoverFill
			}
			return layout.Background{}.Layout(gtx, rounded(bg, 8), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(16), gtx.Dp(16)))
							if busy {
								return brandSpinner(gtx, tint, 16)
							}
							return layout.UniformInset(2).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return ic.Layout(gtx, tint)
							})
						}),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return v.label(gtx, title, 13, weight, tint)
						}),
					)
				})
			})
		}
		if !enabled {
			return content(gtx)
		}
		return c.Layout(gtx, content)
	})
}

func (v *popupView) footerMark(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := v.footer.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return logo(gtx, v.cyber5) })
				pointerCursor(gtx, dims.Size)
				return dims
			}),
		)
	})
}
