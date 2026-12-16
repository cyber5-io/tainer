//go:build linux

package systray

import "testing"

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
