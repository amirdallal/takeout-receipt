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
	return &Folder{root: abs, files: map[string]string{}}, nil
}

// Folder is an opened folder target. Refs are the target-relative, "/"-separated paths it listed.
type Folder struct {
	root  string
	mu    sync.Mutex
	files map[string]string // ref -> absolute path, filled by Assets; Open accepts only these
}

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
		err := filepath.WalkDir(f.root, func(full string, d fs.DirEntry, werr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if werr != nil {
				if full == f.root {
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
			ref := filepath.ToSlash(rel)
			f.mu.Lock()
			f.files[ref] = full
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

// Open implements target.Target. It opens, read-only, only a file that Assets listed.
func (f *Folder) Open(_ context.Context, ref string) (io.ReadCloser, error) {
	f.mu.Lock()
	full, ok := f.files[ref]
	f.mu.Unlock()
	if !ok {
		return nil, &target.AccessError{Reason: ReasonUnknownFile, Err: fmt.Errorf("%q was not listed", ref)}
	}
	return os.Open(full)
}

// Close implements target.Target.
func (f *Folder) Close() error { return nil }
