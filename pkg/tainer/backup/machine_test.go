package backup

import (
	"regexp"
	"runtime"
	"testing"
)

const ioregFixture = `+-o J314sAP  <class IOPlatformExpertDevice, id 0x100000254, registered, matched, active, busy 0 (45 ms), retain 40>
    {
      "IOPlatformUUID" = "34FA701D-25C6-501F-AF57-8170A61EEB6D"
      "IOPlatformSerialNumber" = "XXXXXXXXXX"
      "model" = <"Mac15,12">
    }
`

func TestParsePlatformUUID(t *testing.T) {
	got, err := parsePlatformUUID(ioregFixture)
	if err != nil {
		t.Fatal(err)
	}
	if want := "34FA701D-25C6-501F-AF57-8170A61EEB6D"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParsePlatformUUIDMissing(t *testing.T) {
	if _, err := parsePlatformUUID(`"IOPlatformSerialNumber" = "XXXXXXXXXX"`); err == nil {
		t.Fatal("expected error when IOPlatformUUID is absent")
	}
	if _, err := parsePlatformUUID(""); err == nil {
		t.Fatal("expected error on empty output")
	}
}

func TestMachineHashIsHex64(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("machine identity is darwin-only")
	}
	h, err := MachineHash()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h) {
		t.Fatalf("MachineHash() = %q, want 64 lowercase hex chars", h)
	}
}
