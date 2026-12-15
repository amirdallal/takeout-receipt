// Package capture reads when a photo was taken from the photo file itself: the EXIF
// DateTimeOriginal (or, failing that, DateTime) of a JPEG or a TIFF-based file (TIFF, DNG and the
// TIFF-based raw formats).
//
// EXIF times carry no time zone, so Time returns the wall-clock reading in UTC. Two such times
// can be compared with each other, never with an absolute time such as a Takeout sidecar's
// photoTakenTime. The engine therefore reads both sides of a probable match with this package.
package capture

import (
	"bufio"
	"encoding/binary"
	"io"
	"time"
)

// maxScan bounds how much of a file is read: EXIF sits at the start of the file.
const maxScan = 256 << 10

const exifLayout = "2006:01:02 15:04:05"

// EXIF tags used.
const (
	tagDateTime         = 0x0132
	tagExifIFD          = 0x8769
	tagDateTimeOriginal = 0x9003
)

// Time returns the capture time recorded in r, as wall-clock time in UTC. ok is false when the
// format is not supported or no valid time is recorded. It reads at most 256 KiB.
func Time(r io.Reader) (t time.Time, ok bool) {
	br := bufio.NewReader(io.LimitReader(r, maxScan))
	head, _ := br.Peek(4)
	var tiff []byte
	switch {
	case len(head) >= 2 && head[0] == 0xFF && head[1] == 0xD8:
		tiff = jpegExif(br)
	case len(head) == 4 && (string(head) == "II*\x00" || string(head) == "MM\x00*"):
		tiff, _ = io.ReadAll(br)
	}
	if tiff == nil {
		return time.Time{}, false
	}
	return fromTIFF(tiff)
}

// jpegExif returns the TIFF data of the first EXIF APP1 segment, or nil.
func jpegExif(br *bufio.Reader) []byte {
	if _, err := br.Discard(2); err != nil {
		return nil
	}
	for {
		b, err := br.ReadByte()
		if err != nil || b != 0xFF {
			return nil
		}
		m, err := br.ReadByte()
		for err == nil && m == 0xFF { // fill bytes
			m, err = br.ReadByte()
		}
		if err != nil || m == 0xDA || m == 0xD9 { // SOS or EOI: no EXIF before the picture
			return nil
		}
		var l [2]byte
		if _, err := io.ReadFull(br, l[:]); err != nil {
			return nil
		}
		n := int(binary.BigEndian.Uint16(l[:])) - 2
		if n < 0 {
			return nil
		}
		if m != 0xE1 {
			if _, err := br.Discard(n); err != nil {
				return nil
			}
			continue
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(br, body); err != nil {
			return nil
		}
		if len(body) > 6 && string(body[:6]) == "Exif\x00\x00" {
			return body[6:]
		}
	}
}

// fromTIFF reads DateTimeOriginal from the EXIF IFD, else DateTime from IFD0.
func fromTIFF(b []byte) (time.Time, bool) {
	if len(b) < 8 {
		return time.Time{}, false
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return time.Time{}, false
	}
	ifd0 := tags(b, bo, bo.Uint32(b[4:8]))
	if off, ok := ifd0[tagExifIFD]; ok {
		if t, ok := ascii(b, tags(b, bo, off.value)[tagDateTimeOriginal]); ok {
			return t, true
		}
	}
	return ascii(b, ifd0[tagDateTime])
}

type entry struct {
	typ, count, value uint32
	present           bool
}

// tags reads one IFD's entries. A malformed IFD gives whatever entries could be read.
func tags(b []byte, bo binary.ByteOrder, off uint32) map[uint16]entry {
	out := map[uint16]entry{}
	if int64(off)+2 > int64(len(b)) {
		return out
	}
	n := int(bo.Uint16(b[off:]))
	p := int(off) + 2
	for i := 0; i < n && p+12 <= len(b); i, p = i+1, p+12 {
		out[bo.Uint16(b[p:])] = entry{
			typ:     uint32(bo.Uint16(b[p+2:])),
			count:   bo.Uint32(b[p+4:]),
			value:   bo.Uint32(b[p+8:]),
			present: true,
		}
	}
	return out
}

// ascii parses an EXIF date string entry ("2006:01:02 15:04:05").
func ascii(b []byte, e entry) (time.Time, bool) {
	const n = len(exifLayout)
	if !e.present || e.typ != 2 || e.count < uint32(n) || int64(e.value)+int64(n) > int64(len(b)) {
		return time.Time{}, false
	}
	t, err := time.Parse(exifLayout, string(b[e.value:int(e.value)+n]))
	if err != nil || t.Year() < 1800 {
		return time.Time{}, false
	}
	return t, true
}
