package engine

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

// Review A's regression script (kept in the private development repository), the cases this
// chip owns, with the script's own fixture bytes. duplicate_zip is TestA4 above.
func scriptBox(tag string, body []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(body)+8)), append([]byte(tag), body...)...)
}

func scriptPNG(red byte, dpi uint32) []byte {
	chunk := func(name string, body []byte) []byte {
		c := append([]byte(name), body...)
		return binary.BigEndian.AppendUint32(append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), c...), crc32.ChecksumIEEE(c))
	}
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write([]byte{0, red, 0, 0})
	w.Close()
	out := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0})...)
	if dpi != 0 {
		d := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, dpi), dpi)
		out = append(out, chunk("pHYs", append(d, 1))...)
	}
	out = append(out, chunk("IDAT", z.Bytes())...)
	return append(out, chunk("IEND", nil)...)
}

func scriptHEIF(data string) []byte {
	info := scriptBox("infe", append([]byte{2, 0, 0, 0, 0, 1, 0, 0}, "hvc1\x00"...))
	meta := append(make([]byte, 4), scriptBox("hdlr", append(append(make([]byte, 8), "pict"...), make([]byte, 13)...))...)
	meta = append(meta, scriptBox("pitm", append(make([]byte, 5), 1))...)
	meta = append(meta, scriptBox("iinf", append(append(make([]byte, 5), 1), info...))...)
	out := append(scriptBox("ftyp", append(append([]byte("heic"), make([]byte, 4)...), "heic"...)), scriptBox("meta", meta)...)
	return append(out, scriptBox("mdat", []byte(data))...)
}

func scriptMovie(label string) []byte {
	out := scriptBox("ftyp", append([]byte("isom"), make([]byte, 4)...))
	out = append(out, scriptBox("moov", nil)...)
	out = append(out, scriptBox("mdat", nil)...)
	return append(out, scriptBox("udta", []byte(label))...)
}

func TestReviewARegressionCases(t *testing.T) {
	y := sourcetest.Root + "Photos from 2020/"
	for _, c := range []struct {
		name             string
		src, dst         string
		srcData, dstData []byte
		found            bool
	}{
		{"unlocated_heic", "a.heic", "b.heic", scriptHEIF("A"), scriptHEIF("B"), false},
		{"empty_movie", "a.mp4", "b.mp4", scriptMovie("A"), scriptMovie("B"), false},
		{"density_only", "a.png", "renamed.png", scriptPNG(10, 0), scriptPNG(10, 1000), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := sourcetest.WriteFolder(dir, []sourcetest.File{{Path: c.dst, Data: c.dstData}}); err != nil {
				t.Fatal(err)
			}
			r := check(t, zips(t, []sourcetest.File{{Path: y + c.src, Data: c.srcData}}, 1), dir, nil)
			if got := r.Verdict.Outcome == receipt.OutcomeAllAccountedFor; got != c.found {
				t.Fatalf("verdict %s", r.Verdict.Outcome)
			}
		})
	}
}
