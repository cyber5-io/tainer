package doctor

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
)

// edgeFixture serves "443" and "80" from local listeners: 443 is a plain
// accept-and-hold socket (the TLS leg is dial-only), 80 is either a real
// HTTP server or a wedge that accepts and slams the connection shut —
// the boot failure doctor must see through a successful TCP dial.
type edgeFixture struct {
	t      *testing.T
	l443   net.Listener
	http80 *httptest.Server
	wedge  net.Listener
	healed atomic.Bool
}

func newEdgeFixture(t *testing.T) *edgeFixture {
	t.Helper()
	f := &edgeFixture{t: t}
	var err error
	if f.l443, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.l443.Close() })
	go func() {
		for {
			c, err := f.l443.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); buf := make([]byte, 1); c.Read(buf) }()
		}
	}()
	f.http80 = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(f.http80.Close)
	if f.wedge, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.wedge.Close() })
	go func() {
		for {
			c, err := f.wedge.Accept()
			if err != nil {
				return
			}
			c.Close() // accepts the dial, serves nothing
		}
	}()
	return f
}

// install points edgeDial at the fixture. Until healed, "80" goes to the
// wedge; after heal() it goes to the real HTTP server.
func (f *edgeFixture) install() {
	orig := edgeDial
	f.t.Cleanup(func() { edgeDial = orig })
	edgeDial = func(port string) (net.Conn, error) {
		switch port {
		case "443":
			return net.Dial("tcp", f.l443.Addr().String())
		case "80":
			if f.healed.Load() {
				return net.Dial("tcp", strings.TrimPrefix(f.http80.URL, "http://"))
			}
			return net.Dial("tcp", f.wedge.Addr().String())
		}
		return nil, fmt.Errorf("unexpected port %s", port)
	}
}

func TestProbeEdgeHealthy(t *testing.T) {
	f := newEdgeFixture(t)
	f.healed.Store(true)
	f.install()
	dead, wedged := probeEdge()
	if len(dead) != 0 || wedged {
		t.Fatalf("dead=%v wedged=%v, want clean", dead, wedged)
	}
}

func TestProbeEdgeSeesThroughAnAcceptingButDeadPort(t *testing.T) {
	f := newEdgeFixture(t)
	f.install()
	dead, wedged := probeEdge()
	if len(dead) != 0 {
		t.Fatalf("dead=%v, want none (everything accepts)", dead)
	}
	if !wedged {
		t.Fatal("a port that accepts and serves nothing must read as wedged")
	}
}

func TestProbeEdgeDeadPorts(t *testing.T) {
	orig := edgeDial
	t.Cleanup(func() { edgeDial = orig })
	edgeDial = func(port string) (net.Conn, error) { return nil, fmt.Errorf("refused") }
	dead, wedged := probeEdge()
	if len(dead) != 2 || wedged {
		t.Fatalf("dead=%v wedged=%v, want both ports dead", dead, wedged)
	}
}

// With --fix, a wedged edge gets the router's web container bounced and
// the probe re-run; without it, an honest failure with the fix hint.
func TestCheckEdgeWedgeFixBouncesTheRouter(t *testing.T) {
	f := newEdgeFixture(t)
	f.install()
	var calls []string
	eng := newDoctorFakeEngine(t, func(method, path string) int {
		if method == "POST" && strings.HasSuffix(path, "/containers/tainer-router-web/stop") {
			calls = append(calls, "stop")
			return 204
		}
		if method == "POST" && strings.HasSuffix(path, "/containers/tainer-router-web/start") {
			calls = append(calls, "start")
			f.healed.Store(true)
			return 204
		}
		return 404
	})

	d := &run{opts: Options{Fix: true}}
	d.checkEdge(context.Background(), eng)
	res := d.report.Results[len(d.report.Results)-1]
	if res.Status != StatusOK || !res.Fixed || !strings.Contains(res.Detail, "restarted") {
		t.Fatalf("result = %+v, want a fixed OK", res)
	}
	if len(calls) != 2 || calls[0] != "stop" || calls[1] != "start" {
		t.Fatalf("calls = %v, want stop then start", calls)
	}
	if !d.edgeUp || !d.fixedInfra {
		t.Fatalf("edgeUp=%v fixedInfra=%v, want both true", d.edgeUp, d.fixedInfra)
	}

	d2 := &run{opts: Options{}}
	f.healed.Store(false)
	d2.checkEdge(context.Background(), eng)
	res = d2.report.Results[len(d2.report.Results)-1]
	if res.Status != StatusFail || !strings.Contains(res.Detail, "serves nothing") ||
		!strings.Contains(res.Hint, "--fix") {
		t.Fatalf("result = %+v, want an honest wedge failure", res)
	}
}

// newDoctorFakeEngine serves a docker-compat API from a unix socket; status
// comes from route, body is empty JSON.
func newDoctorFakeEngine(t *testing.T, route func(method, path string) int) *engine.Client {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "eng")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "e.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := route(r.Method, r.URL.Path)
		if code == 204 {
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte("{}"))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	t.Setenv("DOCKER_HOST", "unix://"+sock)
	eng, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return eng
}
