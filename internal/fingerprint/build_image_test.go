package fingerprint

// Fixture builders for JPEG, PNG, GIF and WebP. Every fixture is synthetic,
// generated in code.

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func testImage(seed int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 48, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 48; x++ {
			img.Set(x, y, color.RGBA{uint8(x*5 + seed), uint8(y * 7), uint8((x + y) * 3), 255})
		}
	}
	return img
}

func encodeJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeGIF(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, img, &gif.Options{NumColors: 64}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// jpegSeg builds a JPEG marker segment.
func jpegSeg(marker byte, body []byte) []byte {
	n := len(body) + 2
	return cat([]byte{0xFF, marker, byte(n >> 8), byte(n)}, body)
}

// jpegInsert puts segments right after SOI, as metadata writers do.
func jpegInsert(jpg []byte, segs ...[]byte) []byte {
	return cat(jpg[:2], cat(segs...), jpg[2:])
}

// exifAPP1 builds an EXIF APP1 segment with a DateTime, an Orientation and an
// embedded JPEG thumbnail in IFD1, little-endian TIFF.
func exifAPP1(date string, orientation uint16, thumb []byte) []byte {
	le := binary.LittleEndian
	var t bytes.Buffer
	t.WriteString("II*\x00")
	binary.Write(&t, le, uint32(8))
	// IFD0 at 8: 2 entries, next IFD offset.
	ifd0 := 8
	dateOff := ifd0 + 2 + 2*12 + 4
	ifd1 := dateOff + 20
	thumbOff := ifd1 + 2 + 2*12 + 4
	binary.Write(&t, le, uint16(2))
	binary.Write(&t, le, [4]uint16{0x0112, 3, 1, 0})
	binary.Write(&t, le, uint32(orientation))
	binary.Write(&t, le, [2]uint16{0x0132, 2})
	binary.Write(&t, le, [2]uint32{20, uint32(dateOff)})
	binary.Write(&t, le, uint32(ifd1))
	d := make([]byte, 20)
	copy(d, date)
	t.Write(d)
	binary.Write(&t, le, uint16(2))
	binary.Write(&t, le, [2]uint16{0x0201, 4})
	binary.Write(&t, le, [2]uint32{1, uint32(thumbOff)})
	binary.Write(&t, le, [2]uint16{0x0202, 4})
	binary.Write(&t, le, [2]uint32{1, uint32(len(thumb))})
	binary.Write(&t, le, uint32(0))
	t.Write(thumb)
	return jpegSeg(0xE1, cat([]byte("Exif\x00\x00"), t.Bytes()))
}

func xmpAPP1(packet string) []byte {
	return jpegSeg(0xE1, cat([]byte("http://ns.adobe.com/xap/1.0/\x00"), []byte(packet)))
}

func iccAPP2(profile []byte) []byte {
	return jpegSeg(0xE2, cat([]byte("ICC_PROFILE\x00\x01\x01"), profile))
}

// scanDataOffset returns the offset of the first entropy-coded byte.
func scanDataOffset(t testing.TB, jpg []byte) int {
	t.Helper()
	i := 2
	for i+4 <= len(jpg) {
		m := jpg[i+1]
		n := int(jpg[i+2])<<8 | int(jpg[i+3])
		if m == 0xDA {
			return i + 2 + n
		}
		i += 2 + n
	}
	t.Fatal("no SOS")
	return 0
}

// flipEntropyByte changes one byte of entropy-coded data without creating or
// destroying a 0xFF marker prefix.
func flipEntropyByte(t testing.TB, jpg []byte) []byte {
	t.Helper()
	out := bytes.Clone(jpg)
	for i := scanDataOffset(t, jpg) + 10; i < len(out)-2; i++ {
		if out[i] != 0xFF && out[i-1] != 0xFF && out[i]^0x01 != 0xFF {
			out[i] ^= 0x01
			return out
		}
	}
	t.Fatal("no byte to flip")
	return nil
}

func pngChunk(typ string, data []byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, uint32(len(data)))
	b.WriteString(typ)
	b.Write(data)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(cat([]byte(typ), data)))
	return b.Bytes()
}

type pngChunkT struct {
	typ  string
	data []byte
}

func pngChunks(t testing.TB, p []byte) []pngChunkT {
	t.Helper()
	var out []pngChunkT
	for i := 8; i < len(p); {
		n := int(binary.BigEndian.Uint32(p[i:]))
		out = append(out, pngChunkT{string(p[i+4 : i+8]), p[i+8 : i+8+n]})
		i += 12 + n
	}
	return out
}

// pngRebuild writes chunks back out; extra chunks go right after IHDR and
// before IEND, and the IDAT data is re-split into pieces of at most split
// bytes (0: keep as one chunk).
func pngRebuild(t testing.TB, p []byte, afterIHDR, beforeIEND [][]byte, split int) []byte {
	t.Helper()
	var idat []byte
	var b bytes.Buffer
	b.Write(p[:8])
	for _, c := range pngChunks(t, p) {
		switch c.typ {
		case "IDAT":
			idat = append(idat, c.data...)
			continue
		case "IEND":
			for len(idat) > 0 {
				n := len(idat)
				if split > 0 && n > split {
					n = split
				}
				b.Write(pngChunk("IDAT", idat[:n]))
				idat = idat[n:]
			}
			for _, x := range beforeIEND {
				b.Write(x)
			}
		}
		b.Write(pngChunk(c.typ, c.data))
		if c.typ == "IHDR" {
			for _, x := range afterIHDR {
				b.Write(x)
			}
		}
	}
	return b.Bytes()
}

// gifInsert puts extension blocks right after the header and global colour
// table.
func gifInsert(g []byte, blocks ...[]byte) []byte {
	at := 13
	if g[10]&0x80 != 0 {
		at += 3 << (int(g[10]&7) + 1)
	}
	return cat(g[:at], cat(blocks...), g[at:])
}

func gifComment(text string) []byte {
	return cat([]byte{0x21, 0xFE, byte(len(text))}, []byte(text), []byte{0})
}

func gifXMP(packet string) []byte {
	return cat([]byte{0x21, 0xFF, 11}, []byte("XMP DataXMP"), []byte{byte(len(packet))}, []byte(packet), []byte{0})
}

func riffChunk(fourcc string, data []byte) []byte {
	var b bytes.Buffer
	b.WriteString(fourcc)
	binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	if len(data)%2 == 1 {
		b.WriteByte(0)
	}
	return b.Bytes()
}

func webpFile(chunks ...[]byte) []byte {
	body := cat([]byte("WEBP"), cat(chunks...))
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(len(body)))
	b.Write(body)
	return b.Bytes()
}

func vp8x(flags byte) []byte {
	return riffChunk("VP8X", []byte{flags, 0, 0, 0, 47, 0, 0, 31, 0, 0})
}

// vp8lData is a stand-in VP8L bitstream: a real header for a 48x32 picture (the size vp8x
// announces), then bytes the parser does not decode.
func vp8lData(seed byte) []byte {
	d := make([]byte, 37)
	copy(d, []byte{0x2F, 0x2F, 0xC0, 0x07, 0x00}) // width-1 = 47, height-1 = 31
	for i := 5; i < len(d); i++ {
		d[i] = byte(i)*13 + seed
	}
	return d
}
