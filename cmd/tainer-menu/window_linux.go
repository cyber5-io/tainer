//go:build linux

package main

import (
	"log/slog"
	"os"
	"sync/atomic"

	"fyne.io/systray"
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// On Linux the menu is a regular GTK window with Adwaita's own header bar,
// created per open and gone on close; everything it shows lives in the app
// struct. It stays open until it is closed (the header bar, Esc, or the
// tray icon again). Not a popover like the Mac's: Wayland doesn't let a
// window place itself next to the tray, so Leni ruled a normal window over
// a fake popover (2026-12-16).
//
// GtkApplication's id makes the menu single-instance: a second launch
// (the app grid while the sign-in copy runs) activates this one, which
// presents the window, and exits.

const appID = "io.cyber5.TainerMenu"

// All of these are touched on the GTK main loop only; other goroutines
// reach them through glib.IdleAdd.
var (
	gtkApp  *adw.Application
	current *app        // the running app, once the tray is up
	menu    *menuWindow // the open window, nil when closed
	style   *gtk.CSSProvider
)

// refreshPending folds a burst of state changes into one redraw.
var refreshPending atomic.Bool

func init() {
	slog.SetDefault(slog.New(quietGLib{Handler: slog.NewTextHandler(os.Stderr, nil), verbose: os.Getenv("G_MESSAGES_DEBUG") != ""}))
	runApp = runGTK
	openPopup = func(a *app) { glib.IdleAdd(func() { togglePopup(a) }) }
	presentPopup = func(a *app) { glib.IdleAdd(func() { showPopup(a) }) }
	appReady = func(a *app) { glib.IdleAdd(func() { current = a }) }
	onStateChanged = scheduleRefresh
}

// runGTK runs the GTK application on this (the main) thread and the tray
// beside it. Quitting the tray quits the application; a second launch
// never gets as far as the tray.
func runGTK(onReady, onExit func()) {
	gtkApp = adw.NewApplication(appID, gio.ApplicationFlagsNone)
	launched := false
	gtkApp.ConnectStartup(func() {
		// The menu lives in the tray: no open window is no reason to quit.
		gtkApp.Hold()
		gtk.WindowSetDefaultIconName("tainer-menu")
		installStyle()
		go systray.Run(onReady, func() {
			onExit()
			glib.IdleAdd(func() { gtkApp.Quit() })
		})
	})
	gtkApp.ConnectActivate(func() {
		// The first activate is this launch's own; later ones are second
		// launches asking for the window.
		if !launched {
			launched = true
			return
		}
		if current != nil {
			showPopup(current)
		}
	})
	gtkApp.Run(os.Args[:1])
}

// installStyle loads tainer's accents for the current colour scheme and
// follows the desktop when it switches.
func installStyle() {
	sm := adw.StyleManagerGetDefault()
	style = gtk.NewCSSProvider()
	style.LoadFromString(styleCSS(sm.Dark()))
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), style, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	sm.NotifyProperty("dark", func() {
		style.LoadFromString(styleCSS(sm.Dark()))
		if menu != nil {
			menu.paintLogos()
		}
	})
}

func scheduleRefresh() {
	if refreshPending.Swap(true) {
		return
	}
	glib.IdleAdd(func() {
		refreshPending.Store(false)
		if menu != nil {
			menu.apply()
		}
	})
}

func togglePopup(a *app) {
	if menu != nil {
		menu.win.Close()
		return
	}
	showPopup(a)
}

func showPopup(a *app) {
	if menu == nil {
		menu = newMenuWindow(a)
		go a.refreshList()
	}
	menu.apply()
	menu.win.Present()
}
