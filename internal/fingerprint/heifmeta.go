package fingerprint

import (
	"bytes"
)

// maxMetaBox caps the HEIF meta box held in memory. Phone HEIC meta boxes are
// tens of kilobytes.
const maxMetaBox = 16 << 20

type heifItem struct {
	id         uint32
	typ        string
	hidden     bool
	protection uint16 // ipro index; 0 = not protected
	image      bool   // false for Exif, XMP and URI items (metadata)
	method     uint16
	located    bool
	extents    [][2]uint64 // absolute offset (or idat offset), length (0 = to end, idat only)
	props      []uint16    // ipma associations, essential bit in 0x8000
	hasProps   bool
}

type heifRef struct {
	typ  string
	from uint32
	to   []uint32
}

type heifMeta struct {
	items   map[uint32]*heifItem
	pitm    uint32
	hasPitm bool
	props   [][]byte // ipco children, whole boxes, 1-based index i+1
	refs    []heifRef
	idat    []byte
	other   [][]byte // unknown meta and iprp children, whole boxes
	seen    map[string]bool
	extents int // iloc extents read, over all items
}

// maxExtents caps the iloc extents of one file. A phone HEIC has one per tile
// (dozens); zero-width offset and length fields would otherwise let a few
// bytes of iloc describe millions of extents.
const maxExtents = 1 << 14

// bbuf is a bounds-checked reader over an in-memory box body.
type bbuf struct {
	p   []byte
	bad bool
}

func (b *bbuf) take(n int) []byte {
	if b.bad || n < 0 || n > len(b.p) {
		b.bad = true
		return make([]byte, max(n, 0))
	}
	q := b.p[:n]
	b.p = b.p[n:]
	return q
}
func (b *bbuf) u8() uint8   { return b.take(1)[0] }
func (b *bbuf) u16() uint16 { return be16(b.take(2)) }
func (b *bbuf) u32() uint32 { return be32(b.take(4)) }

// uN reads a big-endian unsigned integer of 0, 4 or 8 bytes.
func (b *bbuf) uN(n int) uint64 {
	switch n {
	case 0:
		return 0
	case 4:
		return uint64(b.u32())
	case 8:
		return be64(b.take(8))
	}
	b.bad = true
	return 0
}

func (b *bbuf) cstring() string {
	i := bytes.IndexByte(b.p, 0)
	if i < 0 {
		b.bad = true
		return ""
	}
	return string(b.take(i + 1)[:i])
}

// children splits a body into child boxes (type, whole box bytes, body).
func children(p []byte, fn func(typ string, whole, body []byte) bool) bool {
	for len(p) > 0 {
		if len(p) < 8 {
			return false
		}
		size := uint64(be32(p[:4]))
		hl := uint64(8)
		if size == 1 {
			if len(p) < 16 {
				return false
			}
			size, hl = be64(p[8:16]), 16
		} else if size == 0 {
			size = uint64(len(p))
		}
		if size < hl || size > uint64(len(p)) {
			return false
		}
		if !fn(string(p[4:8]), p[:size], p[hl:size]) {
			return false
		}
		p = p[size:]
	}
	return true
}

// parseMeta reads the HEIF meta box: item types, locations, properties,
// references and the primary item. Any structure it cannot read exactly, or
// a singleton box that appears twice, makes the file unparseable.
func parseMeta(body []byte) (*heifMeta, bool) {
	if len(body) < 4 {
		return nil, false
	}
	hm := &heifMeta{items: map[uint32]*heifItem{}, seen: map[string]bool{}}
	var iloc, iprp []byte
	ok := children(body[4:], func(typ string, whole, b []byte) bool {
		switch typ {
		case "hdlr", "pitm", "iinf", "iloc", "iprp", "iref", "idat", "dinf":
			if hm.seen[typ] {
				return false
			}
			hm.seen[typ] = true
		}
		switch typ {
		case "hdlr":
			return len(b) >= 12 && string(b[8:12]) == "pict"
		case "pitm":
			r := &bbuf{p: b}
			if r.u8() == 0 {
				r.take(3)
				hm.pitm = uint32(r.u16())
			} else {
				r.take(3)
				hm.pitm = r.u32()
			}
			hm.hasPitm = true
			return !r.bad
		case "iinf":
			return hm.iinf(b)
		case "iloc":
			iloc = b // resolved once every item is known
		case "iprp":
			iprp = b
		case "iref":
			return hm.iref(b)
		case "idat":
			hm.idat = b
		case "dinf":
			// Only self-contained data references are supported.
			return selfContainedDinf(b)
		default:
			// Unknown children (grpl entity groups, ipro, ...) may change
			// what a reader shows: hash them verbatim.
			hm.other = append(hm.other, whole)
		}
		return true
	})
	if !ok || !hm.seen["hdlr"] || !hm.seen["iinf"] || !hm.hasPitm {
		return nil, false
	}
	if (iloc != nil && !hm.iloc(iloc)) || (iprp != nil && !hm.iprp(iprp)) {
		return nil, false
	}
	if hm.items[hm.pitm] == nil || !hm.items[hm.pitm].image {
		return nil, false
	}
	return hm, true
}

func selfContainedDinf(b []byte) bool {
	return children(b, func(typ string, _, dref []byte) bool {
		if typ != "dref" || len(dref) < 8 {
			return typ != "dref"
		}
		return children(dref[8:], func(_ string, _, e []byte) bool {
			return len(e) >= 4 && e[3]&1 == 1
		})
	})
}
