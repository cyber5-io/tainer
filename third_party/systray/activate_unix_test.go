//go:build linux

package systray

import (
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

func TestActivateInvokesTappedHandler(t *testing.T) {
	defer func() { tappedLeft = nil }()
	item := &leftRightNotifierItem{}

	if err := item.Activate(0, 0); err == nil {
		t.Fatal("Activate without a handler should return an error")
	}

	called := 0
	SetOnTapped(func() { called++ })
	if err := item.Activate(0, 0); err != nil {
		t.Fatalf("Activate with a handler returned %v", err)
	}
	if called != 1 {
		t.Fatalf("handler called %d times, want 1", called)
	}
}

func TestProvideXdgActivationTokenReachesTheApp(t *testing.T) {
	defer func() { activationToken = nil }()
	item := &leftRightNotifierItem{}
	if err := item.ProvideXdgActivationToken("lost"); err != nil {
		t.Fatalf("a token with no handler must still be accepted, got %v", err)
	}
	var got []string
	SetOnActivationToken(func(tok string) { got = append(got, tok) })
	if err := item.ProvideXdgActivationToken("tok-1"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "tok-1" {
		t.Fatalf("handler got %v", got)
	}
}

func TestItemIsMenuFalseOnlyWhenHandlerSet(t *testing.T) {
	defer func() { tappedLeft = nil }()
	isMenu := func() bool {
		spec := (&tray{}).createPropSpec()
		return spec["org.kde.StatusNotifierItem"]["ItemIsMenu"].Value.(bool)
	}

	if !isMenu() {
		t.Fatal("ItemIsMenu should be true with no handler")
	}
	SetOnTapped(func() {})
	if isMenu() {
		t.Fatal("ItemIsMenu should be false once a handler is set")
	}
}

// The app sets its click handler once the item may already be on the bus;
// the live property has to follow, or hosts keep treating the icon as a
// menu and never call Activate.
func TestItemIsMenuFollowsAHandlerSetAfterStart(t *testing.T) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Skip("no session bus:", err)
	}
	defer conn.Close()
	props, err := prop.Export(conn, "/StatusNotifierItemTest", (&tray{}).createPropSpec())
	if err != nil {
		t.Fatal(err)
	}
	instance.lock.Lock()
	instance.props = props
	instance.lock.Unlock()
	defer func() {
		tappedLeft = nil
		instance.lock.Lock()
		instance.props = nil
		instance.lock.Unlock()
	}()

	isMenu := func() bool { return props.GetMust("org.kde.StatusNotifierItem", "ItemIsMenu").(bool) }
	if !isMenu() {
		t.Fatal("ItemIsMenu should start true with no handler")
	}
	SetOnTapped(func() {})
	if isMenu() {
		t.Fatal("ItemIsMenu still true after a handler was set on the live item")
	}
}
