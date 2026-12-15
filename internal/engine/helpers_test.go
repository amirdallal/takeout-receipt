package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

const stamp = "20261214T190939Z"

// zips writes files as an export of n parts (dropping the parts in drop) and returns part 1's
// path, or the first written part when part 1 is dropped.
func zips(t *testing.T, files []sourcetest.File, n int, drop ...int) string {
	t.Helper()
	paths, err := sourcetest.WriteZips(t.TempDir(), stamp, true, files, n, drop...)
	if err != nil {
		t.Fatal(err)
	}
	return paths[0]
}

// edit changes what a target folder holds for one export path: new name (relative to the
// target) and bytes, or drop.
type edit struct {
	to   string
	data []byte
	drop bool
}

// targetOf copies every media file of the export into a fresh folder, at its path below the
// Google Photos folder, as a copy tool would. Album copies are copied too.
func targetOf(t *testing.T, files []sourcetest.File, edits map[string]edit) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "My Photos")
	var out []sourcetest.File
	for _, f := range files {
		rel, ok := strings.CutPrefix(f.Path, sourcetest.Root)
		if !ok || strings.HasSuffix(f.Path, ".json") || strings.HasSuffix(f.Path, ".html") {
			continue
		}
		data := f.Data
		for name, e := range edits {
			if strings.HasSuffix(rel, "/"+name) {
				if e.drop {
					rel = ""
					break
				}
				if e.to != "" {
					rel = e.to
				}
				if e.data != nil {
					data = e.data
				}
			}
		}
		if rel != "" {
			out = append(out, sourcetest.File{Path: rel, Data: data})
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sourcetest.WriteFolder(dir, out); err != nil {
		t.Fatal(err)
	}
	return dir
}

// check runs the engine and encodes the receipt, which validates it against the schema.
func check(t *testing.T, takeout, target string, expect *int64) *receipt.Receipt {
	t.Helper()
	cfg := Config{TakeoutPath: takeout, Target: FolderTarget(target), ProbableToleranceSeconds: 2, UserCount: expect}
	if _, err := Preflight(context.Background(), cfg); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	r, err := Run(context.Background(), cfg, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	encodes(t, r)
	return r
}

func encodes(t *testing.T, r *receipt.Receipt) {
	t.Helper()
	var b bytes.Buffer
	if err := receipt.Encode(&b, r); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if err := receipt.Encode(&b, receipt.Redact(r)); err != nil {
		t.Fatalf("encode shareable copy: %v", err)
	}
}

// find returns the item and component whose export path ends in suffix.
func find(t *testing.T, r *receipt.Receipt, suffix string) (receipt.Item, receipt.Component) {
	t.Helper()
	for _, it := range r.Items {
		for _, c := range it.Components {
			if strings.HasSuffix(c.Path, "/"+suffix) {
				return it, c
			}
		}
	}
	t.Fatalf("no component ends in %q", suffix)
	return receipt.Item{}, receipt.Component{}
}

func checkOf(t *testing.T, r *receipt.Receipt, id string) receipt.Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no check %s", id)
	return receipt.Check{}
}

func n64(n int64) *int64 { return &n }

// clean is a small export with nothing odd about it: two photos, one also in an album, and a
// real JPEG with EXIF data (for the content level).
func clean() []sourcetest.File {
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	side := func(name string) []byte {
		return sourcetest.Sidecar(sourcetest.SidecarSpec{Title: name, Created: at, Taken: at})
	}
	y := sourcetest.Root + "Photos from 2020/"
	return []sourcetest.File{
		{Path: y + "a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: y + "a.jpg.supplemental-metadata.json", Data: side("a.jpg")},
		{Path: y + "b.mp4", Data: sourcetest.Bytes("b.mp4", "", 0)},
		{Path: y + "b.mp4.supplemental-metadata.json", Data: side("b.mp4")},
		{Path: y + "real.jpg", Data: exifJPEG(3, "2020:01:01 10:00:00")},
		{Path: y + "real.jpg.supplemental-metadata.json", Data: side("real.jpg")},
		{Path: sourcetest.Root + "Trip/metadata.json", Data: sourcetest.AlbumMetadata("Trip", at)},
		{Path: sourcetest.Root + "Trip/a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: sourcetest.Root + "Trip/a.jpg.supplemental-metadata.json", Data: side("a.jpg")},
	}
}

func exifJPEG(seed int, date string) []byte { return testimg.WithExif(testimg.JPEG(seed), date) }
