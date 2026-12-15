package folder

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/target"
)

// Tests named after the findings of the two outside audits of 2026-12-15 (A-n, B-n).

// linkDir makes link point at the folder dst: a symbolic link, or on Windows without the right
// to make one, a junction. It reports whether it could.
func linkDir(dst, link string) bool {
	if os.Symlink(dst, link) == nil {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	return exec.Command("cmd", "/c", "mklink", "/J", link, dst).Run() == nil
}

func list(t *testing.T, tg target.Target) (refs []string, errs []error) {
	t.Helper()
	for a, err := range tg.Assets(context.Background()) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		refs = append(refs, a.Ref)
	}
	return refs, errs
}

// A-9: a listed file replaced after listing (by another file or a link to one outside the
// folder) is refused on Open instead of being read.
func TestA9OpenChecksListedIdentity(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	write(t, dir, "a.jpg", "aaaa")
	write(t, dir, "b.jpg", "bbbb")
	write(t, outside, "export.jpg", "EEEE")
	tg := open(t, dir)
	list(t, tg)

	// Replaced by a different file of the same size.
	write(t, dir, "repl.tmp", "cccc")
	if err := os.Rename(filepath.Join(dir, "repl.tmp"), filepath.Join(dir, "a.jpg")); err != nil {
		t.Fatal(err)
	}
	if rc, err := tg.Open(context.Background(), "a.jpg"); err == nil {
		b, _ := io.ReadAll(rc)
		rc.Close()
		t.Errorf("replaced file was read: %q", b)
	}

	// Replaced by a link to a file outside the folder.
	if err := os.Remove(filepath.Join(dir, "b.jpg")); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(filepath.Join(outside, "export.jpg"), filepath.Join(dir, "b.jpg")) != nil {
		t.Skip("cannot create file links here: the link-replacement case did not run")
	}
	if rc, err := tg.Open(context.Background(), "b.jpg"); err == nil {
		b, _ := io.ReadAll(rc)
		rc.Close()
		t.Errorf("a link that replaced a listed file was followed: %q", b)
	}
}

// A-13 / B-4: a target path that is itself a link to a folder lists that folder's files.
func TestA13LinkedRootIsResolved(t *testing.T) {
	real := t.TempDir()
	write(t, real, "photo.jpg", "pppp")
	link := filepath.Join(t.TempDir(), "Photos")
	if !linkDir(real, link) {
		t.Skip("cannot create links here")
	}
	refs, errs := list(t, open(t, link))
	if len(errs) != 0 || len(refs) != 1 || refs[0] != "photo.jpg" {
		t.Fatalf("refs %v, errors %v", refs, errs)
	}
}

// B-4: a link inside the folder is not followed, but it is not silently dropped either: it is
// reported as a part of the folder that could not be listed, so nothing is called lost while a
// photo might sit behind it.
func TestB4LinkInsideIsAListingError(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	write(t, dir, "a.jpg", "a")
	write(t, outside, "elsewhere.jpg", "e")
	if !linkDir(outside, filepath.Join(dir, "linked")) { // a linked folder that holds a photo
		t.Skip("cannot create links here")
	}
	refs, errs := list(t, open(t, dir))
	if len(refs) != 1 || refs[0] != "a.jpg" {
		t.Errorf("refs %v", refs)
	}
	if len(errs) != 1 {
		t.Errorf("errors %v, want one for the link", errs)
	}
}

// B-4: a link that resolves inside the folder is no listing error: its target is listed under
// its own path, once.
func TestB4LinkWithinFolderIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "sub/a.jpg", "a")
	if os.Symlink(filepath.Join(dir, "sub"), filepath.Join(dir, "again")) != nil ||
		os.Symlink(filepath.Join(dir, "sub", "a.jpg"), filepath.Join(dir, "alias.jpg")) != nil {
		t.Skip("cannot create links here")
	}
	refs, errs := list(t, open(t, dir))
	if len(errs) != 0 || len(refs) != 1 || refs[0] != "sub/a.jpg" {
		t.Fatalf("refs %v, errors %v", refs, errs)
	}
}

// B-15: a file whose full path is longer than Windows' 260-character MAX_PATH is listed and read
// (Go's os package adds the \\?\ prefix to long absolute paths itself).
func TestB15LongPaths(t *testing.T) {
	dir := t.TempDir()
	rel := strings.Repeat("a-rather-long-folder-name/", 12) + "photo.jpg"
	if len(filepath.Join(dir, rel)) <= 260 {
		t.Fatalf("path not long enough: %d", len(filepath.Join(dir, rel)))
	}
	write(t, dir, rel, "long")
	tg := open(t, dir)
	refs, errs := list(t, tg)
	if len(errs) != 0 || len(refs) != 1 || refs[0] != rel {
		t.Fatalf("refs %v, errors %v", refs, errs)
	}
	rc, err := tg.Open(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "long" {
		t.Fatalf("read %q", b)
	}
}
