package match

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

// Tests named after the findings of the two outside audits of 2026-12-15 (A-n, B-n).

func cs(s string) *source.ContentSum {
	return &source.ContentSum{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: s} // as item() builds
}

// scanning gives f a Scan that reads through f.fps, as the folder target's scan does.
func (f *fake) scanning(in Input) Input {
	in.Scan = func(_ context.Context, a target.Asset) (Fingerprint, error) {
		f.reads[a.Ref]++
		if f.fail[a.Ref] {
			return Fingerprint{}, errors.New("unreadable")
		}
		return f.fps[a.Ref], nil
	}
	return in
}

// A-12 / B-6: an unreadable target file read (and cached) at the exact level could still be a
// renamed, re-tagged copy of any content candidate, so every unmatched content candidate is
// reported as a failed lookup, and the result names the unreadable file.
func TestA12UnreadableFileFlagsEveryContentCandidate(t *testing.T) {
	f := newFake()
	f.fail["a.jpg"] = true
	f.fps["other.jpg"] = Fingerprint{SHA256: "oo", Content: cs("co")}
	in := f.scanning(f.input(
		[]source.Item{item("T/a.jpg", 10, "sa", "ca"), item("T/b.jpg", 20, "sb", "cb")},
		[]target.Asset{asset("a.jpg", 10), asset("other.jpg", 30)},
	))
	res := one(t, in)
	for i, name := range []string{"a", "b"} {
		got := res[i][0]
		if got.Level != None || got.Reason != ReasonLookupFailed {
			t.Errorf("%s: %+v, want %s", name, got, ReasonLookupFailed)
			continue
		}
		if got.Asset == nil || got.Asset.Ref != "a.jpg" {
			t.Errorf("%s: the unreadable file is not named: %+v", name, got.Asset)
		}
	}
	if f.reads["a.jpg"] != 1 {
		t.Errorf("a.jpg read %d times", f.reads["a.jpg"])
	}
}

// A-29 / B-14: a name in NFD and the same name in NFC are one name.
func TestA29NamesComparedInNFC(t *testing.T) {
	nfc, nfd := "café.tif", "café.tif"
	if normName(nfc) != normName(nfd) {
		t.Fatalf("normName: %q vs %q", normName(nfc), normName(nfd))
	}
	f := newFake()
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	f.times["T/"+nfc], f.times[nfd] = at, at
	res := one(t, f.input([]source.Item{item("T/"+nfc, 10, "", "")}, []target.Asset{asset(nfd, 10)}))
	if got := res[0][0]; got.Level != Probable {
		t.Fatalf("%+v", got)
	}
}

// A-32: the exact level looks a digest up in its size bucket once, instead of comparing every
// component with every same-size file.
func TestA32ExactIsIndexed(t *testing.T) {
	const n = 300
	f := newFake()
	var items []source.Item
	var assets []target.Asset
	for i := range n {
		s := strconv.Itoa(i)
		items = append(items, item("T/s"+s+".jpg", 10, "src"+s, ""))
		assets = append(assets, asset("t"+s+".jpg", 10))
		f.fps["t"+s+".jpg"] = Fingerprint{SHA256: "dst" + s}
	}
	assets = append(assets, asset("hit.jpg", 10))
	f.fps["hit.jpg"] = Fingerprint{SHA256: "src7"}
	r := newRun(context.Background(), f.input(items, assets))
	bySize := map[int64][]int{}
	for ai, a := range assets {
		bySize[a.Size] = append(bySize[a.Size], ai)
	}
	if err := r.exact(r.pathOrder(), bySize, nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if r.probes > 2*(n+1) {
		t.Errorf("%d probes for %d components and %d files of one size", r.probes, n, n+1)
	}
	if got := r.res[7][0]; got.Level != Exact || got.Asset.Ref != "hit.jpg" {
		t.Errorf("%+v", got)
	}
}

// A-35: cancelled during the last read the matcher makes (a probable candidate's capture
// time), Match reports the cancellation instead of success.
func TestA35CancelDuringLastRead(t *testing.T) {
	f := newFake()
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	f.times["T/a.jpg"], f.times["a.jpg"] = at, at
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := f.input([]source.Item{item("T/a.jpg", 10, "", "")}, []target.Asset{asset("a.jpg", 10)})
	times := in.CaptureTimes
	in.CaptureTimes = func(ctx context.Context, it *source.Item, c *source.Component, a target.Asset) (time.Time, time.Time, bool) {
		cancel() // interrupted while reading
		return times(ctx, it, c, a)
	}
	if _, err := (Default{}).Match(ctx, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// B-3: a Motion Photo whose copy lost its video matches at the content level by its still
// picture, and the result says the motion part is missing.
func TestB3StillMatchesMotionMissing(t *testing.T) {
	f := newFake()
	f.fps["IMG.jpg"] = Fingerprint{SHA256: "t", Content: cs("still")} // the video was stripped
	f.fps["MVIMG.jpg"] = Fingerprint{SHA256: "u", Content: cs("other-full"), Still: "still2"}
	in := f.scanning(f.input(
		[]source.Item{item("T/IMG.jpg", 10, "s", "full"), item("T/MVIMG.jpg", 10, "s2", "full2")},
		[]target.Asset{asset("IMG.jpg", 8), asset("MVIMG.jpg", 9)},
	))
	in.StillSum = func(c *source.Component) string {
		return map[string]string{"T/IMG.jpg": "still", "T/MVIMG.jpg": "still2"}[c.Entry.Path]
	}
	res := one(t, in)
	for i, want := range []string{"IMG.jpg", "MVIMG.jpg"} {
		got := res[i][0]
		if got.Level != Content || !got.MotionMissing || got.Asset.Ref != want {
			t.Errorf("%s: %+v", want, got)
		}
	}
	// A whole match is not a still match.
	f.fps["IMG.jpg"] = Fingerprint{SHA256: "t", Content: cs("full")}
	if got := one(t, in)[0][0]; got.Level != Content || got.MotionMissing {
		t.Errorf("whole match: %+v", got)
	}
}
