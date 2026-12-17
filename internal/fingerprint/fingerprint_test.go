package fingerprint

import (
	"bytes"
	"errors"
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
