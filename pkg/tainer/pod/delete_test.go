package pod

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/controldev"
	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/registry"
)

const (
	delManifestNoDB = "version: 2\nproject:\n  name: %s\n  type: nodejs\n  domain: %s.tainer.me\nruntime:\n  node: \"22\"\n  database: none\n"
	delManifestDB   = "version: 2\nproject:\n  name: %s\n  type: wordpress\n  domain: %s.tainer.me\nruntime:\n  php: \"8.3\"\n  database: mariadb\n"
)

// delFixture is one registered pod in a temp project folder with a temp
// home: every path Delete may touch lives under t.TempDir().
type delFixture struct {
	name string
	dir  string
}

// newDelFixture isolates HOME and XDG_CONFIG_HOME, writes the project tree
// (dirs end in "/"), registers the pod with the given provenance record and
// seeds every home-side artifact: slots entry, backups dir, sshpiper dir,
// secrets file and a control-dev approval.
func newDelFixture(t *testing.T, manifestTmpl string, tree []string, created *[]string) delFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	name := "demo"
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "demo-project")
	mustMkdir(t, dir)
	if manifestTmpl != "" {
		mustWrite(t, filepath.Join(dir, "tainer.yaml"), strings.ReplaceAll(manifestTmpl, "%s", name))
	}
	for _, p := range tree {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if strings.HasSuffix(p, "/") {
			mustMkdir(t, full)
			mustWrite(t, filepath.Join(full, "keep.txt"), "x")
			continue
		}
		mustMkdir(t, filepath.Dir(full))
		body := "x"
		if strings.HasSuffix(p, ".yaml") {
			body = "{}\n"
		}
		mustWrite(t, full, body)
	}
	if err := registry.Add(name, dir, "nodejs", name+".tainer.me"); err != nil {
		t.Fatal(err)
	}
	if created != nil {
		if err := registry.SetCreatedFiles(name, *created); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := AllocatePodID(name); err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, config.BackupProjectDir(name))
	mustWrite(t, filepath.Join(config.BackupProjectDir(name), "tainer.yaml"), "x")
	mustMkdir(t, filepath.Join(config.SSHPiperDir(), name))
	mustWrite(t, filepath.Join(config.SSHPiperDir(), name, "sshpiper_upstream"), "x")
	mustMkdir(t, filepath.Dir(SecretsPath(name)))
	mustWrite(t, SecretsPath(name), "DB_PASSWORD=x\n")
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	return delFixture{name: name, dir: dir}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func (f delFixture) p(rel string) string { return filepath.Join(f.dir, filepath.FromSlash(rel)) }

func itemFor(items []DeleteItem, path string) (DeleteItem, bool) {
	for _, it := range items {
		if it.Path == path {
			return it, true
		}
	}
	return DeleteItem{}, false
}

func paths(items []DeleteItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Path)
	}
	sort.Strings(out)
	return out
}

func assertForgotten(t *testing.T, name, dir string) {
	t.Helper()
	if _, ok := registry.Get(name); ok {
		t.Error("registry entry survived")
	}
	if id, _ := LookupPodID(name); id != 0 {
		t.Errorf("slot survived: %d", id)
	}
	if exists(config.BackupProjectDir(name)) {
		t.Error("backups dir survived")
	}
	if exists(filepath.Join(config.SSHPiperDir(), name)) {
		t.Error("sshpiper dir survived")
	}
	if controldev.Approved(dir) {
		t.Error("control-dev approval survived")
	}
	if !exists(config.BackupsDir()) {
		t.Error("the backups root must never go")
	}
	if !exists(config.SSHPiperDir()) {
		t.Error("the sshpiper root must never go")
	}
	if !exists(dir) {
		t.Fatal("the project folder itself was removed")
	}
}

var scaffolding = []string{"tainer.yaml.v1.bak", ".tainer.local.yaml", ".tainer-authorized_keys", ".tainer.local.staging"}

func fullTree() []string {
	return append([]string{"app/", "data/", "db/", ".env", ".git/", "notes.txt", "stray/"}, scaffolding...)
}

func TestForgetLeavesProjectFiles(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", ".env"}
	f := newDelFixture(t, delManifestNoDB, fullTree(), &created)
	mustWrite(t, f.p(".gitignore"), "# tainer per-machine overlay\n.tainer.local.yaml\n")

	rep, err := Delete(context.Background(), nil, f.name, TierForget)
	if err != nil {
		t.Fatal(err)
	}
	assertForgotten(t, f.name, f.dir)
	for _, rel := range append(fullTree(), "tainer.yaml", ".gitignore") {
		if !exists(f.p(rel)) {
			t.Errorf("tier 1 touched %s", rel)
		}
	}
	if b, _ := os.ReadFile(f.p(".gitignore")); !strings.Contains(string(b), ".tainer.local.yaml") {
		t.Error("tier 1 edited .gitignore")
	}
	if !exists(SecretsPath(f.name)) {
		t.Error("tier 1 removed the secrets file")
	}
	for _, it := range rep.Removed {
		if strings.HasPrefix(it.Path, f.dir) {
			t.Errorf("tier 1 reports removing %s inside the project", it.Path)
		}
	}
	if len(rep.Warnings) == 0 {
		t.Error("a nil engine must leave a warning that containers weren't removed")
	}
}

func TestCleanKeepsDataAndExport(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestNoDB, append(fullTree(), "app/.env"), &created)

	rep, err := Delete(context.Background(), nil, f.name, TierClean)
	if err != nil {
		t.Fatal(err)
	}
	assertForgotten(t, f.name, f.dir)
	for _, rel := range append([]string{"tainer.yaml", "app", "db", ".env"}, scaffolding...) {
		if exists(f.p(rel)) {
			t.Errorf("%s survived --clean", rel)
		}
		if _, ok := itemFor(rep.Removed, f.p(rel)); !ok {
			t.Errorf("%s not reported as removed", rel)
		}
	}
	if exists(SecretsPath(f.name)) {
		t.Error("secrets survived --clean with no database to export")
	}
	for _, rel := range []string{"data/keep.txt", "notes.txt", "stray/keep.txt", ".git/keep.txt"} {
		if !exists(f.p(rel)) {
			t.Errorf("%s was removed by --clean", rel)
		}
	}
	if _, ok := itemFor(rep.Kept, f.p("data")); !ok {
		t.Error("data/ not reported as kept")
	}
	if rep.Export != "" {
		t.Errorf("no database, yet export = %q", rep.Export)
	}
}

// snapshot records every entry under root (relative path, mode, size, and
// the content hash or link target), so a test can assert that nothing at
// all changed: not a name, not a byte, not a file swapped for a link.
func snapshot(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		entry := fmt.Sprintf("%s %v %d", rel, fi.Mode(), fi.Size())
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			entry += " -> " + target
		case fi.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			entry += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		out = append(out, entry)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// assertUntouched checks a refused delete changed nothing: project files,
// registry, slot, and every home-side artifact are all still there.
func assertUntouched(t *testing.T, f delFixture, before []string) {
	t.Helper()
	if got := snapshot(t, f.dir); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Errorf("project folder changed:\n%v\nwas:\n%v", got, before)
	}
	if _, ok := registry.Get(f.name); !ok {
		t.Error("registry entry removed")
	}
	if id, _ := LookupPodID(f.name); id == 0 {
		t.Error("slot freed")
	}
	for _, p := range []string{SecretsPath(f.name), config.BackupProjectDir(f.name), filepath.Join(config.SSHPiperDir(), f.name)} {
		if !exists(p) {
			t.Errorf("%s removed", p)
		}
	}
	if !controldev.Approved(f.dir) {
		t.Error("control-dev approval dropped")
	}
}

func assertRefused(t *testing.T, err error, code string) {
	t.Helper()
	var refused *DeleteRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want a DeleteRefusedError", err)
	}
	if refused.Code != code {
		t.Errorf("code = %q, want %q", refused.Code, code)
	}
}

func TestCleanWithoutDumpChangesNothing(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	mustWrite(t, f.p(".gitignore"), "# tainer per-machine overlay\n.tainer.local.yaml\n")
	before := snapshot(t, f.dir)

	rep, err := Delete(context.Background(), nil, f.name, TierClean)
	if rep != nil {
		t.Errorf("a refused delete returned a report: %+v", rep)
	}
	assertRefused(t, err, DeleteCodeExportFailed)
	for _, want := range []string{"run tainer delete --clean again", "tainer delete --nuke"} {
		if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(want)) {
			t.Errorf("message lacks %q: %s", want, err)
		}
	}
	assertUntouched(t, f, before)
}

// deadEngine is a real client pointed at a socket that isn't there: every
// engine call errors cleanly, and the seams below stand in for the ones a
// tier-2 export needs.
func deadEngine(t *testing.T) *engine.Client {
	t.Helper()
	t.Setenv("DOCKER_HOST", "unix:///nonexistent-tainer-test.sock")
	eng, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}
	return eng
}

func seamExportDeps(t *testing.T) *exportDeps {
	t.Helper()
	restore := deleteExportDeps
	retry := exportRetry
	t.Cleanup(func() { deleteExportDeps = restore; exportRetry = retry })
	exportRetry.Window = 50 * time.Millisecond
	exportRetry.Every = time.Millisecond
	deleteExportDeps.stop = func(context.Context, *engine.Client, string) error { return nil }
	return &deleteExportDeps
}

// A clean on a stopped pod starts it first: the database only answers while
// it's up. The delete then takes the containers right back down.
func TestCleanStartsAStoppedPodForItsExport(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	eng := deadEngine(t)
	deps := seamExportDeps(t)
	started := false
	deps.dbRunning = func(context.Context, *engine.Client, string) bool { return false }
	deps.start = func(_ context.Context, _ *engine.Client, opts StartOptions) (*StartResult, error) {
		started = true
		if opts.ProjectDir != f.dir {
			t.Errorf("start dir = %q, want %q", opts.ProjectDir, f.dir)
		}
		return &StartResult{}, nil
	}
	deps.dump = func(_ context.Context, _ *engine.Client, _ string, _ *manifest.Manifest, outPath string) error {
		return os.WriteFile(outPath, []byte("-- dump\n"), 0o644)
	}

	rep, err := Delete(context.Background(), eng, f.name, TierClean)
	if err != nil {
		t.Fatal(err)
	}
	if !started {
		t.Error("a stopped pod was not started for its export")
	}
	if rep.Export == "" || !exists(rep.Export) {
		t.Errorf("export missing: %q", rep.Export)
	}
	if filepath.Dir(rep.Export) != f.p("data") {
		t.Errorf("export landed in %s, not data/", rep.Export)
	}
	for _, rel := range []string{"tainer.yaml", "app", "db", ".env"} {
		if exists(f.p(rel)) {
			t.Errorf("%s survived --clean", rel)
		}
	}
}

// A pod whose database is already up is exported as it stands — no restart.
func TestCleanLeavesARunningPodAloneBeforeItsExport(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	eng := deadEngine(t)
	deps := seamExportDeps(t)
	deps.dbRunning = func(context.Context, *engine.Client, string) bool { return true }
	deps.start = func(context.Context, *engine.Client, StartOptions) (*StartResult, error) {
		t.Error("a running pod was restarted for its export")
		return nil, nil
	}
	deps.dump = func(_ context.Context, _ *engine.Client, _ string, _ *manifest.Manifest, outPath string) error {
		return os.WriteFile(outPath, []byte("-- dump\n"), 0o644)
	}

	if _, err := Delete(context.Background(), eng, f.name, TierClean); err != nil {
		t.Fatal(err)
	}
}

// A database tainer just started may still be warming up: the dump gets a
// window to come good before the delete gives up.
func TestCleanRetriesTheDumpWhileAStartedDatabaseWarmsUp(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	eng := deadEngine(t)
	deps := seamExportDeps(t)
	deps.dbRunning = func(context.Context, *engine.Client, string) bool { return false }
	deps.start = func(context.Context, *engine.Client, StartOptions) (*StartResult, error) {
		return &StartResult{}, nil
	}
	dumps := 0
	deps.dump = func(_ context.Context, _ *engine.Client, _ string, _ *manifest.Manifest, outPath string) error {
		dumps++
		if dumps < 3 {
			return errors.New("connection refused")
		}
		return os.WriteFile(outPath, []byte("-- dump\n"), 0o644)
	}

	rep, err := Delete(context.Background(), eng, f.name, TierClean)
	if err != nil {
		t.Fatal(err)
	}
	if dumps != 3 {
		t.Errorf("dump ran %d times, want 3", dumps)
	}
	if rep.Export == "" || !exists(rep.Export) {
		t.Errorf("export missing: %q", rep.Export)
	}
}

// When the dump never comes good, the pod tainer started is stopped again:
// a refused delete leaves things as it found them.
func TestCleanStopsThePodItStartedWhenTheDumpStillFails(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	before := snapshot(t, f.dir)
	eng := deadEngine(t)
	deps := seamExportDeps(t)
	deps.dbRunning = func(context.Context, *engine.Client, string) bool { return false }
	deps.start = func(context.Context, *engine.Client, StartOptions) (*StartResult, error) {
		return &StartResult{}, nil
	}
	deps.dump = func(context.Context, *engine.Client, string, *manifest.Manifest, string) error {
		return errors.New("connection refused")
	}
	stopped := 0
	deps.stop = func(_ context.Context, _ *engine.Client, name string) error {
		stopped++
		if name != f.name {
			t.Errorf("stopped %q, want %q", name, f.name)
		}
		return nil
	}

	rep, err := Delete(context.Background(), eng, f.name, TierClean)
	if rep != nil {
		t.Errorf("a refused delete returned a report: %+v", rep)
	}
	assertRefused(t, err, DeleteCodeExportFailed)
	if stopped != 1 {
		t.Errorf("the started pod was stopped %d times, want 1", stopped)
	}
	assertUntouched(t, f, before)
}

// A pod that was already running stays running when its dump fails — tainer
// only takes down what it brought up.
func TestCleanLeavesARunningPodUpWhenTheDumpFails(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	eng := deadEngine(t)
	deps := seamExportDeps(t)
	deps.dbRunning = func(context.Context, *engine.Client, string) bool { return true }
	deps.dump = func(context.Context, *engine.Client, string, *manifest.Manifest, string) error {
		return errors.New("dump exited 2")
	}
	deps.stop = func(context.Context, *engine.Client, string) error {
		t.Error("a pod tainer didn't start was stopped")
		return nil
	}

	_, err := Delete(context.Background(), eng, f.name, TierClean)
	assertRefused(t, err, DeleteCodeExportFailed)
}

// When the pod can't be started, nothing at all changes.
func TestCleanThatCannotStartThePodChangesNothing(t *testing.T) {
	created := []string{"tainer.yaml", "app/", "data/", "db/", ".env"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)
	before := snapshot(t, f.dir)
	eng := deadEngine(t)
	deps := seamExportDeps(t)
	deps.dbRunning = func(context.Context, *engine.Client, string) bool { return false }
	deps.start = func(context.Context, *engine.Client, StartOptions) (*StartResult, error) {
		return nil, errors.New("image missing")
	}
	deps.dump = func(context.Context, *engine.Client, string, *manifest.Manifest, string) error {
		t.Error("dump ran after a failed start")
		return nil
	}

	rep, err := Delete(context.Background(), eng, f.name, TierClean)
	if rep != nil {
		t.Errorf("a refused delete returned a report: %+v", rep)
	}
	assertRefused(t, err, DeleteCodeExportFailed)
	assertUntouched(t, f, before)
}

func TestNukeRespectsProvenance(t *testing.T) {
	created := []string{"tainer.yaml", "data/", "db/", "app/package.json", "app/server.js"}
	tree := append(fullTree(), "app/package.json", "app/server.js")
	f := newDelFixture(t, delManifestNoDB, tree, &created)

	rep, err := Delete(context.Background(), nil, f.name, TierNuke)
	if err != nil {
		t.Fatal(err)
	}
	assertForgotten(t, f.name, f.dir)
	for _, rel := range []string{"app", ".env", ".git"} {
		if !exists(f.p(rel)) {
			t.Errorf("unrecorded %s was removed", rel)
		}
		it, ok := itemFor(rep.Kept, f.p(rel))
		if !ok {
			t.Errorf("unrecorded %s not listed as kept", rel)
			continue
		}
		if it.Note != "yours before tainer — left alone" {
			t.Errorf("%s note = %q", rel, it.Note)
		}
	}
	if !exists(f.p("app/keep.txt")) {
		t.Error("the user's own file inside an adopted app/ was removed")
	}
	for _, rel := range []string{"app/package.json", "app/server.js", "data", "db", "tainer.yaml"} {
		if exists(f.p(rel)) {
			t.Errorf("recorded %s survived --nuke", rel)
		}
	}
	if !exists(f.p("notes.txt")) || !exists(f.p("stray/keep.txt")) {
		t.Error("stray files must survive --nuke")
	}
	if exists(SecretsPath(f.name)) {
		t.Error("secrets survived --nuke")
	}
}

// A managed type (WordPress) lays its own app down: the image materializes
// app/, the database engine fills db/, and init writes .env. They are
// tainer's at tiers 2 and 3 even when the provenance record says tainer
// created nothing — the record a start backfill leaves on a pod that was
// forgotten and started again.
func TestCleanOnManagedTypeIgnoresEmptyRecord(t *testing.T) {
	created := []string{}
	f := newDelFixture(t, delManifestDB, append(fullTree(), "app/.env"), &created)

	remove, keep, err := DeletePlan(f.name, TierClean)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"app", "db", ".env"} {
		if _, ok := itemFor(remove, f.p(rel)); !ok {
			t.Errorf("%s not planned for removal on a managed type with an empty record", rel)
		}
	}
	if _, ok := itemFor(keep, f.p("data")); !ok {
		t.Error("data/ not kept at --clean")
	}
	if _, ok := itemFor(remove, f.p(".git")); ok {
		t.Error(".git/ planned for removal — it stays the user's whatever the type")
	}
}

func TestNukeOnManagedTypeIgnoresEmptyRecord(t *testing.T) {
	created := []string{}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)

	if _, err := Delete(context.Background(), nil, f.name, TierNuke); err != nil {
		t.Fatal(err)
	}
	assertForgotten(t, f.name, f.dir)
	for _, rel := range append([]string{"tainer.yaml", "app", "db", ".env", "data"}, scaffolding...) {
		if exists(f.p(rel)) {
			t.Errorf("%s survived --nuke on a managed type with an empty record", rel)
		}
	}
	for _, rel := range []string{"notes.txt", "stray/keep.txt", ".git/keep.txt"} {
		if !exists(f.p(rel)) {
			t.Errorf("%s was removed", rel)
		}
	}
}

// init on an existing WordPress folder records exactly what it created, and
// that record keeps the last word: the user's own app/, .env and db/ stay at
// --clean and --nuke even on a managed type.
func TestManagedTypeRespectsInitsAdoptionRecord(t *testing.T) {
	created := []string{"tainer.yaml", "data/"}
	f := newDelFixture(t, delManifestDB, fullTree(), &created)

	if _, err := Delete(context.Background(), nil, f.name, TierNuke); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"app/keep.txt", "db/keep.txt", ".env"} {
		if !exists(f.p(rel)) {
			t.Errorf("%s was removed despite init's adoption record", rel)
		}
	}
	for _, rel := range []string{"tainer.yaml", "data"} {
		if exists(f.p(rel)) {
			t.Errorf("recorded %s survived --nuke", rel)
		}
	}
}

// A source type (nodejs) with an empty record is an adopted project: the
// user's app/, .env and db/ stay at --clean, exactly as the record says.
func TestCleanOnSourceTypeKeepsEmptyRecordFiles(t *testing.T) {
	created := []string{}
	f := newDelFixture(t, delManifestNoDB, fullTree(), &created)

	rep, err := Delete(context.Background(), nil, f.name, TierClean)
	if err != nil {
		t.Fatal(err)
	}
	assertForgotten(t, f.name, f.dir)
	for _, rel := range []string{"app/keep.txt", "db/keep.txt", ".env", "data/keep.txt"} {
		if !exists(f.p(rel)) {
			t.Errorf("%s was removed from an adopted project", rel)
		}
	}
	if exists(f.p("tainer.yaml")) {
		t.Error("tainer.yaml survived --clean")
	}
	if _, ok := itemFor(rep.Kept, f.p("app")); !ok {
		t.Error("app/ not reported as kept")
	}
}

func TestNukeWhitelistOnPreProvenancePod(t *testing.T) {
	f := newDelFixture(t, delManifestDB, append(fullTree(), "app/.env"), nil)

	if _, err := Delete(context.Background(), nil, f.name, TierNuke); err != nil {
		t.Fatal(err)
	}
	assertForgotten(t, f.name, f.dir)
	for _, rel := range append([]string{"tainer.yaml", "app", "data", "db", ".env"}, scaffolding...) {
		if exists(f.p(rel)) {
			t.Errorf("%s survived --nuke on a pre-provenance pod", rel)
		}
	}
	for _, rel := range []string{"notes.txt", "stray/keep.txt", ".git/keep.txt"} {
		if !exists(f.p(rel)) {
			t.Errorf("%s was removed", rel)
		}
	}
}

func TestGitignoreStrippedNotDeleted(t *testing.T) {
	cases := []struct {
		name, before, after string
		gone                bool
	}{
		{
			name:   "user lines survive",
			before: "node_modules/\n.env\n# tainer per-machine overlay\n.tainer.local.yaml\n\n# Tainer (local dev)\n.tainer-authorized_keys\n",
			after:  "node_modules/\n.env\n",
		},
		{
			name:   "user's own tainer-ish line outside the blocks survives",
			before: "# Tainer (local dev)\n.env\n.tainer-authorized_keys\n.tainer.local.yaml\n# mine\n.tainer.local.yaml\n",
			after:  "# mine\n.tainer.local.yaml\n",
		},
		{
			name:   "all tainer: file deleted",
			before: "# tainer per-machine overlay\n.tainer.local.yaml\n\n# Tainer (local dev)\n.env\n.tainer-authorized_keys\n",
			gone:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			created := []string{"tainer.yaml"}
			f := newDelFixture(t, delManifestNoDB, nil, &created)
			mustWrite(t, f.p(".gitignore"), tc.before)
			rep, err := Delete(context.Background(), nil, f.name, TierClean)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(f.p(".gitignore"))
			if tc.gone {
				if err == nil {
					t.Fatalf(".gitignore survived with %q", b)
				}
				if _, ok := itemFor(rep.Removed, f.p(".gitignore")); !ok {
					t.Error(".gitignore not reported as removed")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.after {
				t.Errorf(".gitignore = %q, want %q", b, tc.after)
			}
			if _, ok := itemFor(rep.Removed, f.p(".gitignore")); ok {
				t.Error("a .gitignore that stays must not be reported as removed")
			}
		})
	}
}

func TestDeletePlanMatchesDelete(t *testing.T) {
	type tc struct {
		name     string
		manifest string
		tier     DeleteTier
		created  *[]string
	}
	rec := []string{"tainer.yaml", "data/", "db/", ".env", "app/package.json"}
	for _, c := range []tc{
		{"forget", delManifestDB, TierForget, &rec},
		{"clean no db", delManifestNoDB, TierClean, &rec},
		{"nuke recorded", delManifestDB, TierNuke, &rec},
		{"nuke pre-provenance", delManifestDB, TierNuke, nil},
		{"folder gone", "", TierNuke, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newDelFixture(t, c.manifest, append(fullTree(), "app/package.json"), c.created)
			mustWrite(t, f.p(".gitignore"), "# tainer per-machine overlay\n.tainer.local.yaml\n")
			remove, keep, err := DeletePlan(f.name, c.tier)
			if err != nil {
				t.Fatal(err)
			}
			rep, err := Delete(context.Background(), nil, f.name, c.tier)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := strings.Join(paths(rep.Removed), "\n"), strings.Join(paths(remove), "\n"); got != want {
				t.Errorf("removed:\n%s\nplan:\n%s", got, want)
			}
			if got, want := strings.Join(paths(rep.Kept), "\n"), strings.Join(paths(keep), "\n"); got != want {
				t.Errorf("kept:\n%s\nplan:\n%s", got, want)
			}
			if c.manifest == "" && c.tier != TierForget {
				for _, it := range rep.Removed {
					if strings.HasPrefix(it.Path, f.dir) {
						t.Errorf("folder gone, yet %s removed", it.Path)
					}
				}
			}
		})
	}
}

func TestDeleteRefusesUnsafeNames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, name := range []string{"", ".", "..", "a/b", "../x", `a\b`} {
		if _, err := Delete(context.Background(), nil, name, TierForget); err == nil {
			t.Errorf("Delete(%q) succeeded", name)
		}
		if _, _, err := DeletePlan(name, TierForget); err == nil {
			t.Errorf("DeletePlan(%q) succeeded", name)
		}
	}
}

func TestNukeRemovesSymlinksNotTheirTargets(t *testing.T) {
	f := newDelFixture(t, delManifestNoDB, nil, nil)
	outside := t.TempDir()
	mustWrite(t, filepath.Join(outside, "precious.txt"), "x")
	if err := os.Symlink(outside, f.p("app")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "precious.txt"), f.p(".gitignore")); err != nil {
		t.Fatal(err)
	}
	if _, err := Delete(context.Background(), nil, f.name, TierNuke); err != nil {
		t.Fatal(err)
	}
	if exists(f.p("app")) {
		t.Error("the app/ link survived")
	}
	if b, err := os.ReadFile(filepath.Join(outside, "precious.txt")); err != nil || string(b) != "x" {
		t.Fatalf("a symlink's target was touched: %q, %v", b, err)
	}
	if !exists(f.p(".gitignore")) {
		t.Error("a symlinked .gitignore is not tainer's to edit or remove")
	}
}

func TestCleanWithUnreadableManifestChangesNothing(t *testing.T) {
	f := newDelFixture(t, delManifestDB, []string{"db/"}, nil)
	mustWrite(t, f.p(".tainer.local.yaml"), "runtime: [not a map\n")
	before := snapshot(t, f.dir)
	_, _, err := DeletePlan(f.name, TierClean)
	assertRefused(t, err, DeleteCodeExportFailed)
	_, err = Delete(context.Background(), nil, f.name, TierClean)
	assertRefused(t, err, DeleteCodeExportFailed)
	assertUntouched(t, f, before)
}

// A pod folder inside tainer's own state is refused on purpose, the built-in
// control pod included.
func TestCleanAndNukeRefuseDangerousFolders(t *testing.T) {
	for _, where := range []string{"home", "config", "cyberstack", "holds config", "inside config", "inside cyberstack"} {
		t.Run(where, func(t *testing.T) {
			f := newDelFixture(t, delManifestNoDB, nil, nil)
			home, _ := os.UserHomeDir()
			var dir string
			switch where {
			case "home":
				dir = home
			case "config":
				dir = config.BaseDir()
			case "cyberstack":
				dir = filepath.Join(home, ".cyberstack")
			case "holds config":
				dir = filepath.Dir(config.BaseDir())
			case "inside config":
				dir = filepath.Join(config.BaseDir(), "control")
			case "inside cyberstack":
				dir = filepath.Join(home, ".cyberstack", "pods", "x")
			}
			mustMkdir(t, dir)
			mustWrite(t, filepath.Join(dir, "tainer.yaml"), strings.ReplaceAll(delManifestNoDB, "%s", f.name))
			mustWrite(t, filepath.Join(dir, ".env"), "x")
			p, _ := registry.Get(f.name)
			p.Path = dir
			if err := registry.Put(f.name, p); err != nil {
				t.Fatal(err)
			}
			for _, tier := range []DeleteTier{TierClean, TierNuke} {
				if _, _, err := DeletePlan(f.name, tier); err == nil {
					t.Errorf("tier %d plan allowed", tier)
				} else {
					assertRefused(t, err, DeleteCodeUnsafeFolder)
				}
				_, err := Delete(context.Background(), nil, f.name, tier)
				assertRefused(t, err, DeleteCodeUnsafeFolder)
				if !exists(filepath.Join(dir, ".env")) || !exists(filepath.Join(dir, "tainer.yaml")) {
					t.Fatalf("tier %d touched %s", tier, dir)
				}
				if _, ok := registry.Get(f.name); !ok {
					t.Fatalf("tier %d removed the registry entry", tier)
				}
			}
			if _, err := Delete(context.Background(), nil, f.name, TierForget); err != nil {
				t.Fatalf("forget refused: %v", err)
			}
			if _, ok := registry.Get(f.name); ok {
				t.Error("forget left the registry entry")
			}
			if !exists(filepath.Join(dir, ".env")) || !exists(filepath.Join(dir, "tainer.yaml")) {
				t.Error("forget touched the folder")
			}
		})
	}
}

func TestNukeNeverFollowsASymlinkedAppForStarterFiles(t *testing.T) {
	created := []string{"tainer.yaml", "app/package.json", "app/server.js"}
	f := newDelFixture(t, delManifestNoDB, nil, &created)
	outside := t.TempDir()
	for _, n := range []string{"package.json", "server.js"} {
		mustWrite(t, filepath.Join(outside, n), "the user's real "+n)
	}
	if err := os.Symlink(outside, f.p("app")); err != nil {
		t.Fatal(err)
	}
	remove, _, err := DeletePlan(f.name, TierNuke)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range remove {
		if strings.HasPrefix(it.Path, f.p("app")+string(filepath.Separator)) {
			t.Errorf("plan removes %s through a symlinked app/", it.Path)
		}
	}
	rep, err := Delete(context.Background(), nil, f.name, TierNuke)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"package.json", "server.js"} {
		if b, err := os.ReadFile(filepath.Join(outside, n)); err != nil || string(b) != "the user's real "+n {
			t.Errorf("%s outside the project was touched: %q, %v", n, b, err)
		}
	}
	if !exists(f.p("app")) {
		t.Error("an unrecorded symlinked app/ must stay")
	}
	if it, ok := itemFor(rep.Kept, f.p("app")); !ok || it.Note != noteAdopted {
		t.Errorf("app/ not kept as adopted: %+v %v", it, ok)
	}
}

func TestSnapshotSeesContentChanges(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "tainer.yaml"), "version: 2\n")
	mustWrite(t, filepath.Join(dir, ".gitignore"), "a\n")
	before := snapshot(t, dir)

	mustWrite(t, filepath.Join(dir, "tainer.yaml"), "version: 3\n")
	if same(snapshot(t, dir), before) {
		t.Error("an edited file of the same size went unnoticed")
	}
	mustWrite(t, filepath.Join(dir, "tainer.yaml"), "version: 2\n")
	if !same(snapshot(t, dir), before) {
		t.Fatal("restoring the bytes should restore the snapshot")
	}
	if err := os.Remove(filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "tainer.yaml"), filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if same(snapshot(t, dir), before) {
		t.Error("a file replaced by a symlink went unnoticed")
	}
}

func same(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

func TestGitignoreKeepsEnvLineWhileAdoptedEnvStays(t *testing.T) {
	created := []string{"tainer.yaml"}
	f := newDelFixture(t, delManifestNoDB, []string{".env"}, &created)
	mustWrite(t, f.p(".gitignore"), "node_modules/\n\n# Tainer (local dev)\n.env\n.tainer-authorized_keys\n")
	if _, err := Delete(context.Background(), nil, f.name, TierClean); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.p(".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "node_modules/\n.env\n"; string(b) != want {
		t.Errorf(".gitignore = %q, want %q: the kept .env must stay ignored", b, want)
	}
	if !exists(f.p(".env")) {
		t.Error("the adopted .env was removed")
	}
}

func TestSecretsGoBeforeTheManifest(t *testing.T) {
	created := []string{"tainer.yaml"}
	f := newDelFixture(t, delManifestNoDB, nil, &created)
	tg, err := loadDeleteTarget(f.name)
	if err != nil {
		t.Fatal(err)
	}
	s := computeDeleteSet(tg, TierClean, false)
	secrets, manifestAt := -1, -1
	for i, r := range s.remove {
		switch r.item.Path {
		case SecretsPath(f.name):
			secrets = i
		case f.p("tainer.yaml"):
			manifestAt = i
		}
	}
	if secrets < 0 || manifestAt < 0 || secrets > manifestAt {
		t.Fatalf("secrets at %d, manifest at %d: credentials must go while tainer.yaml can still find them on a re-run", secrets, manifestAt)
	}
}

func TestNukeReportsWhatIsStillInTheFolder(t *testing.T) {
	f := newDelFixture(t, delManifestNoDB, []string{"app/", "notes.txt", "stray/"}, &[]string{"app/", "tainer.yaml"})
	before, _ := os.ReadDir(f.dir)
	rep, err := Delete(context.Background(), nil, f.name, TierNuke)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"notes.txt", "stray/"}
	if strings.Join(rep.Leftovers, ",") != strings.Join(want, ",") {
		t.Fatalf("Leftovers = %v, want %v", rep.Leftovers, want)
	}
	if !exists(f.p("notes.txt")) || !exists(f.p("stray/keep.txt")) {
		t.Error("listing leftovers must not delete them")
	}
	if len(before) == 0 {
		t.Fatal("fixture empty")
	}
}

// newDelFakeEngine serves handler on a unix socket and returns a Client
// dialing it, so a test can watch the engine calls a delete makes.
func newDelFakeEngine(t *testing.T, handler http.Handler) *engine.Client {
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
	srv := &http.Server{Handler: handler}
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

// A delete takes running containers down gently before removing them: a
// straight force-remove kills a database engine mid-write, and at tier 1
// the db/ it was writing stays in the user's folder.
func TestDeleteStopsRunningContainersBeforeRemoving(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	state := map[string]string{"blog-app": "running", "blog-db": "running", "blog-web": "exited"}
	roles := map[string]string{"blog-app": "app", "blog-db": "db", "blog-web": "web"}
	eng := newDelFakeEngine(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/containers/json"):
			type c struct {
				Names  []string          `json:"Names"`
				Labels map[string]string `json:"Labels"`
				State  string            `json:"State"`
			}
			out := []c{}
			for name, st := range state {
				out = append(out, c{
					Names:  []string{"/" + name},
					Labels: map[string]string{LabelPod: "blog", LabelRole: roles[name]},
					State:  st,
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
			name := path.Base(path.Dir(r.URL.Path))
			calls = append(calls, "stop "+name)
			state[name] = "exited"
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete:
			name := path.Base(r.URL.Path)
			calls = append(calls, "rm "+name)
			delete(state, name)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "not here", http.StatusNotFound)
		}
	}))

	removeContainers(context.Background(), eng, "blog", func(string, ...any) {})

	mu.Lock()
	defer mu.Unlock()
	idx := func(s string) int { return slices.Index(calls, s) }
	for _, name := range []string{"blog-app", "blog-db"} {
		if i, j := idx("stop "+name), idx("rm "+name); i == -1 || j == -1 || i > j {
			t.Errorf("%s: want a graceful stop before its removal, calls = %v", name, calls)
		}
	}
	if idx("stop blog-web") != -1 {
		t.Errorf("blog-web was already stopped and got stopped again, calls = %v", calls)
	}
	if idx("rm blog-web") == -1 {
		t.Errorf("blog-web wasn't removed, calls = %v", calls)
	}
}
