package fingerprint

// Regression tests for false matches and malformed-input sums found in
// review.

import (
	"bytes"
	"testing"
)

func notOK(t *testing.T, name string, data []byte) {
	t.Helper()
	sum, _, ok, err := Content(bytes.NewReader(data))
	if ok || sum != "" || err != nil {
		t.Errorf("%s: ok=%v sum=%q err=%v, want ok=false", name, ok, sum, err)
	}
}

func TestPNGIDATCannotAbsorbLaterChunks(t *testing.T) {
	p := encodePNG(t, testImage(0))
	cs := pngChunks(t, p)
	ihdr, idat := cs[0].data, cs[1].data
	x := []byte("frame-data")
	var fr [8]byte
	putU64(fr[:], uint64(len(x)))
	a := cat(p[:8], pngChunk("IHDR", ihdr), pngChunk("IDAT", idat), pngChunk("fdAT", x), pngChunk("IEND", nil))
	b := cat(p[:8], pngChunk("IHDR", ihdr), pngChunk("IDAT", cat(idat, []byte("fdAT\x00"), fr[:], x)), pngChunk("IEND", nil))
	sa, _ := mustContent(t, a)
	sb, _ := mustContent(t, b)
	if sa == sb {
		t.Error("a chunk hidden inside IDAT hashes like a real chunk")
	}
	notOK(t, "IDAT, tEXt, IDAT", cat(p[:8], pngChunk("IHDR", ihdr), pngChunk("IDAT", idat[:10]),
		pngChunk("tEXt", []byte("k\x00v")), pngChunk("IDAT", idat[10:]), pngChunk("IEND", nil)))
}

func TestJPEGMalformedMarkersRejected(t *testing.T) {
	jpg := encodeJPEG(t, testImage(0))
	// After the first segment, junk that is not a marker.
	n := 2 + 2 + (int(jpg[4])<<8 | int(jpg[5]))
	notOK(t, "junk between segments", cat(jpg[:n], []byte{0x41, 0x00, 0x04, 0x01, 0x02}, jpg[n:]))
	at := scanDataOffset(t, jpg) + 10
	if jpg[at-1] == 0xFF {
		at++
	}
	notOK(t, "fill byte before stuffed zero", cat(jpg[:at], []byte{0xFF, 0xFF, 0x00}, jpg[at:]))
}

func TestMovieEditListOutsideTrackRejected(t *testing.T) {
	edts := bx("edts", fullbx("elst", 0, 0, u32b(1), u32b(6000), u32b(0), u32b(0x10000)))
	notOK(t, "edts in moov", buildMovie(movieOpts{udta: edts}))
}

func TestWebPChunkWithoutVP8XFlagRejected(t *testing.T) {
	vp8l := riffChunk("VP8L", vp8lData(0))
	notOK(t, "ICCP with flag clear", webpFile(vp8x(0x00), riffChunk("ICCP", []byte("p")), vp8l))
	notOK(t, "ICCP without VP8X", webpFile(riffChunk("ICCP", []byte("p")), vp8l))
}

// iloc may come before iinf in meta (the order the format lists them).
func TestHEICBoxOrderInMeta(t *testing.T) {
	h := buildHEIC(defaultHEIC())
	box := func(typ string) (int, int) {
		i := bytes.Index(h, []byte(typ)) - 4
		return i, i + int(be32(h[i:]))
	}
	is, ie := box("iinf")
	ls, le := box("iloc")
	if ls < ie {
		t.Fatal("fixture: expected iloc after iinf")
	}
	moved := cat(h[:is], h[ls:le], h[is:ls], h[le:])
	a, _ := mustContent(t, h)
	b, _ := mustContent(t, moved)
	if a != b {
		t.Error("moving iloc before iinf changed Content")
	}
}
