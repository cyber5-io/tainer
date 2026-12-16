package main

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

// The menu runs once per session. The deb starts it at sign-in and also
// lists it in the app grid, where opening it again is the obvious way to
// "open tainer"; that second launch asks the running copy to show its
// popup and leaves, instead of putting a second icon in the tray.

const (
	instanceName  = "io.cyber5.TainerMenu"
	instancePath  = dbus.ObjectPath("/io/cyber5/TainerMenu")
	instanceIface = "io.cyber5.TainerMenu"
)

// instanceBus is the slice of the session bus the guard needs.
type instanceBus interface {
	// claim takes the well-known name; false when another copy holds it.
	claim() (bool, error)
	// askOwnerToOpen asks the copy holding the name to open its popup.
	askOwnerToOpen() error
}

// firstInstance reports whether this launch should run. Without a bus to
// ask there is no way to tell, and running beats refusing to start.
func firstInstance(b instanceBus) bool {
	owned, err := b.claim()
	if err != nil {
		return true
	}
	if owned {
		return true
	}
	_ = b.askOwnerToOpen()
	return false
}

// openRequests carries a tray click or a later launch's ask to the running
// menu; asks that arrive before the last was served fold into it.
var openRequests = make(chan struct{}, 1)

func requestOpen() {
	select {
	case openRequests <- struct{}{}:
	default:
	}
}

// sessionInstance claims the name on a connection of its own, kept open
// for the life of the process: closing it would give the name up.
type sessionInstance struct{ conn *dbus.Conn }

// instanceObject is what a later launch calls.
type instanceObject struct{}

func (instanceObject) Open() *dbus.Error {
	requestOpen()
	return nil
}

func (s *sessionInstance) claim() (bool, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false, err
	}
	// Exported before the name is taken, so whoever sees us as the owner
	// always finds Open there.
	if err := conn.Export(instanceObject{}, instancePath, instanceIface); err != nil {
		conn.Close()
		return false, err
	}
	reply, err := conn.RequestName(instanceName, dbus.NameFlagDoNotQueue)
	if err != nil {
		conn.Close()
		return false, err
	}
	s.conn = conn
	return reply == dbus.RequestNameReplyPrimaryOwner || reply == dbus.RequestNameReplyAlreadyOwner, nil
}

func (s *sessionInstance) askOwnerToOpen() error {
	defer s.conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.conn.Object(instanceName, instancePath).CallWithContext(ctx, instanceIface+".Open", 0).Err
}

// instance holds the running copy's claim for the life of the process.
var instance = &sessionInstance{}
