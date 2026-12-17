//go:build !linux

package menulaunch

import "io"

// MaybeStart does nothing off Linux: the Mac's menu is its own app.
func MaybeStart(io.Writer) {}
