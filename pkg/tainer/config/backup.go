package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BackupsDir returns the path to the backups directory.
func BackupsDir() string {
	return filepath.Join(BaseDir(), "backups")
}

// BackupProjectDir returns the path for a specific project's backup directory.
func BackupProjectDir(projectName string) string {
	return filepath.Join(BackupsDir(), projectName)
}

// BackupMetadata holds information about a config backup.
type BackupMetadata struct {
	Project  string `json:"project"`
	Path     string `json:"path"`
	BackedUp string `json:"backed_up"`
}

// configFiles lists all project config files to back up.
var configFiles = []string{
	"tainer.yaml",
	".env",
	".tainer-authorized_keys",
	".tainer.local.yaml",
	".git/config",
}

// ProjectConfigFiles returns the project-relative paths that are backed up
// for every project.
func ProjectConfigFiles() []string {
	return append([]string(nil), configFiles...)
}

// Backup copies project config files from projectDir into the backup location
// for the given project name under BaseDir(). See BackupTo.
func Backup(projectName, projectDir string) error {
	return BackupTo(BaseDir(), projectName, projectDir)
}

// BackupTo copies project config files from projectDir into
// baseDir/backups/<projectName>, overwriting any previous copy. Files that are
// already identical are left alone, and metadata.json is only rewritten when
// something changed, so repeated calls leave the tree byte-for-byte stable.
// Copies are written 0600 in 0700 directories: .env and authorized keys are
// secrets.
func BackupTo(baseDir, projectName, projectDir string) error {
	backupDir := filepath.Join(baseDir, "backups", projectName)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return fmt.Errorf("creating backup directory: %w", err)
	}
	_ = os.Chmod(backupDir, 0o700)

	// tainer.yaml is required
	changed, err := syncFile(filepath.Join(projectDir, "tainer.yaml"), filepath.Join(backupDir, "tainer.yaml"))
	if err != nil {
		return fmt.Errorf("backing up tainer.yaml: %w", err)
	}

	// Back up optional config files
	for _, name := range configFiles[1:] {
		src := filepath.Join(projectDir, filepath.FromSlash(name))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		c, err := syncFile(src, filepath.Join(backupDir, filepath.FromSlash(name)))
		if err != nil {
			return fmt.Errorf("backing up %s: %w", name, err)
		}
		changed = changed || c
	}

	metaPath := filepath.Join(backupDir, "metadata.json")
	if prev, err := readMetadata(metaPath); !changed && err == nil && prev.Project == projectName && prev.Path == projectDir {
		return nil
	}
	meta := BackupMetadata{
		Project:  projectName,
		Path:     projectDir,
		BackedUp: time.Now().UTC().Format(time.RFC3339),
	}
	metaData, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshalling metadata: %w", err)
	}
	if err := os.WriteFile(metaPath, metaData, 0o600); err != nil {
		return fmt.Errorf("writing metadata: %w", err)
	}
	return nil
}

func readMetadata(path string) (*BackupMetadata, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var meta BackupMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// syncFile copies src to dst (0600) unless dst already holds the same bytes
// with mode 0600. It reports whether dst was written.
func syncFile(src, dst string) (bool, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	if cur, err := os.ReadFile(dst); err == nil && bytes.Equal(cur, data) {
		if fi, err := os.Stat(dst); err == nil && fi.Mode().Perm() == 0o600 {
			return false, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return false, err
	}
	return true, os.Chmod(dst, 0o600)
}

// Restore copies all backed-up config files back into projectDir.
// Returns the list of files that were restored.
func Restore(projectName, projectDir string) ([]string, error) {
	backupDir := BackupProjectDir(projectName)

	yamlSrc := filepath.Join(backupDir, "tainer.yaml")
	if _, err := os.Stat(yamlSrc); err != nil {
		return nil, fmt.Errorf("no backup found for project %q", projectName)
	}

	var restored []string
	for _, name := range configFiles {
		src := filepath.Join(backupDir, name)
		if _, err := os.Stat(src); err == nil {
			if err := copyFile(src, filepath.Join(projectDir, name)); err != nil {
				return restored, fmt.Errorf("restoring %s: %w", name, err)
			}
			restored = append(restored, name)
		}
	}

	return restored, nil
}

// RestoreFiles copies only the specified files from backup into projectDir.
func RestoreFiles(projectName, projectDir string, files []string) ([]string, error) {
	backupDir := BackupProjectDir(projectName)
	var restored []string
	for _, name := range files {
		src := filepath.Join(backupDir, name)
		if _, err := os.Stat(src); err == nil {
			if err := copyFile(src, filepath.Join(projectDir, name)); err != nil {
				return restored, fmt.Errorf("restoring %s: %w", name, err)
			}
			restored = append(restored, name)
		}
	}
	return restored, nil
}

// MissingWithBackup returns config files that are missing from projectDir but exist in backup.
func MissingWithBackup(projectName, projectDir string) []string {
	backupDir := BackupProjectDir(projectName)
	var missing []string
	for _, name := range configFiles {
		projPath := filepath.Join(projectDir, name)
		backupPath := filepath.Join(backupDir, name)
		if _, err := os.Stat(projPath); os.IsNotExist(err) {
			if _, err := os.Stat(backupPath); err == nil {
				missing = append(missing, name)
			}
		}
	}
	return missing
}

// BackedUpFiles returns which config files exist in the backup for a project.
func BackedUpFiles(projectName string) []string {
	backupDir := BackupProjectDir(projectName)
	var files []string
	for _, name := range configFiles {
		if _, err := os.Stat(filepath.Join(backupDir, name)); err == nil {
			files = append(files, name)
		}
	}
	return files
}

// BackupExists checks whether a backup exists for the given project name.
func BackupExists(projectName string) bool {
	yamlPath := filepath.Join(BackupProjectDir(projectName), "tainer.yaml")
	_, err := os.Stat(yamlPath)
	return err == nil
}

// LoadBackupMetadata reads the metadata for a project backup.
func LoadBackupMetadata(projectName string) (*BackupMetadata, error) {
	return readMetadata(filepath.Join(BackupProjectDir(projectName), "metadata.json"))
}

// FindBackupForPath returns the project name if any backup's metadata.path matches
// the given directory. Returns ("", false) if no match.
func FindBackupForPath(dir string) (string, bool) {
	backupsDir := BackupsDir()
	entries, err := os.ReadDir(backupsDir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		meta, err := LoadBackupMetadata(entry.Name())
		if err != nil {
			continue
		}
		if meta.Path == dir {
			return meta.Project, true
		}
	}
	return "", false
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}
