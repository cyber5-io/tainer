package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEveryMenuIconHasItsSVGAndNoneIsSpare(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range menuIcons {
		if !strings.HasPrefix(name, "tm-") || !strings.HasSuffix(name, "-symbolic") {
			t.Errorf("%q: our icons are tm-<name>-symbolic, so GTK recolours them and no theme shadows them", name)
		}
		if seen[name] {
			t.Errorf("%q listed twice", name)
		}
		seen[name] = true
		if _, err := fs.Stat(iconFiles, "assets/icons/"+name+".svg"); err != nil {
			t.Errorf("%q has no SVG: %v", name, err)
		}
	}
	files, err := fs.Glob(iconFiles, "assets/icons/*.svg")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !seen[strings.TrimSuffix(filepath.Base(f), ".svg")] {
			t.Errorf("%s is embedded but no icon constant names it", f)
		}
	}
}

func TestTheWindowOnlyNamesOurOwnIcons(t *testing.T) {
	names := []string{iconPod, iconPodReady, iconDashboard, iconNewPod, iconFolder, iconQuit, iconCancel}
	for _, a := range []podAction{actOpen, actRestart, actStop, actStart, actManage, actUpdate} {
		names = append(names, actionIcon(a))
	}
	for _, s := range []rowSymbol{symbolPulse, symbolCheck, symbolWarning, symbolSync, symbolDownload} {
		names = append(names, symbolIcon(s))
	}
	listed := map[string]bool{}
	for _, n := range menuIcons {
		listed[n] = true
	}
	for _, n := range names {
		if !listed[n] {
			t.Errorf("%q is used by the window but missing from menuIcons", n)
		}
	}
}

var hexColour = regexp.MustCompile(`#[0-9A-Fa-f]{3,8}\b`)

// The icons are original drawings in the Mac's visual language, drawn on a
// 16px grid; their colour is a placeholder GTK replaces, kept mid-grey so a
// recolour failure shows in both schemes.
func TestIconSVGsAreSymbolicSixteenPixelDrawings(t *testing.T) {
	files, _ := fs.Glob(iconFiles, "assets/icons/*.svg")
	if len(files) == 0 {
		t.Fatal("no icons embedded")
	}
	for _, f := range files {
		b, _ := fs.ReadFile(iconFiles, f)
		d := xml.NewDecoder(bytes.NewReader(b))
		root := ""
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Errorf("%s: not well-formed: %v", f, err)
				break
			}
			if se, ok := tok.(xml.StartElement); ok && root == "" {
				root = se.Name.Local
				vb := ""
				for _, a := range se.Attr {
					if a.Name.Local == "viewBox" {
						vb = a.Value
					}
				}
				if vb != "0 0 16 16" {
					t.Errorf("%s: viewBox %q, want 0 0 16 16", f, vb)
				}
			}
		}
		if root != "svg" {
			t.Errorf("%s: root element %q", f, root)
		}
		for _, c := range hexColour.FindAllString(string(b), -1) {
			if c != "#777" {
				t.Errorf("%s: colour %s; use #777", f, c)
			}
		}
		if !strings.Contains(string(b), "#777") {
			t.Errorf("%s: draws with no colour", f)
		}
	}
}

func TestWriteIconsLaysOutEveryIconPrivately(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tainer-menu", "icons")
	for range 2 { // a second start finds the files there and rewrites them
		if err := writeIcons(iconFiles, dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range menuIcons {
		got, err := os.ReadFile(filepath.Join(dir, name+".svg"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, _ := fs.ReadFile(iconFiles, "assets/icons/"+name+".svg")
		if !bytes.Equal(got, want) {
			t.Errorf("%s: written bytes differ from the embedded file", name)
		}
	}
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o700 {
		t.Errorf("icon dir mode %v, want 0700", st.Mode().Perm())
	}
}

func TestIconDirPrefersTheRuntimeDir(t *testing.T) {
	got, err := iconDir("/run/user/1000")
	if err != nil || got != "/run/user/1000/tainer-menu/icons" {
		t.Errorf("got %q, %v", got, err)
	}
}

// Without a runtime directory the icons go to a fresh temp directory of
// our own: a fixed /tmp path is one another local user could plant first.
func TestIconDirFallbackIsFreshAndOurs(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	a, err := iconDir("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := iconDir("")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("two starts got the same guessable directory %q", a)
	}
	st, err := os.Lstat(a)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("fallback dir %q: %v, %v", a, st, err)
	}
	if err := writeIcons(iconFiles, a); err != nil {
		t.Fatalf("icons can't be written to the fallback: %v", err)
	}
}
