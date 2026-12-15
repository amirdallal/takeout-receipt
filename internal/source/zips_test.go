package source_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

func partNumbers(ps []source.Part) []int {
	var ns []int
	for _, p := range ps {
		ns = append(ns, p.Number)
	}
	return ns
}

// TestMissingMiddlePart: parts 1, 2 and 4 of four, in both naming forms. The gap is found; the
// entries of the parts that are there are still read.
func TestMissingMiddlePart(t *testing.T) {
	files := append(sourcetest.RealShaped(), sourcetest.Extras()...)
	for _, series := range []bool{true, false} {
		src := openZips(t, files, 4, series, 3)
		ps := src.Parts()
		if got := partNumbers(ps); !slices.Equal(got, []int{1, 2, 4}) {
			t.Fatalf("series=%v parts = %v", series, got)
		}
		missing, highest := source.MissingParts(ps)
		if !slices.Equal(missing, []int{3}) || highest != 4 {
			t.Errorf("missing %v highest %d", missing, highest)
		}
		d := src.Describe()
		if d.Kind != source.KindZips || d.Name != "takeout-"+stamp || d.ExportStamp != stamp {
			t.Errorf("describe = %+v", d)
		}
		es, errs := collect(t, src)
		per := (len(files) + 3) / 4
		if len(errs) != 0 || len(es) != len(files)-per {
			t.Errorf("entries %d (errors %v), want %d", len(es), errs, len(files)-per)
		}
	}
}

// TestOtherExportIgnored: a part of another export in the same folder is not picked up.
func TestOtherExportIgnored(t *testing.T) {
	dir := t.TempDir()
	files := sourcetest.RealShaped()
	if _, err := sourcetest.WriteZips(dir, stamp, true, files, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := sourcetest.WriteZips(dir, "20251111T111111Z", true, files, 3); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), filepath.Join(dir, sourcetest.PartFile(stamp, true, 2)))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if got := partNumbers(src.Parts()); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("parts = %v", got)
	}
}

func TestUnreadablePart(t *testing.T) {
	dir := t.TempDir()
	if _, err := sourcetest.WriteZips(dir, stamp, true, sourcetest.RealShaped(), 1); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, sourcetest.PartFile(stamp, true, 2))
	if err := os.WriteFile(bad, []byte("not a zip at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), filepath.Join(dir, sourcetest.PartFile(stamp, true, 1)))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	ps := src.Parts()
	if len(ps) != 2 || !ps[0].Readable || ps[1].Readable {
		t.Fatalf("parts = %+v", ps)
	}
	if es, _ := collect(t, src); len(es) != sourcetest.RealEntries {
		t.Errorf("entries of the readable part = %d", len(es))
	}
}

func TestOpenRejectsOtherFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "photos.zip")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Open(context.Background(), p); !errors.Is(err, source.ErrNotTakeout) {
		t.Errorf("err = %v, want ErrNotTakeout", err)
	}
}

// TestZipSlipNamesRejected: names that could escape a folder are reported as corrupt entries,
// with a path that is itself safe; the safe entry next to them is read.
func TestZipSlipNamesRejected(t *testing.T) {
	dir := t.TempDir()
	unsafe := []string{"../evil.jpg", "/abs.jpg", "C:/win.jpg", `Takeout\..\..\x.jpg`, "Takeout/a/../../x.jpg", "Takeout/./x.jpg", "nul\x00.jpg"}
	files := []sourcetest.File{{Path: "Takeout/Google Photos/ok.jpg", Data: []byte("ok")}}
	for _, n := range unsafe {
		files = append(files, sourcetest.File{Path: n, Data: []byte("x")})
	}
	p := filepath.Join(dir, sourcetest.PartFile(stamp, true, 1))
	if err := sourcetest.WriteZip(p, files); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	es, errs := collect(t, src)
	if len(es) != 1 || es[0].Path != "Takeout/Google Photos/ok.jpg" {
		t.Errorf("entries = %v", es)
	}
	if len(errs) != len(unsafe) {
		t.Fatalf("errors = %d, want %d: %v", len(errs), len(unsafe), errs)
	}
	for _, err := range errs {
		var ee *source.EntryError
		if !errors.As(err, &ee) || ee.Reason != source.ReasonCorrupt || !errors.Is(err, source.ErrUnsafeName) {
			t.Errorf("err = %v", err)
			continue
		}
		if source.CheckName(ee.Path) != nil {
			t.Errorf("reported path %q is not safe", ee.Path)
		}
	}
}

func readAll(t *testing.T, e source.Entry) ([]byte, error) {
	t.Helper()
	rc, err := e.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func TestEntryBytes(t *testing.T) {
	files := sourcetest.RealShaped()
	want := map[string]string{}
	for _, f := range files {
		want[f.Path] = string(f.Data)
	}
	for name, src := range map[string]source.Source{"zip": openZips(t, files, 2, true), "folder": openFolder(t, files)} {
		es, _ := collect(t, src)
		for _, e := range es {
			b, err := readAll(t, e)
			if err != nil || string(b) != want[e.Path] || int64(len(b)) != e.Size {
				t.Errorf("%s %s: %d bytes, err %v", name, e.Path, len(b), err)
			}
		}
	}
}

// TestStreamLongerThanDeclared: a file that yields more bytes than its declared size is an
// error, not a longer read (the zip-bomb guard, exercised through a folder file that grew).
func TestStreamLongerThanDeclared(t *testing.T) {
	dir := t.TempDir()
	files := []sourcetest.File{{Path: "Takeout/Google Photos/a.jpg", Data: []byte("12345")}}
	if err := sourcetest.WriteFolder(dir, files); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	es, _ := collect(t, src)
	if err := os.WriteFile(filepath.Join(dir, "Takeout", "Google Photos", "a.jpg"), []byte("1234567890"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = readAll(t, es[0])
	var ee *source.EntryError
	if !errors.As(err, &ee) || ee.Reason != source.ReasonCorrupt {
		t.Errorf("err = %v, want an EntryError", err)
	}
}

func TestEntriesStopOnCancel(t *testing.T) {
	src := openFolder(t, sourcetest.RealShaped())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	var last error
	for _, err := range src.Entries(ctx) {
		n++
		if n == 3 {
			cancel()
		}
		last = err
	}
	if !errors.Is(last, context.Canceled) || n > 4 {
		t.Errorf("after cancel: %d entries, last err %v", n, last)
	}
}
