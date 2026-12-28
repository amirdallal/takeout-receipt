package source

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
)

// errNotRegular is the error inside an *EntryError for a symbolic link or other non-regular
// file: the walk never follows one, so it cannot lead outside the folder.
var errNotRegular = errors.New("not a regular file")

// ErrFolderOfParts is returned by Open for a folder that holds the zip parts themselves. Read as
// an unpacked export, every zip would count as an item that is missing from the target.
var ErrFolderOfParts = errors.New("this folder holds the Takeout zip parts")

type folderSource struct {
	root string
	desc Description
}

func openFolder(root string) (*folderSource, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &folderSource{root: abs, desc: Description{Kind: KindFolder, Name: filepath.Base(abs)}}, nil
}

func (s *folderSource) Describe() Description { return s.desc }
func (s *folderSource) Parts() []Part         { return nil }
func (s *folderSource) Close() error          { return nil }

// Entries walks the folder in lexical order. Paths are relative to the folder, "/"-separated.
// Each entry's opener keeps the walked OS path, so an entry's name is never turned back into a
// filesystem path.
func (s *folderSource) Entries(ctx context.Context) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		stop := errors.New("stop")
		err := filepath.WalkDir(s.root, func(full string, d fs.DirEntry, werr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			rel := "."
			if r, err := filepath.Rel(s.root, full); err == nil {
				rel = escapeInvalid(filepath.ToSlash(r)) // a label only: the opener keeps full
			}
			if werr != nil {
				if full == s.root {
					return werr
				}
				ee := &EntryError{Path: rel, Reason: ReasonUnreadable, Err: werr}
				if !yield(Entry{Path: rel}, ee) {
					return stop
				}
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				ee := &EntryError{Path: rel, Reason: ReasonUnreadable, Err: errNotRegular}
				if !yield(Entry{Path: rel}, ee) {
					return stop
				}
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				ee := &EntryError{Path: rel, Reason: ReasonUnreadable, Err: err}
				if !yield(Entry{Path: rel}, ee) {
					return stop
				}
				return nil
			}
			if !yield(folderEntry(full, rel, fi), nil) {
				return stop
			}
			return nil
		})
		if err != nil && !errors.Is(err, stop) {
			yield(Entry{}, err)
		}
	}
}

func folderEntry(full, rel string, fi fs.FileInfo) Entry {
	size := fi.Size()
	return NewEntry("", rel, size, fi.ModTime(), 0, func() (io.ReadCloser, error) {
		f, err := os.Open(full)
		if err != nil {
			return nil, &EntryError{Path: rel, Reason: ReasonUnreadable, Err: err}
		}
		return &boundedReader{rc: f, left: size, path: rel, reason: ReasonUnreadable}, nil
	})
}

// partIn returns the name of the first Takeout zip part directly in dir, or "". A folder that
// cannot be listed returns "": the walk reports that failure.
func partIn(dir string) string {
	des, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, de := range des {
		if _, ok := ParsePartName(de.Name()); ok && !de.IsDir() {
			return de.Name()
		}
	}
	return ""
}
