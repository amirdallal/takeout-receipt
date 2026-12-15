package fingerprint

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"sort"
)

// extent is one piece of an image item's data in the file.
type extent struct {
	off, end uint64
	done     uint64 // bytes of it already hashed
	h        hash.Hash
}

// parseHEIF hashes a HEIF image (HEIC, AVIF): for every image item (not Exif,
// XMP or URI items) its type, hidden flag, properties and coded data, then
// the primary item and the item references, all with item IDs replaced by
// ordinals; plus every top-level box other than ftyp, meta, mdat, free and
// skip (for example a motion-photo video box). See doc.go.
func parseHEIF(s *stream, kind string) (string, error) {
	var (
		hm    *heifMeta
		exts  []*extent
		next  int // first extent not yet complete
		extra = sha256.New()
		items []*heifItem
		dataH = map[uint32]hash.Hash{}
	)
	for {
		eof, err := s.atEOF()
		if err != nil {
			return kind, err
		}
		if eof {
			break
		}
		b, err := readBox(s, -1)
		if err != nil {
			return kind, err
		}
		switch b.typ {
		case "meta":
			if hm != nil {
				return kind, errBad
			}
			body, err := readBody(s, b, maxMetaBox)
			if err != nil {
				return kind, err
			}
			var ok bool
			if hm, ok = parseMeta(body); !ok {
				return kind, errBad
			}
			if items, exts, ok = hm.layout(dataH); !ok {
				return kind, errBad
			}
		case "mdat":
			if hm == nil {
				return kind, errBad // item data before meta: not supported
			}
			if next, err = streamExtents(s, b, exts, next); err != nil {
				return kind, err
			}
		case "free", "skip":
			err = skipBox(s, b)
		case "ftyp", "moov", "moof":
			return kind, errBad
		default:
			if b.body < 0 {
				return kind, errBad
			}
			frame(extra, b.typ, b.body)
			err = s.copyTo(extra, b.body)
		}
		if err != nil {
			return kind, err
		}
		if b.body < 0 {
			break
		}
	}
	if hm == nil || next < len(exts) {
		return kind, errBad // no meta, or item data missing (truncated)
	}
	if !hm.finish(s.h, items, dataH) {
		return kind, errBad
	}
	frame(s.h, "boxes", 0)
	s.h.Write(extra.Sum(nil))
	return kind, nil
}

// layout picks the image items (sorted by ID), hashes their idat data, and
// returns the file extents of the rest sorted by offset. Every image item must
// be located and have data (an item without any would add nothing to the sum,
// so two different files could share it). Extents of one item must be
// ascending and no two extents may overlap; idat bytes may be used once.
func (hm *heifMeta) layout(dataH map[uint32]hash.Hash) ([]*heifItem, []*extent, bool) {
	var items []*heifItem
	for _, it := range hm.items {
		if it.image {
			items = append(items, it)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].id < items[j].id })
	var exts []*extent
	var idatUsed uint64
	for _, it := range items {
		if !it.located {
			return nil, nil, false
		}
		h := sha256.New()
		dataH[it.id] = h
		var last, total uint64
		for j, e := range it.extents {
			if it.method == 1 {
				off, l := e[0], e[1]
				if off > uint64(len(hm.idat)) {
					return nil, nil, false
				}
				if l == 0 {
					l = uint64(len(hm.idat)) - off
				}
				if l > uint64(len(hm.idat))-off {
					return nil, nil, false
				}
				if idatUsed += l; idatUsed > uint64(len(hm.idat)) {
					return nil, nil, false // idat bytes referenced more than once
				}
				total += l
				h.Write(hm.idat[off : off+l])
				continue
			}
			end := e[0] + e[1]
			if end < e[0] || (j > 0 && e[0] < last) {
				return nil, nil, false
			}
			last = end
			total += e[1]
			exts = append(exts, &extent{off: e[0], end: end, h: h})
		}
		if total == 0 {
			return nil, nil, false
		}
	}
	sort.SliceStable(exts, func(i, j int) bool { return exts[i].off < exts[j].off })
	for i := 1; i < len(exts); i++ {
		if exts[i].off < exts[i-1].end {
			return nil, nil, false
		}
	}
	return items, exts, true
}

// streamExtents reads one mdat body, feeding the bytes of image-item
// extents to their item hashes. An extent must lie wholly inside one mdat
// body. It returns the index of the first extent not yet complete.
func streamExtents(s *stream, b box, exts []*extent, next int) (int, error) {
	toEOF := b.body < 0
	end := uint64(s.pos) + uint64(b.body)
	for toEOF || uint64(s.pos) < end {
		if next >= len(exts) {
			if toEOF {
				_, err := discardRest(s)
				return next, err
			}
			return next, s.copyTo(nil, int64(end-uint64(s.pos)))
		}
		e := exts[next]
		pos := uint64(s.pos)
		at := e.off + e.done
		if at < pos {
			return next, errBad // extent starts outside an mdat body
		}
		if at > pos {
			gap := at - pos
			if !toEOF && at > end {
				gap = end - pos
			}
			if err := s.copyTo(nil, int64(gap)); err != nil {
				return next, err
			}
			continue
		}
		n := e.end - at
		if !toEOF && at+n > end {
			return next, errBad // extent runs past the end of this mdat
		}
		if err := s.copyTo(e.h, int64(n)); err != nil {
			return next, err
		}
		e.done += n
		next++
	}
	return next, nil
}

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
