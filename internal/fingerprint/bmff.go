package fingerprint

import (
	"encoding/binary"
	"io"
)

// ISO base media file format (MP4, QuickTime MOV, HEIF/HEIC, AVIF): shared
// box reading and the dispatch from the ftyp brand to the movie or the image
// parser.

func isBMFFStart(t string) bool {
	switch t {
	case "ftyp", "moov", "mdat", "wide", "free", "skip", "pnot":
		return true
	}
	return false
}

// box is a box header. body is the body length, or -1 for a box that runs to
// the end of the input (size field 0).
type box struct {
	typ   string
	start int64 // file offset of the header
	body  int64
}

// readBox reads a box header. limit is the end of the enclosing box, or -1
// at top level (where a size-0 box may run to the end of the input).
func readBox(s *stream, limit int64) (box, error) {
	start := s.pos
	if limit >= 0 && limit-start < 8 {
		return box{}, errBad
	}
	var h [8]byte
	if err := s.full(h[:]); err != nil {
		return box{}, err
	}
	b := box{typ: string(h[4:8]), start: start}
	size := int64(binary.BigEndian.Uint32(h[:4]))
	switch size {
	case 0:
		if limit >= 0 {
			return box{}, errBad
		}
		b.body = -1
		return b, nil
	case 1:
		var l [8]byte
		if err := s.full(l[:]); err != nil {
			return box{}, err
		}
		size = int64(binary.BigEndian.Uint64(l[:]))
		if size < 16 {
			return box{}, errBad
		}
	default:
		if size < 8 {
			return box{}, errBad
		}
	}
	b.body = start + size - s.pos
	if b.body < 0 || (limit >= 0 && s.pos+b.body > limit) {
		return box{}, errBad
	}
	return b, nil
}

// readBody reads a whole box body into memory, refusing bodies over max
// bytes (or running to the end of input).
func readBody(s *stream, b box, max int64) ([]byte, error) {
	if b.body < 0 || b.body > max {
		return nil, errBad
	}
	p := make([]byte, b.body)
	return p, s.full(p)
}

// xmpUUID is the uuid box user type under which XMP is stored in MP4/MOV.
var xmpUUID = string([]byte{0xBE, 0x7A, 0xCF, 0xCB, 0x97, 0xA9, 0x42, 0xE8, 0x9C, 0x71, 0x99, 0x94, 0x91, 0xE3, 0xAF, 0xAC})

var heifImageBrands = map[string]bool{
	"heic": true, "heix": true, "heim": true, "heis": true,
	"mif1": true, "mif2": true, "avif": true, "avio": true,
}

var heifSequenceBrands = map[string]bool{
	"msf1": true, "hevc": true, "hevx": true, "hevm": true, "hevs": true, "avis": true,
}

func parseBMFF(s *stream) (string, error) {
	first, err := readBox(s, -1)
	if err != nil {
		return "", err
	}
	if first.typ != "ftyp" {
		// Old QuickTime files have no ftyp.
		return parseMovie(s, "mov", &first)
	}
	ftyp, err := readBody(s, first, 4096)
	if err != nil {
		return "", err
	}
	if len(ftyp) < 8 || (len(ftyp)-8)%4 != 0 {
		return "", errBad
	}
	major := string(ftyp[:4])
	compat := map[string]bool{}
	for i := 8; i+4 <= len(ftyp); i += 4 {
		compat[string(ftyp[i:i+4])] = true
	}
	switch {
	case heifImageBrands[major]:
		kind := "heic"
		if major == "avif" || major == "avio" || (major[:3] == "mif" && compat["avif"] && !compat["heic"]) {
			kind = "avif"
		}
		return parseHEIF(s, kind)
	case heifSequenceBrands[major]:
		// Image sequences are not supported yet.
		kind := "heic"
		if major == "avis" {
			kind = "avif"
		}
		return kind, errBad
	case major == "qt  ":
		return parseMovie(s, "mov", nil)
	default:
		return parseMovie(s, "mp4", nil)
	}
}

// discardRest reads and drops everything up to the end of input.
func discardRest(s *stream) (int64, error) {
	n, err := io.Copy(io.Discard, s.r)
	s.pos += n
	if err != nil {
		return n, &readError{err}
	}
	return n, nil
}

// copyRest streams everything up to the end of input into w.
func copyRest(s *stream, w io.Writer) (int64, error) {
	n, err := io.Copy(w, s.r)
	s.pos += n
	if err != nil {
		return n, &readError{err}
	}
	return n, nil
}

func be16(b []byte) uint16 { return binary.BigEndian.Uint16(b) }
func be32(b []byte) uint32 { return binary.BigEndian.Uint32(b) }
func be64(b []byte) uint64 { return binary.BigEndian.Uint64(b) }
