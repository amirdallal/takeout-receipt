package fingerprint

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
