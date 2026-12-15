package fingerprint

// webpMetadata lists the RIFF chunks of a WebP that carry only metadata.
var webpMetadata = map[string]bool{"EXIF": true, "XMP ": true}

// parseWebP hashes every chunk inside the RIFF container except EXIF and
// XMP, then the trailer after the RIFF data. The RIFF size field and pad bytes
// are not hashed. VP8X is hashed whole only for animations: writing EXIF or
// XMP to a simple (VP8/VP8L-only) file makes tools add a VP8X chunk, and for a
// still picture its flags are repeated by the ALPH/ICCP chunks or announce
// metadata. A still picture's canvas size is hashed: the VP8X canvas when there
// is one, else the size in the bitstream header, so adding a VP8X with the
// bitstream's size changes nothing and a different canvas changes the sum.
func parseWebP(s *stream) (string, error) {
	hdr := make([]byte, 12)
	if err := s.full(hdr); err != nil {
		return "", err
	}
	riff := int64(le32(hdr[4:8]))
	if riff < 4 {
		return "", errBad
	}
	end := 8 + riff
	images := 0
	vflags := -1                    // VP8X feature flags, -1 before a VP8X chunk
	var canvas, bitstream [2]uint32 // width, height; zero when unknown
	ch := make([]byte, 8)
	for s.pos < end {
		if end-s.pos < 8 {
			return "", errBad
		}
		if err := s.full(ch); err != nil {
			return "", err
		}
		fourcc := string(ch[:4])
		n := int64(le32(ch[4:8]))
		padded := n + n%2
		if padded > end-s.pos && !(n == end-s.pos) {
			return "", errBad
		}
		if padded > end-s.pos {
			padded = n // odd final chunk without its pad byte
		}
		switch fourcc {
		case "VP8 ", "VP8L", "ANMF":
			images++
		case "ICCP", "ALPH":
			// A viewer ignores these unless VP8X announces them; reject the
			// file rather than hash bytes that may not be shown.
			bit := 0x20
			if fourcc == "ALPH" {
				bit = 0x10
			}
			if vflags < 0 || vflags&bit == 0 {
				return "", errBad
			}
		}
		switch {
		case webpMetadata[fourcc]:
			if err := s.copyTo(nil, padded); err != nil {
				return "", err
			}
			continue
		case fourcc == "VP8X":
			if n < 10 {
				return "", errBad
			}
			flags, err := s.byte()
			if err != nil {
				return "", err
			}
			if vflags >= 0 {
				return "", errBad // a second VP8X
			}
			vflags = int(flags)
			if flags&0x02 != 0 { // animation
				frame(s.h, fourcc, n)
				// EXIF (0x08) and XMP (0x04) bits only announce metadata.
				s.h.Write([]byte{flags &^ (0x08 | 0x04)})
				if err := s.copyTo(s.h, n-1); err != nil {
					return "", err
				}
			} else {
				c := make([]byte, 9) // reserved (3), canvas width-1 (3), height-1 (3)
				if err := s.full(c); err != nil {
					return "", err
				}
				canvas = [2]uint32{1 + le24(c[3:6]), 1 + le24(c[6:9])}
				if err := s.copyTo(nil, n-10); err != nil {
					return "", err
				}
			}
		default:
			if (fourcc == "VP8 " || fourcc == "VP8L") && images == 1 {
				p, _ := s.r.Peek(int(min(n, 10)))
				bitstream = bitstreamSize(fourcc, p)
			}
			frame(s.h, fourcc, n)
			if err := s.copyTo(s.h, n); err != nil {
				return "", err
			}
		}
		if err := s.copyTo(nil, padded-n); err != nil {
			return "", err
		}
	}
	if images == 0 {
		return "", errBad
	}
	if vflags < 0 || vflags&0x02 == 0 { // a still picture: hash its canvas size
		size := canvas
		if size[0] == 0 {
			size = bitstream
		}
		if size[0] == 0 || size[1] == 0 {
			return "", errBad // no canvas and no readable bitstream header
		}
		frame(s.h, "canvas", 8)
		s.h.Write([]byte{byte(size[0] >> 24), byte(size[0] >> 16), byte(size[0] >> 8), byte(size[0]),
			byte(size[1] >> 24), byte(size[1] >> 16), byte(size[1] >> 8), byte(size[1])})
	}
	frame(s.h, "end", 0)
	return "webp", hashTrailer(s)
}

// bitstreamSize reads the picture size from the start p of a VP8 or VP8L chunk, or zeros.
func bitstreamSize(fourcc string, p []byte) [2]uint32 {
	switch {
	case fourcc == "VP8L" && len(p) >= 5 && p[0] == 0x2F:
		bits := le32(p[1:5])
		return [2]uint32{bits&0x3FFF + 1, (bits>>14)&0x3FFF + 1}
	case fourcc == "VP8 " && len(p) >= 10 && p[3] == 0x9D && p[4] == 0x01 && p[5] == 0x2A:
		return [2]uint32{(uint32(p[6]) | uint32(p[7])<<8) & 0x3FFF, (uint32(p[8]) | uint32(p[9])<<8) & 0x3FFF}
	}
	return [2]uint32{}
}

func le24(b []byte) uint32 { return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 }

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}
