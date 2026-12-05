//go:build !darwin

package backup

import "errors"

// MachineHash is not yet implemented outside macOS.
func MachineHash() (string, error) {
	return "", errors.New("settings backup is not supported on this platform yet")
}
