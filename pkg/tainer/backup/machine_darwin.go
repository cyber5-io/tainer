package backup

import (
	"fmt"
	"os/exec"
)

// MachineHash returns a stable, non-reversible identifier for this Mac: the
// sha256 hex of its IOPlatformUUID.
func MachineHash() (string, error) {
	out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return "", fmt.Errorf("read hardware identifier: %w", err)
	}
	uuid, err := parsePlatformUUID(string(out))
	if err != nil {
		return "", err
	}
	return hashMachineID(uuid), nil
}
