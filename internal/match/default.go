package match

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

// Default is the matcher of docs/RECEIPT-SPEC.md §5.2. For every component it tries, in order:
//
//   - exact: an asset with the same SHA-256, reported by the target or computed from the bytes
//     of assets of the same size (only those can be byte-identical); each size bucket is read and
//     indexed by digest once;
//   - content: an asset with the same media-payload hash. Hashes are computed only for
//     candidates: assets already read for the exact level, and assets whose normalised name
//     stem equals the component's (docs/ARCHITECTURE.md, data flow step 4). With Input.Scan,
//     also every asset still unmatched after the exact level, so a file renamed and re-tagged is
//     still found (docs/DECISIONS.md D-030). A Motion Photo JPEG whose copy holds the same
//     picture without the same embedded video matches by its still picture, with
//     Result.MotionMissing set;
//   - probable: an asset with the same normalised name, the same size and a capture time within
//     the tolerance, that no other component claimed. Components claim in archive path order.
//
// Several components may match one asset at the exact and content levels (the target
// deduplicated identical media).
type Default struct{}

type cref struct{ i, j int }

// sizeIndex is one size bucket of the exact level, read once.
type sizeIndex struct {
	bySHA  map[string]int // digest -> first asset with it, in listing order
	failed int            // first asset of the bucket that could not be read, or -1
}

type run struct {
	ctx       context.Context
	in        Input
	res       [][]Result
	failed    map[cref]int         // component -> first asset that could not be read for it
	fps       map[int]*Fingerprint // asset index -> computed fingerprint (nil: could not be read)
	bySHA     map[string][]int
	byContent map[string][]int
	byStill   map[string][]int // Motion Photo still sums of assets
	sizes     map[int64]*sizeIndex
	used      map[int]bool // assets matched by some component
	probes    int          // fingerprint lookups (cached or read): candidates examined
}

func newRun(ctx context.Context, in Input) *run {
	r := &run{ctx: ctx, in: in, failed: map[cref]int{}, fps: map[int]*Fingerprint{},
		bySHA: map[string][]int{}, byContent: map[string][]int{}, byStill: map[string][]int{},
		sizes: map[int64]*sizeIndex{}, used: map[int]bool{}}
	r.res = make([][]Result, len(in.Items))
	for i, it := range in.Items {
		r.res[i] = make([]Result, len(it.Components))
		for j := range it.Components {
			r.res[i][j] = Result{Level: None, Reason: ReasonNotFound}
		}
	}
	return r
}

// Match implements Matcher.
func (Default) Match(ctx context.Context, in Input) ([][]Result, error) {
	r := newRun(ctx, in)
	reported := slices.Contains(in.Capabilities, target.CapDigestSHA256)
	canExact := slices.Contains(in.Levels, Exact) && (reported || in.Fingerprint != nil)
	canContent := slices.Contains(in.Levels, Content) && in.Fingerprint != nil
	canProbable := slices.Contains(in.Levels, Probable) && in.CaptureTimes != nil
	if !canExact && !canContent && !canProbable {
		for i := range r.res {
			for j := range r.res[i] {
				r.res[i][j].Reason = ReasonLevelNotAvailable
			}
		}
		return r.res, nil
	}

	order := r.pathOrder()
	bySize, byName, byStem := map[int64][]int{}, map[string][]int{}, map[string][]int{}
	for ai, a := range in.Assets {
		bySize[a.Size] = append(bySize[a.Size], ai)
		n := normName(assetName(a))
		byName[n] = append(byName[n], ai)
		byStem[stemOf(n)] = append(byStem[stemOf(n)], ai)
		if d := a.Digests["sha256"]; reported && d != "" {
			r.bySHA[d] = append(r.bySHA[d], ai)
		}
	}
	steps := []struct {
		on bool
		fn func([]cref, map[int64][]int, map[string][]int, map[string][]int, bool) error
	}{{canExact, r.exact}, {canContent, r.content}, {canProbable, r.probable}}
	for _, s := range steps {
		if !s.on {
			continue
		}
		if err := s.fn(order, bySize, byName, byStem, reported); err != nil {
			return nil, err
		}
	}
	for _, c := range order {
		res := &r.res[c.i][c.j]
		if ai, failed := r.failed[c]; failed && res.Level == None && res.Reason == ReasonNotFound {
			a := in.Assets[ai]
			res.Reason, res.Asset = ReasonLookupFailed, &a
		}
	}
	// A read interrupted by cancellation may have been the last thing the run did: report it,
	// so a cancelled run is never taken for a completed one (A-35).
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r.res, nil
}

// pathOrder lists every component in archive path order, the order probable claims follow.
func (r *run) pathOrder() []cref {
	var out []cref
	for i, it := range r.in.Items {
		for j := range it.Components {
			out = append(out, cref{i, j})
		}
	}
	slices.SortStableFunc(out, func(a, b cref) int {
		return strings.Compare(r.comp(a).Entry.Path, r.comp(b).Entry.Path)
	})
	return out
}

func (r *run) comp(c cref) *source.Component { return &r.in.Items[c.i].Components[c.j] }
func (r *run) open(c cref) bool              { return r.res[c.i][c.j].Level == None }

func (r *run) set(c cref, lvl Level, reason string, ev *Evidence, ai int) {
	a := r.in.Assets[ai]
	r.res[c.i][c.j] = Result{Level: lvl, Reason: reason, Evidence: ev, Asset: &a}
	r.used[ai] = true
}

// fail records that asset ai, a candidate for c, could not be read (the first one is named).
func (r *run) fail(c cref, ai int) {
	if _, ok := r.failed[c]; !ok {
		r.failed[c] = ai
	}
}

// fingerprint returns the computed fingerprint of asset ai, reading it whole on first use. A
// fingerprint from Scan without a SHA-256 (only the start was read) is read again whole.
func (r *run) fingerprint(ai int) *Fingerprint {
	r.probes++
	if fp, seen := r.fps[ai]; seen && (fp == nil || fp.SHA256 != "") {
		return fp
	}
	got, err := r.in.Fingerprint(r.ctx, r.in.Assets[ai])
	return r.remember(ai, got, err)
}

// scanned returns asset ai's fingerprint for the content scan, reading it with Input.Scan when
// it was not read yet.
func (r *run) scanned(ai int) *Fingerprint {
	if fp, seen := r.fps[ai]; seen {
		return fp
	}
	got, err := r.in.Scan(r.ctx, r.in.Assets[ai])
	return r.remember(ai, got, err)
}

func (r *run) remember(ai int, got Fingerprint, err error) *Fingerprint {
	var fp *Fingerprint
	if err == nil {
		fp = &got
		if got.SHA256 != "" {
			r.bySHA[got.SHA256] = append(r.bySHA[got.SHA256], ai)
		}
		if k := contentKey(got.Content); k != "" {
			r.byContent[k] = append(r.byContent[k], ai)
		}
		if got.Still != "" {
			r.byStill[got.Still] = append(r.byStill[got.Still], ai)
		}
	}
	r.fps[ai] = fp
	return fp
}

// bucket reads every asset of one size once and indexes them by digest.
func (r *run) bucket(size int64, bySize map[int64][]int) *sizeIndex {
	if x := r.sizes[size]; x != nil {
		return x
	}
	x := &sizeIndex{bySHA: map[string]int{}, failed: -1}
	for _, ai := range bySize[size] {
		fp := r.fingerprint(ai)
		switch {
		case fp == nil:
			if x.failed < 0 {
				x.failed = ai
			}
		case fp.SHA256 != "":
			if _, dup := x.bySHA[fp.SHA256]; !dup {
				x.bySHA[fp.SHA256] = ai
			}
		}
	}
	r.sizes[size] = x
	return x
}

func (r *run) exact(order []cref, bySize map[int64][]int, _, _ map[string][]int, reported bool) error {
	if !reported {
		r.prefetch(r.exactReads(order, bySize), false)
	}
	for _, c := range order {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		d := r.comp(c).Digests["sha256"]
		if d == "" {
			continue
		}
		if reported {
			if as := r.bySHA[d]; len(as) > 0 {
				r.set(c, Exact, ReasonSameBytes, &Evidence{Algo: "sha256", Reported: true}, as[0])
			}
			continue
		}
		x := r.bucket(r.comp(c).Entry.Size, bySize)
		if ai, ok := x.bySHA[d]; ok {
			r.set(c, Exact, ReasonSameBytes, &Evidence{Algo: "sha256"}, ai)
		} else if x.failed >= 0 {
			r.fail(c, x.failed)
		}
	}
	return nil
}

func (r *run) content(order []cref, _ map[int64][]int, _, byStem map[string][]int, _ bool) error {
	var want []cref
	for _, c := range order {
		if r.open(c) && r.comp(c).Content != nil {
			want = append(want, c)
		}
	}
	r.prefetch(r.stemReads(want, byStem), false)
	for _, c := range want { // read the name candidates first, then look every component up
		if err := r.ctx.Err(); err != nil {
			return err
		}
		for _, ai := range byStem[stemOf(normName(path.Base(r.comp(c).Entry.Path)))] {
			if r.fingerprint(ai) == nil {
				r.fail(c, ai)
			}
		}
	}
	scanFailed := -1 // first asset the scan could not read
	if r.in.Scan != nil && len(want) > 0 {
		r.prefetch(r.scanReads(), true)
		for ai := range r.in.Assets {
			if err := r.ctx.Err(); err != nil {
				return err
			}
			if r.used[ai] {
				continue
			}
			// An asset read before and found unreadable counts as much as one read now.
			if r.scanned(ai) == nil && scanFailed < 0 {
				scanFailed = ai
			}
		}
	}
	for _, c := range want {
		comp := r.comp(c)
		cs := comp.Content
		algo := "content/" + cs.Algo + "/v" + strconv.Itoa(cs.Version)
		if as := r.byContent[contentKey(cs)]; len(as) > 0 {
			r.set(c, Content, ReasonSameMedia, &Evidence{Algo: algo}, as[0])
			continue
		}
		if ai, ok := r.still(comp); ok {
			r.set(c, Content, ReasonSameMedia, &Evidence{Algo: algo}, ai)
			r.res[c.i][c.j].MotionMissing = true
			continue
		}
		if scanFailed >= 0 { // any of them might have been the unreadable file (D-030)
			r.fail(c, scanFailed)
		}
	}
	return nil
}

// still finds an asset holding a Motion Photo component's still picture: one whose whole sum
// is the still sum (the video was stripped) or whose own still sum is (the video differs).
func (r *run) still(comp *source.Component) (int, bool) {
	if r.in.StillSum == nil {
		return 0, false
	}
	s := r.in.StillSum(comp)
	if s == "" {
		return 0, false
	}
	k := *comp.Content
	k.Sum = s
	if as := r.byContent[contentKey(&k)]; len(as) > 0 {
		return as[0], true
	}
	if as := r.byStill[s]; len(as) > 0 {
		return as[0], true
	}
	return 0, false
}

func (r *run) probable(order []cref, _ map[int64][]int, byName, _ map[string][]int, _ bool) error {
	tol := time.Duration(r.in.ProbableTolerance) * time.Second
	for _, c := range order {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if !r.open(c) {
			continue
		}
		comp := r.comp(c)
		claimed := false
		for _, ai := range byName[normName(path.Base(comp.Entry.Path))] {
			a := r.in.Assets[ai]
			if a.Size != comp.Entry.Size {
				continue
			}
			src, dst, ok := r.in.CaptureTimes(r.ctx, &r.in.Items[c.i], comp, a)
			if !ok || src.Sub(dst).Abs() > tol {
				continue
			}
			if r.used[ai] {
				claimed = true
				continue
			}
			r.set(c, Probable, ReasonSameNameSizeTime, nil, ai)
			break
		}
		if claimed && r.open(c) {
			r.res[c.i][c.j].Reason = ReasonAlreadyClaimed
		}
	}
	return nil
}
