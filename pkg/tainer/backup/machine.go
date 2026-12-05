package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
)

// platformUUIDRe matches the IOPlatformUUID line in `ioreg` output.
var platformUUIDRe = regexp.MustCompile(`"IOPlatformUUID"\s*=\s*"([^"]+)"`)

// parsePlatformUUID extracts the hardware UUID from `ioreg -rd1 -c
// IOPlatformExpertDevice` output.
func parsePlatformUUID(ioregOut string) (string, error) {
	m := platformUUIDRe.FindStringSubmatch(ioregOut)
	if m == nil {
		return "", errors.New("hardware identifier not found")
	}
	uuid := strings.TrimSpace(m[1])
	if uuid == "" {
		return "", errors.New("hardware identifier is empty")
	}
	return uuid, nil
}

// hashMachineID returns the sha256 hex digest of a raw machine identifier.
// Only the digest leaves the machine; the raw UUID is never stored or sent.
func hashMachineID(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
