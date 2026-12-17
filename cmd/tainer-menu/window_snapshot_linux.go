//go:build linux && menudebug

package main

// A debug-only harness (go build -tags menudebug; never in the shipped
// binary): with TAINER_MENU_SNAPSHOT=<dir> the menu opens its window under
// its own application id, runs it through sample states in both colour
// schemes, saves each as a PNG at the window's scale with its size in
// sizes.txt, and quits. Its init wraps window_linux.go's hooks, so this
// file's name must sort after window_linux.go (Go runs inits in that order).

// The render-node step is C: gotk4 wraps a GskRenderNode as a GObject,
// which it is not, and the wrapper fails its type checks.

// #cgo pkg-config: gtk4
// #include <stdlib.h>
// #include <gtk/gtk.h>
// static int tm_snap(GtkWidget *w, double scale, const char *file) {
//   GdkPaintable *p = gtk_widget_paintable_new(w);
//   GtkSnapshot *s = gtk_snapshot_new();
//   gtk_snapshot_scale(s, scale, scale);
//   gdk_paintable_snapshot(p, s, gtk_widget_get_width(w), gtk_widget_get_height(w));
//   GskRenderNode *node = gtk_snapshot_free_to_node(s);
//   int ok = 0;
//   if (node) {
//     GskRenderer *r = gtk_native_get_renderer(gtk_widget_get_native(w));
//     GdkTexture *t = gsk_renderer_render_texture(r, node, NULL);
//     ok = gdk_texture_save_to_png(t, file);
//     g_object_unref(t);
//     gsk_render_node_unref(node);
//   }
//   g_object_unref(p);
//   return ok;
// }
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"fyne.io/systray"
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func init() {
	if dir := os.Getenv("TAINER_MENU_REPRO"); dir != "" {
		initRepro(dir)
		return
	}
	dir := os.Getenv("TAINER_MENU_SNAPSHOT")
	if dir == "" {
		return
	}
	appID = "io.cyber5.TainerMenuSnapshot"
	ready := appReady
	appReady = func(a *app) {
		ready(a)
		glib.TimeoutAdd(1500, func() bool { showPopup(a); return false })
	}
	started := false
	afterPresent = func(m *menuWindow) {
		if started {
			return
		}
		started = true
		runSnapshots(m, dir)
	}
}

func samplePods(n int) []PodData {
	if n == 3 {
		return []PodData{
			{Name: "blog", Domain: "blog.tainer.me", State: "running", Running: 3, Total: 3},
			{Name: "shop", Domain: "shop.tainer.me", State: "stopped", Total: 3},
			{Name: "zine", State: "stopped"},
		}
	}
	var pods []PodData
	for i := range n {
		p := PodData{Name: fmt.Sprintf("pod%02d", i), Domain: fmt.Sprintf("pod%02d.tainer.me", i), State: "stopped", Total: 2}
		if i%3 == 0 {
			p.State, p.Running = "running", 2
		}
		pods = append(pods, p)
	}
	return pods
}

func inject(a *app, pods []PodData) {
	a.fold(Event{Hello: &HelloData{Engine: EngineData{State: "healthy"}, Pods: pods}})
	a.mu.Lock()
	a.listed = nil
	a.mu.Unlock()
	onStateChanged()
}

func runSnapshots(m *menuWindow, dir string) {
	sm := adw.StyleManagerGetDefault()
	log, _ := os.Create(filepath.Join(dir, "sizes.txt"))
	steps := []func(){
		func() { inject(m.a, samplePods(3)); sm.SetColorScheme(adw.ColorSchemeForceLight) },
		func() { snap(m, dir, "light-3pods", log); sm.SetColorScheme(adw.ColorSchemeForceDark) },
		func() {
			snap(m, dir, "dark-3pods", log)
			sm.SetColorScheme(adw.ColorSchemeForceLight)
			inject(m.a, samplePods(14))
		},
		func() { snap(m, dir, "light-14pods", log); inject(m.a, nil) },
		func() { snap(m, dir, "light-0pods", log); log.Close(); systray.Quit() },
	}
	i := 0
	glib.TimeoutAdd(1200, func() bool {
		steps[i]()
		i++
		return i < len(steps)
	})
}

func snap(m *menuWindow, dir, name string, log *os.File) {
	content := gtk.BaseWidget(m.win.Content())
	w, h, scale := m.win.Width(), m.win.Height(), m.win.ScaleFactor()
	fmt.Fprintf(log, "%s window=%dx%d content=%dx%d scale=%d\n", name, w, h, content.Width(), content.Height(), scale)
	path := C.CString(filepath.Join(dir, name+".png"))
	defer C.free(unsafe.Pointer(path))
	if C.tm_snap((*C.GtkWidget)(unsafe.Pointer(m.win.Native())), C.double(scale), path) == 0 {
		fmt.Fprintln(log, name, "snapshot failed")
	}
}

// With TAINER_MENU_REPRO=<dir> the menu opens its window and minimises it
// 3s after every present, logging the window's state twice a second to
// <dir>/state.txt for 42s while a script drives the tray from outside.
func initRepro(dir string) {
	appID = "io.cyber5.TainerMenuRepro"
	if os.Getenv("TAINER_MENU_REPRO_OLD") != "" {
		// The window logic before the fix: toggle closes, anything else presents.
		decideWindow = func(exists, _, _, toggles bool) winAction {
			switch {
			case !exists:
				return winOpen
			case toggles:
				return winClose
			}
			return winPresent
		}
		systray.SetOnActivationToken(nil)
	}
	ready := appReady
	appReady = func(a *app) {
		ready(a)
		glib.TimeoutAdd(1500, func() bool { showPopup(a); return false })
	}
	log, _ := os.Create(filepath.Join(dir, "state.txt"))
	ticking := false
	afterPresent = func(m *menuWindow) {
		fmt.Fprintf(log, "present %p\n", m)
		glib.TimeoutAdd(3000, func() bool {
			if menu != nil {
				fmt.Fprintf(log, "minimize %p\n", menu)
				menu.win.Minimize()
			}
			return false
		})
		if ticking {
			return
		}
		ticking = true
		ticks := 0
		glib.TimeoutAdd(500, func() bool {
			ticks++
			if menu == nil {
				fmt.Fprintf(log, "t=%.1f menu=nil\n", float64(ticks)/2)
			} else {
				fmt.Fprintf(log, "t=%.1f menu=%p visible=%v suspended=%v active=%v\n", float64(ticks)/2, menu, menu.win.IsVisible(), menu.win.IsSuspended(), menu.win.IsActive())
			}
			if ticks >= 84 {
				log.Close()
				systray.Quit()
				return false
			}
			return true
		})
	}
}
