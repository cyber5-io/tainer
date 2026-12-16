package systray

import "github.com/godbus/dbus/v5"

// tainer fork: godbus hands every signal on a connection to every channel
// registered on it, so the re-register loop sees whatever else the app
// subscribes to on the shared session bus (a portal reply, say). Upstream
// returned on the first signal that wasn't three fields long, which ended
// re-registration for the rest of the session; foreign signals are skipped.

const watcherName = "org.kde.StatusNotifierWatcher"

// watcherCameBack reports whether sig is the bus announcing that a
// StatusNotifierWatcher has just taken its name.
func watcherCameBack(sig *dbus.Signal) bool {
	if sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || sig.Sender != "org.freedesktop.DBus" || len(sig.Body) < 3 {
		return false
	}
	name, _ := sig.Body[0].(string)
	newOwner, _ := sig.Body[2].(string)
	return name == watcherName && newOwner != ""
}

// followWatcher registers again each time the watcher comes back, until
// quit closes or the connection does (a closed or nil signal).
func followWatcher(sc <-chan *dbus.Signal, quit <-chan struct{}, register func()) {
	for {
		select {
		case sig, ok := <-sc:
			if !ok || sig == nil {
				return
			}
			if watcherCameBack(sig) {
				register()
			}
		case <-quit:
			return
		}
	}
}
