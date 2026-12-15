package fingerprint

import (
	"encoding/binary"
	"io"
	"sort"
)

// table reads a sample table box into t. stsz and stsc are also hashed
// verbatim; stco/co64 are not, because their absolute file offsets shift
// when a tool grows moov in front of mdat. They enter the hash later as
// positions inside an mdat body (chunkPositions).
func (m *movie) table(s *stream, b box, t *track) error {
	if b.typ == "stz2" {
		return errBad // compact sample sizes: not supported
	}
	var w io.Writer = io.Discard
	if b.typ == "stsz" || b.typ == "stsc" {
		frame(m.structH, b.typ, b.body)
		w = m.structH
	}
	var hdr [12]byte
	hlen := 8
	if b.typ == "stsz" {
		hlen = 12
	}
	if b.body < int64(hlen) {
		return errBad
	}
	if err := s.full(hdr[:hlen]); err != nil {
		return err
	}
	w.Write(hdr[:hlen])
	count := int64(be32(hdr[hlen-4 : hlen]))
	width := int64(4)
	switch b.typ {
	case "co64":
		width = 8
	case "stsc":
		width = 12
	case "stsz":
		t.constSize = be32(hdr[4:8])
		t.nSamples = uint32(count)
		if t.constSize != 0 {
			width = 0
		}
	}
	if b.body != int64(hlen)+count*width {
		return errBad
	}
	if width == 0 {
		return nil
	}
	if m.entries += int(count); m.entries > maxTableEntries {
		return errBad
	}
	var e [12]byte
	for i := int64(0); i < count; i++ {
		p := e[:width]
		if err := s.full(p); err != nil {
			return err
		}
		w.Write(p)
		switch b.typ {
		case "stco":
			t.offsets = append(t.offsets, uint64(be32(p)))
		case "co64":
			t.offsets = append(t.offsets, be64(p))
		case "stsz":
			t.sizes = append(t.sizes, be32(p))
		case "stsc":
			// first_chunk must strictly ascend and every run hold samples:
			// decoders disagree on other tables.
			first, spc := be32(p[0:4]), be32(p[4:8])
			if spc == 0 || (len(t.stsc) > 0 && first <= t.stsc[len(t.stsc)-1][0]) {
				return errBad
			}
			t.stsc = append(t.stsc, [2]uint32{first, spc})
		}
	}
	return nil
}

// chunkPositions writes, for every track, each chunk's position as (index of
// the mdat holding it, offset from that mdat's body start). Every chunk must
// lie wholly inside one mdat body, so sample data outside mdat or past the end
// of a truncated file cannot go unhashed. stco and co64 tables of equal values
// give equal output.
func (m *movie) chunkPositions(w io.Writer) error {
	var buf [16]byte
	var covered uint64 // sample bytes located inside mdat, over all tracks
	for _, t := range m.tracks {
		if !t.hasSamples {
			frame(w, "track-without-samples", 0)
			continue
		}
		frame(w, "track", int64(len(t.offsets)))
		e := 0 // current stsc entry
		sample := uint32(0)
		if len(t.offsets) > 0 && (len(t.stsc) == 0 || t.stsc[0][0] != 1) {
			return errBad
		}
		for i, off := range t.offsets {
			chunk := uint32(i + 1)
			for e+1 < len(t.stsc) && t.stsc[e+1][0] <= chunk {
				e++
			}
			n := t.stsc[e][1]
			if uint64(sample)+uint64(n) > uint64(t.nSamples) {
				return errBad
			}
			var size uint64
			if t.constSize != 0 {
				size = uint64(n) * uint64(t.constSize)
			} else {
				for _, z := range t.sizes[sample : sample+n] {
					size += uint64(z)
				}
			}
			sample += n
			idx, rel, ok := m.locate(off, size)
			if !ok {
				return errBad
			}
			covered += size
			binary.BigEndian.PutUint64(buf[:8], uint64(idx))
			binary.BigEndian.PutUint64(buf[8:], rel)
			w.Write(buf[:])
		}
		if sample != t.nSamples {
			return errBad
		}
	}
	if covered == 0 {
		return errBad // no track has sample data: nothing of the movie itself would be hashed
	}
	return nil
}

// locate finds the mdat body that wholly contains [off, off+size).
func (m *movie) locate(off, size uint64) (int, uint64, bool) {
	// mdats are in file order, so their starts ascend: take the last one
	// starting at or before off.
	i := sort.Search(len(m.mdats), func(i int) bool { return uint64(m.mdats[i][0]) > off }) - 1
	if i < 0 {
		return 0, 0, false
	}
	start, end := uint64(m.mdats[i][0]), uint64(m.mdats[i][1])
	if off <= end && size <= end-off {
		return i, off - start, true
	}
	return 0, 0, false
}
