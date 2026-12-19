package pod

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/controldev"
	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/registry"
	"github.com/cyber5-io/tainer/pkg/tainer/router"
)

// DeleteTier is how much of a pod `tainer delete` takes with it.
type DeleteTier int

const (
	// TierForget removes the pod from tainer and leaves every file in the
	// project folder alone.
	TierForget DeleteTier = iota
	// TierClean also removes the app and tainer's scaffolding, keeping
	// data/ with a SQL export of the database in it.
	TierClean
	// TierNuke removes everything tainer put in the folder, data/ included.
	TierNuke
)

// DeleteItem is one path that went or stayed, with an optional note for
// the user.
type DeleteItem struct {
	Path string `json:"path"`
	Note string `json:"note,omitempty"`
}

// DeleteReport is what Delete did.
type DeleteReport struct {
	Removed []DeleteItem `json:"removed"`
	Kept    []DeleteItem `json:"kept"`
	// Leftovers names what is still in the project folder after the file
	// phase and isn't already listed in Kept: the user's own files. It is
	// for display only; nothing here is ever removed.
	Leftovers []string `json:"leftovers,omitempty"`
	Export    string   `json:"export,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

const (
	noteAdopted = "yours before tainer — left alone"
	noteExport  = "kept, with your database export inside"
	noteGitTidy = "tainer's lines taken out — yours stay"
	noteGitKeep = "your git history — left alone"
	noteStarter = "tainer's starter file"
	noteDBPlan  = "goes once your database is safely exported to data/"

	exportTimeout = 10 * time.Minute
)

// scaffoldingFiles are the project files tainer writes for itself. They go
// at tiers 2 and 3 whoever created them. tainer.yaml is not listed: it goes
// last of all, so a delete cut short still finds the project on a re-run.
var scaffoldingFiles = []string{
	manifest.FileName + ".v1.bak",
	manifest.LocalOverlayName,
	".tainer-authorized_keys",
	".tainer.local.staging",
}

// deleteTarget is everything Delete needs to know about a pod before it
// touches anything.
type deleteTarget struct {
	name string
	// dir is the registered project folder; "" when the pod is not
	// registered or its manifest is gone, which means nothing in any folder
	// may be touched.
	dir string
	// registered is the project path as the registry has it, even when the
	// folder is gone.
	registered string
	record     *[]string
	m          *manifest.Manifest
}

// safePodName refuses names that would turn a per-pod path (backups,
// sshpiper, secrets) into its parent or a sibling.
func safePodName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return fmt.Errorf("%q isn't a pod name", name)
	}
	return nil
}

func loadDeleteTarget(name string) (*deleteTarget, error) {
	if err := safePodName(name); err != nil {
		return nil, err
	}
	t := &deleteTarget{name: name}
	p, ok := registry.Get(name)
	if !ok {
		return t, nil
	}
	t.registered = p.Path
	t.record = p.CreatedFiles
	dir := p.Path
	if dir == "" || !filepath.IsAbs(dir) {
		return t, nil
	}
	dir = filepath.Clean(dir)
	if filepath.Dir(dir) == dir {
		return t, nil
	}
	if _, err := os.Lstat(filepath.Join(dir, manifest.FileName)); err != nil {
		// Folder gone: the registry path's manifest is missing, so there is
		// no project left to clean and every tier is a forget.
		return t, nil
	}
	t.dir = dir
	if m, err := manifest.LoadFromDir(dir); err == nil {
		t.m = m
	}
	return t, nil
}

// Codes carried by DeleteRefusedError.
const (
	DeleteCodeExportFailed = "export-failed"
	DeleteCodeUnsafeFolder = "unsafe-folder"
)

// DeleteRefusedError is a delete that stopped before changing anything.
type DeleteRefusedError struct {
	Code string
	Msg  string
	Err  error
}

func (e *DeleteRefusedError) Error() string { return e.Msg }
func (e *DeleteRefusedError) Unwrap() error { return e.Err }

func exportFailed(name string, err error) error {
	return &DeleteRefusedError{
		Code: DeleteCodeExportFailed,
		Msg: fmt.Sprintf("Nothing was deleted: %s's database couldn't be exported (%v). "+
			"Fix that and run tainer delete --clean again to save it to data/ first. "+
			"Or run tainer delete to keep every file, or tainer delete --nuke to remove everything without an export.", name, err),
		Err: err,
	}
}

// exportDeps are the engine touchpoints of a tier-2 export, seamed so tests
// can drive Delete's orchestration without a live engine.
type exportDeps struct {
	dbRunning func(ctx context.Context, eng *engine.Client, name string) bool
	start     func(ctx context.Context, eng *engine.Client, opts StartOptions) (*StartResult, error)
	dump      func(ctx context.Context, eng *engine.Client, name string, m *manifest.Manifest, outPath string) error
	stop      func(ctx context.Context, eng *engine.Client, name string) error
}

var deleteExportDeps = exportDeps{dbRunning: dbContainerRunning, start: Start, dump: DBExport, stop: Stop}

// exportRetry paces the dumps against a database that is still warming up
// after Delete started the pod itself. Package vars so tests can shrink them.
var exportRetry = struct {
	Window time.Duration
	Every  time.Duration
}{Window: 60 * time.Second, Every: 2 * time.Second}

// dbContainerRunning reports whether the pod's database container is up.
func dbContainerRunning(ctx context.Context, eng *engine.Client, name string) bool {
	p, err := Get(ctx, eng, name)
	if err != nil || p == nil {
		return false
	}
	for _, c := range p.Containers {
		if c.Role == RoleDB && c.State == string(StateRunning) {
			return true
		}
	}
	return false
}

// exportBeforeDelete saves the database into data/ before anything is
// removed. The cheap refusals come first; then a pod whose database isn't
// up is started — the database only answers while it's running, and a clean
// on a stopped pod shouldn't ask the user to start what they're deleting.
// A database tainer just started may still be warming up, so the dump gets
// a window; if it still fails, the pod is stopped again (best effort) so a
// refused delete leaves things as it found them.
func exportBeforeDelete(ctx context.Context, eng *engine.Client, t *deleteTarget) (string, error) {
	if eng == nil {
		return "", errors.New("tainer's background service isn't running")
	}
	if t.m == nil {
		return "", fmt.Errorf("%s couldn't be read", manifest.FileName)
	}
	if !present(SecretsPath(t.name)) {
		return "", errors.New("the pod's database credentials are missing")
	}
	started := false
	if !deleteExportDeps.dbRunning(ctx, eng, t.name) {
		if _, err := deleteExportDeps.start(ctx, eng, StartOptions{
			ManifestPath: filepath.Join(t.dir, manifest.FileName),
			ProjectDir:   t.dir,
			Notices:      io.Discard,
		}); err != nil {
			return "", fmt.Errorf("the pod couldn't be started to reach it: %w", err)
		}
		started = true
	}
	out, err := exportForDelete(ctx, eng, t)
	for deadline := time.Now().Add(exportRetry.Window); err != nil && started && time.Now().Before(deadline) && ctx.Err() == nil; {
		select {
		case <-ctx.Done():
		case <-time.After(exportRetry.Every):
		}
		out, err = exportForDelete(ctx, eng, t)
	}
	if err != nil {
		if started {
			// The stop gets its own lease: the ctx may be the very timeout
			// that killed the export, and the pod must not stay running.
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			_ = deleteExportDeps.stop(stopCtx, eng, t.name)
			cancel()
		}
		return "", err
	}
	return out, nil
}

// preflight refuses tiers 2 and 3 for a pod registered at a folder whose
// whitelisted names are too dangerous to touch: the home folder itself, or
// a folder that is or holds tainer's own state.
func (t *deleteTarget) preflight(tier DeleteTier) error {
	if tier == TierForget || t.registered == "" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return &DeleteRefusedError{Code: DeleteCodeUnsafeFolder, Err: err,
			Msg: "Nothing was deleted: tainer couldn't find your home folder to check this pod's folder is safe to clean. Run tainer delete to forget the pod and leave its files alone."}
	}
	dir := canonicalPath(t.registered)
	unsafe := dir == canonicalPath(home)
	for _, guarded := range []string{config.BaseDir(), filepath.Join(home, ".cyberstack")} {
		if isWithin(canonicalPath(guarded), dir) {
			unsafe = true
		}
	}
	if !unsafe {
		return nil
	}
	return &DeleteRefusedError{Code: DeleteCodeUnsafeFolder,
		Msg: fmt.Sprintf("Nothing was deleted: %s lives in %s, which is your home folder or holds tainer's own files, so tainer won't clean it. "+
			"Run tainer delete to forget the pod and leave its files alone.", t.name, t.registered)}
}

// canonicalPath is p made absolute, cleaned and with symlinks resolved as
// far as the path exists.
func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	rest := ""
	for cur := abs; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(cur) == cur {
			return abs
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

// isWithin reports whether p is dir or sits inside it.
func isWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// needsExport reports whether tier 2 must dump a database before removing
// anything. An unreadable manifest counts: without it tainer can't tell,
// so db/ is treated as holding data that was never exported.
func (t *deleteTarget) needsExport(tier DeleteTier) bool {
	if tier != TierClean || t.dir == "" {
		return false
	}
	return t.m == nil || t.m.HasDatabase()
}

// managed reports whether an empty provenance record should be overruled:
// the pod's type lays its own app down (the image materializes app/, the
// database engine fills db/, init writes .env), and the record — stamped by
// start's registry backfill on a pod that was forgotten and started again —
// says tainer created nothing, which can't be true for such a type. A
// non-empty record is init's own accurate account of an adopted folder
// (the user's themes, uploads or .env), and it keeps the last word.
func (t *deleteTarget) managed() bool {
	if t.m == nil || t.record == nil || len(*t.record) != 0 {
		return false
	}
	spec, ok := manifest.SpecFor(t.m.Project.Type)
	return ok && spec.ManagedApp
}

// owned reports whether tainer may remove entry (a whitelisted top-level
// name, directories ending in "/") under the provenance rule: the record
// governs when present; without one the whitelist does, except .git/.
func (t *deleteTarget) owned(entry string) bool {
	if t.record == nil {
		return entry != ".git/"
	}
	bare := strings.TrimSuffix(entry, "/")
	for _, r := range *t.record {
		if r == entry || r == bare || r == bare+"/" {
			return true
		}
	}
	return false
}

// starterFiles are recorded files directly inside app/ (the nodejs
// starter), removed one by one when app/ itself is kept.
func (t *deleteTarget) starterFiles() []string {
	if t.record == nil {
		return nil
	}
	var out []string
	for _, r := range *t.record {
		if strings.HasSuffix(r, "/") || path.Clean(r) != r || path.Dir(r) != "app" {
			continue
		}
		if base := path.Base(r); base == "." || base == ".." || base == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// removal is one planned removal.
type removal struct {
	item DeleteItem
	dir  bool // RemoveAll; files use os.Remove so a surprise directory survives
}

// deleteSet is the whitelist for one tier: computed once and shared by
// DeletePlan and Delete so the preview and the deed cannot drift.
type deleteSet struct {
	remove    []removal
	keep      []DeleteItem
	gitignore *gitignoreEdit
}

type gitignoreEdit struct {
	path    string
	content string // the stripped content; "" means delete the file
}

func present(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// computeDeleteSet builds the whitelist. A tier-2 pod with a database
// only gets here once its export has succeeded (or, for a plan, before it
// runs); planning only changes notes, never membership.
func computeDeleteSet(t *deleteTarget, tier DeleteTier, planning bool) deleteSet {
	var s deleteSet
	rm := func(p string, dir bool, note string) {
		if present(p) {
			s.remove = append(s.remove, removal{item: DeleteItem{Path: p, Note: note}, dir: dir})
		}
	}
	keep := func(p, note string) {
		if present(p) {
			s.keep = append(s.keep, DeleteItem{Path: p, Note: note})
		}
	}

	if t.dir != "" && tier >= TierClean {
		in := func(rel string) string { return filepath.Join(t.dir, rel) }
		managed := t.managed()
		for _, f := range scaffoldingFiles {
			rm(in(f), false, "")
		}

		if managed || t.owned("app/") {
			rm(in("app"), true, "")
		} else {
			keep(in("app"), noteAdopted)
			// Starter files are reached through app/, so only a real
			// directory will do: through a symlinked app/ they'd be the
			// link target's files, somewhere outside the project.
			if isRealDir(in("app")) {
				for _, f := range t.starterFiles() {
					rm(in(filepath.FromSlash(f)), false, noteStarter)
				}
			}
		}

		if managed || t.owned("db/") {
			note := ""
			if planning && t.needsExport(tier) {
				note = noteDBPlan
			}
			rm(in("db"), true, note)
		} else {
			keep(in("db"), noteAdopted)
		}

		if managed || t.owned(".env") {
			rm(in(".env"), false, "")
		} else {
			keep(in(".env"), noteAdopted)
		}

		if tier == TierNuke {
			if managed || t.owned("data/") {
				rm(in("data"), true, "")
			} else {
				keep(in("data"), noteAdopted)
			}
			if t.owned(".git/") {
				rm(in(".git"), true, "")
			} else if t.record == nil {
				keep(in(".git"), noteGitKeep)
			} else {
				keep(in(".git"), noteAdopted)
			}
		} else {
			note := ""
			if t.needsExport(tier) {
				note = noteExport
			}
			keep(in("data"), note)
		}

		if g := planGitignore(in(".gitignore"), present(in(".env")) && !managed && !t.owned(".env")); g != nil {
			if g.content == "" {
				rm(g.path, false, "")
			} else {
				keep(g.path, noteGitTidy)
			}
			s.gitignore = g
		}

		// Secrets before the manifest: a delete cut short between the two
		// must still find the project on a re-run and finish the job.
		rm(SecretsPath(t.name), false, "")
		rm(in(manifest.FileName), false, "")
	}

	rm(filepath.Join(config.SSHPiperDir(), t.name), true, "")
	rm(config.BackupProjectDir(t.name), true, "")
	return s
}

// planGitignore returns the edit that strips tainer's blocks from path, or
// nil when the file is absent, not a regular file, or has none of them.
// keepEnv leaves the .env line in place: the user's own .env stays on disk
// and must stay ignored by git.
func planGitignore(p string, keepEnv bool) *gitignoreEdit {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	out, changed := stripTainerGitignore(string(b), keepEnv)
	if !changed {
		return nil
	}
	if strings.TrimSpace(out) == "" {
		out = ""
	}
	return &gitignoreEdit{path: p, content: out}
}

// stripTainerGitignore removes the exact blocks tainer appends to a root
// .gitignore: init's overlay block (marker + .tainer.local.yaml) and
// gitsetup's "# Tainer (local dev)" header with the entries it writes
// right under it (plus the blank separator it adds before the header).
// Lines elsewhere, even identical ones, are the user's.
func stripTainerGitignore(content string, keepEnv bool) (string, bool) {
	lines := strings.Split(content, "\n")
	norm := func(s string) string { return strings.TrimRight(s, " \t\r") }
	var out []string
	changed := false
	for i := 0; i < len(lines); i++ {
		l := norm(lines[i])
		if l == "# tainer per-machine overlay" && i+1 < len(lines) && norm(lines[i+1]) == manifest.LocalOverlayName {
			i++
			changed = true
			continue
		}
		if l == "# Tainer (local dev)" {
			changed = true
			if n := len(out); n > 0 && norm(out[n-1]) == "" {
				out = out[:n-1]
			}
			seen := map[string]bool{}
			for i+1 < len(lines) {
				next := norm(lines[i+1])
				if seen[next] || !slices.Contains([]string{".env", ".tainer-authorized_keys", manifest.LocalOverlayName}, next) {
					break
				}
				seen[next] = true
				i++
				if keepEnv && next == ".env" {
					out = append(out, lines[i])
				}
			}
			continue
		}
		out = append(out, lines[i])
	}
	if !changed {
		return content, false
	}
	res := strings.Join(out, "\n")
	// Leave at most one trailing newline, as an editor would.
	res = strings.TrimRight(res, "\n")
	if res != "" {
		res += "\n"
	}
	return res, true
}

// DeletePlan lists what Delete would remove and keep for podName at tier,
// assuming a needed database export succeeds whenever the manifest can be
// read. It changes nothing.
func DeletePlan(podName string, tier DeleteTier) (remove []DeleteItem, keep []DeleteItem, err error) {
	t, err := loadDeleteTarget(podName)
	if err != nil {
		return nil, nil, err
	}
	if err := t.preflight(tier); err != nil {
		return nil, nil, err
	}
	if t.needsExport(tier) && t.m == nil {
		return nil, nil, exportFailed(t.name, fmt.Errorf("%s couldn't be read", manifest.FileName))
	}
	s := computeDeleteSet(t, tier, true)
	remove = make([]DeleteItem, 0, len(s.remove))
	for _, r := range s.remove {
		remove = append(remove, r.item)
	}
	keep = append([]DeleteItem{}, s.keep...)
	return remove, keep, nil
}

// Delete removes podName at tier. eng may be nil: containers and the
// router are then skipped with a warning. A tier-2 pod with a database is
// exported first, and if that fails nothing at all changes (an
// *DeleteRefusedError with code "export-failed"). Every removal is by exact
// whitelisted path; a failure to remove one item becomes a warning and the
// rest proceeds. The registry entry and pod-id slot go last, so a delete
// cut short can be run again by name.
func Delete(ctx context.Context, eng *engine.Client, podName string, tier DeleteTier) (*DeleteReport, error) {
	t, err := loadDeleteTarget(podName)
	if err != nil {
		return nil, err
	}
	if err := t.preflight(tier); err != nil {
		return nil, err
	}
	rep := &DeleteReport{Removed: []DeleteItem{}, Kept: []DeleteItem{}}
	warn := func(format string, a ...any) { rep.Warnings = append(rep.Warnings, fmt.Sprintf(format, a...)) }

	// Export-or-nothing: below this point things get deleted.
	if t.needsExport(tier) {
		out, err := exportBeforeDelete(ctx, eng, t)
		if err != nil {
			return nil, exportFailed(t.name, err)
		}
		rep.Export = out
	}

	removeContainers(ctx, eng, podName, warn)

	s := computeDeleteSet(t, tier, false)
	for _, r := range s.remove {
		if !safeRemovalPath(t, r.item.Path) {
			warn("Skipped %s: it isn't a path tainer deletes", r.item.Path)
			continue
		}
		var err error
		switch {
		case r.item.Path == filepath.Join(config.SSHPiperDir(), t.name):
			router.RemoveSSHPiperEntry(config.SSHPiperDir(), t.name)
			if present(r.item.Path) {
				err = errors.New("it's still there")
			}
		case r.dir:
			err = os.RemoveAll(r.item.Path)
		default:
			err = os.Remove(r.item.Path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			warn("Couldn't remove %s: %v", r.item.Path, err)
			continue
		}
		rep.Removed = append(rep.Removed, r.item)
	}
	if g := s.gitignore; g != nil && g.content != "" {
		if err := os.WriteFile(g.path, []byte(g.content), 0o644); err != nil {
			warn("Couldn't tidy %s: %v", g.path, err)
		}
	}
	rep.Kept = append(rep.Kept, s.keep...)
	if t.dir != "" && tier >= TierClean {
		rep.Leftovers = folderLeftovers(t.dir, rep.Kept)
	}

	if p, ok := registry.Get(podName); ok && p.Path != "" {
		if err := controldev.Revoke(p.Path); err != nil && !errors.Is(err, controldev.ErrNotApproved) {
			warn("Couldn't drop the control-dev approval for %s: %v", p.Path, err)
		}
	}
	if err := FreePodID(podName); err != nil {
		warn("Couldn't free the pod's port slot: %v", err)
	}
	registry.Remove(podName)
	return rep, nil
}

// folderLeftovers lists the top-level names still in dir that the report
// doesn't already carry as kept. Read-only.
func folderLeftovers(dir string, kept []DeleteItem) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	known := map[string]bool{}
	for _, k := range kept {
		known[k.Path] = true
	}
	var out []string
	for _, e := range entries {
		if known[filepath.Join(dir, e.Name())] {
			continue
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		out = append(out, name)
	}
	return out
}

// safeRemovalPath is the last check before a removal: the path is either a
// per-pod path in tainer's own config, or sits inside the project folder
// (one level down, or inside a real, non-symlinked app/ for starter files)
// and is never the folder itself.
func safeRemovalPath(t *deleteTarget, p string) bool {
	switch p {
	case SecretsPath(t.name), filepath.Join(config.SSHPiperDir(), t.name), config.BackupProjectDir(t.name):
		return true
	}
	if t.dir == "" || p == t.dir {
		return false
	}
	rel, err := filepath.Rel(t.dir, p)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return false
	}
	switch filepath.Dir(rel) {
	case ".":
		return true
	case "app":
		return isRealDir(filepath.Join(t.dir, "app"))
	}
	return false
}

// isRealDir reports whether p is a directory itself, not a symlink to one.
func isRealDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

// exportForDelete dumps the database into data/<name>-<UTC ts>.sql. It
// needs the running db container and the pod's credentials.
func exportForDelete(ctx context.Context, eng *engine.Client, t *deleteTarget) (string, error) {
	if eng == nil {
		return "", errors.New("tainer's background service isn't running")
	}
	if t.m == nil {
		return "", fmt.Errorf("%s couldn't be read", manifest.FileName)
	}
	if !present(SecretsPath(t.name)) {
		return "", errors.New("the pod's database credentials are missing")
	}
	data := filepath.Join(t.dir, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(data, fmt.Sprintf("%s-%s.sql", t.name, time.Now().UTC().Format("2006-01-02T15-04-05Z")))
	ctx, cancel := context.WithTimeout(ctx, exportTimeout)
	defer cancel()
	if err := deleteExportDeps.dump(ctx, eng, t.name, t.m, out); err != nil {
		return "", err
	}
	return out, nil
}

// removeContainers force-removes every container labelled for the pod and
// rebuilds the router so its site block goes. Best-effort: failures warn.
func removeContainers(ctx context.Context, eng *engine.Client, podName string, warn func(string, ...any)) {
	if eng == nil {
		warn("The pod's containers weren't removed: tainer's background service isn't running. tainer doctor --fix clears them later.")
		return
	}
	p, err := Get(ctx, eng, podName)
	if err != nil {
		warn("The pod's containers weren't removed: %v", err)
		return
	}
	if p != nil {
		for _, c := range p.Containers {
			if err := eng.Remove(ctx, c.Name, true); err != nil {
				warn("Couldn't remove container %s: %v", c.Name, err)
			}
		}
	}
	all, err := List(ctx, eng)
	if err == nil {
		var endpoints []router.PodEndpoint
		if endpoints, err = buildEndpoints(ctx, eng, runningOnly(all)); err == nil {
			err = router.UpdateConfig(ctx, eng, endpoints)
		}
	}
	if err != nil {
		warn("Couldn't refresh the router: %v", err)
	}
}
