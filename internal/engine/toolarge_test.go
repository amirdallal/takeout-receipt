package engine

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

// An export entry rejected for its declared size (D-041) is "too large to check", with its own
// reason code, not "damaged": source_too_large, level none, status error. The shareable copy
// keeps the code.
func TestSourceTooLargeReason(t *testing.T) {
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	y := sourcetest.Root + "Photos from 2020/"
	ok := []sourcetest.File{
		{Path: y + "a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: y + "a.jpg.supplemental-metadata.json", Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: "a.jpg", Created: at, Taken: at})},
	}
	part := filepath.Join(t.TempDir(), sourcetest.PartFile(stamp, true, 1))
	f, err := os.Create(part)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range ok {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.Path, Method: zip.Deflate, Modified: sourcetest.Mod})
		if err != nil {
			t.Fatal(err)
		}
		w.Write(e.Data)
	}
	var comp bytes.Buffer
	fw, _ := flate.NewWriter(&comp, flate.BestCompression)
	fw.Write(make([]byte, 4096))
	fw.Close()
	w, err := zw.CreateRaw(&zip.FileHeader{Name: y + "huge.mp4", Method: zip.Deflate, Modified: sourcetest.Mod,
		CompressedSize64: uint64(comp.Len()), UncompressedSize64: 1 << 40, CRC32: 1})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(comp.Bytes())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	r := check(t, part, targetOf(t, ok, nil), nil)
	_, c := find(t, r, "huge.mp4")
	if c.Status != receipt.StatusError || c.Match.Level != receipt.LevelNone || c.Match.Reason != "source_too_large" {
		t.Fatalf("huge.mp4: %s %+v, want error / none / source_too_large", c.Status, c.Match)
	}
	if r.Verdict.Outcome != receipt.OutcomeItemsMissing {
		t.Errorf("verdict %s", r.Verdict.Outcome)
	}
	shared := receipt.Redact(r)
	for _, it := range shared.Items {
		for _, sc := range it.Components {
			if sc.Status == receipt.StatusError && sc.Match.Reason != "source_too_large" {
				t.Errorf("shareable copy says %q", sc.Match.Reason)
			}
		}
	}
}
