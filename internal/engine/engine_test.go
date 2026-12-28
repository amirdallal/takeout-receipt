package engine

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/fingerprint"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

// (a) Everything found in a clean export: all accounted for, every item at the exact level.
func TestAllFound(t *testing.T) {
	files := clean()
	r := check(t, zips(t, files, 2), targetOf(t, files, nil), nil)
	if r.Verdict.Outcome != receipt.OutcomeAllAccountedFor {
		t.Fatalf("verdict %s, checks %+v", r.Verdict.Outcome, r.Checks)
	}
	if r.Totals.Items != 3 || r.Totals.ByLevel.Exact != 3 || r.Totals.NeedsReview != 0 {
		t.Fatalf("totals %+v", r.Totals)
	}
	it, c := find(t, r, "a.jpg")
	if len(it.Albums) != 1 || it.Albums[0] != "Trip" || len(c.AlsoIn) != 1 || c.Match.Evidence.Origin != receipt.OriginComputed {
		t.Fatalf("album copy: %+v %+v", it, c)
	}
	if r.Target.Kind != "folder" || r.Target.Name != "My Photos" || r.Target.AssetsTotal != 4 {
		t.Fatalf("target %+v", r.Target)
	}
	if s := checkOf(t, r, CheckPartsSequence); s.Status != receipt.CheckPass || s.Detail != detailTrailingParts {
		t.Fatalf("parts check %+v", s)
	}
}

// (a) The real-shaped export: every item found; its swapped same-name pair makes it
// review_needed (D-027, D-028). (e) Both files of the pair are found.
func TestRealShapedAllFound(t *testing.T) {
	files := sourcetest.RealShaped()
	r := check(t, zips(t, files, 3), targetOf(t, files, nil), nil)
	if r.Totals.Items != sourcetest.RealItems || r.Totals.ByStatus.Matched != sourcetest.RealItems {
		t.Fatalf("totals %+v", r.Totals)
	}
	if r.Verdict.Outcome != receipt.OutcomeReviewNeeded {
		t.Fatalf("verdict %s", r.Verdict.Outcome)
	}
	pair := checkOf(t, r, CheckSidecarPairing)
	if pair.Status != receipt.CheckWarn || pair.Detail != detailSameName || *pair.Observed != sourcetest.RealUncertain {
		t.Fatalf("pairing check %+v", pair)
	}
	for _, name := range []string{"IMG_0001.jpg", "IMG_0001(1).jpg"} {
		_, c := find(t, r, name)
		if c.Status != receipt.StatusMatched || c.Match.Level != receipt.LevelExact || !strings.HasSuffix(c.Match.Target.Path, "/"+name) {
			t.Fatalf("%s: %+v", name, c)
		}
	}
	// The edited copy is a component of its original, found, never a lost original.
	it, _ := find(t, r, "img_005.jpg")
	if len(it.Components) != 2 || it.Components[1].Role != receipt.RoleEdited || it.Status != receipt.StatusMatched {
		t.Fatalf("edited item %+v", it)
	}
}

// (b) A photo deleted from the target is lost, and named.
func TestDeletedIsLost(t *testing.T) {
	files := sourcetest.RealShaped()
	r := check(t, zips(t, files, 3), targetOf(t, files, map[string]edit{"img_006.jpg": {drop: true}}), nil)
	if r.Verdict.Outcome != receipt.OutcomeItemsMissing || r.Totals.ByStatus.Lost != 1 {
		t.Fatalf("verdict %s, totals %+v", r.Verdict.Outcome, r.Totals)
	}
	it, c := find(t, r, "img_006.jpg")
	if it.Status != receipt.StatusLost || c.Match.Reason != "not_found" || c.Path == "" {
		t.Fatalf("%+v", it)
	}
	// An edited copy missing from the target makes its item partial, not lost.
	r = check(t, zips(t, files, 3), targetOf(t, files, map[string]edit{"img_005-edited.jpg": {drop: true}}), nil)
	if it, _ := find(t, r, "img_005.jpg"); it.Status != receipt.StatusPartial || !it.Review || r.Totals.ByStatus.Lost != 0 {
		t.Fatalf("%+v", it)
	}
}

// (c) The target copy's EXIF date was rewritten: found at the content level, not lost.
// (d) A renamed copy is found by its bytes.
func TestRewrittenAndRenamed(t *testing.T) {
	files := clean()
	tgt := targetOf(t, files, map[string]edit{
		// A second EXIF block changes the size too, so only the name makes it a candidate.
		"real.jpg": {data: testimg.WithExif(exifJPEG(3, "2021:06:30 08:00:00"), "2021:06:30 08:00:00")},
		"b.mp4":    {to: "renamed/VID_0001.mp4"},
	})
	r := check(t, zips(t, files, 1), tgt, nil)
	if r.Verdict.Outcome != receipt.OutcomeAllAccountedFor {
		t.Fatalf("verdict %s", r.Verdict.Outcome)
	}
	_, c := find(t, r, "real.jpg")
	if c.Match.Level != receipt.LevelContent || c.Match.Reason != "same_media_metadata_differs" ||
		c.Match.Evidence.Algo != "content/sha256/v"+strconv.Itoa(fingerprint.Version) || c.Content == nil || c.Content.Kind != "jpeg" {
		t.Fatalf("rewritten: %+v", c)
	}
	_, c = find(t, r, "b.mp4")
	if c.Match.Level != receipt.LevelExact || c.Match.Target.Path != "renamed/VID_0001.mp4" {
		t.Fatalf("renamed: %+v", c.Match)
	}
}

// (h) A copy renamed by date AND re-tagged (other EXIF date, other size): found at the content
// level, never lost. Its name shares nothing with the export's, so only D-030's scan finds it.
func TestRenamedAndRewritten(t *testing.T) {
	files := clean()
	tgt := targetOf(t, files, map[string]edit{"real.jpg": {
		to:   "2020/2020-01-01_10-00-00.jpg",
		data: testimg.WithExif(exifJPEG(3, "2021:06:30 08:00:00"), "2021:06:30 08:00:00"),
	}})
	r := check(t, zips(t, files, 1), tgt, nil)
	_, c := find(t, r, "real.jpg")
	if c.Status != receipt.StatusMatched || c.Match.Level != receipt.LevelContent ||
		c.Match.Target.Path != "2020/2020-01-01_10-00-00.jpg" {
		t.Fatalf("%+v %+v", c.Status, c.Match)
	}
	if r.Verdict.Outcome != receipt.OutcomeAllAccountedFor {
		t.Fatalf("verdict %s", r.Verdict.Outcome)
	}
}

// Same name, same size and the same EXIF capture time, but other picture data: probable,
// which always needs review.
func TestProbable(t *testing.T) {
	files := clean()
	src := files[4].Data
	other := append([]byte{}, src...)
	i := len(other) - 3 // inside the entropy-coded data, before EOI
	for other[i] == 0xFF || other[i]^1 == 0xFF || other[i] == 0x00 {
		i--
	}
	other[i] ^= 1
	r := check(t, zips(t, files, 1), targetOf(t, files, map[string]edit{"real.jpg": {data: other}}), nil)
	_, c := find(t, r, "real.jpg")
	if c.Match.Level != receipt.LevelProbable || c.Match.Reason != "same_name_size_and_time" {
		t.Fatalf("%+v", c.Match)
	}
	if r.Verdict.Outcome != receipt.OutcomeReviewNeeded || r.Totals.NeedsReview != 1 {
		t.Fatalf("verdict %s, totals %+v", r.Verdict.Outcome, r.Totals)
	}
}

// (f) The number the user typed: equal passes, different warns (never fails).
func TestExpect(t *testing.T) {
	files := clean()
	z, tgt := zips(t, files, 1), targetOf(t, files, nil)
	if c := checkOf(t, check(t, z, tgt, nil), CheckUserCount); c.Status != receipt.CheckNotRun {
		t.Fatalf("%+v", c)
	}
	r := check(t, z, tgt, n64(3))
	if c := checkOf(t, r, CheckUserCount); c.Status != receipt.CheckPass || r.Verdict.Outcome != receipt.OutcomeAllAccountedFor {
		t.Fatalf("%+v", c)
	}
	r = check(t, z, tgt, n64(5))
	c := checkOf(t, r, CheckUserCount)
	if c.Status != receipt.CheckWarn || *c.Observed != 3 || *c.Expected != 5 || r.Verdict.Outcome != receipt.OutcomeReviewNeeded {
		t.Fatalf("%+v, verdict %s", c, r.Verdict.Outcome)
	}
}

// (g) A missing middle part fails the part check: the export itself is incomplete.
func TestMissingMiddlePart(t *testing.T) {
	files := sourcetest.RealShaped()
	r := check(t, zips(t, files, 3, 2), targetOf(t, files, nil), nil)
	c := checkOf(t, r, CheckPartsSequence)
	if c.Status != receipt.CheckFail || *c.Observed != 2 || *c.Expected != 3 {
		t.Fatalf("%+v", c)
	}
	if r.Verdict.Outcome != receipt.OutcomeItemsMissing || r.Totals.ByStatus.Lost != 0 || r.Source.PartsCount != 2 {
		t.Fatalf("verdict %s, totals %+v", r.Verdict.Outcome, r.Totals)
	}
}

// onPhase calls do when phase starts.
type onPhase struct {
	phase Phase
	do    func()
}

func (o onPhase) Event(e Event) {
	if p, ok := e.(PhaseStarted); ok && p.Phase == o.phase {
		o.do()
	}
}

// A fatal error still gives a valid, incomplete receipt. Only an input that could not be opened
// is marked as a run that never started.
func TestFatalErrorsGiveIncompleteReceipts(t *testing.T) {
	files := clean()
	z := zips(t, files, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gone := targetOf(t, files, nil)
	for name, tc := range map[string]struct {
		ctx             context.Context
		takeout, target string
		obs             Observer
		notStarted      bool
	}{
		"no target":  {context.Background(), z, t.TempDir() + "/missing", nil, true},
		"no takeout": {context.Background(), t.TempDir() + "/nothing.zip", targetOf(t, files, nil), nil, true},
		"cancelled":  {ctx, z, targetOf(t, files, nil), nil, false},
		"target gone after the start": {context.Background(), z, gone, onPhase{PhaseFingerprint, func() {
			if err := os.RemoveAll(gone); err != nil {
				t.Error(err)
			}
		}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := Run(tc.ctx, Config{TakeoutPath: tc.takeout, Target: FolderTarget(tc.target)}, tc.obs)
			if err == nil || r == nil {
				t.Fatalf("err %v, receipt %v", err, r != nil)
			}
			var ns *NotStartedError
			if got := errors.As(err, &ns); got != tc.notStarted {
				t.Errorf("not started = %v, want %v (%v)", got, tc.notStarted, err)
			}
			encodes(t, r)
			if r.Verdict.Outcome != receipt.OutcomeIncomplete || r.Run.Completed {
				t.Fatalf("verdict %s", r.Verdict.Outcome)
			}
			for _, it := range r.Items {
				if it.Status != receipt.StatusNotChecked {
					t.Fatalf("%+v", it)
				}
			}
		})
	}
	if _, err := Run(context.Background(), Config{TakeoutPath: z, Importer: "nope"}, nil); !errors.Is(err, ErrConfig) {
		t.Fatalf("bad importer: %v", err)
	}
}
