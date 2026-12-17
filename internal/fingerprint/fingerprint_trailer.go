package fingerprint

import (
	"bytes"
	"errors"
	"io"
)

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
