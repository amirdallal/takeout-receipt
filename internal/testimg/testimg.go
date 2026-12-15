// Package testimg builds small synthetic JPEG files for tests: a real picture made in code, and
// the same picture with an EXIF block whose capture date can be changed without touching the
// picture data. Nothing here comes from a real photo (docs/DECISIONS.md D-006).
package testimg

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
)

// JPEG returns a 32x24 JPEG whose pixels depend on seed.
func JPEG(seed int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{uint8(x*7 + seed), uint8(y*5 + seed*3), uint8(x + y), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
		panic(err) // encoding an in-memory image cannot fail
	}
	return b.Bytes()
}

// WithExif inserts, right after SOI, an EXIF APP1 segment whose DateTimeOriginal is date
// ("2006:01:02 15:04:05"). The picture data is unchanged, so the content hash is too.
func WithExif(jpg []byte, date string) []byte {
	le := binary.LittleEndian
	var t bytes.Buffer
	t.WriteString("II*\x00")
	_ = binary.Write(&t, le, uint32(8))
	// IFD0 at 8: one entry, the EXIF IFD pointer; next IFD 0.
	exifIFD := uint32(8 + 2 + 12 + 4)
	_ = binary.Write(&t, le, uint16(1))
	writeEntry(&t, 0x8769, 4, 1, exifIFD)
	_ = binary.Write(&t, le, uint32(0))
	// EXIF IFD: one entry, DateTimeOriginal, string right after the IFD.
	str := exifIFD + 2 + 12 + 4
	_ = binary.Write(&t, le, uint16(1))
	writeEntry(&t, 0x9003, 2, 20, str)
	_ = binary.Write(&t, le, uint32(0))
	t.WriteString(date + "\x00")

	body := append([]byte("Exif\x00\x00"), t.Bytes()...)
	n := len(body) + 2
	seg := append([]byte{0xFF, 0xE1, byte(n >> 8), byte(n)}, body...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

// Exif lists the date tags WithExifTags writes; empty fields are left out.
type Exif struct {
	Original       string // DateTimeOriginal, "2006:01:02 15:04:05"
	DateTime       string // DateTime (IFD0), the time the file was last changed
	OffsetOriginal string // OffsetTimeOriginal, "+02:00"
	Offset         string // OffsetTime
}

// WithExifTags inserts, right after SOI, an EXIF APP1 segment holding the tags of e.
func WithExifTags(jpg []byte, e Exif) []byte {
	le := binary.LittleEndian
	type ent struct {
		tag uint16
		s   string
	}
	var ifd0, exif []ent
	if e.DateTime != "" {
		ifd0 = append(ifd0, ent{0x0132, e.DateTime})
	}
	for _, x := range []ent{{0x9003, e.Original}, {0x9010, e.Offset}, {0x9011, e.OffsetOriginal}} {
		if x.s != "" {
			exif = append(exif, x)
		}
	}
	exifIFD := uint32(8 + 2 + 12*(len(ifd0)+1) + 4)
	data := exifIFD + uint32(2+12*len(exif)+4)
	var strs bytes.Buffer
	put := func(t *bytes.Buffer, x ent) {
		s := x.s + "\x00"
		writeEntry(t, x.tag, 2, uint32(len(s)), data+uint32(strs.Len()))
		strs.WriteString(s)
	}
	var t bytes.Buffer
	t.WriteString("II*\x00")
	_ = binary.Write(&t, le, uint32(8))
	_ = binary.Write(&t, le, uint16(len(ifd0)+1))
	for _, x := range ifd0 {
		put(&t, x)
	}
	writeEntry(&t, 0x8769, 4, 1, exifIFD)
	_ = binary.Write(&t, le, uint32(0))
	_ = binary.Write(&t, le, uint16(len(exif)))
	for _, x := range exif {
		put(&t, x)
	}
	_ = binary.Write(&t, le, uint32(0))
	t.Write(strs.Bytes())
	return insertAPP1(jpg, t.Bytes())
}

func insertAPP1(jpg, tiff []byte) []byte {
	body := append([]byte("Exif\x00\x00"), tiff...)
	n := len(body) + 2
	seg := append([]byte{0xFF, 0xE1, byte(n >> 8), byte(n)}, body...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func writeEntry(t *bytes.Buffer, tag, typ uint16, count, value uint32) {
	le := binary.LittleEndian
	_ = binary.Write(t, le, tag)
	_ = binary.Write(t, le, typ)
	_ = binary.Write(t, le, count)
	_ = binary.Write(t, le, value)
}
