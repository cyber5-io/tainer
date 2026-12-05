package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func writeFile(t *testing.T, base, rel, content string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(base, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func tarNames(t *testing.T, blob []byte) []string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			names = append(names, h.Name)
		}
	}
	sort.Strings(names)
	return names
}

func TestPackPacksOnlyAllowlist(t *testing.T) {
	base := t.TempDir()
	writeFile(t, base, "networks.json", "{}", 0o600)
	writeFile(t, base, "projects.json", "[]", 0o600)
	writeFile(t, base, "keys/tainer_rsa", "k", 0o600)
	writeFile(t, base, "keys/rsa.lock", "x", 0o600)
	writeFile(t, base, "keys/rsa.log", "x", 0o600)
	writeFile(t, base, "keys/rsa.bak1", "x", 0o600)
	writeFile(t, base, "templates/a/b.txt", "t", 0o644)
	writeFile(t, base, "backups/b1", "b", 0o600)
	writeFile(t, base, "certs/x", "c", 0o600)
	writeFile(t, base, "account.json", "{}", 0o600)
	writeFile(t, base, "foo.lock", "x", 0o600)
	writeFile(t, base, "foo.log", "x", 0o600)

	blob, _, err := Pack(base)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"backups/b1", "keys/tainer_rsa", "manifest.json", "networks.json", "projects.json", "templates/a/b.txt"}
	if got := tarNames(t, blob); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
}

func TestPackUnpackRoundTrip(t *testing.T) {
	src := t.TempDir()
	writeFile(t, src, "projects.json", `[{"name":"a"}]`, 0o644)
	writeFile(t, src, "keys/tainer_rsa", "secret\x00bytes", 0o644)
	writeFile(t, src, "templates/x/y.txt", "tmpl", 0o755)

	blob, _, err := Pack(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, err := Unpack(blob, dst); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"projects.json", "keys/tainer_rsa", "templates/x/y.txt"} {
		want, _ := os.ReadFile(filepath.Join(src, rel))
		got, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s content mismatch", rel)
		}
		fi, _ := os.Stat(filepath.Join(dst, rel))
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, want 0600", rel, fi.Mode().Perm())
		}
	}
	fi, _ := os.Stat(filepath.Join(dst, "keys"))
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("keys dir mode = %v, want 0700", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dst, "manifest.json")); err == nil {
		t.Error("manifest.json should not be written to disk")
	}
}

func buildTar(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: 4, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte("evil"))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestUnpackRefusesTraversal(t *testing.T) {
	cases := map[string][]string{
		"dotdot":   {"../evil"},
		"nested":   {"keys/../../evil"},
		"absolute": {"/abs"},
		"after-ok": {"projects.json", "../evil"},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			base := filepath.Join(parent, "base")
			if err := os.Mkdir(base, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := Unpack(buildTar(t, entries...), base); err == nil {
				t.Fatal("expected error")
			}
			if _, err := os.Stat(filepath.Join(parent, "evil")); err == nil {
				t.Error("file written outside baseDir")
			}
			if _, err := os.Stat("/abs"); err == nil {
				t.Error("absolute path written")
			}
			if ents, _ := os.ReadDir(base); len(ents) != 0 {
				t.Errorf("baseDir not empty: %v", ents)
			}
		})
	}
}

func TestManifestCountsProjects(t *testing.T) {
	base := t.TempDir()
	writeFile(t, base, "projects.json", `[{"name":"a"},{"name":"b"}]`, 0o600)
	blob, m, err := Pack(base)
	if err != nil {
		t.Fatal(err)
	}
	if m.Projects != 2 {
		t.Errorf("Projects = %d, want 2", m.Projects)
	}
	if m.Files != 1 {
		t.Errorf("Files = %d, want 1", m.Files)
	}
	um, err := Unpack(blob, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if um.Projects != 2 {
		t.Errorf("unpacked Projects = %d, want 2", um.Projects)
	}
}

func TestAllowlistIsCopy(t *testing.T) {
	a := Allowlist()
	a[0] = "zzz"
	if Allowlist()[0] == "zzz" {
		t.Error("Allowlist must return a copy")
	}
}

func TestManifestCountsWrapperShape(t *testing.T) {
	base := t.TempDir()
	writeFile(t, base, "projects.json", `{"projects":{"a":{"type":"php"},"b":{"type":"nodejs"}}}`, 0o600)
	_, m, err := Pack(base)
	if err != nil {
		t.Fatal(err)
	}
	if m.Projects != 2 {
		t.Errorf("Projects = %d, want 2", m.Projects)
	}
}
