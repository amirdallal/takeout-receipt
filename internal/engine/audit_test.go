package engine

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
	"github.com/amirdallal/takeout-receipt/internal/target"
	"github.com/amirdallal/takeout-receipt/internal/target/folder"
	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

// Tests named after the findings of the two outside audits of 2026-12-15 (A-n, B-n).

// wrapKind is a test target: a folder target whose Open is counted and can fail or cancel.
const wrapKind = "test-wrapped-folder"

var wrap struct {
	mu     sync.Mutex
	opens  map[string]int
	fail   map[string]bool
	onOpen func(ref string)
}

func init() { target.Register(wrapFactory{}) }

type wrapFactory struct{}

func (wrapFactory) Kind() string         { return wrapKind }
func (wrapFactory) Spec() []target.Field { return folder.Factory{}.Spec() }
func (wrapFactory) Open(ctx context.Context, v target.Values) (target.Target, error) {
	t, err := folder.Factory{}.Open(ctx, v)
	if err != nil {
		return nil, err
	}
	return wrapped{t}, nil
}

type wrapped struct{ t target.Target }

func (w wrapped) Describe() target.Description { return w.t.Describe() } // Kind "folder"
func (w wrapped) Assets(ctx context.Context) iter.Seq2[target.Asset, error] {
	return w.t.Assets(ctx)
}
func (w wrapped) Close() error { return w.t.Close() }
func (w wrapped) Open(ctx context.Context, ref string) (io.ReadCloser, error) {
	wrap.mu.Lock()
	wrap.opens[ref]++
	fail, on := wrap.fail[ref], wrap.onOpen
	wrap.mu.Unlock()
	if on != nil {
		on(ref)
	}
	if fail {
		return nil, errors.New("permission denied")
	}
	return w.t.Open(ctx, ref)
}

func resetWrap() {
	wrap.mu.Lock()
	defer wrap.mu.Unlock()
	wrap.opens, wrap.fail, wrap.onOpen = map[string]int{}, map[string]bool{}, nil
}

func wrappedTarget(dir string) TargetConfig {
	return TargetConfig{Kind: wrapKind, Values: target.Values{Plain: map[string]string{folder.FieldPath: dir}}}
}

func runWrapped(t *testing.T, ctx context.Context, takeout, dir string) (*receipt.Receipt, error) {
	t.Helper()
	cfg := Config{TakeoutPath: takeout, Target: wrappedTarget(dir), ProbableToleranceSeconds: 2}
	return Run(ctx, cfg, nil)
}

// A-4: two zip entries stored under one name are two files, never one cached digest.
func TestA4DuplicateMemberNamesHashedApart(t *testing.T) {
	y := sourcetest.Root + "Photos from 2020/"
	first, second := []byte("first photo bytes AAAA"), []byte("other photo bytes BBBB")
	part := t.TempDir() + "/" + sourcetest.PartFile(stamp, true, 1)
	if err := sourcetest.WriteZip(part, []sourcetest.File{{Path: y + "x.jpg", Data: first}, {Path: y + "x.jpg", Data: second}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := sourcetest.WriteFolder(dir, []sourcetest.File{{Path: "x.jpg", Data: first}}); err != nil {
		t.Fatal(err)
	}
	r := check(t, part, dir, nil)
	var digests []string
	for _, it := range r.Items {
		for _, c := range it.Components {
			if c.Digests != nil {
				digests = append(digests, c.Digests.SHA256)
			}
			for range c.AlsoIn {
				digests = append(digests, "also_in "+c.Digests.SHA256)
			}
		}
	}
	if r.Verdict.Outcome == receipt.OutcomeAllAccountedFor {
		t.Errorf("verdict %s with only one of two different files copied (digests %v)", r.Verdict.Outcome, digests)
	}
}

// Review A's regression script (reviews/2026-12-15-review-A-regressions.py), the cases this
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

// A-34: the hashing workers are no more than the lanes there are, and never more than maxJobs.
func TestA34WorkersBounded(t *testing.T) {
	for _, c := range []struct{ jobs, lanes, want int }{
		{1_000_000, 1, 1}, {1_000_000, 10_000, maxJobs}, {4, 2, 2}, {0, 9, 0}, {3, 0, 0},
	} {
		if got := workers(c.jobs, c.lanes); got != c.want {
			t.Errorf("workers(%d, %d) = %d, want %d", c.jobs, c.lanes, got, c.want)
		}
	}
}

// A-35: a run cancelled during its reads is never marked completed (the matcher's own check is
// TestA35CancelDuringLastRead in internal/match).
func TestA35CancelledRunIncomplete(t *testing.T) {
	resetWrap()
	files := clean()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tgt := targetOf(t, files, map[string]edit{"real.jpg": {data: bytes.Repeat([]byte{1}, len(files[4].Data))}})
	wrap.onOpen = func(string) { cancel() }
	r, err := runWrapped(t, ctx, zips(t, files, 1), tgt)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if r == nil || r.Run.Completed {
		t.Errorf("a cancelled run is marked completed")
	}
}

// A-40 / B-16: a probable candidate is read once: the capture time comes from the same read as
// its hashes.
func TestA40ProbableCandidateReadOnce(t *testing.T) {
	resetWrap()
	files := clean()
	other := append([]byte{}, files[4].Data...)
	i := len(other) - 3
	for other[i] == 0xFF || other[i]^1 == 0xFF || other[i] == 0x00 {
		i--
	}
	other[i] ^= 1
	tgt := targetOf(t, files, map[string]edit{"real.jpg": {data: other}})
	r, err := runWrapped(t, context.Background(), zips(t, files, 1), tgt)
	if err != nil {
		t.Fatal(err)
	}
	if _, c := find(t, r, "real.jpg"); c.Match.Level != receipt.LevelProbable {
		t.Fatalf("%+v", c.Match)
	}
	for ref, n := range wrap.opens {
		if n != 1 {
			t.Errorf("%s opened %d times", ref, n)
		}
	}
}

// B-5: the content scan picks files by their bytes, not their extension.
func TestB5ContentScanByBytes(t *testing.T) {
	files := clean()
	tgt := targetOf(t, files, map[string]edit{"real.jpg": {
		to:   "2024/vacation.image",
		data: testimg.WithExif(exifJPEG(3, "2021:06:30 08:00:00"), "2021:06:30 08:00:00"),
	}})
	r := check(t, zips(t, files, 1), tgt, nil)
	_, c := find(t, r, "real.jpg")
	if c.Status != receipt.StatusMatched || c.Match.Level != receipt.LevelContent {
		t.Fatalf("%s %+v", c.Status, c.Match)
	}
}

// B-3: a Motion Photo whose copy lost its embedded video is the still picture found plus a
// missing motion part (partial), not lost.
func TestB3MotionPhotoWithoutVideoIsPartial(t *testing.T) {
	at := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)
	y := sourcetest.Root + "Photos from 2020/"
	movie := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom\x00\x00\x00\x08mdat")
	files := []sourcetest.File{
		{Path: y + "PXL_1.MP.jpg", Data: append(exifJPEG(3, "2020:01:01 10:00:00"), movie...)},
		{Path: y + "PXL_1.MP.jpg.supplemental-metadata.json", Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: "PXL_1.MP.jpg", Created: at, Taken: at})},
	}
	tgt := targetOf(t, files, map[string]edit{"PXL_1.MP.jpg": {to: "PXL_1.jpg", data: exifJPEG(3, "2021:06:30 08:00:00")}})
	r := check(t, zips(t, files, 1), tgt, nil)
	it, c := find(t, r, "PXL_1.MP.jpg")
	if it.Status != receipt.StatusPartial || c.Match.Level != receipt.LevelContent {
		t.Fatalf("item %s, primary %+v", it.Status, c.Match)
	}
	var motion *receipt.Component
	for i := range it.Components {
		if it.Components[i].Role == receipt.RoleMotion {
			motion = &it.Components[i]
		}
	}
	if motion == nil || motion.Status != receipt.StatusLost {
		t.Fatalf("motion component %+v", motion)
	}
}

// B-6 / A-12: one unreadable target file turns the unmatched content candidates into errors
// (D-030 stands), and the receipt names that file.
func TestB6UnreadableTargetFileNamed(t *testing.T) {
	resetWrap()
	files := clean()
	tgt := targetOf(t, files, map[string]edit{"real.jpg": {drop: true}})
	if err := sourcetest.WriteFolder(tgt, []sourcetest.File{{Path: "locked/unrelated.jpg", Data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	wrap.fail["locked/unrelated.jpg"] = true
	r, err := runWrapped(t, context.Background(), zips(t, files, 1), tgt)
	if err != nil {
		t.Fatal(err)
	}
	_, c := find(t, r, "real.jpg")
	if c.Status != receipt.StatusError || c.Match.Reason != "target_lookup_failed" {
		t.Fatalf("%s %+v", c.Status, c.Match)
	}
	if c.Match.Target == nil || !strings.HasSuffix(c.Match.Target.Path, "locked/unrelated.jpg") {
		t.Fatalf("unreadable file not named: %+v", c.Match.Target)
	}
}
