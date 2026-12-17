package main

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// GNOME finds a window's dock icon by matching the application id GTK
// gives the compositor to a desktop entry named after it. Every place that
// names the menu's identity has to agree, or the dock shows a stock icon.

const desktopEntry = "../../packaging/linux/" + applicationID + ".desktop"

func readDesktopEntry(t *testing.T) map[string]string {
	t.Helper()
	f, err := os.Open(desktopEntry)
	if err != nil {
		t.Fatalf("the desktop entry must be named after the application id: %v", err)
	}
	defer f.Close()
	keys := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		if k, v, ok := strings.Cut(s.Text(), "="); ok {
			keys[k] = v
		}
	}
	return keys
}

func TestDesktopEntryIsNamedAndMarkedForTheApplicationID(t *testing.T) {
	if applicationID != "io.cyber5.TainerMenu" {
		t.Fatalf("application id %q: changing it orphans installed desktop entries", applicationID)
	}
	keys := readDesktopEntry(t)
	want := map[string]string{
		"Name":           "tainer menu",
		"Exec":           "/opt/tainer/bin/tainer-menu",
		"Icon":           "tainer-menu",
		"StartupWMClass": applicationID,
	}
	for k, v := range want {
		if keys[k] != v {
			t.Errorf("%s=%q, want %q", k, keys[k], v)
		}
	}
	if _, err := os.Stat("../../packaging/linux/tainer-menu.desktop"); err == nil {
		t.Error("the old tainer-menu.desktop is still shipped; GNOME can't match it to the window")
	}
}

func TestThePackageInstallsTheEntryAndItsIcon(t *testing.T) {
	b, err := os.ReadFile("../../packaging/linux/nfpm-menu.yaml.in")
	if err != nil {
		t.Fatal(err)
	}
	overlay := string(b)
	for _, want := range []string{
		"src: packaging/linux/" + applicationID + ".desktop",
		"dst: /usr/share/applications/" + applicationID + ".desktop",
		"dst: /etc/xdg/autostart/" + applicationID + ".desktop",
		"dst: /usr/share/icons/hicolor/256x256/apps/" + readDesktopEntry(t)["Icon"] + ".png",
	} {
		if !strings.Contains(overlay, want) {
			t.Errorf("nfpm-menu.yaml.in lacks %q", want)
		}
	}
	if strings.Contains(overlay, "tainer-menu.desktop") {
		t.Error("nfpm-menu.yaml.in still installs tainer-menu.desktop")
	}
}

// doctor checks the autostart entry by path; it must look for the one the
// package installs.
func TestDoctorLooksForTheInstalledAutostartEntry(t *testing.T) {
	b, err := os.ReadFile("../../pkg/tainer/doctor/loginitem_menu.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"/etc/xdg/autostart/`+applicationID+`.desktop"`) {
		t.Error("doctor's linuxMenuAutostart does not name the installed autostart entry")
	}
}
