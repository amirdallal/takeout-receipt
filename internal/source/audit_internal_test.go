package source

// Internal tests for the 2026-12-15 audit findings (TKR-F2) that need unexported parts.

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// rawZip writes one zip part holding a single deflated entry whose header declares size bytes.
func rawZip(t *testing.T, data []byte, declared uint64) string {
	t.Helper()
	var comp bytes.Buffer
	fw, _ := flate.NewWriter(&comp, flate.BestCompression)
	fw.Write(data)
	fw.Close()
	p := filepath.Join(t.TempDir(), "takeout-20261214T190939Z-1-001.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "Takeout/Google Photos/x.bmp", Method: zip.Deflate,
		CompressedSize64: uint64(comp.Len()), UncompressedSize64: declared, Modified: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(comp.Bytes())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func onlyEntry(t *testing.T, p string) (Entry, error) {
	t.Helper()
	src, err := Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Close() })
	var es []Entry
	var errs []error
	for e, err := range src.Entries(context.Background()) {
		es, errs = append(es, e), append(errs, err)
	}
	if len(es) != 1 {
		t.Fatalf("%d entries", len(es))
	}
	return es[0], errs[0]
}

// A-19 / B-11: a declared size that does not fit an int64, or that expands far beyond what the
// compressed bytes could plausibly hold, is that entry's error, decided before any byte is read.
func TestA19B11ZipSizeBounds(t *testing.T) {
	zeros := make([]byte, 1<<20)
	cases := map[string]struct {
		declared uint64
		bad      bool
	}{
		"honest":          {1 << 20, false},
		"above max int64": {math.MaxInt64 + 5, true},
		"expansion bomb":  {1 << 40, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e, err := onlyEntry(t, rawZip(t, zeros, c.declared))
			var ee *EntryError
			if got := errors.As(err, &ee); got != c.bad {
				t.Fatalf("entry error = %v, want bad %v", err, c.bad)
			}
			if c.bad && (ee.Reason != ReasonTooLarge || e.Path != "Takeout/Google Photos/x.bmp") {
				t.Errorf("reason %q, path %q", ee.Reason, e.Path)
			}
			if !c.bad && e.Size != 1<<20 {
				t.Errorf("size %d", e.Size)
			}
		})
	}
}

// A-19: hashing an entry stops when the run is cancelled, not when the stream ends.
func TestA19DigestStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reads := 0
	e := NewEntry("", "x.jpg", math.MaxInt64, time.Time{}, 0, func() (io.ReadCloser, error) {
		return io.NopCloser(readerFunc(func(p []byte) (int, error) {
			reads++
			if reads == 3 {
				cancel()
			}
			if reads > 1000 {
				return 0, errors.New("kept reading after cancel")
			}
			return len(p), nil
		})), nil
	})
	if _, err := digestEntry(ctx, e); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// A-31: a parsed sidecar keeps a fixed-size digest of its document, not a copy of it.
func TestA31SidecarKeepsDigestNotCopy(t *testing.T) {
	ty := reflect.TypeOf(Sidecar{})
	for i := range ty.NumField() {
		if k := ty.Field(i).Type.Kind(); k == reflect.Slice || k == reflect.Map || k == reflect.Pointer {
			t.Errorf("Sidecar.%s is a %s: it grows with the document", ty.Field(i).Name, k)
		}
	}
	doc := `{"title": "a.jpg", "description": "` + strings.Repeat("d", 2000) + `", "photoTakenTime": {"timestamp": "1"}}`
	_, a, _ := parseJSON([]byte(doc))
	_, b, _ := parseJSON([]byte(strings.Replace(doc, `"title": "a.jpg", `, ``, 1) + "\n"))
	_, c, _ := parseJSON([]byte(strings.Replace(doc, "ddd", "dde", 1)))
	if !sameSidecar(a, a) || sameSidecar(a, b) || sameSidecar(a, c) {
		t.Error("digest comparison does not tell documents apart")
	}
	_, d, _ := parseJSON([]byte(`{"photoTakenTime": {"timestamp": "1"}, "title": "a.jpg", "description": "` + strings.Repeat("d", 2000) + `"}`))
	if !sameSidecar(a, d) {
		t.Error("key order must not matter")
	}
}
