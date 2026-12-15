package fingerprint

import "crypto/sha256"

// parseJPEG hashes the coded picture of a JPEG: every marker segment except
// APPn (all but an Adobe APP14) and COM, the entropy-coded data after each SOS,
// and then the trailer after EOI. See doc.go.
func parseJPEG(s *stream) (string, error) {
	soi := make([]byte, 2)
	if err := s.full(soi); err != nil {
		return "", err
	}
	if soi[0] != 0xFF || soi[1] != 0xD8 {
		return "", errBad
	}
	sawSOS := false
	m, err := nextMarker(s)
	for {
		if err != nil {
			return "", err
		}
		switch {
		case m == 0xD9: // EOI
			if !sawSOS {
				return "", errBad
			}
			frame(s.h, "eoi", 0)
			s.snapshot() // the sum without the trailer, for Result.Still
			return "jpeg", hashTrailer(s)
		case m == 0xD8 || m == 0x01 || (m >= 0xD0 && m <= 0xD7):
			// A second SOI, TEM or RSTn outside entropy-coded data.
			return "", errBad
		}
		n, lerr := s.u16be()
		if lerr != nil {
			return "", lerr
		}
		if n < 2 {
			return "", errBad
		}
		body := int64(n) - 2
		switch {
		case m >= 0xE0 && m <= 0xEF:
			if err := hashAPP(s, m, body); err != nil {
				return "", err
			}
		case m == 0xFE:
			// APPn / COM: metadata (EXIF incl. thumbnail, XMP, ICC, MPF, ...).
			if err := s.copyTo(nil, body); err != nil {
				return "", err
			}
		default:
			s.h.Write([]byte{0xFF, m, byte(n >> 8), byte(n)})
			if err := s.copyTo(s.h, body); err != nil {
				return "", err
			}
		}
		if m == 0xDA { // SOS: entropy-coded data follows
			sawSOS = true
			m, err = scanEntropy(s)
			continue
		}
		m, err = nextMarker(s)
	}
}

// hashAPP decides whether an APPn segment changes how the picture looks, and
// hashes it whole if so. Included: APP2 ICC_PROFILE (colour), APP14 Adobe
// (its transform flag changes how CMYK/YCCK data decode) and APP11 unless it
// carries JUMBF boxes (C2PA, provenance), because APP11 can also carry JPEG XT
// residual image data. Every other APPn is metadata: JFIF, EXIF with its
// thumbnail, XMP, MPF, Photoshop IRB, maker data.
func hashAPP(s *stream, m byte, body int64) error {
	idLen := int64(16)
	if body < idLen {
		idLen = body
	}
	id := make([]byte, idLen)
	if err := s.full(id); err != nil {
		return err
	}
	keep := false
	switch m {
	case 0xE2:
		keep = len(id) >= 12 && string(id[:12]) == "ICC_PROFILE\x00"
	case 0xEE:
		keep = len(id) >= 5 && string(id[:5]) == "Adobe"
	case 0xEB:
		keep = !(len(id) >= 16 && string(id[:2]) == "JP" && string(id[12:16]) == "jumb")
	}
	if !keep {
		return s.copyTo(nil, body-idLen)
	}
	n := body + 2
	s.h.Write([]byte{0xFF, m, byte(n >> 8), byte(n)})
	s.h.Write(id)
	return s.copyTo(s.h, body-idLen)
}

// nextMarker expects a marker: 0xFF, optional 0xFF fill bytes (not hashed),
// then the marker code.
func nextMarker(s *stream) (byte, error) {
	c, err := s.byte()
	if err != nil {
		return 0, err
	}
	if c != 0xFF {
		return 0, errBad
	}
	for {
		c, err = s.byte()
		if err != nil {
			return 0, err
		}
		if c != 0xFF {
			break
		}
	}
	if c == 0x00 {
		return 0, errBad
	}
	return c, nil
}

// scanEntropy hashes entropy-coded data verbatim (stuffed 0xFF00 and RSTn
// markers included) until the next other marker, which it returns. The data
// goes into its own hash whose digest is written framed, so the scan cannot
// absorb the frames that follow it. Fill bytes before the closing marker are
// not hashed; fill bytes before a stuffed 0x00 or an RSTn are malformed.
func scanEntropy(s *stream) (byte, error) {
	scan := sha256.New()
	var out [4096]byte
	n := 0
	flush := func() {
		scan.Write(out[:n])
		n = 0
	}
	put := func(b ...byte) {
		if n+len(b) > len(out) {
			flush()
		}
		n += copy(out[n:], b)
	}
	for {
		c, err := s.byte()
		if err != nil {
			return 0, err
		}
		if c != 0xFF {
			put(c)
			continue
		}
		d, err := s.byte()
		if err != nil {
			return 0, err
		}
		filled := false
		for d == 0xFF {
			filled = true
			if d, err = s.byte(); err != nil {
				return 0, err
			}
		}
		if d == 0x00 || (d >= 0xD0 && d <= 0xD7) {
			if filled {
				return 0, errBad
			}
			put(0xFF, d)
			continue
		}
		flush()
		frame(s.h, "scan", 0)
		s.h.Write(scan.Sum(nil))
		return d, nil
	}
}
