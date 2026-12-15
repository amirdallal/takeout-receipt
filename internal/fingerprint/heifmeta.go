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

func (hm *heifMeta) iinf(b []byte) bool {
	r := &bbuf{p: b}
	v := r.u8()
	r.take(3)
	if v == 0 {
		r.u16()
	} else {
		r.u32()
	}
	if r.bad {
		return false
	}
	return children(r.p, func(typ string, _, e []byte) bool {
		if typ != "infe" {
			return false
		}
		r := &bbuf{p: e}
		ver := r.u8()
		fl := r.take(3)
		it := &heifItem{hidden: fl[2]&1 == 1, image: true}
		switch ver {
		case 2:
			it.id = uint32(r.u16())
		case 3:
			it.id = r.u32()
		default:
			return false // legacy item info entries: not supported
		}
		it.protection = r.u16()
		it.typ = string(r.take(4))
		r.cstring() // name
		switch it.typ {
		case "Exif", "uri ":
			it.image = false
		case "mime":
			if r.cstring() == "application/rdf+xml" {
				it.image = false // XMP
			}
		}
		if r.bad || hm.items[it.id] != nil {
			return false
		}
		hm.items[it.id] = it
		return true
	})
}

func (hm *heifMeta) iloc(b []byte) bool {
	r := &bbuf{p: b}
	v := r.u8()
	r.take(3)
	sz := r.u8()
	offSize, lenSize := int(sz>>4), int(sz&15)
	sz = r.u8()
	baseSize, idxSize := int(sz>>4), int(sz&15)
	if v == 0 {
		idxSize = 0
	}
	if v > 2 {
		return false
	}
	var n uint32
	if v < 2 {
		n = uint32(r.u16())
	} else {
		n = r.u32()
	}
	for i := uint32(0); i < n && !r.bad; i++ {
		var id uint32
		if v < 2 {
			id = uint32(r.u16())
		} else {
			id = r.u32()
		}
		var method uint16
		if v >= 1 {
			method = r.u16() & 0x0F
		}
		if r.u16() != 0 { // data_reference_index: data in another file
			return false
		}
		base := r.uN(baseSize)
		ec := r.u16()
		it := hm.items[id]
		if it == nil || it.located || method > 1 {
			return false
		}
		it.located, it.method = true, method
		for j := uint16(0); j < ec && !r.bad; j++ {
			if hm.extents++; hm.extents > maxExtents {
				return false
			}
			r.uN(idxSize)
			off := base + r.uN(offSize)
			l := r.uN(lenSize)
			if l == 0 && method == 0 {
				return false // "to end of file" extents are not supported
			}
			it.extents = append(it.extents, [2]uint64{off, l})
		}
	}
	return !r.bad && len(r.p) == 0
}

func (hm *heifMeta) iprp(b []byte) bool {
	return children(b, func(typ string, whole, c []byte) bool {
		switch typ {
		case "ipco":
			if hm.props != nil {
				return false
			}
			hm.props = [][]byte{}
			return children(c, func(_ string, whole, _ []byte) bool {
				hm.props = append(hm.props, whole)
				return true
			})
		case "ipma":
			return hm.ipma(c)
		default:
			hm.other = append(hm.other, whole)
		}
		return true
	})
}

func (hm *heifMeta) ipma(b []byte) bool {
	r := &bbuf{p: b}
	v := r.u8()
	fl := r.take(3)
	wide := fl[2]&1 == 1
	n := r.u32()
	for i := uint32(0); i < n && !r.bad; i++ {
		var id uint32
		if v < 1 {
			id = uint32(r.u16())
		} else {
			id = r.u32()
		}
		it := hm.items[id]
		if it == nil || it.hasProps {
			return false
		}
		it.hasProps = true
		c := r.u8()
		for j := uint8(0); j < c; j++ {
			if wide {
				it.props = append(it.props, r.u16())
			} else {
				x := uint16(r.u8())
				it.props = append(it.props, (x&0x80)<<8|x&0x7F)
			}
		}
	}
	return !r.bad
}

func (hm *heifMeta) iref(b []byte) bool {
	r := &bbuf{p: b}
	v := r.u8()
	r.take(3)
	if r.bad {
		return false
	}
	return children(r.p, func(typ string, _, e []byte) bool {
		r := &bbuf{p: e}
		id := func() uint32 {
			if v == 0 {
				return uint32(r.u16())
			}
			return r.u32()
		}
		ref := heifRef{typ: typ, from: id()}
		n := r.u16()
		for i := uint16(0); i < n; i++ {
			ref.to = append(ref.to, id())
		}
		hm.refs = append(hm.refs, ref)
		return !r.bad && len(r.p) == 0
	})
}
