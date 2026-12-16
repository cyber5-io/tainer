//go:build linux

package main

import "fyne.io/systray"

// setTrayIcon publishes every size, so the host never scales a lone bitmap.
func setTrayIcon(icon trayIcon) { systray.SetIconSizes(icon...) }
