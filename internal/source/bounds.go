package source

import (
	"archive/zip"
	"errors"
	"io"
	"math"
)

// Expansion ceiling of one zip entry (A-19, B-11). The declared size is chosen by whoever wrote
// the archive, and boundedReader only holds a stream to it, so a small entry declaring terabytes
// could keep a worker hashing for as long as it likes. An entry may expand to at most
// MaxExpansionRatio times its compressed size, plus ExpansionSlack bytes, which no photo or
// video comes near (they are already compressed); a larger declared size is that entry's error.
const (
	MaxExpansionRatio = 100
	ExpansionSlack    = 256 << 20
)

var (
	errSizeOverflow = errors.New("declared size does not fit a signed 64-bit integer")
	errExpansion    = errors.New("declared size beyond the expansion ceiling")
)

// checkSize rejects a zip entry whose declared size is not representable or exceeds the
// expansion ceiling, before any byte of it is read.
func checkSize(f *zip.File) error {
	if f.UncompressedSize64 > math.MaxInt64 || f.CompressedSize64 > math.MaxInt64 {
		return errSizeOverflow
	}
	limit := uint64(ExpansionSlack)
	if f.CompressedSize64 <= (math.MaxInt64-limit)/MaxExpansionRatio {
		limit += f.CompressedSize64 * MaxExpansionRatio
	} else {
		limit = math.MaxInt64
	}
	if f.UncompressedSize64 > limit {
		return errExpansion
	}
	return nil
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
