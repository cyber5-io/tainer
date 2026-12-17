package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestQuietGLibDropsOnlyGLibChatter(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(quietGLib{Handler: slog.NewTextHandler(&buf, nil)})
	log.Info("Vulkan: Loader Message", "priority", "6", "glib_domain", "Gdk")
	log.Debug("debug noise", "priority", "7")
	log.Info("a GLib message", "priority", "5")
	log.Warn("a GLib warning", "priority", "4")
	log.Info("systray error: failed to connect to DBus")
	out := buf.String()
	if strings.Contains(out, "Vulkan") || strings.Contains(out, "debug noise") {
		t.Errorf("chatter got through:\n%s", out)
	}
	for _, want := range []string{"a GLib message", "a GLib warning", "systray error"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q was dropped:\n%s", want, out)
		}
	}
}

func TestQuietGLibVerboseKeepsEverything(t *testing.T) {
	var buf bytes.Buffer
	slog.New(quietGLib{Handler: slog.NewTextHandler(&buf, nil), verbose: true}).Info("Vulkan", "priority", "6")
	if !strings.Contains(buf.String(), "Vulkan") {
		t.Error("G_MESSAGES_DEBUG must show the chatter")
	}
}
