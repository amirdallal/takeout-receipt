package fingerprint

// Hand-built ISO-BMFF fixtures: MP4/MOV movies and HEIC images.

import (
	"bytes"
	"encoding/binary"
)

func u16b(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func u32b(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
func u64b(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

func bx(typ string, body ...[]byte) []byte {
	b := cat(body...)
	return cat(u32b(uint32(8+len(b))), []byte(typ), b)
}

func fullbx(typ string, version byte, flags uint32, body ...[]byte) []byte {
	return bx(typ, cat([]byte{version, byte(flags >> 16), byte(flags >> 8), byte(flags)}, cat(body...)))
}

var identity = cat(u32b(0x10000), u32b(0), u32b(0), u32b(0), u32b(0x10000), u32b(0), u32b(0), u32b(0), u32b(0x40000000))
var rot90 = cat(u32b(0), u32b(0x10000), u32b(0), u32b(0xFFFF0000), u32b(0), u32b(0), u32b(1080<<16), u32b(0), u32b(0x40000000))
var mirror = cat(u32b(0xFFFF0000), u32b(0), u32b(0), u32b(0), u32b(0x10000), u32b(0), u32b(48<<16), u32b(0), u32b(0x40000000))

// movieOpts describes one synthetic movie. The zero value plus samples is a
// plain moov-after-mdat MP4.
type movieOpts struct {
	brand     string // "isom" default; "qt  " for MOV
	moovFirst bool
	ctime     uint32
	matrix    []byte
	co64      bool
	udta      []byte // extra metadata box inside moov
	topMeta   []byte // extra top-level box (e.g. XMP uuid), before mdat
	samples   [][]byte
	perChunk  uint32
	stts      []byte // override
	mdatPad   []byte // bytes in mdat before the samples
}

func defaultSamples() [][]byte {
	s := make([][]byte, 6)
	for i := range s {
		s[i] = bytes.Repeat([]byte{byte(0x10 + i)}, 40+i*9)
	}
	return s
}

func buildMovie(o movieOpts) []byte {
	if o.brand == "" {
		o.brand = "isom"
	}
	if o.samples == nil {
		o.samples = defaultSamples()
	}
	if o.perChunk == 0 {
		o.perChunk = 2
	}
	if o.matrix == nil {
		o.matrix = identity
	}
	ftyp := bx("ftyp", []byte(o.brand), u32b(0x200), []byte(o.brand), []byte("mp41"))
	payload := cat(o.mdatPad, cat(o.samples...))
	mdat := bx("mdat", payload)
	moov := func(mdatBody int) []byte {
		var offs []uint64
		pos := uint64(mdatBody + len(o.mdatPad))
		for i, s := range o.samples {
			if uint32(i)%o.perChunk == 0 {
				offs = append(offs, pos)
			}
			pos += uint64(len(s))
		}
		var stco []byte
		if o.co64 {
			stco = fullbx("co64", 0, 0, u32b(uint32(len(offs))))
			for _, v := range offs {
				stco = append(stco, u64b(v)...)
			}
		} else {
			stco = fullbx("stco", 0, 0, u32b(uint32(len(offs))))
			for _, v := range offs {
				stco = append(stco, u32b(uint32(v))...)
			}
		}
		binary.BigEndian.PutUint32(stco, uint32(len(stco)))
		var sizes []byte
		for _, s := range o.samples {
			sizes = append(sizes, u32b(uint32(len(s)))...)
		}
		stts := o.stts
		if stts == nil {
			stts = fullbx("stts", 0, 0, u32b(1), u32b(uint32(len(o.samples))), u32b(1000))
		}
		avc1 := bx("avc1", make([]byte, 78), bx("avcC", []byte{1, 0x64, 0, 0x1F, 0xFF, 0xE1}))
		stbl := bx("stbl",
			fullbx("stsd", 0, 0, u32b(1), avc1),
			stts,
			fullbx("stsc", 0, 0, u32b(1), u32b(1), u32b(o.perChunk), u32b(1)),
			fullbx("stsz", 0, 0, u32b(0), u32b(uint32(len(o.samples))), sizes),
			stco,
		)
		minf := bx("minf",
			fullbx("vmhd", 0, 1, make([]byte, 8)),
			bx("dinf", fullbx("dref", 0, 0, u32b(1), fullbx("url ", 0, 1))),
			stbl,
		)
		mdia := bx("mdia",
			fullbx("mdhd", 0, 0, u32b(o.ctime), u32b(o.ctime), u32b(30000), u32b(6000), u16b(0x55C4), u16b(0)),
			fullbx("hdlr", 0, 0, u32b(0), []byte("vide"), make([]byte, 12), []byte("VideoHandler\x00")),
			minf,
		)
		tkhd := fullbx("tkhd", 0, 3, u32b(o.ctime), u32b(o.ctime), u32b(1), u32b(0), u32b(6000),
			make([]byte, 8), u16b(0), u16b(0), u16b(0), u16b(0), o.matrix, u32b(48<<16), u32b(32<<16))
		mvhd := fullbx("mvhd", 0, 0, u32b(o.ctime), u32b(o.ctime), u32b(1000), u32b(6000),
			u32b(0x10000), u16b(0x100), make([]byte, 10), o.matrix, make([]byte, 24), u32b(2))
		return bx("moov", mvhd, bx("trak", tkhd, mdia), o.udta)
	}
	if o.moovFirst {
		probe := moov(0)
		start := len(ftyp) + len(probe) + len(o.topMeta) + 8
		return cat(ftyp, moov(start), o.topMeta, mdat)
	}
	start := len(ftyp) + len(o.topMeta) + 8
	return cat(ftyp, o.topMeta, mdat, moov(start))
}

func appleUdta(date string) []byte {
	return bx("udta", bx("\xa9day", u16b(uint16(len(date))), u16b(0x55C4), []byte(date)))
}

func xmpUUIDBox(packet string) []byte {
	return bx("uuid", []byte(xmpUUID), []byte(packet))
}

// heicOpts describes one synthetic HEIC: a 2-tile grid (primary), a
// thumbnail, optional Exif and XMP items.
type heicOpts struct {
	exif         []byte
	xmp          []byte
	metaSeparate bool // put Exif/XMP data in a second mdat after the image data (exiftool style)
	tiles        [2][]byte
	thumb        []byte
	dimgOrder    [2]uint32
	pitm         uint32
	irot         byte
	extraTop     []byte // e.g. an mpvd motion-photo box after mdat
	renumber     uint32 // added to every item ID
}

func defaultHEIC() heicOpts {
	return heicOpts{
		tiles:     [2][]byte{bytes.Repeat([]byte{0xA1}, 300), bytes.Repeat([]byte{0xB2}, 280)},
		thumb:     bytes.Repeat([]byte{0xC3}, 90),
		dimgOrder: [2]uint32{2, 3},
		pitm:      1,
	}
}

func buildHEIC(o heicOpts) []byte {
	id := func(v uint32) uint32 { return v + o.renumber }
	ftyp := bx("ftyp", []byte("heic"), u32b(0), []byte("mif1heic"))
	type item struct {
		id   uint32
		typ  string
		mime string
		data []byte
		idat bool
		meta bool
	}
	grid := []byte{0, 0, 0, 1, 0, 32, 0, 48} // version, flags, rows-1, cols-1, h, w
	items := []item{
		{id: id(1), typ: "grid", data: grid, idat: true},
		{id: id(2), typ: "hvc1", data: o.tiles[0]},
		{id: id(3), typ: "hvc1", data: o.tiles[1]},
		{id: id(4), typ: "hvc1", data: o.thumb},
	}
	if o.exif != nil {
		items = append(items, item{id: id(5), typ: "Exif", data: o.exif, meta: true})
	}
	if o.xmp != nil {
		items = append(items, item{id: id(6), typ: "mime", mime: "application/rdf+xml", data: o.xmp, meta: true})
	}
	meta := func(dataStart int) []byte {
		var infe [][]byte
		for _, it := range items {
			body := cat(u16b(uint16(it.id)), u16b(0), []byte(it.typ), []byte("\x00"))
			if it.mime != "" {
				body = cat(body, []byte(it.mime+"\x00"))
			}
			flags := uint32(0)
			if it.typ == "hvc1" && it.id != id(4) {
				flags = 1 // tiles are hidden
			}
			infe = append(infe, fullbx("infe", 2, flags, body))
		}
		// Data layout: image data first, then (optionally separately) metadata.
		var iloc [][]byte
		pos := uint32(dataStart)
		place := func(it item) {
			iloc = append(iloc, cat(u16b(uint16(it.id)), u16b(0), u16b(0), u16b(1), u32b(pos), u32b(uint32(len(it.data)))))
			pos += uint32(len(it.data))
		}
		if !o.metaSeparate {
			for _, it := range items {
				if it.meta {
					place(it)
				}
			}
		}
		for _, it := range items {
			if it.idat {
				iloc = append(iloc, cat(u16b(uint16(it.id)), u16b(1), u16b(0), u16b(1), u32b(0), u32b(uint32(len(it.data)))))
			} else if !it.meta {
				place(it)
			}
		}
		if o.metaSeparate {
			pos += 8 // second mdat header
			for _, it := range items {
				if it.meta {
					place(it)
				}
			}
		}
		irefs := [][]byte{
			bx("dimg", u16b(uint16(id(1))), u16b(2), u16b(uint16(id(o.dimgOrder[0]))), u16b(uint16(id(o.dimgOrder[1])))),
			bx("thmb", u16b(uint16(id(4))), u16b(1), u16b(uint16(id(1)))),
		}
		for _, it := range items {
			if it.meta {
				irefs = append(irefs, bx("cdsc", u16b(uint16(it.id)), u16b(1), u16b(uint16(id(1)))))
			}
		}
		props := [][]byte{
			bx("hvcC", []byte{1, 1, 0x60, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x5A}),
			fullbx("ispe", 0, 0, u32b(48), u32b(32)),
			bx("irot", []byte{o.irot}),
		}
		ipma := [][]byte{
			cat(u16b(uint16(id(1))), []byte{2, 2, 3}),
			cat(u16b(uint16(id(2))), []byte{2, 0x81, 2}),
			cat(u16b(uint16(id(3))), []byte{2, 0x81, 2}),
			cat(u16b(uint16(id(4))), []byte{2, 0x81, 2}),
		}
		return fullbx("meta", 0, 0,
			fullbx("hdlr", 0, 0, u32b(0), []byte("pict"), make([]byte, 12), []byte("\x00")),
			fullbx("pitm", 0, 0, u16b(uint16(id(o.pitm)))),
			fullbx("iinf", 0, 0, u16b(uint16(len(infe))), cat(infe...)),
			fullbx("iref", 0, 0, cat(irefs...)),
			bx("iprp", bx("ipco", cat(props...)), fullbx("ipma", 0, 0, u32b(uint32(len(ipma))), cat(ipma...))),
			fullbx("iloc", 1, 0, []byte{0x44, 0x00}, u16b(uint16(len(iloc))), cat(iloc...)),
			bx("idat", grid),
		)
	}
	var imgData, metaData []byte
	if !o.metaSeparate {
		for _, it := range items {
			if it.meta {
				imgData = append(imgData, it.data...)
			}
		}
	}
	for _, it := range items {
		if !it.idat && !it.meta {
			imgData = append(imgData, it.data...)
		}
	}
	if o.metaSeparate {
		for _, it := range items {
			if it.meta {
				metaData = append(metaData, it.data...)
			}
		}
	}
	probe := meta(0)
	start := len(ftyp) + len(probe) + 8
	out := cat(ftyp, meta(start), bx("mdat", imgData), o.extraTop)
	if o.metaSeparate {
		if o.extraTop != nil {
			panic("metaSeparate with extraTop: offsets would be wrong")
		}
		out = cat(out, bx("mdat", metaData))
	}
	return out
}
