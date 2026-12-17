package engine

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

// B-16 (review B, the part TKR-F3 left): every export file and every target file is opened once
// per run (D-029), and the target side is read by the same worker limit as the export side.

// B-16: export side. Two zip members stored under one name, and a byte-identical album copy, are
// all hashed by Assemble (same size) and again asked for by the fingerprint phase: each is
// opened once.
func TestB16SourceEntryOpenedOnce(t *testing.T) {
	y := sourcetest.Root + "Photos from 2020/"
	var mu sync.Mutex
	opens := map[uint64]int{}
	entry := func(path string, data []byte) source.Entry {
		var e source.Entry
		e = source.NewEntry("takeout-1-001.zip", path, int64(len(data)), time.Time{}, 0, func() (io.ReadCloser, error) {
			mu.Lock()
			opens[e.ID()]++
			mu.Unlock()
			return io.NopCloser(bytes.NewReader(data)), nil
		})
		return e
	}
	a, b := []byte("first photo bytes AAAA"), []byte("other photo bytes BBBB")
	entries := []source.Entry{
		entry(y+"x.jpg", a),
		entry(y+"x.jpg", b), // the same name stored twice (A-4)
		entry(sourcetest.Root+"Trip/x.jpg", a),
	}
	ctx := context.Background()
	h := newSourceHasher(ctx)
	inv, err := source.Assemble(ctx, entries, source.Options{Digest: h.digest})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.fingerprintItems(ctx, inv.Items, 4, nil); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if n := opens[e.ID()]; n != 1 {
			t.Errorf("%s (entry %d) opened %d times", e.Path, e.ID(), n)
		}
	}
}

// b16Export is an export whose target folder makes every target-side read happen: exact copies,
// a renamed and re-tagged photo (content scan), a changed photo found by name, size and time
// (probable), files of no format the content hash reads (scanned, start only) and extra files.
func b16Export(t *testing.T) (takeout, dir string) {
	t.Helper()
	files := clean()
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	y := sourcetest.Root + "Photos from 2020/"
	for i := range 12 {
		name := "s" + string(rune('a'+i)) + ".jpg"
		files = append(files,
			sourcetest.File{Path: y + name, Data: exifJPEG(10+i, "2020:01:01 10:00:00")},
			sourcetest.File{Path: y + name + ".supplemental-metadata.json", Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: name, Created: at, Taken: at})})
	}
	changed := append([]byte{}, files[4].Data...) // real.jpg, one byte of its picture flipped
	i := len(changed) - 3
	for changed[i] == 0xFF || changed[i]^1 == 0xFF || changed[i] == 0x00 {
		i--
	}
	changed[i] ^= 1
	dir = targetOf(t, files, map[string]edit{
		"real.jpg": {data: changed},
		"sa.jpg":   {to: "2024/vacation.image", data: testimg.WithExif(exifJPEG(10, "2020:01:01 10:00:00"), "2021:06:30 08:00:00")},
	})
	extra := []sourcetest.File{{Path: "notes/readme.txt", Data: []byte("not a photo")}, {Path: "notes/list.bin", Data: bytes.Repeat([]byte{7}, 4096)}}
	if err := sourcetest.WriteFolder(dir, extra); err != nil {
		t.Fatal(err)
	}
	return zips(t, files, 1), dir
}

// runJobs runs the wrapped target with jobs workers and returns the receipt, the opens per
// target file and the most target opens seen in flight at once.
func runJobs(t *testing.T, takeout, dir string, jobs int) (*receipt.Receipt, map[string]int, int64) {
	t.Helper()
	resetWrap()
	var inFlight, most atomic.Int64
	wrap.onOpen = func(string) {
		n := inFlight.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		time.Sleep(20 * time.Millisecond) // long enough for other workers to open theirs
		inFlight.Add(-1)
	}
	cfg := Config{TakeoutPath: takeout, Target: wrappedTarget(dir), ProbableToleranceSeconds: 2, Jobs: jobs}
	r, err := Run(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	wrap.mu.Lock()
	opens := maps.Clone(wrap.opens)
	wrap.mu.Unlock()
	return r, opens, most.Load()
}

// B-16: target side. Every target file is opened exactly once at every level, the reads are
// spread over the workers, and the receipt does not depend on how many there are.
func TestB16TargetReadOncePooled(t *testing.T) {
	takeout, dir := b16Export(t)
	serial, opensSerial, mostSerial := runJobs(t, takeout, dir, 1)
	pooled, opens, most := runJobs(t, takeout, dir, 8)

	levels := map[receipt.Level]bool{}
	for _, it := range pooled.Items {
		for _, c := range it.Components {
			levels[c.Match.Level] = true
		}
	}
	for _, l := range []receipt.Level{receipt.LevelExact, receipt.LevelContent, receipt.LevelProbable} {
		if !levels[l] {
			t.Errorf("no component matched at level %s: the fixture no longer reaches it", l)
		}
	}
	inFolder := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, _ error) error {
		if d != nil && d.Type().IsRegular() {
			inFolder++
		}
		return nil
	})
	if len(opens) != inFolder {
		t.Fatalf("%d of the %d target files opened: the fixture no longer reads them all", len(opens), inFolder)
	}
	for _, o := range []map[string]int{opensSerial, opens} {
		for _, ref := range slices.Sorted(maps.Keys(o)) {
			if o[ref] != 1 {
				t.Errorf("%s opened %d times", ref, o[ref])
			}
		}
	}
	if mostSerial != 1 {
		t.Errorf("--jobs 1 had %d target reads in flight", mostSerial)
	}
	if most < 2 {
		t.Errorf("--jobs 8 read the target one file at a time")
	}
	for i := range serial.Items {
		if a, b := serial.Items[i], pooled.Items[i]; !sameMatches(a, b) {
			t.Errorf("item %d differs between --jobs 1 and 8:\n%+v\n%+v", i, a, b)
		}
	}
	if serial.Verdict != pooled.Verdict {
		t.Errorf("verdict %s with --jobs 1, %s with 8", serial.Verdict.Outcome, pooled.Verdict.Outcome)
	}
}

func sameMatches(a, b receipt.Item) bool {
	if len(a.Components) != len(b.Components) {
		return false
	}
	for j := range a.Components {
		x, y := a.Components[j], b.Components[j]
		if x.Path != y.Path || x.Status != y.Status || x.Match.Level != y.Match.Level || x.Match.Reason != y.Match.Reason {
			return false
		}
		if (x.Match.Target == nil) != (y.Match.Target == nil) || x.Match.Target != nil && x.Match.Target.Path != y.Match.Target.Path {
			return false
		}
	}
	return true
}
