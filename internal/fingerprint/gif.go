package fingerprint

// parseGIF hashes the logical screen, colour tables, image data and every
// extension except comments and XMP application extensions, then the trailer
// after the GIF terminator (0x3B). The 87a/89a version is not hashed.
func parseGIF(s *stream) (string, error) {
	hdr := make([]byte, 6+7)
	if err := s.full(hdr); err != nil {
		return "", err
	}
	frame(s.h, "lsd", 7)
	s.h.Write(hdr[6:])
	if hdr[10]&0x80 != 0 { // global colour table
		if err := s.copyTo(s.h, colorTableSize(hdr[10])); err != nil {
			return "", err
		}
	}
	images := 0
	for {
		c, err := s.byte()
		if err != nil {
			return "", err
		}
		switch c {
		case 0x3B: // trailer
			if images == 0 {
				return "", errBad
			}
			frame(s.h, "end", 0)
			return "gif", hashTrailer(s)
		case 0x2C: // image descriptor
			images++
			d := make([]byte, 9)
			if err := s.full(d); err != nil {
				return "", err
			}
			frame(s.h, "img", 9)
			s.h.Write(d)
			if d[8]&0x80 != 0 {
				if err := s.copyTo(s.h, colorTableSize(d[8])); err != nil {
					return "", err
				}
			}
			lzw, err := s.byte()
			if err != nil {
				return "", err
			}
			s.h.Write([]byte{lzw})
			if err := gifSubBlocks(s, true); err != nil {
				return "", err
			}
		case 0x21: // extension
			label, err := s.byte()
			if err != nil {
				return "", err
			}
			if err := gifExtension(s, label); err != nil {
				return "", err
			}
		default:
			return "", errBad
		}
	}
}

func colorTableSize(flags byte) int64 { return 3 << (int64(flags&0x07) + 1) }

func gifExtension(s *stream, label byte) error {
	switch label {
	case 0xFE: // comment
		return gifSubBlocks(s, false)
	case 0xFF: // application extension: first sub-block is the identifier
		n, err := s.byte()
		if err != nil {
			return err
		}
		if n == 0 {
			return errBad // decoders end the extension here; the rest is ambiguous
		}
		id := make([]byte, n)
		if err := s.full(id); err != nil {
			return err
		}
		if n == 11 && string(id) == "XMP DataXMP" {
			return gifSubBlocks(s, false)
		}
		s.h.Write([]byte{0x21, label, n})
		s.h.Write(id)
		return gifSubBlocks(s, true)
	default: // graphic control, plain text, unknown
		s.h.Write([]byte{0x21, label})
		return gifSubBlocks(s, true)
	}
}

// gifSubBlocks reads data sub-blocks up to the zero terminator, hashing them
// (with their size bytes) when keep is true.
func gifSubBlocks(s *stream, keep bool) error {
	for {
		n, err := s.byte()
		if err != nil {
			return err
		}
		if keep {
			s.h.Write([]byte{n})
		}
		if n == 0 {
			return nil
		}
		if keep {
			err = s.copyTo(s.h, int64(n))
		} else {
			err = s.copyTo(nil, int64(n))
		}
		if err != nil {
			return err
		}
	}
}
