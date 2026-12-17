package fingerprint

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
