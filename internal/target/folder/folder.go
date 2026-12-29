// Package folder is the plain-folder target: the folder a person copied their photos into.
//
// It only reads. It walks the folder without following symbolic links or junctions, opens files
// read-only, never writes and never touches a network. It reports each file's name and size and
// can stream its bytes; it does not report capture times or digests (a plain folder has none to
// report), so the engine computes what it needs, and only for candidates
// (docs/ARCHITECTURE.md, data flow step 4).
package folder

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/amirdallal/takeout-receipt/internal/target"
)

// Kind is the registered target kind.
const Kind = "folder"

// FieldPath is the name of the one input this target needs.
const FieldPath = "path"

// Reason codes of an *target.AccessError from Open.
const (
	ReasonNotFound    = "target_not_found"
	ReasonNotADir     = "target_not_a_folder"
	ReasonUnreadable  = "target_unreadable"
	ReasonUnknownFile = "target_unknown_file"
)

func init() { target.Register(Factory{}) }

// Factory opens folder targets.
type Factory struct{}

// Kind implements target.Factory.
func (Factory) Kind() string { return Kind }

// Spec implements target.Factory.
func (Factory) Spec() []target.Field {
	return []target.Field{{Name: FieldPath, LabelCode: "target_folder_path", Kind: target.FieldPath, Required: true}}
}

// Open implements target.Factory. It fails with an *target.AccessError when the folder cannot
// be used at all.
func (Factory) Open(_ context.Context, v target.Values) (target.Target, error) {
	root := v.Plain[FieldPath]
	if root == "" {
		return nil, &target.AccessError{Reason: ReasonNotFound, Err: errors.New("no folder given")}
	}
	fi, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, &target.AccessError{Reason: ReasonNotFound, Err: err}
	case err != nil:
		return nil, &target.AccessError{Reason: ReasonUnreadable, Err: err}
	case !fi.IsDir():
		return nil, &target.AccessError{Reason: ReasonNotADir, Err: fmt.Errorf("%s is not a folder", root)}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, &target.AccessError{Reason: ReasonUnreadable, Err: err}
	}
	// The folder the person named may itself be a link (a common macOS layout): resolve it once,
	// so the walk lists the folder it points at. Links below it are still not followed.
	// If it cannot be resolved (Stat above already worked), walk it as given.
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	walk := abs
	if li, err := os.Lstat(abs); err == nil && !li.IsDir() {
		// Still a link after EvalSymlinks: a Windows junction. A trailing separator makes the
		// walk's first Lstat follow it.
		walk = abs + string(filepath.Separator)
	}
	// A folder that cannot be listed is refused now, not after the whole export has been read.
	if _, err := os.ReadDir(walk); err != nil {
		return nil, &target.AccessError{Reason: ReasonUnreadable, Err: err}
	}
	return &Folder{root: abs, walk: walk, files: map[string]listed{}}, nil
}

// Folder is an opened folder target. Refs are the target-relative, "/"-separated paths it listed.
type Folder struct {
	root  string
	walk  string // root as given to the walk
	mu    sync.Mutex
	files map[string]listed // filled by Assets; Open accepts only these
}

// listed is a file as Assets saw it.
type listed struct {
	full string
	fi   fs.FileInfo
}

// ErrChanged means a listed file was replaced, or became a link, between listing and reading.
var ErrChanged = errors.New("folder: file changed since it was listed")

// safeName is what a receipt may carry as the folder's name.
var safeName = regexp.MustCompile(`^[^/\\@?#:]+$`)

// Describe implements target.Target. Name is the folder's base name, left empty when it cannot
// be written into a receipt (a drive root, for example).
func (f *Folder) Describe() target.Description {
	name := filepath.Base(f.root)
	if !safeName.MatchString(name) {
		name = ""
	}
	return target.Description{
		Kind:         Kind,
		Name:         name,
		Capabilities: []target.Capability{target.CapBytes, target.CapName},
	}
}

// Assets implements target.Target: every regular file under the folder, in lexical order.
// Symbolic links, junctions and other special files are not followed and not listed. A file or
// subfolder that cannot be read is yielded as an error and the walk goes on.
func (f *Folder) Assets(ctx context.Context) iter.Seq2[target.Asset, error] {
	return func(yield func(target.Asset, error) bool) {
		stop := errors.New("stop")
		err := filepath.WalkDir(f.walk, func(full string, d fs.DirEntry, werr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if werr != nil {
				if full == f.walk {
					return werr
				}
				if !yield(target.Asset{}, fmt.Errorf("folder: %w", werr)) {
					return stop
				}
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				// A link, junction or other reparse point (a cloud placeholder, say) is not
				// followed. A link that resolves inside the folder adds nothing: its target is
				// listed under its own path. Any other may hide a photo: report it as unlisted.
				if f.inside(full) {
					return nil
				}
				if !yield(target.Asset{}, fmt.Errorf("folder: %s is a link, not followed", full)) {
					return stop
				}
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(f.root, full)
			if err != nil {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				if !yield(target.Asset{}, fmt.Errorf("folder: %w", err)) {
					return stop
				}
				return nil
			}
			// Fix the file's identity now: on volumes without file ids in the directory listing
			// (FAT, exFAT, some network shares) Windows would otherwise read it lazily, inside
			// Open's SameFile, after any swap (A-9).
			os.SameFile(fi, fi)
			ref := filepath.ToSlash(rel)
			f.mu.Lock()
			f.files[ref] = listed{full: full, fi: fi}
			f.mu.Unlock()
			a := target.Asset{Ref: ref, Path: ref, Name: d.Name(), Size: fi.Size(), State: target.StateActive}
			if !yield(a, nil) {
				return stop
			}
			return nil
		})
		if err != nil && !errors.Is(err, stop) {
			yield(target.Asset{}, &target.AccessError{Reason: ReasonUnreadable, Err: err})
		}
	}
}

// inside reports whether link resolves to an existing file or folder within the folder.
func (f *Folder) inside(link string) bool {
	to, err := filepath.EvalSymlinks(link)
	if err != nil || to == filepath.Clean(link) { // unresolved: a junction or reparse point
		return false
	}
	rel, err := filepath.Rel(f.root, to)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
		!filepath.IsAbs(rel)
}

// Open implements target.Target. It opens, read-only, only a file that Assets listed, and only
// while it is still that file: a regular file with the listed identity, size and modification
// time. A file replaced since (by another file, or by a link to one anywhere) fails with
// ErrChanged, so bytes from outside the folder can never be read as the listed file.
func (f *Folder) Open(_ context.Context, ref string) (io.ReadCloser, error) {
	f.mu.Lock()
	l, ok := f.files[ref]
	f.mu.Unlock()
	if !ok {
		return nil, &target.AccessError{Reason: ReasonUnknownFile, Err: fmt.Errorf("%q was not listed", ref)}
	}
	if fi, err := os.Lstat(l.full); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q", ErrChanged, ref)
	}
	file, err := os.Open(l.full)
	if err != nil {
		return nil, err
	}
	fi, err := file.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != l.fi.Size() ||
		!fi.ModTime().Equal(l.fi.ModTime()) || !os.SameFile(fi, l.fi) {
		file.Close()
		return nil, fmt.Errorf("%w: %q", ErrChanged, ref)
	}
	return file, nil
}

// Close implements target.Target.
func (f *Folder) Close() error { return nil }
