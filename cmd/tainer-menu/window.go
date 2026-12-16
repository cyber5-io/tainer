//go:build linux

package main

import (
	"sync"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/godbus/dbus/v5"
)

// The popup is one frameless Gio window, created per open and gone on
// close; everything it shows lives in the app struct.

const popupWidth = unit.Dp(340)

// A click on the tray icon while the popup is open first steals its
// focus (closing it), then arrives as a toggle; within this window the
// toggle is that same click and must not reopen it.
const reopenGuard = 400 * time.Millisecond

// popup.w is touched from other goroutines only through Invalidate, the
// one Window method Gio makes safe for that; a close asked from the tray
// is a flag the window's own loop acts on.
var popup struct {
	mu        sync.Mutex
	w         *gioapp.Window
	closedAt  time.Time
	wantClose bool
}

func init() {
	openPopup = togglePopup
	onStateChanged = invalidatePopup
}

func togglePopup(a *app) {
	popup.mu.Lock()
	w := popup.w
	if w == nil && time.Since(popup.closedAt) >= reopenGuard {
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
	w.Option(gioapp.Title("tainer"), gioapp.Size(popupWidth, 400), gioapp.Decorated(false))
	var ops op.Ops
	focused := false
	for {
		switch e := w.Event().(type) {
		case gioapp.DestroyEvent:
			// Closing the popup on an unanswered restart question is a Cancel.
			a.answerConfirm(false)
			popup.mu.Lock()
			if popup.w == w {
				popup.w = nil
				popup.closedAt = time.Now()
			}
			popup.mu.Unlock()
			return
		case gioapp.ConfigEvent:
			if e.Config.Focused {
				focused = true
			} else if focused {
				w.Perform(system.ActionClose)
			}
		case gioapp.FrameEvent:
			gtx := gioapp.NewContext(&ops, e)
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
