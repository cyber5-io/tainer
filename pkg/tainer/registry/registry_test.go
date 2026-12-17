package registry

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func setupTestRegistry(t *testing.T) string {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	os.MkdirAll(filepath.Join(dir, "tainer"), 0755)
	return dir
}

func TestAddAndGet(t *testing.T) {
	setupTestRegistry(t)
	err := Add("my-client", "/tmp/projects/my-client", "wordpress", "my-client.tainer.me")
	if err != nil {
		t.Fatalf("Add() error: %v", err)
	}
	p, ok := Get("my-client")
	if !ok {
		t.Fatal("Get() returned false for registered project")
	}
	if p.Path != "/tmp/projects/my-client" {
		t.Errorf("Path = %q, want %q", p.Path, "/tmp/projects/my-client")
	}
	if p.Type != "wordpress" {
		t.Errorf("Type = %q, want %q", p.Type, "wordpress")
	}
	if p.Domain != "my-client.tainer.me" {
		t.Errorf("Domain = %q, want %q", p.Domain, "my-client.tainer.me")
	}
}

func TestGetNotFound(t *testing.T) {
	setupTestRegistry(t)
	_, ok := Get("nonexistent")
	if ok {
		t.Error("Get() should return false for unregistered project")
	}
}

func TestAddDuplicateName(t *testing.T) {
	setupTestRegistry(t)
	// Materialise a real tainer.yaml at path a so the existing entry
	// counts as live — otherwise Add reclaims a stale slot. See
	// TestAddReclaimsStaleEntry for the reclamation case.
	liveA := t.TempDir()
	if err := os.WriteFile(filepath.Join(liveA, "tainer.yaml"), []byte("version: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	Add("my-client", liveA, "wordpress", "a.tainer.me")
	err := Add("my-client", "/tmp/b", "wordpress", "b.tainer.me")
	if err == nil {
		t.Fatal("Add() should error on duplicate name from different live path")
	}
}

// TestAddReclaimsStaleEntry verifies that when the existing entry's path
// no longer holds a manifest (deleted dir, gone tmpfs, etc.), Add silently
// reclaims the slot instead of rejecting the new registration.
func TestAddReclaimsStaleEntry(t *testing.T) {
	setupTestRegistry(t)
	// Old path has no tainer.yaml — counts as stale.
	if err := Add("my-client", "/tmp/does-not-exist", "wordpress", "a.tainer.me"); err != nil {
		t.Fatal(err)
	}
	if err := Add("my-client", "/tmp/new-path", "wordpress", "b.tainer.me"); err != nil {
		t.Fatalf("Add() should reclaim stale entry, got error: %v", err)
	}
	p, _ := Get("my-client")
	if p.Path != "/tmp/new-path" {
		t.Errorf("Path = %q, want %q after reclaim", p.Path, "/tmp/new-path")
	}
}

func TestAddSamePathUpdates(t *testing.T) {
	setupTestRegistry(t)
	Add("my-client", "/tmp/a", "wordpress", "old.tainer.me")
	err := Add("my-client", "/tmp/a", "wordpress", "new.tainer.me")
	if err != nil {
		t.Fatalf("Add() same path should update, got error: %v", err)
	}
	p, _ := Get("my-client")
	if p.Domain != "new.tainer.me" {
		t.Errorf("Domain = %q, want %q after update", p.Domain, "new.tainer.me")
	}
}

func TestRemove(t *testing.T) {
	setupTestRegistry(t)
	Add("my-client", "/tmp/a", "wordpress", "a.tainer.me")
	Remove("my-client")
	_, ok := Get("my-client")
	if ok {
		t.Error("Get() should return false after Remove()")
	}
}

func TestAll(t *testing.T) {
	setupTestRegistry(t)
	Add("a", "/tmp/a", "wordpress", "a.tainer.me")
	Add("b", "/tmp/b", "nodejs", "b.tainer.me")
	all := All()
	if len(all) != 2 {
		t.Errorf("All() returned %d projects, want 2", len(all))
	}
}

func TestSelfHeal(t *testing.T) {
	setupTestRegistry(t)
	Add("stale", "/tmp/nonexistent-path-xyz", "wordpress", "stale.tainer.me")
	pruned := SelfHeal()
	if len(pruned) != 1 {
		t.Errorf("SelfHeal() pruned %d, want 1", len(pruned))
	}
	_, ok := Get("stale")
	if ok {
		t.Error("stale project should be pruned after SelfHeal()")
	}
}

func TestPersistence(t *testing.T) {
	setupTestRegistry(t)
	Add("persistent", "/tmp/p", "nodejs", "p.tainer.me")

	p, ok := Get("persistent")
	if !ok {
		t.Fatal("project should survive reload from disk")
	}
	if p.Path != "/tmp/p" {
		t.Errorf("Path = %q after reload, want %q", p.Path, "/tmp/p")
	}
}

func TestPutReplacesEntryVerbatim(t *testing.T) {
	setupTestRegistry(t)
	live := t.TempDir()
	os.WriteFile(filepath.Join(live, "tainer.yaml"), []byte("x"), 0644)
	if err := Add("control", live, "nodejs", "my.tainer.me"); err != nil {
		t.Fatal(err)
	}
	want := Project{Path: "/new/home", Type: "nodejs", Domain: "my.tainer.me", Created: "2026-01-01T00:00:00Z", ImageVersion: "1.2.0"}
	if err := Put("control", want); err != nil {
		t.Fatalf("Put: %v", err)
	}

	if got, _ := Get("control"); got != want {
		t.Errorf("Get after Put = %+v, want %+v", got, want)
	}
}

// TestHelperRegistryWriter is not a test: it is the body of a separate tainer
// process for TestConcurrentProcessesKeepEveryEntry.
func TestHelperRegistryWriter(t *testing.T) {
	prefix := os.Getenv("TAINER_TEST_REGISTRY_WRITER")
	if prefix == "" {
		t.Skip("helper process only")
	}
	for i := 0; i < 15; i++ {
		if err := Put(fmt.Sprintf("%s-%d", prefix, i), Project{Path: "/p/" + prefix}); err != nil {
			t.Fatal(err)
		}
	}
}

// Several tainer processes (a command and the detached control child) write
// the registry at once: no process may wipe another's entries.
func TestConcurrentProcessesKeepEveryEntry(t *testing.T) {
	dir := setupTestRegistry(t)
	const procs = 6
	var cmds []*exec.Cmd
	for p := 0; p < procs; p++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperRegistryWriter$")
		cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+dir, fmt.Sprintf("TAINER_TEST_REGISTRY_WRITER=w%d", p))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	for _, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatalf("writer: %v", err)
		}
	}
	if got := len(All()); got != procs*15 {
		t.Fatalf("registry has %d entries after concurrent writers, want %d", got, procs*15)
	}
}

// Another process's write is seen by this one, not shadowed by a cache.
func TestReadsSeeOtherProcessesWrites(t *testing.T) {
	dir := setupTestRegistry(t)
	if err := Put("mine", Project{Path: "/a"}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperRegistryWriter$")
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+dir, "TAINER_TEST_REGISTRY_WRITER=other")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("writer: %v\n%s", err, out)
	}
	if _, ok := Get("other-0"); !ok {
		t.Fatal("this process doesn't see the other process's entry")
	}
	if err := Put("mine-2", Project{Path: "/b"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := Get("other-14"); !ok {
		t.Fatal("this process's write wiped the other process's entries")
	}
}

func TestCreatedFilesRoundTrip(t *testing.T) {
	setupTestRegistry(t)
	if err := Add("my-client", "/tmp/projects/my-client", "wordpress", "my-client.tainer.me"); err != nil {
		t.Fatal(err)
	}

	p, _ := Get("my-client")
	if p.CreatedFiles != nil {
		t.Fatalf("CreatedFiles = %v, want nil for a pod with no record", *p.CreatedFiles)
	}

	want := []string{"app/", "data/", ".env", "app/package.json"}
	if err := SetCreatedFiles("my-client", want); err != nil {
		t.Fatalf("SetCreatedFiles() error: %v", err)
	}
	p, _ = Get("my-client")
	if p.CreatedFiles == nil {
		t.Fatal("CreatedFiles = nil after SetCreatedFiles")
	}
	if len(*p.CreatedFiles) != len(want) {
		t.Fatalf("CreatedFiles = %v, want %v", *p.CreatedFiles, want)
	}
	for i := range want {
		if (*p.CreatedFiles)[i] != want[i] {
			t.Errorf("CreatedFiles[%d] = %q, want %q", i, (*p.CreatedFiles)[i], want[i])
		}
	}

	if err := SetCreatedFiles("my-client", []string{}); err != nil {
		t.Fatalf("SetCreatedFiles(empty) error: %v", err)
	}
	p, _ = Get("my-client")
	if p.CreatedFiles == nil {
		t.Fatal("empty record came back nil; it must stay non-nil")
	}
	if len(*p.CreatedFiles) != 0 {
		t.Errorf("CreatedFiles = %v, want empty", *p.CreatedFiles)
	}
}

func TestSetCreatedFilesUnknownName(t *testing.T) {
	setupTestRegistry(t)
	if err := SetCreatedFiles("nobody", []string{"app/"}); err == nil {
		t.Fatal("SetCreatedFiles() should error for an unregistered name")
	}
}

func TestAddPreservesProvenanceAndMetadata(t *testing.T) {
	setupTestRegistry(t)
	if err := Add("my-client", "/tmp/projects/my-client", "wordpress", "my-client.tainer.me"); err != nil {
		t.Fatal(err)
	}
	if err := SetCreatedFiles("my-client", []string{"app/", ".env"}); err != nil {
		t.Fatal(err)
	}
	before, _ := Get("my-client")
	if err := Put("my-client", Project{
		Path: before.Path, Type: before.Type, Domain: before.Domain,
		Created: before.Created, ImageVersion: "1.2.3", CreatedFiles: before.CreatedFiles,
	}); err != nil {
		t.Fatal(err)
	}

	if err := Add("my-client", "/tmp/projects/my-client", "wordpress", "my-client.tainer.me"); err != nil {
		t.Fatalf("re-Add() error: %v", err)
	}
	p, _ := Get("my-client")
	if p.Created != before.Created {
		t.Errorf("Created = %q, want %q preserved", p.Created, before.Created)
	}
	if p.ImageVersion != "1.2.3" {
		t.Errorf("ImageVersion = %q, want %q preserved", p.ImageVersion, "1.2.3")
	}
	if p.CreatedFiles == nil || len(*p.CreatedFiles) != 2 || (*p.CreatedFiles)[0] != "app/" {
		t.Errorf("CreatedFiles = %v, want [app/ .env] preserved", p.CreatedFiles)
	}
}

func TestSetCreatedFilesNilIsEmptyRecord(t *testing.T) {
	setupTestRegistry(t)
	if err := Add("my-client", "/tmp/projects/my-client", "wordpress", "my-client.tainer.me"); err != nil {
		t.Fatal(err)
	}
	var none []string
	if err := SetCreatedFiles("my-client", none); err != nil {
		t.Fatalf("SetCreatedFiles(nil) error: %v", err)
	}
	p, _ := Get("my-client")
	if p.CreatedFiles == nil {
		t.Fatal("nil slice lost the record: CreatedFiles = nil after SetCreatedFiles(nil)")
	}
	if len(*p.CreatedFiles) != 0 {
		t.Errorf("CreatedFiles = %v, want empty", *p.CreatedFiles)
	}
}
