//go:build linux

package menulaunch

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// MaybeStart starts the menu on the CLI's first run in a desktop session
// and says so on w. It is a courtesy, never a step: it doesn't wait for the
// menu and nothing it hits fails the command. Once the menu has run, the
// whole cost is one stat.
func MaybeStart(w io.Writer) {
	in := Inputs{Graphical: Graphical(os.Getenv), Root: os.Geteuid() == 0}
	if !in.Graphical || in.Root {
		return
	}
	if _, err := os.Stat(UserStampPath()); err == nil {
		return
	}
	_, err := os.Stat(MenuBinary)
	in.BinaryExists = err == nil
	in.Running = menuRunning
	if fire, _ := Decide(in); !fire {
		return
	}
	if start(MenuBinary) != nil {
		return
	}
	fmt.Fprintln(w, JoinedLine)
}

// menuRunning asks the session bus whether a menu holds its name.
func menuRunning() (bool, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false, err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var has bool
	err = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, MenuBusName).Store(&has)
	return has, err
}

// start runs the menu in a session of its own, detached from the CLI:
// no shared pipes, nothing waited for.
func start(bin string) error {
	cmd := exec.Command(bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
