package fingerprint

import (
	"encoding/binary"
	"hash"
)

// finish writes the item description into h. Item IDs are replaced by the
// item's ordinal among image items, so only structure, not numbering, counts.
func (hm *heifMeta) finish(h hash.Hash, items []*heifItem, dataH map[uint32]hash.Hash) bool {
	ord := map[uint32]uint32{}
	for i, it := range items {
		ord[it.id] = uint32(i)
	}
	var u [4]byte
	put := func(v uint32) {
		binary.BigEndian.PutUint32(u[:], v)
		h.Write(u[:])
	}
	frame(h, "items", int64(len(items)))
	for _, it := range items {
		frame(h, "item", 0)
		h.Write([]byte(it.typ))
		if it.hidden {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
		put(uint32(it.protection))
		frame(h, "props", int64(len(it.props)))
		for _, p := range it.props {
			idx := int(p & 0x7FFF)
			if idx > len(hm.props) {
				return false
			}
			put(uint32(p & 0x8000))
			if idx > 0 {
				prop := hm.props[idx-1]
				frame(h, "prop", int64(len(prop)))
				h.Write(prop)
			}
		}
		frame(h, "data", 0)
		h.Write(dataH[it.id].Sum(nil))
	}
	frame(h, "primary", 0)
	put(ord[hm.pitm])
	for _, o := range hm.other {
		frame(h, "other", int64(len(o)))
		h.Write(o)
	}
	for _, r := range hm.refs {
		from, ok := ord[r.from]
		if !ok {
			continue // reference from a metadata item, e.g. Exif cdsc
		}
		frame(h, "ref", int64(len(r.to)))
		h.Write([]byte(r.typ))
		put(from)
		for _, to := range r.to {
			if o, ok := ord[to]; ok {
				put(o)
			} else {
				put(0xFFFFFFFF) // a metadata item
			}
		}
	}
	return true
}
