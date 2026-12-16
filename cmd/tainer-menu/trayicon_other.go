//go:build !linux

package main

import "fyne.io/systray"

func setTrayIcon(icon trayIcon) { systray.SetIcon(icon[0]) }
