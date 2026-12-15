package match

import (
	"context"
	"errors"
	"path"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

var all = []Level{Exact, Content, Probable}

// comp builds a one-component item. sha and content may be empty.
func item(p string, size int64, sha, content string) source.Item {
	c := source.Component{Role: source.RolePrimary, Entry: source.NewEntry("", p, size, time.Time{}, 0, nil)}
	if sha != "" {
		c.Digests = map[string]string{"sha256": sha}
	}
	if content != "" {
		c.Content = &source.ContentSum{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: content}
	}
	return source.Item{Kind: "photo", Components: []source.Component{c}}
}

type fake struct {
	fps   map[string]Fingerprint // by ref
	reads map[string]int
	times map[string]time.Time // by source path or asset ref
	fail  map[string]bool
}

func (f *fake) input(items []source.Item, assets []target.Asset) Input {
	return Input{
		Items: items, Assets: assets, Levels: all, ProbableTolerance: 2,
		Capabilities: []target.Capability{target.CapBytes, target.CapName},
		Fingerprint: func(_ context.Context, a target.Asset) (Fingerprint, error) {
			f.reads[a.Ref]++
			if f.fail[a.Ref] {
				return Fingerprint{}, errors.New("unreadable")
			}
			return f.fps[a.Ref], nil
		},
		CaptureTimes: func(_ context.Context, _ *source.Item, c *source.Component, a target.Asset) (time.Time, time.Time, bool) {
			s, ok1 := f.times[c.Entry.Path]
			d, ok2 := f.times[a.Ref]
			return s, d, ok1 && ok2
		},
	}
}

func newFake() *fake {
	return &fake{fps: map[string]Fingerprint{}, reads: map[string]int{}, times: map[string]time.Time{}, fail: map[string]bool{}}
}

func asset(ref string, size int64) target.Asset {
	return target.Asset{Ref: ref, Path: ref, Name: ref, Size: size, State: target.StateActive}
}

func one(t *testing.T, in Input) [][]Result {
	t.Helper()
	res, err := Default{}.Match(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestExactReadsOnlySameSizeAssets(t *testing.T) {
	f := newFake()
	f.fps["renamed.jpg"] = Fingerprint{SHA256: "aa"}
	f.fps["other.jpg"] = Fingerprint{SHA256: "bb"}
	res := one(t, f.input(
		[]source.Item{item("T/a.jpg", 10, "aa", "")},
		[]target.Asset{asset("other.jpg", 99), asset("renamed.jpg", 10)},
	))
	got := res[0][0]
	if got.Level != Exact || got.Reason != ReasonSameBytes || got.Asset.Ref != "renamed.jpg" || got.Evidence.Reported {
		t.Fatalf("%+v", got)
	}
	if f.reads["other.jpg"] != 0 {
		t.Fatal("an asset of another size was read")
	}
}

func TestExactReported(t *testing.T) {
	f := newFake()
	in := f.input([]source.Item{item("T/a.jpg", 10, "aa", "")}, []target.Asset{{Ref: "x", Size: 10, Digests: map[string]string{"sha256": "aa"}}})
	in.Capabilities = []target.Capability{target.CapDigestSHA256}
	in.Fingerprint = nil
	got := one(t, in)[0][0]
	if got.Level != Exact || !got.Evidence.Reported {
		t.Fatalf("%+v", got)
	}
}

func TestContentUsesNameCandidates(t *testing.T) {
	f := newFake()
	f.fps["IMG_1.jpg"] = Fingerprint{SHA256: "zz", Content: &source.ContentSum{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: "c1"}}
	f.fps["unrelated.jpg"] = Fingerprint{SHA256: "yy", Content: &source.ContentSum{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: "c2"}}
	res := one(t, f.input(
		[]source.Item{item("T/img_1(1).JPG", 10, "aa", "c1"), item("T/b.jpg", 10, "bb", "c2")},
		[]target.Asset{asset("IMG_1.jpg", 12), asset("unrelated.jpg", 13)},
	))
	if got := res[0][0]; got.Level != Content || got.Evidence.Algo != "content/sha256/v1" || got.Asset.Ref != "IMG_1.jpg" {
		t.Fatalf("%+v", got)
	}
	// b.jpg shares no name stem with unrelated.jpg, so unrelated.jpg is never read.
	if got := res[1][0]; got.Level != None || f.reads["unrelated.jpg"] != 0 {
		t.Fatalf("%+v, reads %v", got, f.reads)
	}
}

func TestContentScanReadsUnmatchedOnly(t *testing.T) {
	f := newFake()
	cs := func(s string) *source.ContentSum {
		return &source.ContentSum{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: s}
	}
	f.fps["same.jpg"] = Fingerprint{SHA256: "aa", Content: cs("c0")}
	f.fps["2020-01-01.jpg"] = Fingerprint{SHA256: "zz", Content: cs("c1")}
	f.fps["notes.txt"] = Fingerprint{SHA256: "tt"}
	in := f.input(
		[]source.Item{item("T/same.jpg", 10, "aa", "c0"), item("T/b.jpg", 10, "bb", "c1")},
		[]target.Asset{asset("same.jpg", 10), asset("2020-01-01.jpg", 12), asset("notes.txt", 5)},
	)
	in.ContentScan = func(a target.Asset) bool { return path.Ext(a.Ref) == ".jpg" }
	res := one(t, in)
	if got := res[1][0]; got.Level != Content || got.Asset.Ref != "2020-01-01.jpg" {
		t.Fatalf("%+v", got)
	}
	if f.reads["same.jpg"] != 1 || f.reads["notes.txt"] != 0 {
		t.Fatalf("reads %v", f.reads)
	}
}

func TestProbableClaimsOnce(t *testing.T) {
	f := newFake()
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	f.times["T/a/IMG.jpg"] = at
	f.times["T/b/img.jpg"] = at.Add(time.Second)
	f.times["IMG.JPG"] = at.Add(time.Second)
	res := one(t, f.input(
		[]source.Item{item("T/b/img.jpg", 10, "", ""), item("T/a/IMG.jpg", 10, "", "")},
		[]target.Asset{asset("IMG.JPG", 10)},
	))
	if got := res[1][0]; got.Level != Probable || got.Reason != ReasonSameNameSizeTime || got.Evidence != nil {
		t.Fatalf("first by path: %+v", got)
	}
	if got := res[0][0]; got.Level != None || got.Reason != ReasonAlreadyClaimed {
		t.Fatalf("second: %+v", got)
	}
}

func TestProbableNeedsSizeAndTime(t *testing.T) {
	f := newFake()
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	f.times["T/a.jpg"], f.times["T/b.jpg"] = at, at
	f.times["a.jpg"], f.times["b.jpg"] = at, at.Add(3*time.Second)
	res := one(t, f.input(
		[]source.Item{item("T/a.jpg", 10, "", ""), item("T/b.jpg", 10, "", "")},
		[]target.Asset{asset("a.jpg", 11), asset("b.jpg", 10)},
	))
	for i := range res {
		if res[i][0].Level != None || res[i][0].Reason != ReasonNotFound {
			t.Errorf("item %d: %+v", i, res[i][0])
		}
	}
}

func TestLookupFailedAndUnavailable(t *testing.T) {
	f := newFake()
	f.fail["a.jpg"] = true
	res := one(t, f.input([]source.Item{item("T/a.jpg", 10, "aa", "")}, []target.Asset{asset("a.jpg", 10)}))
	if got := res[0][0]; got.Reason != ReasonLookupFailed {
		t.Fatalf("%+v", got)
	}
	in := f.input([]source.Item{item("T/a.jpg", 10, "aa", "")}, nil)
	in.Fingerprint, in.CaptureTimes = nil, nil
	if got := one(t, in)[0][0]; got.Reason != ReasonLevelNotAvailable {
		t.Fatalf("%+v", got)
	}
}

func TestNormName(t *testing.T) {
	for in, want := range map[string]string{
		"IMG_0001(1).JPG":        "img_0001.jpg",
		"img_005-edited.jpg":     "img_005.jpg",
		"IMG-EDITED(2).jpeg":     "img.jpeg",
		"-edited.jpg":            "-edited.jpg",
		"noext":                  "noext",
		"café(12).heic":          "café.heic",
		"photo(1)(2).png":        "photo(1).png",
		"a.tar.gz":               "a.tar.gz",
		"x(1)-edited(3).jpg":     "x.jpg",
		"Mixed Case Name(1).Mp4": "mixed case name.mp4",
	} {
		if got := normName(in); got != want {
			t.Errorf("normName(%q) = %q, want %q", in, got, want)
		}
	}
}
