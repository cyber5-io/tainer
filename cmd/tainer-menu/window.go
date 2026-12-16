//go:build linux

package main

import (
	"sync"

	gioapp "gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"github.com/godbus/dbus/v5"
)

// On Linux the menu is a regular window with the desktop's title bar,
// created per open and gone on close; everything it shows lives in the
// app struct. It stays open until it is closed (title bar, Esc, or the
// tray icon again). Not a popover like the Mac's: Wayland doesn't let a
// window place itself next to the tray, so a frameless "popup" landed
// wherever the compositor put it; Leni ruled a normal window over a fake
// popover (2026-12-16).

// popup.w is touched from other goroutines only through Invalidate, the
// one Window method Gio makes safe for that; a close asked from the tray
// is a flag the window's own loop acts on.
var popup struct {
	mu        sync.Mutex
	w         *gioapp.Window
	wantClose bool
}

func init() {
	openPopup = togglePopup
	onStateChanged = invalidatePopup
}

func togglePopup(a *app) {
	popup.mu.Lock()
	w := popup.w
	if w == nil {
		w = new(gioapp.Window)
		popup.w = w
		popup.wantClose = false
		popup.mu.Unlock()
		go a.refreshList()
		go runPopup(a, w)
		return
	}
	if w != nil {
		popup.wantClose = true
	}
	popup.mu.Unlock()
	if w != nil {
		w.Invalidate()
	}
}

// takeClose reports, once, whether the tray asked w to close.
func takeClose(w *gioapp.Window) bool {
	popup.mu.Lock()
	defer popup.mu.Unlock()
	if popup.w != w || !popup.wantClose {
		return false
	}
	popup.wantClose = false
	return true
}

func invalidatePopup() {
	popup.mu.Lock()
	w := popup.w
	popup.mu.Unlock()
	if w != nil {
		w.Invalidate()
	}
}

func runPopup(a *app, w *gioapp.Window) {
	v := newPopupView(a, w, prefersDark())
	w.Option(gioapp.Title("tainer menu"), gioapp.Size(windowWidth, 400), gioapp.Decorated(true))
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case gioapp.DestroyEvent:
			// Closing the popup on an unanswered restart question is a Cancel.
			a.answerConfirm(false)
			popup.mu.Lock()
			if popup.w == w {
				popup.w = nil
			}
			popup.mu.Unlock()
			return
		case gioapp.FrameEvent:
			gtx := gioapp.NewContext(&ops, e)
			gtx.Metric = scaledMetric(gtx.Metric)
			v.layout(gtx)
			e.Frame(gtx.Ops)
			if takeClose(w) {
				w.Perform(system.ActionClose)
			}
		}
	}
}

// prefersDark asks the desktop portal for the color scheme; light when it
// can't say.
func prefersDark() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	var v dbus.Variant
	if obj.Call("org.freedesktop.portal.Settings.ReadOne", 0, "org.freedesktop.appearance", "color-scheme").Store(&v) != nil &&
		obj.Call("org.freedesktop.portal.Settings.Read", 0, "org.freedesktop.appearance", "color-scheme").Store(&v) != nil {
		return false
	}
	val := v.Value()
	for {
		inner, ok := val.(dbus.Variant) // the older Read wraps the value twice
		if !ok {
			break
		}
		val = inner.Value()
	}
	return schemeIsDark(val)
}
