package systray

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func ownerChanged(name, oldOwner, newOwner string) *dbus.Signal {
	return &dbus.Signal{
		Sender: "org.freedesktop.DBus",
		Path:   "/org/freedesktop/DBus",
		Name:   "org.freedesktop.DBus.NameOwnerChanged",
		Body:   []any{name, oldOwner, newOwner},
	}
}

func TestWatcherCameBack(t *testing.T) {
	cases := []struct {
		name string
		sig  *dbus.Signal
		want bool
	}{
		{"watcher took the name", ownerChanged(watcherName, "", ":1.42"), true},
		{"watcher went away", ownerChanged(watcherName, ":1.42", ""), false},
		{"some other name", ownerChanged("org.example.Other", "", ":1.7"), false},
		{"portal reply on the same connection", &dbus.Signal{
			Sender: ":1.9",
			Path:   "/org/freedesktop/portal/desktop/request/1_5/tainer1",
			Name:   "org.freedesktop.portal.Request.Response",
			Body:   []any{uint32(0), map[string]dbus.Variant{}},
		}, false},
		{"short NameOwnerChanged", &dbus.Signal{
			Sender: "org.freedesktop.DBus",
			Name:   "org.freedesktop.DBus.NameOwnerChanged",
			Body:   []any{watcherName},
		}, false},
		{"NameOwnerChanged from a peer, not the bus", &dbus.Signal{
			Sender: ":1.66",
			Name:   "org.freedesktop.DBus.NameOwnerChanged",
			Body:   []any{watcherName, "", ":1.66"},
		}, false},
	}
	for _, c := range cases {
		if got := watcherCameBack(c.sig); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// A foreign signal must not end the loop: the watcher can still come back
// after it, and the item has to register again then.
func TestFollowWatcherOutlivesForeignSignals(t *testing.T) {
	sc := make(chan *dbus.Signal, 4)
	quit := make(chan struct{})
	registered := make(chan struct{}, 4)
	done := make(chan struct{})
	go func() {
		followWatcher(sc, quit, func() { registered <- struct{}{} })
		close(done)
	}()

	sc <- &dbus.Signal{Name: "org.freedesktop.portal.Request.Response", Body: []any{uint32(1), map[string]dbus.Variant{}}}
	sc <- ownerChanged(watcherName, "", ":1.42")
	select {
	case <-registered:
	case <-time.After(2 * time.Second):
		t.Fatal("the watcher came back after a foreign signal and nothing re-registered")
	}

	close(quit)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("quit did not end the loop")
	}
}

func TestFollowWatcherEndsWhenTheConnectionCloses(t *testing.T) {
	sc := make(chan *dbus.Signal)
	done := make(chan struct{})
	go func() {
		followWatcher(sc, make(chan struct{}), func() {})
		close(done)
	}()
	close(sc)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a closed signal channel did not end the loop")
	}
}
