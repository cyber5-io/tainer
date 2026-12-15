package doctor

import (
	"os"
	"path/filepath"
	"testing"
)

// A registered project whose folder no longer holds a tainer.yaml gets a
// warn naming the folder and the command that clears the registration.
func TestStaleRegistrations(t *testing.T) {
	ok := t.TempDir()
	if err := os.WriteFile(filepath.Join(ok, "tainer.yaml"), []byte("project:\n  name: fine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "went-away") // never created

	d := &run{opts: Options{ProjectPaths: map[string]string{"fine": ok, "stale": gone}}}
	d.checkStaleRegistrations()

	if len(d.report.Results) != 1 {
		t.Fatalf("results = %+v, want exactly one warn", d.report.Results)
	}
	r := d.report.Results[0]
	if r.Name != "pod stale" || r.Status != StatusWarn {
		t.Fatalf("result = %+v", r)
	}
	wantDetail := "its folder is gone (no tainer.yaml at " + filepath.Join(gone, "tainer.yaml") + ")"
	if r.Detail != wantDetail {
		t.Fatalf("detail = %q, want %q", r.Detail, wantDetail)
	}
	if r.Hint != "`tainer destroy stale` clears the leftover registration" {
		t.Fatalf("hint = %q", r.Hint)
	}
}

func TestStaleRegistrationsNoProjects(t *testing.T) {
	d := &run{}
	d.checkStaleRegistrations()
	if len(d.report.Results) != 0 {
		t.Fatalf("results = %+v, want none", d.report.Results)
	}
}
