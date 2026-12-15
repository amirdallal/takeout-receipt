package fingerprint

import (
	"bytes"
	"strings"
	"testing"
)

// Tests named after the findings of the two outside audits of 2026-12-15 (A-n, B-n).

// smallHEIC builds a minimal HEIC whose one hvc1 item is described by locs (raw iloc item
// entries for an iloc of version 1 with the given size byte), with idat and mdat bodies.
func smallHEIC(sizes byte, locs [][]byte, idat, mdat []byte) []byte {
	meta := [][]byte{
		fullbx("hdlr", 0, 0, u32b(0), []byte("pict"), make([]byte, 12), []byte("\x00")),
		fullbx("pitm", 0, 0, u16b(1)),
		fullbx("iinf", 0, 0, u16b(1), fullbx("infe", 2, 0, u16b(1), u16b(0), []byte("hvc1\x00"))),
		bx("iprp", bx("ipco", bx("hvcC", []byte{1, 1, 0x60, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x5A})),
			fullbx("ipma", 0, 0, u32b(1), u16b(1), []byte{1, 0x81})),
	}
	if locs != nil {
		meta = append(meta, fullbx("iloc", 1, 0, []byte{sizes, 0x00}, u16b(uint16(len(locs))), cat(locs...)))
	}
	if idat != nil {
		meta = append(meta, bx("idat", idat))
	}
	out := cat(bx("ftyp", []byte("heic"), u32b(0), []byte("mif1heic")), fullbx("meta", 0, 0, meta...))
	if mdat != nil {
		out = cat(out, bx("mdat", mdat))
	}
	return out
}

func content(t *testing.T, data []byte) (string, bool) {
	t.Helper()
	sum, _, ok, err := Content(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return sum, ok
}

// A-6: an image item whose data is never located must not yield a content sum; two such files
// with different mdat bytes used to share one.
func TestA6HEIFItemWithoutDataHasNoSum(t *testing.T) {
	a := smallHEIC(0, nil, nil, bytes.Repeat([]byte{1}, 64))
	b := smallHEIC(0, nil, nil, bytes.Repeat([]byte{2}, 64))
	if _, ok := content(t, a); ok {
		t.Error("unlocated primary item: got a content sum")
	}
	if _, ok := content(t, b); ok {
		t.Error("unlocated primary item: got a content sum")
	}
	// An item located with zero bytes of data is refused too.
	empty := smallHEIC(0x44, [][]byte{cat(u16b(1), u16b(1), u16b(0), u16b(0))}, []byte{9}, nil)
	if _, ok := content(t, empty); ok {
		t.Error("item with no extents: got a content sum")
	}
}

// A-18: zero-width extent fields let a short iloc name the whole idat thousands of times.
func TestA18HEIFRepeatedExtentsRefused(t *testing.T) {
	loc := cat(u16b(1), u16b(1), u16b(0), u16b(0xFFFF)) // method 1, 65535 extents of 0 bytes each
	data := smallHEIC(0x00, [][]byte{loc}, bytes.Repeat([]byte{7}, 4096), nil)
	if _, ok := content(t, data); ok {
		t.Error("65535 extents over the same idat bytes: got a content sum")
	}
	// One extent over the whole idat is still fine.
	one := smallHEIC(0x44, [][]byte{cat(u16b(1), u16b(1), u16b(0), u16b(1), u32b(0), u32b(0))}, bytes.Repeat([]byte{7}, 64), nil)
	if _, ok := content(t, one); !ok {
		t.Error("one idat extent: no content sum")
	}
}

// moovOnly builds a movie with no track: an mvhd, an empty mdat and a udta box.
func moovOnly(udta string) []byte {
	mvhd := fullbx("mvhd", 0, 0, u32b(0), u32b(0), u32b(1000), u32b(0),
		u32b(0x10000), u16b(0x100), make([]byte, 10), identity, make([]byte, 24), u32b(2))
	return cat(bx("ftyp", []byte("isom"), u32b(0x200), []byte("isommp41")),
		bx("moov", mvhd), bx("mdat"), bx("udta", []byte(udta)))
}

// A-7: a movie with no track and no sample data must not yield a content sum.
func TestA7MovieWithoutSamplesHasNoSum(t *testing.T) {
	if _, ok := content(t, moovOnly("one")); ok {
		t.Error("movie without samples: got a content sum")
	}
	if _, ok := content(t, moovOnly("other")); ok {
		t.Error("movie without samples: got a content sum")
	}
}

// A-17: containers nested where they do not belong are refused, so nesting depth is bounded.
func TestA17MovieNestingBounded(t *testing.T) {
	m := buildMovie(movieOpts{})
	i := bytes.Index(m, []byte("mdia"))
	if i < 4 {
		t.Fatal("no mdia")
	}
	// Wrap the mdia box in 2000 further mdia boxes.
	start := i - 4
	size := int(be32(m[start:]))
	inner := m[start : start+size]
	for range 2000 {
		inner = bx("mdia", inner)
	}
	grow := len(inner) - size
	out := cat(m[:start], inner, m[start+size:])
	// Fix the sizes of trak and moov, which enclose mdia.
	for _, typ := range []string{"trak", "moov"} {
		j := bytes.Index(out, []byte(typ)) - 4
		putBE32(out[j:], be32(out[j:])+uint32(grow))
	}
	if _, ok := content(t, out); ok {
		t.Error("mdia nested in mdia: got a content sum")
	}
}

func putBE32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
}

// A-30: a pHYs chunk (pixel density) is metadata.
func TestA30PNGPhysIsMetadata(t *testing.T) {
	raw := encodePNG(t, testImage(0))
	phys := pngChunk("pHYs", []byte{0, 0, 0x0B, 0x13, 0, 0, 0x0B, 0x13, 1})
	with := pngRebuild(t, raw, [][]byte{phys}, nil, 0)
	a, _ := mustContent(t, raw)
	b, _ := mustContent(t, with)
	if a != b {
		t.Error("adding pHYs changed the content sum")
	}
	// Unequal X and Y densities change the pixel aspect ratio: that is payload.
	wide := pngChunk("pHYs", []byte{0, 0, 0x0B, 0x13, 0, 0, 0x05, 0x89, 1})
	c, _ := mustContent(t, pngRebuild(t, raw, [][]byte{wide}, nil, 0))
	if c == a {
		t.Error("a non-square pHYs did not change the content sum")
	}
}

// B-13: two still WebP files with one bitstream and different VP8X canvases differ.
func TestB13WebPStillCanvasHashed(t *testing.T) {
	vp8l := riffChunk("VP8L", vp8lData(0))
	canvas := func(w, h byte) []byte { return riffChunk("VP8X", []byte{0, 0, 0, 0, w, 0, 0, h, 0, 0}) }
	a, _ := mustContent(t, webpFile(canvas(47, 31), vp8l))
	b, _ := mustContent(t, webpFile(canvas(99, 31), vp8l))
	if a == b {
		t.Error("different VP8X canvas sizes gave one content sum")
	}
	// A VP8X whose canvas is the bitstream's size changes nothing (a tool adding EXIF adds one).
	plain, _ := mustContent(t, webpFile(vp8l))
	if a != plain {
		t.Error("VP8X with the bitstream's canvas changed the content sum")
	}
}

// B-3: a Motion Photo JPEG yields, besides its sum, the sum of its still picture alone, which
// equals the sum of the same JPEG with the video stripped.
func TestB3MotionPhotoStillSum(t *testing.T) {
	jpg := jpegInsert(encodeJPEG(t, testImage(0)), exifAPP1("2019:01:01 10:00:00", 1, nil))
	motion := cat(jpg, buildMovie(movieOpts{}))
	still, err := Sums(bytes.NewReader(motion))
	if err != nil || !still.OK {
		t.Fatalf("motion photo: %+v %v", still, err)
	}
	plain, err := Sums(bytes.NewReader(jpegInsert(encodeJPEG(t, testImage(0)), exifAPP1("2020:02:02 10:00:00", 1, nil))))
	if err != nil || !plain.OK {
		t.Fatalf("plain: %+v %v", plain, err)
	}
	if still.Still == "" || still.Still != plain.Sum {
		t.Errorf("still sum %q, want the stripped copy's sum %q", still.Still, plain.Sum)
	}
	if still.Sum == plain.Sum {
		t.Error("the whole motion photo's sum equals the still's")
	}
	if plain.Still != "" {
		t.Error("a JPEG without a video has a still sum")
	}
	// A trailer that is not a movie (a gain map, say) gives no still sum.
	gain := cat(jpg, encodeJPEG(t, testImage(5)))
	if s, _ := Sums(bytes.NewReader(gain)); s.Still != "" {
		t.Error("a JPEG trailer without a movie gave a still sum")
	}
}

// The content-sum version was bumped once for the changes above (D-022).
func TestContentVersionBumped(t *testing.T) {
	if Version != 2 {
		t.Fatalf("Version = %d, want 2", Version)
	}
	if !strings.Contains(tagPrefix, "/v2/") {
		t.Fatalf("tag %q", tagPrefix)
	}
}
