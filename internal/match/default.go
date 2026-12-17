package match

import (
	"context"
	"slices"
	"strings"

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
