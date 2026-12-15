// Package capture reads the time recorded in a photo file itself: the EXIF DateTimeOriginal (when
// the photo was taken) or, failing that, DateTime (when the file was last changed), of a JPEG or a
// TIFF-based file (TIFF, DNG and the TIFF-based raw formats), with the EXIF time-zone offset when
// the file records one.
//
// EXIF times are wall-clock readings. Two of them can be compared with each other, never with an
// absolute time such as a Takeout sidecar's photoTakenTime, and only when they are the same kind
// of evidence: a DateTimeOriginal with a DateTimeOriginal, a DateTime with a DateTime
// (Comparable). The engine therefore reads both sides of a probable match with this package.
package capture

import (
	"bufio"
	"encoding/binary"
	"io"
	"time"
)

// MaxScan bounds how much of a file Read looks at: EXIF sits at the start of the file.
const MaxScan = 256 << 10

const exifLayout = "2006:01:02 15:04:05"

// EXIF tags used.
const (
	tagDateTime           = 0x0132
	tagExifIFD            = 0x8769
	tagDateTimeOriginal   = 0x9003
	tagOffsetTime         = 0x9010
	tagOffsetTimeOriginal = 0x9011
)

// Stamp is a time recorded in a file.
type Stamp struct {
	Wall      time.Time // the wall-clock reading, in UTC
	Original  bool      // from DateTimeOriginal (when taken); false: DateTime (when last changed)
	Offset    time.Duration
	HasOffset bool // the file records the reading's offset from UTC
}

// Comparable returns the two times to compare for a and b, and false when they are not the same
// kind of evidence. When both record an offset the times are instants (so equal wall clocks in
// two time zones differ); otherwise they are the wall-clock readings.
func Comparable(a, b Stamp) (time.Time, time.Time, bool) {
	if a.Original != b.Original {
		return time.Time{}, time.Time{}, false
	}
	if a.HasOffset && b.HasOffset {
		return a.Wall.Add(-a.Offset), b.Wall.Add(-b.Offset), true
	}
	return a.Wall, b.Wall, true
}

// Detect reports whether head, the first bytes of a file, starts a format Read reads.
func Detect(head []byte) bool {
	return len(head) >= 2 && head[0] == 0xFF && head[1] == 0xD8 ||
		len(head) >= 4 && (string(head[:4]) == "II*\x00" || string(head[:4]) == "MM\x00*")
}

// Time returns the time Read finds, as wall-clock time in UTC.
func Time(r io.Reader) (t time.Time, ok bool) {
	s, ok := Read(r)
	return s.Wall, ok
}

// Read returns the time recorded in r. ok is false when the format is not supported or no valid
// time is recorded. It reads at most MaxScan bytes.
func Read(r io.Reader) (Stamp, bool) {
	br := bufio.NewReader(io.LimitReader(r, MaxScan))
	head, _ := br.Peek(4)
	var tiff []byte
	switch {
	case len(head) >= 2 && head[0] == 0xFF && head[1] == 0xD8:
		tiff = jpegExif(br)
	case len(head) == 4 && (string(head) == "II*\x00" || string(head) == "MM\x00*"):
		tiff, _ = io.ReadAll(br)
	}
	if tiff == nil {
		return Stamp{}, false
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

// fromTIFF reads DateTimeOriginal from the EXIF IFD, else DateTime from IFD0, each with its
// offset (OffsetTimeOriginal, OffsetTime, both in the EXIF IFD) when present.
func fromTIFF(b []byte) (Stamp, bool) {
	if len(b) < 8 {
		return Stamp{}, false
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return Stamp{}, false
	}
	ifd0 := tags(b, bo, bo.Uint32(b[4:8]))
	exif := map[uint16]entry{}
	if off, ok := ifd0[tagExifIFD]; ok {
		exif = tags(b, bo, off.value)
	}
	if t, ok := ascii(b, exif[tagDateTimeOriginal]); ok {
		s := Stamp{Wall: t, Original: true}
		s.Offset, s.HasOffset = offset(b, exif[tagOffsetTimeOriginal])
		return s, true
	}
	if t, ok := ascii(b, ifd0[tagDateTime]); ok {
		s := Stamp{Wall: t}
		s.Offset, s.HasOffset = offset(b, exif[tagOffsetTime])
		return s, true
	}
	return Stamp{}, false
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

// offset parses an EXIF offset string entry ("+02:00"). With its NUL the string is 7 bytes, so
// it is stored at an offset, never inline.
func offset(b []byte, e entry) (time.Duration, bool) {
	const n = 6
	if !e.present || e.typ != 2 || e.count < n || int64(e.value)+n > int64(len(b)) {
		return 0, false
	}
	s := b[e.value : e.value+n]
	digit := func(c byte) (int, bool) { return int(c - '0'), c >= '0' && c <= '9' }
	h1, ok1 := digit(s[1])
	h2, ok2 := digit(s[2])
	m1, ok3 := digit(s[4])
	m2, ok4 := digit(s[5])
	if (s[0] != '+' && s[0] != '-') || s[3] != ':' || !ok1 || !ok2 || !ok3 || !ok4 {
		return 0, false
	}
	h, m := h1*10+h2, m1*10+m2
	if h > 14 || m > 59 {
		return 0, false
	}
	d := time.Duration(h)*time.Hour + time.Duration(m)*time.Minute
	if s[0] == '-' {
		d = -d
	}
	return d, true
}
