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

func openZips(ctx context.Context, path string) (*zipSource, error) {
	dir, base := filepath.Split(path)
	want, ok := ParsePartName(base)
	if !ok {
		return nil, ErrNotTakeout
	}
	if dir == "" {
		dir = "."
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	s := &zipSource{desc: Description{Kind: KindZips, Name: want.Export(), ExportStamp: want.Stamp}}
	for _, de := range des {
		if err := ctx.Err(); err != nil {
			s.Close()
			return nil, err
		}
		pn, ok := ParsePartName(de.Name())
		if !ok || pn.key() != want.key() || de.IsDir() {
			continue
		}
		s.parts = append(s.parts, openPart(filepath.Join(dir, de.Name()), de.Name(), pn.Number))
	}
	sort.Slice(s.parts, func(i, j int) bool { return s.parts[i].Number < s.parts[j].Number })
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
					ee := &EntryError{Path: safePath(f.Name), Reason: ReasonCorrupt, Err: err}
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
	size := int64(f.UncompressedSize64)
	name := f.Name
	return NewEntry(part, name, size, f.Modified, f.CRC32, func() (io.ReadCloser, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, &EntryError{Path: name, Reason: ReasonCorrupt, Err: err}
		}
		return &boundedReader{rc: rc, left: size, path: name, reason: ReasonCorrupt}, nil
	})
}

// boundedReader stops a stream that yields more than its declared size (a zip-bomb guard on top
// of archive/zip's own checks) and turns read failures into *EntryError.
type boundedReader struct {
	rc     io.ReadCloser
	left   int64
	path   string
	reason string // for read failures: ReasonCorrupt in a zip, ReasonUnreadable in a folder
}

var errTooLong = errors.New("entry longer than its declared size")

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		// Probe one byte: a stream that goes on past its declared size is corrupt.
		var one [1]byte
		n, err := b.rc.Read(one[:])
		if n > 0 {
			return 0, &EntryError{Path: b.path, Reason: ReasonCorrupt, Err: errTooLong}
		}
		if err == nil || err == io.EOF {
			return 0, io.EOF
		}
		return 0, &EntryError{Path: b.path, Reason: b.reason, Err: err}
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.rc.Read(p)
	b.left -= int64(n)
	if err != nil && err != io.EOF {
		return n, &EntryError{Path: b.path, Reason: b.reason, Err: err}
	}
	if err == io.EOF && b.left > 0 {
		return n, &EntryError{Path: b.path, Reason: ReasonCorrupt, Err: io.ErrUnexpectedEOF}
	}
	return n, err
}

func (b *boundedReader) Close() error { return b.rc.Close() }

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
