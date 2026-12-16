//go:build linux

package main

import (
	"errors"
	"os"
	"strings"

	"github.com/godbus/dbus/v5"
)

// startTrayHeal runs at startup: when nothing on the session bus is hosting
// tray icons and the desktop is GNOME, switch the tray extension on.
func startTrayHeal() {
	if !strings.Contains(os.Getenv("XDG_CURRENT_DESKTOP"), "GNOME") {
		return
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return
	}
	var registered dbus.Variant
	w := conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher")
	if err := w.Call("org.freedesktop.DBus.Properties.Get", 0, "org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered").Store(&registered); err == nil {
		if ok, _ := registered.Value().(bool); ok {
			return
		}
	}
	healTray(&gnomeBus{conn: conn})
}

type gnomeBus struct{ conn *dbus.Conn }

func (g *gnomeBus) shell() dbus.BusObject {
	return g.conn.Object("org.gnome.Shell.Extensions", "/org/gnome/Shell/Extensions")
}

func (g *gnomeBus) GetExtensionInfo() (extState, error) {
	var info map[string]dbus.Variant
	err := g.shell().Call("org.gnome.Shell.Extensions.GetExtensionInfo", 0, appIndicatorUUID).Store(&info)
	if err != nil {
		return extNotGnome, err
	}
	if len(info) == 0 {
		return extAbsent, nil
	}
	if on, _ := info["enabled"].Value().(bool); on {
		return extEnabled, nil
	}
	return extDisabled, nil
}

func (g *gnomeBus) EnableExtension() error {
	var ok bool
	if err := g.shell().Call("org.gnome.Shell.Extensions.EnableExtension", 0, appIndicatorUUID).Store(&ok); err != nil {
		return err
	}
	if !ok {
		return errors.New("GNOME declined to enable the extension")
	}
	return nil
}

func (g *gnomeBus) Notify(body string) error {
	n := g.conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	return n.Call("org.freedesktop.Notifications.Notify", 0, "tainer", uint32(0), "", "tainer", body, []string{}, map[string]dbus.Variant{}, int32(-1)).Err
}
