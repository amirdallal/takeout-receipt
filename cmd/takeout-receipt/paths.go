package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The output guard. Paths are compared by file identity (os.SameFile), not by spelling: a
// symbolic link, a Windows junction, a case alias on Windows or macOS, or ".." all name the same
// folder and are caught alike. Every existing ancestor of a path is compared twice, along the
// path as written and along the path with its links resolved, because the operating system
// and filepath.Clean can disagree about "link/..". Anything that cannot be resolved is refused.

// chain returns every existing folder or file on the way from p up to the root, along both
// routes. Missing parts of p are skipped: a file that does not exist yet has no identity.
func chain(p string) ([]os.FileInfo, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	var out []os.FileInfo
	deepest := ""
	for d := abs; ; d = filepath.Dir(d) {
		fi, err := os.Stat(d)
		switch {
		case err == nil:
			out = append(out, fi)
			if deepest == "" {
				deepest = d
			}
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if deepest == "" {
		return nil, fmt.Errorf("no part of %s exists", abs)
	}
	resolved, err := filepath.EvalSymlinks(deepest)
	if err != nil {
		return nil, err
	}
	for d := resolved; ; d = filepath.Dir(d) {
		fi, err := os.Stat(d)
		if err != nil {
			return nil, err
		}
		out = append(out, fi)
		if filepath.Dir(d) == d {
			break
		}
	}
	return out, nil
}

// within reports whether p is root or lies inside it.
func within(p string, root os.FileInfo) (bool, error) {
	c, err := chain(p)
	if err != nil {
		return false, err
	}
	for _, fi := range c {
		if os.SameFile(fi, root) {
			return true, nil
		}
	}
	return false, nil
}

// sameFile reports whether a and b name the same file: the same name (folded on Windows and
// macOS) in the same folder, or one existing file reached two ways.
func sameFile(a, b string) (bool, error) {
	fa, ea := os.Stat(a)
	fb, eb := os.Stat(b)
	if ea == nil && eb == nil {
		return os.SameFile(fa, fb), nil
	}
	if !foldEqual(filepath.Base(a), filepath.Base(b)) {
		return false, nil
	}
	da, err := statDir(filepath.Dir(a))
	if err != nil || da == nil {
		return false, err
	}
	db, err := statDir(filepath.Dir(b))
	if err != nil || db == nil {
		return false, err
	}
	return os.SameFile(da, db), nil
}

// statDir stats a folder that must be compared; a folder that does not exist is nil, no error.
func statDir(p string) (os.FileInfo, error) {
	fi, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return fi, err
}

func foldEqual(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// guardCheck refuses outputs that could replace or land among the inputs of check (review A
// F-1, F-2, F-3; review B F-9): an unpacked export and the target that are the same folder or
// one inside the other; any output inside the export folder, equal to the zip part given or to
// any other zip file next to it, or inside the target; and two outputs that are one file.
// It returns the message for a usage error, or "" when the outputs are safe.
func guardCheck(takeout, target string, outs []string) string {
	src, err := statDir(takeout)
	if err != nil {
		return fmt.Sprintf("cannot tell where --takeout %s is: %v", takeout, err)
	}
	tgt, err := statDir(target)
	if err != nil {
		return fmt.Sprintf("cannot tell where --target %s is: %v", target, err)
	}
	var parts []string
	if src != nil && !src.IsDir() {
		parts = append(parts, takeout)
		entries, _ := os.ReadDir(filepath.Dir(takeout))
		for _, e := range entries {
			if strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
				parts = append(parts, filepath.Join(filepath.Dir(takeout), e.Name()))
			}
		}
	}
	if src != nil && src.IsDir() && tgt != nil {
		a, err1 := within(target, src)
		b, err2 := within(takeout, tgt)
		if err := errors.Join(err1, err2); err != nil {
			return fmt.Sprintf("cannot tell where --takeout and --target are: %v", err)
		}
		if a || b {
			return "--takeout and --target overlap (the same folder, or one inside the other): " +
				"the export would be compared with itself"
		}
	}
	for i, o := range outs {
		if tgt != nil {
			in, err := within(o, tgt)
			if err != nil {
				return fmt.Sprintf("cannot tell where %s is: %v", o, err)
			}
			if in {
				return "--out and --html must not be inside the --target folder: this tool never writes there"
			}
		}
		if src != nil && src.IsDir() {
			in, err := within(o, src)
			if err != nil {
				return fmt.Sprintf("cannot tell where %s is: %v", o, err)
			}
			if in {
				return "--out and --html must not be inside the --takeout folder: this tool never writes there"
			}
		}
		for _, p := range parts {
			same, err := sameFile(o, p)
			if err != nil {
				return fmt.Sprintf("cannot tell where %s is: %v", o, err)
			}
			if same {
				return fmt.Sprintf("%s is a zip file of the --takeout export: this tool never writes there", o)
			}
		}
		for _, other := range outs[:i] {
			same, err := sameFile(o, other)
			if err != nil {
				return fmt.Sprintf("cannot tell where %s is: %v", o, err)
			}
			if same {
				return "--out, --html and the shareable copies must name different files"
			}
		}
	}
	// Only now, with every output known to lie outside both inputs, may a probe file be made.
	for _, o := range outs {
		if msg := writable(o); msg != "" {
			return msg
		}
	}
	return ""
}

// writable refuses an output that cannot be written before the check runs, so a long run does
// not end in exit 3 for a typing slip (advisor review): its folder must exist and take a new
// file, the path must not be a folder, and on Windows its name must not hold ':', which names
// an alternate data stream of another file there.
func writable(o string) string {
	if runtime.GOOS == "windows" && strings.ContainsRune(filepath.Base(o), ':') {
		return fmt.Sprintf("%s: a file name must not contain ':'", o)
	}
	if fi, err := os.Stat(o); err == nil && fi.IsDir() {
		return fmt.Sprintf("%s is a folder: give a file name", o)
	}
	dir := filepath.Dir(o)
	probe, err := os.CreateTemp(dir, ".takeout-receipt-probe-*")
	if err != nil {
		return fmt.Sprintf("cannot write in %s: %v", dir, err)
	}
	probe.Close()
	os.Remove(probe.Name())
	return ""
}
