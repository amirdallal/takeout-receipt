package fingerprint

import "encoding/binary"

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
