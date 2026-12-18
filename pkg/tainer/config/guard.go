package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CodeUnsafeFolder is the machine-readable code carried by UnsafeFolderError.
const CodeUnsafeFolder = "unsafe-folder"

// ErrNoHome is wrapped by the error UnsafeProjectDir returns when it can't
// find the home folder to judge a folder against.
var ErrNoHome = errors.New("home folder not found")

// UnsafeFolderError is a folder tainer won't keep a pod in.
type UnsafeFolderError struct {
	Code string
	Dir  string
	Msg  string
	Err  error
}

func (e *UnsafeFolderError) Error() string { return e.Msg }
func (e *UnsafeFolderError) Unwrap() error { return e.Err }

// UnsafeProjectDir is nil when dir is fine to hold a pod. It refuses the home
// folder itself, tainer's own settings folder and ~/.cyberstack, anything
// inside those, and any folder that contains them. Links are resolved first,
// so a symlink to home is home.
func UnsafeProjectDir(dir string) error {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return &UnsafeFolderError{Code: CodeUnsafeFolder, Dir: dir, Err: fmt.Errorf("%w: %v", ErrNoHome, err),
			Msg: "tainer couldn't find your home folder to check this folder is a safe place for a pod. Pick another folder and try again."}
	}
	d := canonicalPath(dir)
	unsafe := d == canonicalPath(home)
	for _, guarded := range []string{BaseDir(), filepath.Join(home, ".cyberstack")} {
		g := canonicalPath(guarded)
		if IsWithin(g, d) || IsWithin(d, g) {
			unsafe = true
		}
	}
	if !unsafe {
		return nil
	}
	return &UnsafeFolderError{Code: CodeUnsafeFolder, Dir: dir,
		Msg: fmt.Sprintf("%s is your home folder or holds tainer's own files, so a pod can't live there. Pick a folder of its own, like a new one inside your home folder.", dir)}
}

// canonicalPath is p made absolute, cleaned and with links resolved as far as
// the path can be: on any resolution error (missing, not a directory,
// unreadable) the nearest resolvable ancestor is resolved and the rest joined
// on, so the result is never less resolved than that ancestor.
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

// IsWithin reports whether p is dir or sits inside it.
func IsWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
