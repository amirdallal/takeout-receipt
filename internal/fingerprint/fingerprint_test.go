package fingerprint

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"
)

type variant struct {
	name string
	data []byte
}

// family is one original file, rewrites of it that change only metadata
// (Content must be equal), and changes to its picture or video data (Content
// must differ, or ok=false).
type family struct {
	name    string
	kind    string
	base    []byte
	same    []variant
	diff    []variant
	payload int // bytes of base, from the start, that are not trailer
}

func families(t testing.TB) []family {
	img := testImage(0)
	px := testImage(0)
	px.Set(10, 10, color.RGBA{255, 0, 0, 255})
	thumbA, thumbB := encodeJPEG(t, testImage(9)), encodeJPEG(t, testImage(40))

	raw := encodeJPEG(t, img)
	exifA := exifAPP1("2019:01:01 10:00:00", 1, thumbA)
	jpg := jpegInsert(raw, exifA)
	fill := bytes.Clone(raw)
	i := bytes.Index(fill, []byte{0xFF, 0xDB})
	fill = cat(fill[:i], []byte{0xFF}, fill[i:])

	movie := buildMovie(movieOpts{})
	motion := cat(jpg, movie)

	pngRaw := encodePNG(t, img)
	pngBase := pngRebuild(t, pngRaw, [][]byte{pngChunk("tEXt", []byte("Title\x00beach"))}, nil, 0)

	pal := image.NewPaletted(image.Rect(0, 0, 16, 16), []color.Color{color.Black, color.White, color.RGBA{200, 10, 10, 255}})
	for i := range pal.Pix {
		pal.Pix[i] = uint8(i % 2)
	}
	gifBase := encodeGIF(t, pal)
	pal.Pix[37] = 2
	gifPx := encodeGIF(t, pal)

	vp8l := riffChunk("VP8L", vp8lData(0))
	exifChunk := riffChunk("EXIF", exifA[10:])
	xmpChunk := riffChunk("XMP ", []byte("<x:xmpmeta/>"))
	anim := riffChunk("ANIM", []byte{0, 0, 0, 0, 0, 0})
	anmf := func(seed byte) []byte { return riffChunk("ANMF", cat(make([]byte, 16), vp8lData(seed))) }

	heic := defaultHEIC()
	heic.exif = []byte("Exif\x00\x00II*\x00date-2019")
	heicBase := buildHEIC(heic)
	hv := func(f func(o *heicOpts)) []byte {
		o := heic
		o.tiles = [2][]byte{bytes.Clone(heic.tiles[0]), bytes.Clone(heic.tiles[1])}
		o.thumb = bytes.Clone(heic.thumb)
		f(&o)
		return buildHEIC(o)
	}

	return []family{
		{
			name: "jpeg", kind: "jpeg", base: jpg, payload: len(jpg),
			same: []variant{
				{"exif removed", raw},
				{"exif date rewritten", jpegInsert(raw, exifAPP1("2021:12:31 23:59:59", 1, thumbA))},
				{"orientation changed", jpegInsert(raw, exifAPP1("2019:01:01 10:00:00", 6, thumbA))},
				{"thumbnail changed", jpegInsert(raw, exifAPP1("2019:01:01 10:00:00", 1, thumbB))},
				{"xmp and comment added", jpegInsert(raw, exifA, xmpAPP1("<x:xmpmeta/>"), jpegSeg(0xFE, []byte("hi")))},
				{"jfif added", jpegInsert(raw, jpegSeg(0xE0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")), exifA)},
				{"zero padding after EOI", cat(jpg, make([]byte, 300))},
				{"fill byte before marker", fill},
			},
			diff: []variant{
				{"one pixel changed", jpegInsert(encodeJPEG(t, px), exifA)},
				{"one entropy byte flipped", flipEntropyByte(t, jpg)},
				{"icc profile added", jpegInsert(raw, exifA, iccAPP2([]byte("display-p3")))},
				{"data after EOI", cat(jpg, []byte("\x00\x00X"))},
			},
		},
		{
			name: "motion photo", kind: "jpeg", base: motion, payload: len(jpg),
			same: []variant{
				{"exif date rewritten", cat(jpegInsert(raw, exifAPP1("2021:12:31 23:59:59", 1, thumbA)), movie)},
			},
			diff: []variant{
				{"video stripped", jpg},
				{"video cut short", motion[:len(motion)-100]},
				{"video byte changed", cat(jpg, buildMovie(movieOpts{samples: func() [][]byte {
					s := defaultSamples()
					s[3][5] ^= 1
					return s
				}()}))},
			},
		},
		{
			name: "png", kind: "png", base: pngBase, payload: len(pngBase),
			same: []variant{
				{"text removed", pngRaw},
				{"exif, time and itxt added", pngRebuild(t, pngRaw, [][]byte{pngChunk("eXIf", exifA[10:]), pngChunk("tIME", []byte{7, 227, 1, 1, 0, 0, 0})}, [][]byte{pngChunk("iTXt", []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00<x/>"))}, 0)},
				{"IDAT re-split", pngRebuild(t, pngBase, nil, nil, 20)},
				{"ztxt before IEND", pngRebuild(t, pngBase, nil, [][]byte{pngChunk("zTXt", []byte("k\x00\x00x"))}, 0)},
			},
			diff: []variant{
				{"one pixel changed", encodePNG(t, px)},
				{"gamma added", pngRebuild(t, pngBase, [][]byte{pngChunk("gAMA", []byte{0, 0, 0xB1, 0x8F})}, nil, 0)},
				{"icc added", pngRebuild(t, pngBase, [][]byte{pngChunk("iCCP", []byte("p\x00\x00xx"))}, nil, 0)},
			},
		},
		{
			name: "gif", kind: "gif", base: gifBase, payload: len(gifBase),
			same: []variant{
				{"comment added", gifInsert(gifBase, gifComment("holiday"))},
				{"xmp added", gifInsert(gifBase, gifXMP("<x:xmpmeta/>"))},
			},
			diff: []variant{
				{"one pixel changed", gifPx},
				{"loop extension added", gifInsert(gifBase, cat([]byte{0x21, 0xFF, 11}, []byte("NETSCAPE2.0"), []byte{3, 1, 0, 0, 0}))},
			},
		},
		{
			name: "webp", kind: "webp", base: webpFile(vp8l), payload: len(webpFile(vp8l)),
			same: []variant{
				{"exif and xmp added with VP8X", webpFile(vp8x(0x08|0x04), vp8l, exifChunk, xmpChunk)},
				{"exif added without VP8X", webpFile(vp8l, exifChunk)},
			},
			diff: []variant{
				{"bitstream byte changed", webpFile(riffChunk("VP8L", vp8lData(1)))},
				{"icc added", webpFile(vp8x(0x20), riffChunk("ICCP", []byte("profile")), vp8l)},
				{"data after RIFF", cat(webpFile(vp8l), []byte("tail"))},
			},
		},
		{
			name: "webp animation", kind: "webp", base: webpFile(vp8x(0x02), anim, anmf(0)),
			payload: len(webpFile(vp8x(0x02), anim, anmf(0))),
			same: []variant{
				{"exif added", webpFile(vp8x(0x02|0x08), anim, anmf(0), exifChunk)},
			},
			diff: []variant{
				{"frame changed", webpFile(vp8x(0x02), anim, anmf(1))},
				{"canvas changed", webpFile(riffChunk("VP8X", []byte{0x02, 0, 0, 0, 99, 0, 0, 31, 0, 0}), anim, anmf(0))},
			},
		},
		{
			name: "mp4", kind: "mp4", base: movie, payload: len(movie),
			same: []variant{
				{"moov moved before mdat", buildMovie(movieOpts{moovFirst: true})},
				{"udta grows moov before mdat", buildMovie(movieOpts{moovFirst: true, udta: appleUdta("2019-01-01T10:00:00Z")})},
				{"udta added after mdat", buildMovie(movieOpts{udta: appleUdta("2021")})},
				{"creation time rewritten", buildMovie(movieOpts{ctime: 0xDEADBEEF})},
				{"rotation changed", buildMovie(movieOpts{matrix: rot90})},
				{"stco upgraded to co64", buildMovie(movieOpts{co64: true})},
				{"xmp uuid added", buildMovie(movieOpts{topMeta: xmpUUIDBox("<x:xmpmeta/>"), moovFirst: true})},
			},
			diff: []variant{
				{"one sample byte changed", buildMovie(movieOpts{samples: func() [][]byte {
					s := defaultSamples()
					s[0][0] ^= 1
					return s
				}()})},
				{"timing changed", buildMovie(movieOpts{stts: fullbx("stts", 0, 0, u32b(1), u32b(6), u32b(1001))})},
				{"chunking changed", buildMovie(movieOpts{perChunk: 3})},
				{"mirrored", buildMovie(movieOpts{matrix: mirror})},
				{"bytes added to mdat", buildMovie(movieOpts{mdatPad: []byte("xx")})},
			},
		},
		{
			name: "mov", kind: "mov", base: buildMovie(movieOpts{brand: "qt  "}), payload: len(buildMovie(movieOpts{brand: "qt  "})),
			same: []variant{{"moov moved before mdat", buildMovie(movieOpts{brand: "qt  ", moovFirst: true})}},
			diff: []variant{{"one sample byte changed", buildMovie(movieOpts{brand: "qt  ", samples: func() [][]byte {
				s := defaultSamples()
				s[5][1] ^= 1
				return s
			}()})}},
		},
		{
			name: "heic", kind: "heic", base: heicBase, payload: len(heicBase),
			same: []variant{
				{"exif removed", hv(func(o *heicOpts) { o.exif = nil })},
				{"exif rewritten, longer", hv(func(o *heicOpts) { o.exif = []byte("Exif\x00\x00II*\x00date-2021-12-31 23:59") })},
				{"exif and xmp in a trailing mdat", hv(func(o *heicOpts) { o.xmp = []byte("<x:xmpmeta/>"); o.metaSeparate = true })},
				{"item IDs renumbered", hv(func(o *heicOpts) { o.renumber = 100 })},
			},
			diff: []variant{
				{"tile byte changed", hv(func(o *heicOpts) { o.tiles[1][7] ^= 1 })},
				{"thumbnail byte changed", hv(func(o *heicOpts) { o.thumb[0] ^= 1 })},
				{"tiles swapped", hv(func(o *heicOpts) { o.dimgOrder = [2]uint32{3, 2} })},
				{"primary item changed", hv(func(o *heicOpts) { o.pitm = 4 })},
				{"rotation property changed", hv(func(o *heicOpts) { o.irot = 1 })},
				{"motion video box added", hv(func(o *heicOpts) { o.extraTop = bx("mpvd", []byte("video")) })},
			},
		},
	}
}

func mustContent(t *testing.T, data []byte) (string, string) {
	t.Helper()
	sum, kind, ok, err := Content(bytes.NewReader(data))
	if err != nil || !ok || sum == "" {
		t.Fatalf("Content: ok=%v err=%v", ok, err)
	}
	return sum, kind
}

func mustExact(t *testing.T, data []byte) string {
	t.Helper()
	sum, err := Exact(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// SUBJECT: two files match at level 2 only if their picture or video data
// is identical. These two tests are its two halves.

func TestMetadataRewriteKeepsContent(t *testing.T) {
	for _, f := range families(t) {
		base, kind := mustContent(t, f.base)
		if kind != f.kind {
			t.Errorf("%s: kind %q, want %q", f.name, kind, f.kind)
		}
		for _, v := range f.same {
			t.Run(f.name+"/"+v.name, func(t *testing.T) {
				got, _ := mustContent(t, v.data)
				if got != base {
					t.Errorf("Content changed by a metadata-only rewrite")
				}
				if mustExact(t, v.data) == mustExact(t, f.base) {
					t.Errorf("fixture error: variant is byte-identical")
				}
			})
		}
	}
}

func TestPayloadChangeChangesContent(t *testing.T) {
	for _, f := range families(t) {
		base, _ := mustContent(t, f.base)
		for _, v := range f.diff {
			t.Run(f.name+"/"+v.name, func(t *testing.T) {
				got, _, ok, err := Content(bytes.NewReader(v.data))
				if err != nil {
					t.Fatal(err)
				}
				if ok && got == base {
					t.Errorf("Content unchanged after a payload change")
				}
			})
		}
	}
}

// Every cut inside a file's own structure must give ok=false, never a sum.
func TestTruncatedNeverYieldsSum(t *testing.T) {
	for _, f := range families(t) {
		for n := 0; n < f.payload; n++ {
			sum, _, ok, err := Content(bytes.NewReader(f.base[:n]))
			if err != nil {
				t.Fatalf("%s cut at %d: err %v", f.name, n, err)
			}
			if ok || sum != "" {
				t.Fatalf("%s cut at %d of %d: got a sum", f.name, n, len(f.base))
			}
		}
	}
}

func TestUnsupportedInput(t *testing.T) {
	inputs := map[string][]byte{
		"empty":            nil,
		"text":             []byte("hello, this is not a photo"),
		"wav":              webpFile()[:4],
		"riff wave":        cat([]byte("RIFF\x04\x00\x00\x00WAVE")),
		"zip":              []byte("PK\x03\x04rest"),
		"heic sequence":    bx("ftyp", []byte("msf1"), u32b(0), []byte("msf1")),
		"fragmented mp4":   cat(bx("ftyp", []byte("isom"), u32b(0)), bx("moof")),
		"jpeg header only": {0xFF, 0xD8, 0xFF},
	}
	for name, in := range inputs {
		sum, _, ok, err := Content(bytes.NewReader(in))
		if ok || sum != "" || err != nil {
			t.Errorf("%s: ok=%v sum=%q err=%v", name, ok, sum, err)
		}
	}
}

func TestKindAVIF(t *testing.T) {
	a := buildHEIC(defaultHEIC())
	copy(a[8:12], "avif")
	if _, kind := mustContent(t, a); kind != "avif" {
		t.Errorf("kind %q, want avif", kind)
	}
}

func TestExact(t *testing.T) {
	got := mustExact(t, []byte("abc"))
	if got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("Exact(abc) = %s", got)
	}
}

type failingReader struct {
	data []byte
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestReaderErrorIsReturned(t *testing.T) {
	boom := errors.New("disk on fire")
	for _, f := range families(t) {
		_, _, ok, err := Content(&failingReader{data: f.base[:f.payload/2], err: boom})
		if ok || !errors.Is(err, boom) {
			t.Errorf("%s: ok=%v err=%v, want the reader's error", f.name, ok, err)
		}
	}
	if _, err := Exact(&failingReader{data: []byte("x"), err: boom}); !errors.Is(err, boom) {
		t.Errorf("Exact: err=%v", err)
	}
}

func TestFamiliesAreDistinct(t *testing.T) {
	seen := map[string]string{}
	for _, f := range families(t) {
		sum, _ := mustContent(t, f.base)
		if prev, dup := seen[sum]; dup && !strings.HasPrefix(f.name, prev) {
			t.Errorf("%s and %s share a Content sum", f.name, prev)
		}
		seen[sum] = f.name
	}
}
