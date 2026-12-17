package main

import (
	"fmt"
	"strings"
)

// The window's look, kept free of GTK so it is testable anywhere: the
// brand colours (Theme.swift's hex values), the stylesheet built from
// them, the themed icon names, and the logo trimming. Everything else
// is Adwaita's: the window background, text colours, fonts and button
// shapes follow the desktop.

const (
	windowTitle = "tainer menu"
	// windowWidth is the window's fixed width in logical pixels: the Mac's
	// 340-point popover at GNOME's larger default text.
	windowWidth = 400
	// visibleRows is how many pods show before the list scrolls (the Mac's
	// page size); podRowHeight is a row's height in logical pixels.
	visibleRows  = 10
	podRowHeight = 36
	// The logos' heights in logical pixels, as on the Mac (height: 30 and 14).
	tainerLogoHeight = 30
	cyber5LogoHeight = 14
)

type rgba struct {
	R, G, B uint8
	A       float64
}

func hex(v uint32) rgba { return rgba{uint8(v >> 16), uint8(v >> 8), uint8(v), 1} }

func (c rgba) alpha(a float64) rgba { c.A = a; return c }

func (c rgba) css() string {
	if c.A >= 1 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%g)", c.R, c.G, c.B, c.A)
}

// brand is the slice of the Mac's palette the window keeps: the accents.
type brand struct {
	teal, link, chipFill rgba
}

var (
	darkBrand  = brand{teal: hex(0x00D4AA), link: hex(0x4E9EF4), chipFill: hex(0xFFFFFF).alpha(0.07)}
	lightBrand = brand{teal: hex(0x089E80), link: hex(0x2563EB), chipFill: hex(0x000000).alpha(0.06)}
)

// pillColors are the status pill's foreground, fill and stroke.
func pillColors(t pillTone, dark bool) (fg, fill, stroke rgba) {
	switch t {
	case toneHealthy:
		if dark {
			return hex(0x00D4AA), hex(0x00D4AA).alpha(0.14), hex(0x00D4AA).alpha(0.3)
		}
		return hex(0x067A64), hex(0x00B894).alpha(0.13), hex(0x00B894).alpha(0.35)
	case toneUnreachable:
		fg = hex(0xC0302A)
		if dark {
			fg = hex(0xFF6A5F)
		}
		return fg, hex(0xFF453A).alpha(0.14), hex(0xFF453A).alpha(0.35)
	default:
		fg = hex(0xC2410C)
		if dark {
			fg = hex(0xFF6B35)
		}
		return fg, hex(0xFF6B35).alpha(0.14), hex(0xFF6B35).alpha(0.35)
	}
}

// toneClass is the CSS class that colours the pill for t.
func toneClass(t pillTone) string {
	switch t {
	case toneHealthy:
		return "tm-healthy"
	case toneUnreachable:
		return "tm-unreachable"
	}
	return "tm-recovering"
}

var allTones = []pillTone{toneHealthy, toneRecovering, toneUnreachable}

// styleCSS is the stylesheet for one colour scheme. It only adds tainer's
// accents and shapes on top of Adwaita.
func styleCSS(dark bool) string {
	b := lightBrand
	if dark {
		b = darkBrand
	}
	var s strings.Builder
	fmt.Fprintf(&s, ".tm-teal { color: %s; }\n", b.teal.css())
	fmt.Fprintf(&s, ".tm-link { color: %s; }\n", b.link.css())
	fmt.Fprintf(&s, ".tm-chip { border-radius: 999px; padding: 1px 8px; background-color: %s; font-size: 0.85em; font-weight: 600; }\n", b.chipFill.css())
	s.WriteString(".tm-pill { border-radius: 999px; padding: 2px 9px; border-width: 1px; border-style: solid; }\n")
	s.WriteString(".tm-pill label { font-size: 0.8em; font-weight: 800; letter-spacing: 0.04em; }\n")
	s.WriteString(".tm-dot { min-width: 6px; min-height: 6px; border-radius: 999px; }\n")
	for _, t := range allTones {
		fg, fill, stroke := pillColors(t, dark)
		fmt.Fprintf(&s, ".tm-pill.%s { color: %s; background-color: %s; border-color: %s; }\n", toneClass(t), fg.css(), fill.css(), stroke.css())
		fmt.Fprintf(&s, ".tm-pill.%s .tm-dot { background-color: %s; }\n", toneClass(t), fg.css())
	}
	s.WriteString(".tm-item { padding: 6px 8px; border-radius: 8px; font-weight: 500; }\n")
	s.WriteString(".tm-item.tm-strong { font-weight: 600; }\n")
	s.WriteString(".tm-heading { font-size: 0.8em; font-weight: 700; letter-spacing: 0.06em; }\n")
	s.WriteString(".tm-pod { border-radius: 8px; padding: 0 2px 0 8px; }\n")
	s.WriteString(".tm-pod.tm-stopped { opacity: 0.75; }\n")
	s.WriteString(".tm-pod-title { font-weight: 600; }\n")
	s.WriteString(".tm-act { min-width: 28px; min-height: 28px; padding: 0; border-radius: 6px; }\n")
	s.WriteString(".tm-logo { padding: 2px; min-height: 0; min-width: 0; }\n")
	return s.String()
}

// Icon names: tainer's own symbolic icons (assets/icons, see icons.go),
// drawn after the Mac menu's symbols. The -symbolic suffix makes GTK
// recolour them to the widget's text colour.
const (
	iconOpen      = "tm-open-symbolic"
	iconRestart   = "tm-restart-symbolic"
	iconStop      = "tm-stop-symbolic"
	iconStart     = "tm-start-symbolic"
	iconManage    = "tm-manage-symbolic"
	iconPod       = "tm-pod-symbolic"
	iconPodReady  = "tm-pod-ready-symbolic"
	iconDashboard = "tm-dashboard-symbolic"
	iconNewPod    = "tm-new-pod-symbolic"
	iconFolder    = "tm-folder-symbolic"
	iconPulse     = "tm-pulse-symbolic"
	iconCheck     = "tm-check-symbolic"
	iconWarning   = "tm-warning-symbolic"
	iconQuit      = "tm-quit-symbolic"
	iconSync      = "tm-sync-symbolic"
	iconDownload  = "tm-download-symbolic"
	iconCancel    = "tm-cancel-symbolic"
)

// menuIcons is every icon the window names; each has its SVG.
var menuIcons = []string{
	iconOpen, iconRestart, iconStop, iconStart, iconManage, iconPod, iconPodReady, iconDashboard,
	iconNewPod, iconFolder, iconPulse, iconCheck, iconWarning, iconQuit, iconSync, iconDownload, iconCancel,
}

// podIcon is the row's box, as on the Mac: filled for a stopped pod whose
// parts are in place (it restarts fast), the outline otherwise.
func podIcon(r podRow) string {
	if r.Ready {
		return iconPodReady
	}
	return iconPod
}

func actionIcon(a podAction) string {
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
	}
	return iconManage
}

func symbolIcon(s rowSymbol) string {
	switch s {
	case symbolCheck:
		return iconCheck
	case symbolWarning:
		return iconWarning
	case symbolSync:
		return iconSync
	case symbolDownload:
		return iconDownload
	}
	return iconPulse
}

// actionClass is the tint class of a row's action button; "" keeps
// Adwaita's own icon colour.
func actionClass(a podAction) string {
	switch {
	case a == actUpdate:
		return "tm-link"
	case a.teal():
		return "tm-teal"
	}
	return ""
}

// countsMarkup is the status line as Pango markup, its numbers in bold.
func countsMarkup(line string) string {
	var s strings.Builder
	for _, seg := range countSegments(line) {
		t := markupEscaper.Replace(seg.Text)
		if seg.Emphasised {
			t = "<b>" + t + "</b>"
		}
		s.WriteString(t)
	}
	return s.String()
}

// box is a pixel rectangle, max exclusive.
type box struct{ X0, Y0, X1, Y1 int }

func (b box) Dx() int { return b.X1 - b.X0 }
func (b box) Dy() int { return b.Y1 - b.Y0 }

// cropRGBA copies b out of an RGBA image into a tightly packed one.
func cropRGBA(pix []byte, stride int, b box) []byte {
	out := make([]byte, 0, b.Dx()*b.Dy()*4)
	for y := b.Y0; y < b.Y1; y++ {
		out = append(out, pix[y*stride+b.X0*4:y*stride+b.X1*4]...)
	}
	return out
}

// logoAsset is one logo's rasters; "dark" is the one for dark backgrounds.
type logoAsset struct{ light1x, light2x, dark1x, dark2x []byte }

// raster picks the raster closest to the scale: @1x at 1, @2x above.
func (l logoAsset) raster(dark bool, scale int) []byte {
	switch {
	case dark && scale >= 2:
		return l.dark2x
	case dark:
		return l.dark1x
	case scale >= 2:
		return l.light2x
	}
	return l.light1x
}

// logoPlan lays a logo out at its Mac size: W×H logical pixels, drawn from
// a ScaleW×ScaleH image on a DevW×(H×scale) texture, so the texture is
// exactly the logical size times the scale and GTK draws it 1:1. A
// fractional logical width becomes transparent padding, never resampling.
type logoPlan struct {
	W, H           int // logical
	ScaleW, ScaleH int // the image, in device pixels
	DevW           int // the texture's width, padding included
}

// planLogo plans a pxW×pxH raster shown h logical pixels tall at scale.
func planLogo(pxW, pxH, h, scale int) logoPlan {
	scale = max(scale, 1)
	p := logoPlan{W: roundDiv(pxW*h, pxH), H: h, ScaleH: h * scale}
	p.ScaleW = roundDiv(pxW*p.ScaleH, pxH)
	p.DevW = p.W * scale
	return p
}

// Native reports whether the plan uses a pxW×pxH raster's pixels as they are.
func (p logoPlan) Native(pxW, pxH int) bool { return p.ScaleW == pxW && p.ScaleH == pxH }

// roundDiv is a/b rounded half up, for positive a and b.
func roundDiv(a, b int) int { return (2*a + b) / (2 * b) }

// padRGBA widens a tightly packed w×h RGBA image to newW with transparent
// pixels on the right.
func padRGBA(pix []byte, w, h, newW int) []byte {
	if newW <= w {
		return pix
	}
	out := make([]byte, 0, newW*h*4)
	pad := make([]byte, (newW-w)*4)
	for y := 0; y < h; y++ {
		out = append(out, pix[y*w*4:(y+1)*w*4]...)
		out = append(out, pad...)
	}
	return out
}
