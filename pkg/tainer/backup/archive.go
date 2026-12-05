// Package backup packs an allowlist of the tainer config tree into a tar.gz
// and unpacks such archives safely.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const manifestName = "manifest.json"

// maxUnpackBytes bounds the total decompressed size accepted by Unpack.
const maxUnpackBytes = 256 << 20

// allowlist names the only top-level entries of the config tree that are backed up.
var allowlist = []string{"networks.json", "projects.json", "backups", "keys", "templates"}

// Allowlist returns a copy of the top-level entries that are backed up.
func Allowlist() []string {
	return append([]string(nil), allowlist...)
}

// Manifest describes the contents of a backup archive.
type Manifest struct {
	Projects  int
	Files     int
	Hostname  string
	CreatedAt time.Time
}

func excluded(name string) bool {
	return strings.HasSuffix(name, ".lock") || strings.HasSuffix(name, ".log") || strings.Contains(name, ".bak")
}

func inAllowlist(rel string) bool {
	top := strings.SplitN(rel, "/", 2)[0]
	for _, a := range allowlist {
		if a == top {
			return true
		}
	}
	return false
}

type packedFile struct {
	rel  string
	abs  string
	mode fs.FileMode
}

// Pack archives the allowlisted entries under baseDir as a tar.gz.
func Pack(baseDir string) ([]byte, Manifest, error) {
	var files []packedFile
	for _, name := range allowlist {
		root := filepath.Join(baseDir, name)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == root && os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			if excluded(d.Name()) || !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(baseDir, p)
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			files = append(files, packedFile{rel: filepath.ToSlash(rel), abs: p, mode: info.Mode().Perm()})
			return nil
		})
		if err != nil {
			return nil, Manifest{}, fmt.Errorf("walk %s: %w", name, err)
		}
	}

	host, _ := os.Hostname()
	m := Manifest{Files: len(files), Hostname: host, CreatedAt: time.Now().UTC()}
	if data, err := os.ReadFile(filepath.Join(baseDir, "projects.json")); err == nil {
		m.Projects = countProjects(data)
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	mj, err := json.Marshal(m)
	if err != nil {
		return nil, Manifest{}, err
	}
	if err := writeEntry(tw, manifestName, 0o600, mj); err != nil {
		return nil, Manifest{}, err
	}
	for _, f := range files {
		data, err := os.ReadFile(f.abs)
		if err != nil {
			return nil, Manifest{}, err
		}
		if err := writeEntry(tw, f.rel, f.mode, data); err != nil {
			return nil, Manifest{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, Manifest{}, err
	}
	if err := gz.Close(); err != nil {
		return nil, Manifest{}, err
	}
	return buf.Bytes(), m, nil
}

func writeEntry(tw *tar.Writer, name string, mode fs.FileMode, data []byte) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(mode), Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// countProjects accepts projects.json as the real wrapper {"projects": {name: ...}},
// a JSON array, or a plain object keyed by project.
func countProjects(data []byte) int {
	var arr []json.RawMessage
	if json.Unmarshal(data, &arr) == nil {
		return len(arr)
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) == nil {
		if raw, ok := obj["projects"]; ok {
			var inner map[string]json.RawMessage
			if json.Unmarshal(raw, &inner) == nil {
				return len(inner)
			}
		}
		return len(obj)
	}
	return 0
}

type unpackEntry struct {
	rel  string
	data []byte
}

// Unpack validates the whole archive, then writes its entries under baseDir
// via temp file and rename (dirs 0700, files 0600). Nothing is written if any
// entry is unsafe or outside the allowlist.
func Unpack(blob []byte, baseDir string) (Manifest, error) {
	gz, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return Manifest{}, fmt.Errorf("open archive: %w", err)
	}
	tr := tar.NewReader(gz)

	var (
		m       Manifest
		entries []unpackEntry
		total   int64
	)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Manifest{}, fmt.Errorf("read archive: %w", err)
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return Manifest{}, fmt.Errorf("unsupported entry type for %q", h.Name)
		}
		rel, err := cleanEntryName(h.Name)
		if err != nil {
			return Manifest{}, err
		}
		total += h.Size
		if total > maxUnpackBytes {
			return Manifest{}, fmt.Errorf("archive too large")
		}
		data, err := io.ReadAll(io.LimitReader(tr, h.Size+1))
		if err != nil {
			return Manifest{}, fmt.Errorf("read %q: %w", h.Name, err)
		}
		if int64(len(data)) != h.Size {
			return Manifest{}, fmt.Errorf("size mismatch for %q", h.Name)
		}
		if rel == manifestName {
			if err := json.Unmarshal(data, &m); err != nil {
				return Manifest{}, fmt.Errorf("invalid manifest: %w", err)
			}
			continue
		}
		if !inAllowlist(rel) {
			return Manifest{}, fmt.Errorf("unexpected entry %q", h.Name)
		}
		entries = append(entries, unpackEntry{rel: rel, data: data})
	}

	for _, e := range entries {
		if err := writeAtomic(filepath.Join(baseDir, filepath.FromSlash(e.rel)), e.data); err != nil {
			return Manifest{}, err
		}
	}
	return m, nil
}

func cleanEntryName(name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || filepath.IsAbs(name) {
		return "", fmt.Errorf("unsafe path %q in archive", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("unsafe path %q in archive", name)
		}
	}
	c := path.Clean(name)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("unsafe path %q in archive", name)
	}
	return c, nil
}

func writeAtomic(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".restore-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		cleanup()
		return err
	}
	return nil
}
