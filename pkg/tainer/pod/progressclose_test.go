package pod

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"testing"
)

// progressEvent mirrors the document progress.Reporter posts.
type progressEvent struct {
	Op      string `json:"op"`
	Pod     string `json:"pod"`
	Step    string `json:"step"`
	Message string `json:"message"`
	Done    bool   `json:"done"`
}

// fakeDaemon is a Unix-socket HTTP server that records progress posts and
// refuses every engine call, so the operation under test fails mid-way.
// It returns a getter for the recorded events.
func fakeDaemon(t *testing.T) func() []progressEvent {
	t.Helper()
	dir, err := os.MkdirTemp("", "tnr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	var mu sync.Mutex
	var events []progressEvent
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cyberstack/progress" {
			var e progressEvent
			if json.NewDecoder(r.Body).Decode(&e) == nil {
				mu.Lock()
				events = append(events, e)
				mu.Unlock()
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, "the engine is unwell", http.StatusInternalServerError)
	})}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	t.Setenv("DOCKER_HOST", "unix://"+sock)
	return func() []progressEvent {
		mu.Lock()
		defer mu.Unlock()
		return append([]progressEvent{}, events...)
	}
}

func assertOpensAndCloses(t *testing.T, events []progressEvent, op string) {
	t.Helper()
	if len(events) < 2 {
		t.Fatalf("got %d progress events, want an opening and a closing one: %+v", len(events), events)
	}
	for _, e := range events {
		if e.Op != op {
			t.Errorf("event op = %q, want %q", e.Op, op)
		}
	}
	if events[0].Done {
		t.Errorf("first event already done: %+v", events[0])
	}
	if last := events[len(events)-1]; !last.Done {
		t.Errorf("last event never closed: %+v", last)
	}
}

// A failed export must close its progress event, or the dashboard's bar
// runs forever.
func TestDBExportClosesItsProgressWhenTheDumpFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	events := fakeDaemon(t)
	eng, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tainer.yaml"), []byte(strings.ReplaceAll(delManifestDB, "%s", "demo")), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.LoadFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "demo.sql")
	if err := DBExport(context.Background(), eng, "demo", m, out); err == nil {
		t.Fatal("DBExport succeeded against a broken engine")
	}
	assertOpensAndCloses(t, events(), "db-export")
}

// A start that stops short must close its progress event too, and it must
// have opened one before the first slow step, so the dashboard shows life
// from the first moment.
func TestStartClosesItsProgressWhenItStopsShort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	events := fakeDaemon(t)
	eng, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tainer.yaml"), []byte(strings.ReplaceAll(delManifestDB, "%s", "demo")), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Start(context.Background(), eng, StartOptions{
		ManifestPath: filepath.Join(dir, "tainer.yaml"),
		ProjectDir:   dir,
	}); err == nil {
		t.Fatal("Start succeeded against a broken engine")
	}
	assertOpensAndCloses(t, events(), "start")
}
