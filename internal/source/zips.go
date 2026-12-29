package source

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ErrNotTakeout is returned by Open for a file that is not a Takeout zip part.
var ErrNotTakeout = errors.New("source: not a Takeout zip part or folder")

// Open opens the Takeout export at path: one zip part, whose siblings are found by name in the
// same folder, or a folder the parts were unpacked into. Nothing is extracted or written.
func Open(ctx context.Context, path string) (Source, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	if fi.IsDir() {
		part, err := partIn(path)
		if err != nil {
			return nil, fmt.Errorf("source: %w", err)
		}
		if part != "" {
			return nil, fmt.Errorf("source: %w: give one of them, such as %q, or a folder with only the unpacked export in it", ErrFolderOfParts, part)
		}
		return openFolder(path)
	}
	return openZips(ctx, path)
}

type zipPart struct {
	Part
	file *os.File
	zr   *zip.Reader
}

type zipSource struct {
	desc  Description
	parts []*zipPart
}

// errPartNotListed is returned when the part given cannot be found in its own folder's listing.
var errPartNotListed = errors.New("source: the zip part given is not in its folder's listing")

func openZips(ctx context.Context, path string) (*zipSource, error) {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	given, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	// The series key is taken from the part's own spelling in the listing, found by file
	// identity: on a case-insensitive volume the name typed may differ from the name stored, and
	// a key built from the typed name would match no sibling, not even the part itself (A-21).
	type cand struct {
		name string
		pn   PartName
	}
	var cands []cand
	var want PartName
	found := false
	for _, de := range des {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pn, ok := ParsePartName(de.Name())
		if !ok || de.IsDir() {
			continue
		}
		cands = append(cands, cand{de.Name(), pn})
		switch {
		case de.Name() == base:
			want, found = pn, true // the typed spelling wins outright
		case found || !strings.EqualFold(de.Name(), base):
			// Identity is asked only of a name that differs from the typed one by case: some
			// network volumes report no file ids, where every file would "match".
		default:
			if fi, err := os.Stat(filepath.Join(dir, de.Name())); err == nil && os.SameFile(fi, given) {
				want, found = pn, true
			}
		}
	}
	if !found {
		if _, ok := ParsePartName(base); !ok {
			return nil, ErrNotTakeout
		}
		return nil, errPartNotListed
	}
	s := &zipSource{desc: Description{Kind: KindZips, Name: want.Export(), ExportStamp: want.Stamp}}
	for _, c := range cands {
		switch {
		case c.pn.key() == want.key():
			s.parts = append(s.parts, openPart(filepath.Join(dir, c.name), c.name, c.pn.Number))
		case c.pn.Prefix == want.Prefix && c.pn.Stamp == want.Stamp:
			// Another series of the same export: not read, and reported (B-1).
			s.desc.OtherSeriesParts = append(s.desc.OtherSeriesParts, c.name)
		}
	}
	sort.Slice(s.parts, func(i, j int) bool { return s.parts[i].Number < s.parts[j].Number })
	sort.Strings(s.desc.OtherSeriesParts)
	return s, nil
}

// openPart opens one part and reads its central directory. A part that cannot be read is kept,
// marked unreadable: it is an archive-check input, not a reason to stop.
func openPart(full, base string, n int) *zipPart {
	p := &zipPart{Part: Part{Number: n, Name: base}}
	f, err := os.Open(full)
	if err != nil {
		return p
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return p
	}
	p.Size = fi.Size()
	zr, err := zip.NewReader(f, fi.Size())
	// ErrInsecurePath still returns a usable reader; unsafe names are reported per entry.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		f.Close()
		return p
	}
	p.file, p.zr, p.Readable = f, zr, true
	return p
}

func (s *zipSource) Describe() Description { return s.desc }

func (s *zipSource) Parts() []Part {
	out := make([]Part, len(s.parts))
	for i, p := range s.parts {
		out[i] = p.Part
	}
	return out
}

// Entries yields every file entry of every readable part, part by part. Within a part, entries
// come in central-directory order, which for Takeout's streamed zips is the on-disk order.
func (s *zipSource) Entries(ctx context.Context) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		for _, p := range s.parts {
			if !p.Readable {
				continue
			}
			for _, f := range p.zr.File {
				if err := ctx.Err(); err != nil {
					yield(Entry{}, err)
					return
				}
				if f.FileInfo().IsDir() {
					continue
				}
				if err := CheckName(f.Name); err != nil {
					ee := &EntryError{Path: escapeInvalid(safePath(f.Name)), Reason: ReasonCorrupt, Err: err}
					if !yield(Entry{Part: p.Name, Path: ee.Path}, ee) {
						return
					}
					continue
				}
				if err := checkSize(f); err != nil {
					ee := &EntryError{Path: escapeInvalid(f.Name), Reason: ReasonTooLarge, Err: err}
					if !yield(Entry{Part: p.Name, Path: ee.Path}, ee) {
						return
					}
					continue
				}
				if !yield(zipEntry(p.Name, f), nil) {
					return
				}
			}
		}
	}
}

func zipEntry(part string, f *zip.File) Entry {
	size := int64(f.UncompressedSize64) // checkSize has bounded it
	name := escapeInvalid(f.Name)
	return NewEntry(part, name, size, f.Modified, f.CRC32, func() (io.ReadCloser, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, &EntryError{Path: name, Reason: ReasonCorrupt, Err: err}
		}
		return &boundedReader{rc: rc, left: size, path: name, reason: ReasonCorrupt}, nil
	})
}

func (s *zipSource) Close() error {
	var first error
	for _, p := range s.parts {
		if p.file != nil {
			if err := p.file.Close(); err != nil && first == nil {
				first = err
			}
			p.file = nil
		}
	}
	return first
}

// MissingParts returns the part numbers absent between 1 and the highest number found, and that
// highest number. A missing last part cannot be detected: part names carry no total.
func MissingParts(parts []Part) (missing []int, highest int) {
	have := map[int]bool{}
	for _, p := range parts {
		have[p.Number] = true
		highest = max(highest, p.Number)
	}
	for n := 1; n <= highest; n++ {
		if !have[n] {
			missing = append(missing, n)
		}
	}
	return missing, highest
}
