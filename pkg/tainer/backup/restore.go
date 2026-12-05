package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
)

// controlPodName is the registry name of the built-in control pod, which
// registers itself on a fresh install and is never re-materialized.
const controlPodName = "control"

// RestoreSummary reports what Restore did.
type RestoreSummary struct {
	// Projects is the number of registered projects (the control pod excluded).
	Projects int
	// Rematerialized is the number of project folders recreated.
	Rematerialized int
	// GitRemotes is the number of recreated folders whose .git/config was installed.
	GitRemotes int
	// Skipped lists projects left alone or partly restored, each with a reason.
	Skipped []string
}

type registryEntry struct {
	Path string `json:"path"`
}

// readRegistry parses projects.json under baseDir; absent is an empty registry.
func readRegistry(baseDir string) (map[string]registryEntry, error) {
	data, err := os.ReadFile(filepath.Join(baseDir, "projects.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r struct {
		Projects map[string]registryEntry `json:"projects"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parse projects.json: %w", err)
	}
	return r.Projects, nil
}

// isControlEntry reports whether name/entry is the control pod's
// self-registration rather than a project of the user's.
func isControlEntry(baseDir, name string, e registryEntry) bool {
	return name == controlPodName && filepath.Clean(e.Path) == filepath.Join(baseDir, "control")
}

// treeIsFresh reports whether the registry holds nothing but the control
// pod's self-registration.
func treeIsFresh(baseDir string) (bool, error) {
	projects, err := readRegistry(baseDir)
	if err != nil {
		return false, err
	}
	for name, e := range projects {
		if !isControlEntry(baseDir, name, e) {
			return false, nil
		}
	}
	return true, nil
}

// Offer returns this machine's backup when the tree looks fresh and a key is
// cached, or (nil, nil) when there is nothing to offer. A backup made before
// a password reset comes back with Stale set: it can't be opened, and the
// caller says so instead of offering it.
func Offer(baseDir, accountsDir string, c *accounts.Client) (*accounts.BackupInfo, error) {
	fresh, err := treeIsFresh(baseDir)
	if err != nil || !fresh {
		return nil, err
	}
	machine, err := MachineHash()
	if err != nil {
		return nil, nil
	}
	kc, err := LoadKeyCache(accountsDir)
	if err != nil || kc == nil {
		return nil, err
	}
	sess, err := accounts.Ensure(accountsDir, c)
	if err != nil || sess == nil {
		return nil, err
	}
	list, err := c.ListBackups(sess.AccessToken)
	if err != nil {
		return nil, err
	}
	var stale *accounts.BackupInfo
	for i := range list {
		if list[i].Machine != machine {
			continue
		}
		if !list[i].Stale {
			return &list[i], nil
		}
		stale = &list[i]
	}
	return stale, nil
}

// Restore downloads, decrypts and unpacks this machine's backup, then
// recreates the folders of registered projects that no longer exist. A
// non-fresh tree is refused unless overwrite is set.
func Restore(baseDir, accountsDir string, c *accounts.Client, overwrite bool) (*RestoreSummary, error) {
	if !overwrite {
		fresh, err := treeIsFresh(baseDir)
		if err != nil {
			return nil, err
		}
		if !fresh {
			return nil, errors.New("this machine already has projects; restoring would replace its settings")
		}
	}
	machine, err := MachineHash()
	if err != nil {
		return nil, fmt.Errorf("identify this machine: %w", err)
	}
	kc, err := LoadKeyCache(accountsDir)
	if err != nil {
		return nil, err
	}
	if kc == nil {
		return nil, errors.New("backup key not available on this machine; log in first")
	}
	sess, err := accounts.Ensure(accountsDir, c)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, errors.New("not logged in")
	}
	blob, keyID, _, stale, err := c.DownloadBackup(sess.AccessToken, machine, "")
	if err != nil {
		return nil, err
	}
	if stale {
		return nil, errors.New("this backup is out of date since the password was reset")
	}
	if keyID != kc.KeyID {
		return nil, errors.New("this backup was made with a different backup key")
	}
	packed, err := Decrypt(blob, kc.DataKey, machine, kc.KeyID)
	if err != nil {
		return nil, fmt.Errorf("decrypt backup: %w", err)
	}
	local := localControlEntry(baseDir)
	if _, err := Unpack(packed, baseDir); err != nil {
		return nil, fmt.Errorf("unpack backup: %w", err)
	}
	if err := pinControlEntry(baseDir, local); err != nil {
		return nil, fmt.Errorf("keep this machine's control pod entry: %w", err)
	}
	sum, err := rematerialize(baseDir)
	if err != nil {
		return nil, err
	}
	if err := markRestored(baseDir, kc.KeyID); err != nil {
		return sum, fmt.Errorf("record the restore: %w", err)
	}
	return sum, nil
}

// localControlEntry returns this machine's raw control pod registry entry,
// or nil when there is none.
func localControlEntry(baseDir string) json.RawMessage {
	data, err := os.ReadFile(filepath.Join(baseDir, "projects.json"))
	if err != nil {
		return nil
	}
	var r struct {
		Projects map[string]json.RawMessage `json:"projects"`
	}
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	raw, ok := r.Projects[controlPodName]
	if !ok {
		return nil
	}
	var e registryEntry
	if json.Unmarshal(raw, &e) != nil || !isControlEntry(baseDir, controlPodName, e) {
		return nil
	}
	return raw
}

// pinControlEntry rewrites the freshly unpacked projects.json so the control
// pod's entry is this machine's own: the backup's one is dropped (unless it
// already points at this machine's control dir) and local, if any, put back.
func pinControlEntry(baseDir string, local json.RawMessage) error {
	path := filepath.Join(baseDir, "projects.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return err
	}
	var projects map[string]json.RawMessage
	if raw, ok := top["projects"]; ok {
		if err := json.Unmarshal(raw, &projects); err != nil {
			return err
		}
	}
	if projects == nil {
		projects = map[string]json.RawMessage{}
	}
	if theirs, ok := projects[controlPodName]; ok {
		var e registryEntry
		if json.Unmarshal(theirs, &e) != nil || !isControlEntry(baseDir, controlPodName, e) {
			delete(projects, controlPodName)
		}
	}
	if local != nil {
		projects[controlPodName] = local
	}
	if top["projects"], err = json.Marshal(projects); err != nil {
		return err
	}
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, out)
}

// confinedProjectPath reports why p may not be a restore target, or "" when
// it is a clean path inside the home directory and outside its dot folders.
func confinedProjectPath(p string) string {
	if !filepath.IsAbs(p) {
		return "no absolute folder path recorded"
	}
	if filepath.Clean(p) != p {
		return "folder path is not clean"
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "home folder unknown"
	}
	rel, err := filepath.Rel(filepath.Clean(home), p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "folder is outside the home folder"
	}
	if strings.HasPrefix(strings.SplitN(rel, string(filepath.Separator), 2)[0], ".") {
		return "folder is inside a hidden home folder"
	}
	return ""
}

func rematerialize(baseDir string) (*RestoreSummary, error) {
	projects, err := readRegistry(baseDir)
	if err != nil {
		return nil, err
	}
	sum := &RestoreSummary{}
	for name, e := range projects {
		if isControlEntry(baseDir, name, e) {
			continue
		}
		sum.Projects++
		skip := func(why string) { sum.Skipped = append(sum.Skipped, name+": "+why) }

		if name == "" || name != filepath.Base(name) || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			skip("unsafe project name")
			continue
		}
		if why := confinedProjectPath(e.Path); why != "" {
			skip(why)
			continue
		}
		if _, err := os.Lstat(e.Path); err == nil {
			skip("folder already exists, left untouched")
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			skip(err.Error())
			continue
		}
		backupDir := filepath.Join(baseDir, "backups", name)
		if _, err := os.Stat(filepath.Join(backupDir, "tainer.yaml")); err != nil {
			skip("no saved settings to restore from")
			continue
		}
		if err := os.MkdirAll(filepath.Dir(e.Path), 0o755); err != nil {
			skip(err.Error())
			continue
		}
		if err := os.Mkdir(e.Path, 0o755); err != nil {
			skip(err.Error())
			continue
		}
		sum.Rematerialized++

		var gitCfg []byte
		for _, rel := range config.ProjectConfigFiles() {
			data, err := os.ReadFile(filepath.Join(backupDir, filepath.FromSlash(rel)))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				skip(fmt.Sprintf("read saved %s: %v", rel, err))
				continue
			}
			if rel == ".git/config" {
				gitCfg = data
				continue
			}
			mode := os.FileMode(0o644)
			if rel == ".env" || rel == ".tainer-authorized_keys" {
				mode = 0o600
			}
			if err := os.WriteFile(filepath.Join(e.Path, rel), data, mode); err != nil {
				skip(fmt.Sprintf("write %s: %v", rel, err))
			}
		}
		if gitCfg == nil {
			continue
		}
		if err := installGitConfig(e.Path, gitCfg); err != nil {
			skip(".git/config not restored: " + err.Error())
			continue
		}
		sum.GitRemotes++
	}
	return sum, nil
}

// installGitConfig initialises a repository in dir and replaces the config
// git init wrote with the backed-up one.
func installGitConfig(dir string, cfg []byte) error {
	git, err := exec.LookPath("git")
	if err != nil {
		return errors.New("git is not installed")
	}
	var out bytes.Buffer
	cmd := exec.Command(git, "init", "--quiet")
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_DIR=") && !strings.HasPrefix(kv, "GIT_WORK_TREE=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git init failed: %s", strings.TrimSpace(out.String()))
	}
	return os.WriteFile(filepath.Join(dir, ".git", "config"), cfg, 0o644)
}
