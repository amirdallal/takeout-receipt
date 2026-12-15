package fingerprint

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"io"
)

// maxTableEntries caps the chunk-offset and sample-size entries held in memory
// for one movie (8 bytes each at most), so a hostile file cannot make memory
// grow without bound. Hours of phone video stay far below it.
const maxTableEntries = 1 << 23

// maxBoxesPerKind caps the tracks and the mdat boxes of one movie.
const maxBoxesPerKind = 4096

// trackParent is the one container each track-level container may sit in, so
// moov > trak > mdia > minf > stbl is as deep as a movie can nest.
var trackParent = map[string]string{
	"mdia": "trak", "edts": "trak", "minf": "mdia", "stbl": "minf", "dinf": "minf",
}

// movie collects what parseMovie needs from moov and the mdat boxes.
type movie struct {
	structH hash.Hash // moov description, in box order
	dataH   hash.Hash // mdat bodies, in file order
	tracks  []*track
	mdats   [][2]int64 // body start, body end
	entries int
	moov    bool
}

type track struct {
	offsets    []uint64 // stco/co64
	sizes      []uint32 // stsz table, or nil with constSize
	constSize  uint32
	nSamples   uint32
	stsc       [][2]uint32 // first chunk (1-based), samples per chunk
	seen       map[string]bool
	hasSamples bool
}

// parseMovie hashes an MP4 or QuickTime movie: a description of moov with
// timestamps, rotation and chunk-offset positions normalised, plus every mdat
// body verbatim; the two are hashed separately and combined, so moving moov
// in front of or behind mdat leaves Content unchanged. See doc.go.
func parseMovie(s *stream, kind string, pending *box) (string, error) {
	m := &movie{structH: sha256.New(), dataH: sha256.New()}
	for {
		var b box
		if pending != nil {
			b, pending = *pending, nil
		} else {
			eof, err := s.atEOF()
			if err != nil {
				return kind, err
			}
			if eof {
				break
			}
			if b, err = readBox(s, -1); err != nil {
				return kind, err
			}
		}
		if err := m.topLevel(s, b); err != nil {
			return kind, err
		}
		if b.body < 0 {
			break
		}
	}
	if !m.moov || len(m.mdats) == 0 {
		return kind, errBad
	}
	offH := sha256.New()
	if err := m.chunkPositions(offH); err != nil {
		return kind, err
	}
	frame(s.h, "moov", 0)
	s.h.Write(m.structH.Sum(nil))
	frame(s.h, "chunks", 0)
	s.h.Write(offH.Sum(nil))
	frame(s.h, "mdat", 0)
	s.h.Write(m.dataH.Sum(nil))
	return kind, nil
}

func (m *movie) topLevel(s *stream, b box) error {
	switch b.typ {
	case "mdat":
		start := s.pos
		var n int64
		var err error
		if b.body < 0 {
			n, err = copyRest(s, m.dataH)
		} else {
			n, err = b.body, s.copyTo(m.dataH, b.body)
		}
		if err != nil {
			return err
		}
		frame(m.dataH, "mdat", n)
		if len(m.mdats) >= maxBoxesPerKind {
			return errBad
		}
		m.mdats = append(m.mdats, [2]int64{start, start + n})
		return nil
	case "moov":
		if m.moov || b.body < 0 {
			return errBad
		}
		m.moov = true
		// Containers are framed without their length: skipped metadata
		// children change it.
		frame(m.structH, "moov", 0)
		return m.container(s, b, nil)
	case "moof", "mfra", "sidx", "ftyp":
		// Fragmented movies are not supported; a second ftyp is malformed.
		return errBad
	case "free", "skip", "wide", "udta", "meta", "pnot":
		return skipBox(s, b)
	case "uuid":
		return m.uuid(s, b, m.structH)
	default:
		if b.body < 0 {
			return errBad
		}
		frame(m.structH, b.typ, b.body)
		return s.copyTo(m.structH, b.body)
	}
}

func skipBox(s *stream, b box) error {
	if b.body < 0 {
		_, err := discardRest(s)
		return err
	}
	return s.copyTo(nil, b.body)
}

// uuid skips an XMP uuid box and hashes any other uuid box.
func (m *movie) uuid(s *stream, b box, w io.Writer) error {
	if b.body < 16 {
		return errBad
	}
	id := make([]byte, 16)
	if err := s.full(id); err != nil {
		return err
	}
	if string(id) == xmpUUID {
		return s.copyTo(nil, b.body-16)
	}
	frame(w, "uuid", b.body)
	w.Write(id)
	return s.copyTo(w, b.body-16)
}

// container walks the children of a moov-level container box. Boxes that
// only carry metadata are skipped; a few are normalised; everything else,
// known or not, is hashed verbatim.
func (m *movie) container(s *stream, parent box, t *track) error {
	end := s.pos + parent.body
	for s.pos < end {
		b, err := readBox(s, end)
		if err != nil {
			return err
		}
		w := m.structH
		switch b.typ {
		case "trak":
			if t != nil || parent.typ != "moov" || len(m.tracks) >= maxBoxesPerKind {
				return errBad
			}
			nt := &track{seen: map[string]bool{}}
			m.tracks = append(m.tracks, nt)
			frame(w, b.typ, 0)
			err = m.container(s, b, nt)
		case "mdia", "minf", "stbl", "edts", "dinf":
			if t == nil || trackParent[b.typ] != parent.typ {
				return errBad // each belongs inside one parent in a trak, which bounds nesting
			}
			frame(w, b.typ, 0)
			err = m.container(s, b, t)
		case "udta", "meta", "free", "skip", "wide":
			err = s.copyTo(nil, b.body)
		case "uuid":
			err = m.uuid(s, b, w)
		case "cmov", "mvex", "moov":
			return errBad // compressed or fragmented movie
		case "mvhd", "tkhd", "mdhd":
			err = m.header(s, b)
		case "dref":
			err = m.dref(s, b)
		case "stco", "co64", "stsz", "stsc", "stz2":
			if t == nil || t.seen[b.typ] {
				return errBad // tables outside a track, or twice in one
			}
			t.seen[b.typ] = true
			err = m.table(s, b, t)
		default:
			frame(w, b.typ, b.body)
			err = s.copyTo(w, b.body)
		}
		if err != nil {
			return err
		}
	}
	// Close the container in the hash, so moving a box out of it (an edit
	// list from trak up to moov, say) changes Content.
	frame(m.structH, "end", 0)
	if t != nil && parent.typ == "stbl" {
		hasOff := t.seen["stco"] || t.seen["co64"]
		if (t.seen["stco"] && t.seen["co64"]) || !hasOff || !t.seen["stsz"] || !t.seen["stsc"] {
			return errBad
		}
		t.hasSamples = true
	}
	return nil
}

// header hashes mvhd, tkhd or mdhd with the creation and modification times
// zeroed, and the transformation matrix zeroed when it is a pure 0/90/180/270
// degree rotation (rotation is metadata, like the EXIF Orientation tag).
func (m *movie) header(s *stream, b box) error {
	p, err := readBody(s, b, 4096)
	if err != nil {
		return err
	}
	if len(p) < 4 || p[0] > 1 {
		return errBad
	}
	v1 := p[0] == 1
	tw := 4 // time field width
	if v1 {
		tw = 8
	}
	if len(p) < 4+2*tw {
		return errBad
	}
	clear(p[4 : 4+2*tw])
	var mat int
	switch b.typ {
	case "mvhd": // timescale, duration, rate, volume, reserved(10), matrix
		mat = 4 + 2*tw + 4 + tw + 4 + 2 + 10
	case "tkhd": // track_ID, reserved, duration, reserved(8), layer, alt, volume, reserved
		mat = 4 + 2*tw + 4 + 4 + tw + 8 + 8
	}
	if mat > 0 {
		if len(p) < mat+36 {
			return errBad
		}
		if isRotation(p[mat : mat+36]) {
			clear(p[mat : mat+36])
		}
	}
	frame(m.structH, b.typ, int64(len(p)))
	m.structH.Write(p)
	return nil
}

func isRotation(mx []byte) bool {
	v := func(i int) int32 { return int32(binary.BigEndian.Uint32(mx[4*i:])) }
	const one = 0x10000
	if v(2) != 0 || v(5) != 0 || v(8) != 0x40000000 {
		return false
	}
	a, b, c, d := v(0), v(1), v(3), v(4)
	switch [4]int32{a, b, c, d} {
	case [4]int32{one, 0, 0, one}, [4]int32{0, one, -one, 0},
		[4]int32{-one, 0, 0, -one}, [4]int32{0, -one, one, 0}:
		return true
	}
	return false
}

// dref requires every data reference to be self-contained (sample data in
// this file, not in another one), then hashes it.
func (m *movie) dref(s *stream, b box) error {
	p, err := readBody(s, b, 64<<10)
	if err != nil {
		return err
	}
	if len(p) < 8 {
		return errBad
	}
	n := int(be32(p[4:8]))
	q := p[8:]
	for i := 0; i < n; i++ {
		if len(q) < 12 {
			return errBad
		}
		size := int(be32(q[:4]))
		if size < 12 || size > len(q) || q[11]&1 == 0 {
			return errBad
		}
		q = q[size:]
	}
	frame(m.structH, b.typ, int64(len(p)))
	m.structH.Write(p)
	return nil
}
