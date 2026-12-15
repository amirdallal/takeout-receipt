package fingerprint

import (
	"bytes"
	"crypto/sha256"
	"hash"
	"hash/crc32"
	"io"
)

// pngMetadata lists the ancillary chunks that carry only metadata. Every
// other chunk, known or not, is part of the payload. pHYs (pixel density) is
// handled in parsePNG: metadata when its pixels are square, hashed otherwise.
var pngMetadata = map[string]bool{
	"tEXt": true, "iTXt": true, "zTXt": true, "eXIf": true, "tIME": true,
}

// parsePNG hashes every chunk except pngMetadata, treating a run of
// consecutive IDAT chunks as one stream, then the trailer after IEND.
func parsePNG(s *stream) (string, error) {
	sig := make([]byte, 8)
	if err := s.full(sig); err != nil {
		return "", err
	}
	first := true
	idats := 0 // count of IDAT chunks seen; -1 once the run has ended
	var idatH hash.Hash
	hdr := make([]byte, 8)
	for {
		if err := s.full(hdr); err != nil {
			return "", err
		}
		n := int64(uint32(hdr[0])<<24 | uint32(hdr[1])<<16 | uint32(hdr[2])<<8 | uint32(hdr[3]))
		typ := string(hdr[4:8])
		if n > 1<<31-1 || !validChunkType(hdr[4:8]) {
			return "", errBad
		}
		if (first != (typ == "IHDR")) || (typ == "IDAT" && idats < 0) {
			// IHDR must come first and only once; IDATs must be consecutive
			// (any other chunk, metadata included, ends the run).
			return "", errBad
		}
		first = false
		if typ == "IDAT" {
			if idats == 0 {
				idatH = sha256.New()
			}
			idats++
		} else if idats > 0 {
			// The IDAT run is over: its data enters the hash as one framed
			// digest, so it cannot absorb the frames of later chunks.
			frame(s.h, "IDAT", 0)
			s.h.Write(idatH.Sum(nil))
			idats = -1
		}
		if typ == "IEND" && idats == 0 {
			return "", errBad
		}
		crc := crc32.NewIEEE()
		crc.Write(hdr[4:8])
		var dst io.Writer = crc
		switch {
		case typ == "pHYs" && n == 9:
			// Square pixels (X density = Y density): metadata. Unequal densities set the pixel
			// aspect ratio, which changes how the picture displays: hashed.
			body := make([]byte, 9)
			if err := s.full(body); err != nil {
				return "", err
			}
			crc.Write(body)
			if !bytes.Equal(body[0:4], body[4:8]) {
				frame(s.h, typ, n)
				s.h.Write(body)
			}
			n = 0
		case pngMetadata[typ]:
			// Not hashed.
		case typ == "IDAT":
			dst = io.MultiWriter(crc, idatH)
		default:
			frame(s.h, typ, n)
			dst = io.MultiWriter(crc, s.h)
		}
		if err := s.copyTo(dst, n); err != nil {
			return "", err
		}
		want, err := s.u32be()
		if err != nil {
			return "", err
		}
		if crc.Sum32() != want {
			return "", errBad
		}
		if typ == "IEND" {
			return "png", hashTrailer(s)
		}
	}
}

func validChunkType(b []byte) bool {
	for _, c := range b {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}
