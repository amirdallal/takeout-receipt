package fingerprint

// webpMetadata lists the RIFF chunks of a WebP that carry only metadata.
var webpMetadata = map[string]bool{"EXIF": true, "XMP ": true}

// parseWebP hashes every chunk inside the RIFF container except EXIF and
// XMP, then the trailer after the RIFF data. The RIFF size field and pad bytes
// are not hashed. VP8X is hashed only for animations: writing EXIF or XMP to
// a simple (VP8/VP8L-only) file makes tools add a VP8X chunk, and for a still
// picture its contents (canvas size, alpha and metadata flags) are either
// repeated by the bitstream and ALPH/ICCP chunks or are metadata.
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
	vflags := -1 // VP8X feature flags, -1 before a VP8X chunk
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
			} else if err := s.copyTo(nil, n-1); err != nil {
				return "", err
			}
		default:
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
	frame(s.h, "end", 0)
	return "webp", hashTrailer(s)
}

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}
