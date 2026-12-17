//go:build linux

package main

import (
	"fmt"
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

// appID is the application id; a debug build may run beside the real one.
var appID = "io.cyber5.TainerMenu"

// All of these are touched on the GTK main loop only; other goroutines
// reach them through glib.IdleAdd.
var (
	gtkApp  *adw.Application
	current *app        // the running app, once the tray is up
	menu    *menuWindow // the open window, nil when closed
	style   *gtk.CSSProvider
	gate    launchGate
)

// decideWindow is windowAction; the debug harness swaps it to replay the
// old behaviour.
var decideWindow = windowAction

// hostToken is the tray host's activation token for the click in flight.
var hostToken activationToken

// refreshPending folds a burst of state changes into one redraw.
var refreshPending atomic.Bool

func init() {
	slog.SetDefault(slog.New(quietGLib{Handler: slog.NewTextHandler(os.Stderr, nil), verbose: os.Getenv("G_MESSAGES_DEBUG") != ""}))
	runApp = runGTK
	systray.SetOnActivationToken(hostToken.set)
	openPopup = func(a *app) { glib.IdleAdd(func() { togglePopup(a) }) }
	presentPopup = func(a *app) { glib.IdleAdd(func() { showPopup(a) }) }
	appReady = func(a *app) {
		glib.IdleAdd(func() {
			current = a
			if gate.markReady() {
				showPopup(a)
			}
		})
	}
	onStateChanged = scheduleRefresh
}

// runGTK runs the GTK application on this (the main) thread and the tray
// beside it. Quitting the tray quits the application; a second launch
// never gets as far as the tray.
func runGTK(onReady, onExit func()) {
	gtkApp = adw.NewApplication(appID, gio.ApplicationFlagsNone)
	gtkApp.ConnectStartup(func() {
		// The menu lives in the tray: no open window is no reason to quit.
		gtkApp.Hold()
		gtk.WindowSetDefaultIconName("tainer-menu")
		installIcons()
		installStyle()
		go systray.Run(onReady, func() {
			onExit()
			glib.IdleAdd(func() { gtkApp.Quit() })
		})
	})
	gtkApp.ConnectActivate(func() {
		if gate.activate() {
			showPopup(current)
		}
	})
	gtkApp.Run(os.Args[:1])
}

// installIcons lays out tainer's own icons where the icon theme finds
// them. Without them the rows show GTK's missing-icon glyph, so a failure
// is reported, not fatal.
func installIcons() {
	dir := iconDir(os.Getenv("XDG_RUNTIME_DIR"), os.TempDir(), os.Getuid())
	if err := writeIcons(iconFiles, dir); err != nil {
		fmt.Fprintln(os.Stderr, "tainer-menu: icons:", err)
		return
	}
	gtk.IconThemeGetForDisplay(gdk.DisplayGetDefault()).AddSearchPath(dir)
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

// togglePopup is the tray icon's click: it hides a shown window and shows
// one that is closed or minimised.
func togglePopup(a *app) { reveal(a, true) }

// showPopup is the tray menu's Open tainer and a second launch: it only
// ever shows the window.
func showPopup(a *app) { reveal(a, false) }

func reveal(a *app, toggles bool) {
	token := hostToken.take()
	exists := menu != nil
	switch decideWindow(exists, exists && menu.win.IsSuspended(), exists && menu.win.IsActive(), toggles) {
	case winClose:
		menu.win.Close()
		return
	case winRecreate:
		// Destroy, not Close: closing answers a pending restart question.
		old := menu
		menu = nil
		old.win.Destroy()
	}
	if menu == nil {
		menu = newMenuWindow(a)
		go a.refreshList()
	}
	menu.apply()
	if token != "" {
		menu.win.SetStartupID(token)
	}
	menu.win.Unminimize()
	menu.win.Present()
	afterPresent(menu)
}

// afterPresent is a hook for the debug build's snapshot harness.
var afterPresent = func(*menuWindow) {}
