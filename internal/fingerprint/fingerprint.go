package fingerprint

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"errors"
	"hash"
	"io"
)

// Exact returns the hex SHA-256 of every byte r yields. It streams: memory use
// does not grow with the input size.
func Exact(r io.Reader) (sum string, err error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Version is the version of the rules Content follows (docs/DECISIONS.md D-022). Every sum
// starts with it, and receipts record it.
const Version = 2

const tagPrefix = "takeout-receipt/content/v2/"

// Result is what one read of a file gives Content.
type Result struct {
	Sum  string // hex SHA-256 of the media payload; empty when !OK
	Kind string // detected format
	OK   bool
	// Still is set for a JPEG whose trailer holds a movie (a Google Motion Photo or a Samsung
	// motion picture): the sum the same JPEG would have without its trailer, so a copy whose
	// video was stripped is still recognised as the same picture. Empty otherwise.
	Still string
}

// Content returns the hex SHA-256 of the media payload of r only, as described
// in the package documentation. kind names the detected format. ok is false
// when the format is not supported or the input cannot be parsed completely
// (including a truncated file); sum is then empty. err is set only when the
// reader itself fails with an error other than end of input.
func Content(r io.Reader) (sum string, kind string, ok bool, err error) {
	res, err := Sums(r)
	return res.Sum, res.Kind, res.OK, err
}

// Sums is Content with the still-picture sum of a Motion Photo JPEG (Result.Still).
func Sums(r io.Reader) (Result, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	head, perr := br.Peek(16)
	if perr != nil && !errors.Is(perr, io.EOF) {
		return Result{}, perr
	}
	k, parse := detect(head)
	if parse == nil {
		return Result{}, nil
	}
	h := sha256.New()
	writeTag(h, k)
	s := &stream{r: br, h: h}
	k2, perr := parse(s)
	if k2 != "" {
		k = k2
	}
	if perr != nil {
		var ioe *readError
		if errors.As(perr, &ioe) {
			return Result{Kind: k}, ioe.err
		}
		return Result{Kind: k}, nil
	}
	// ISO-BMFF files learn their kind from ftyp, after the tag was written.
	res := Result{Sum: finish(h, k), Kind: k, OK: true}
	if s.still != nil && s.movieTrailer {
		res.Still = finish(s.still, k)
	}
	return res, nil
}

func finish(h hash.Hash, kind string) string {
	frame(h, "kind", int64(len(kind)))
	io.WriteString(h, kind)
	return hex.EncodeToString(h.Sum(nil))
}

// Detect reports whether head, the first 16 bytes of a file (fewer for a shorter file), starts
// a format Content reads. Content may still return ok=false for such a file.
func Detect(head []byte) bool {
	_, p := detect(head)
	return p != nil
}

// writeTag starts every Content hash with a version and the detected format
// family ("" for ISO-BMFF, whose kind is appended at the end), so payloads of
// different formats can never collide and a future change of the rules can
// bump the version.
func writeTag(h hash.Hash, kind string) {
	io.WriteString(h, tagPrefix+kind+"\x00")
}

type parser func(s *stream) (kind string, err error)

func detect(b []byte) (string, parser) {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpeg", parseJPEG
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "png", parsePNG
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "gif", parseGIF
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp", parseWebP
	case len(b) >= 8 && isBMFFStart(string(b[4:8])):
		return "", parseBMFF
	}
	return "", nil
}

// errBad marks input that is not a well-formed file of the detected format.
var errBad = errors.New("fingerprint: malformed or truncated input")

// readError wraps a failure of the underlying reader (not end of input).
type readError struct{ err error }

func (e *readError) Error() string { return e.err.Error() }
func (e *readError) Unwrap() error { return e.err }

// stream is a byte reader that counts its position and converts read
// failures: end of input becomes errBad (a truncated file), anything else a
// readError.
type stream struct {
	r   *bufio.Reader
	h   hash.Hash
	pos int64
	buf [8]byte
	// still is a copy of h taken at a JPEG's EOI, before the trailer; movieTrailer is set when
	// the trailer holds an ISO-BMFF movie ("ftyp"). Together they give Result.Still.
	still        hash.Hash
	movieTrailer bool
}

// snapshot copies the state of s.h into s.still.
func (s *stream) snapshot() {
	m, ok := s.h.(encoding.BinaryMarshaler)
	if !ok {
		return
	}
	st, err := m.MarshalBinary()
	if err != nil {
		return
	}
	c := sha256.New()
	if c.(encoding.BinaryUnmarshaler).UnmarshalBinary(st) == nil {
		s.still = c
	}
}

func (s *stream) fail(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errBad
	}
	return &readError{err}
}

func (s *stream) byte() (byte, error) {
	c, err := s.r.ReadByte()
	if err != nil {
		return 0, s.fail(err)
	}
	s.pos++
	return c, nil
}

func (s *stream) full(p []byte) error {
	n, err := io.ReadFull(s.r, p)
	s.pos += int64(n)
	if err != nil {
		return s.fail(err)
	}
	return nil
}

func (s *stream) u16be() (uint16, error) {
	if err := s.full(s.buf[:2]); err != nil {
		return 0, err
	}
	return uint16(s.buf[0])<<8 | uint16(s.buf[1]), nil
}

func (s *stream) u32be() (uint32, error) {
	if err := s.full(s.buf[:4]); err != nil {
		return 0, err
	}
	b := s.buf[:4]
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), nil
}

// copyTo streams exactly n bytes into w (nil discards them).
func (s *stream) copyTo(w io.Writer, n int64) error {
	if n < 0 {
		return errBad
	}
	if w == nil {
		w = io.Discard
	}
	got, err := io.CopyN(w, s.r, n)
	s.pos += got
	if err != nil {
		return s.fail(err)
	}
	return nil
}

// atEOF reports whether no bytes remain.
func (s *stream) atEOF() (bool, error) {
	_, err := s.r.Peek(1)
	if err == nil {
		return false, nil
	}
	if errors.Is(err, io.EOF) {
		return true, nil
	}
	return false, &readError{err}
}

// frame writes a length-prefixed label into h so that adjacent fields can
// never run into each other.
func frame(h io.Writer, label string, n int64) {
	var b [8]byte
	putU64(b[:], uint64(n))
	io.WriteString(h, label)
	h.Write([]byte{0})
	h.Write(b[:])
}

func putU64(b []byte, v uint64) {
	for i := 7; i >= 0; i-- {
		b[i] = byte(v)
		v >>= 8
	}
}

// hashTrailer hashes everything after a format's end marker verbatim, except
// when the whole trailer is one repeated padding byte (all 0x00 or all 0xFF),
// which some tools strip or add; such a trailer is ignored. Trimming the tail
// of a real trailer is never ignored, so a truncated embedded video does not
// match. Memory use is constant: the pending padding run is held as a byte
// value and a count.
func hashTrailer(s *stream) error {
	tw := &trailerWriter{h: s.h}
	if err := tw.copyFrom(s); err != nil {
		return err
	}
	tw.finish()
	s.movieTrailer = tw.movie
	return nil
}

type trailerWriter struct {
	h       io.Writer
	started bool
	padVal  byte
	padN    int64
	buf     [32 << 10]byte
	movie   bool    // "ftyp" seen in the trailer
	tail    [3]byte // last bytes written, so "ftyp" split across reads is found
	tailN   int
}

// look searches written trailer bytes for an ISO-BMFF ftyp box type.
func (t *trailerWriter) look(p []byte) {
	if t.movie || len(p) == 0 {
		return
	}
	if t.tailN > 0 {
		var j [6]byte
		n := copy(j[:], t.tail[:t.tailN])
		n += copy(j[n:], p[:min(len(p), 3)])
		if bytes.Contains(j[:n], []byte("ftyp")) {
			t.movie = true
			return
		}
	}
	if bytes.Contains(p, []byte("ftyp")) {
		t.movie = true
		return
	}
	if len(p) >= 3 {
		t.tailN = copy(t.tail[:], p[len(p)-3:])
	} else {
		keep := append(append([]byte{}, t.tail[:t.tailN]...), p...)
		if len(keep) > 3 {
			keep = keep[len(keep)-3:]
		}
		t.tailN = copy(t.tail[:], keep)
	}
}

func (t *trailerWriter) begin() {
	if !t.started {
		frame(t.h, "trailer", 0)
		t.started = true
	}
}

func (t *trailerWriter) flushPad() {
	var chunk [4096]byte
	for i := range chunk {
		chunk[i] = t.padVal
	}
	for t.padN > 0 {
		n := int64(len(chunk))
		if t.padN < n {
			n = t.padN
		}
		t.h.Write(chunk[:n])
		t.padN -= n
	}
}

func (t *trailerWriter) copyFrom(s *stream) error {
	for {
		n, err := s.r.Read(t.buf[:])
		s.pos += int64(n)
		t.write(t.buf[:n])
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return &readError{err}
		}
	}
}

func (t *trailerWriter) write(p []byte) {
	if t.started {
		t.h.Write(p)
		t.look(p)
		return
	}
	for len(p) > 0 {
		c := p[0]
		if (c == 0x00 || c == 0xFF) && (t.padN == 0 || c == t.padVal) {
			// Still nothing but one repeated padding byte.
			i := 1
			for i < len(p) && p[i] == c {
				i++
			}
			t.padVal = c
			t.padN += int64(i)
			p = p[i:]
			continue
		}
		// Real trailer data: the pending run belongs to it, and so does
		// everything from here to the end of input.
		t.begin()
		t.flushPad()
		t.h.Write(p)
		t.look(p)
		return
	}
}

func (t *trailerWriter) finish() {
	// A trailer that never left the padding state is ignored.
	t.padN = 0
}
