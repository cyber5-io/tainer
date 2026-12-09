package runtime

import (
	"os"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/network"
	"github.com/cyber5-io/tainer/pkg/tainer/router"
)

func TestDaemonArgsIncludesDNSPortAndMode(t *testing.T) {
	args := DaemonArgs("/tmp/cyberstack.sock", network.ModeCompatibility, 7753)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-socket /tmp/cyberstack.sock") {
		t.Errorf("missing socket flag: %s", joined)
	}
	if !strings.Contains(joined, "-dns-port 7753") {
		t.Errorf("missing dns-port flag: %s", joined)
	}
	if !strings.Contains(joined, "-network-mode external-gvproxy") {
		t.Errorf("missing network-mode flag: %s", joined)
	}
}

func TestDaemonArgsDefaultMode(t *testing.T) {
	args := DaemonArgs("/tmp/x.sock", network.ModePerformance, 7753)
	if !strings.Contains(strings.Join(args, " "), "vmnet-helper") {
		t.Errorf("performance mode should pass vmnet-helper: %v", args)
	}
}

func TestDaemonArgsPassesTainerMeAlias(t *testing.T) {
	args := DaemonArgs("/tmp/x.sock", network.ModeCompatibility, 7753)
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-dns-alias" && args[i+1] == "tainer.me="+router.WebContainerName {
			return
		}
	}
	t.Errorf("missing adjacent -dns-alias tainer.me=tainer-router-web pair: %v", args)
}

func TestLinuxUnitAliasMatchesDaemonArgs(t *testing.T) {
	b, err := os.ReadFile("../../../packaging/linux/cyberstack.service")
	if err != nil {
		t.Fatal(err)
	}
	want := "-dns-alias tainer.me=" + router.WebContainerName
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "ExecStart=") {
			if !strings.Contains(line, want) {
				t.Errorf("unit ExecStart lacks %q: %s", want, line)
			}
			return
		}
	}
	t.Fatal("no ExecStart line in cyberstack.service")
}
