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
//     of assets of the same size (only those can be byte-identical);
//   - content: an asset with the same media-payload hash. Hashes are computed only for
//     candidates: assets already read for the exact level, and assets whose normalised name
//     stem equals the component's (docs/ARCHITECTURE.md, data flow step 4). With
//     Input.ContentScan, also every asset still unmatched after the exact level that it accepts,
//     so a file renamed and re-tagged is still found (docs/DECISIONS.md D-030);
//   - probable: an asset with the same normalised name, the same size and a capture time within
//     the tolerance, that no other component claimed. Components claim in archive path order.
//
// Several components may match one asset at the exact and content levels (the target
// deduplicated identical media).
type Default struct{}

type cref struct{ i, j int }

type run struct {
	ctx       context.Context
	in        Input
	res       [][]Result
	failed    map[cref]bool        // a candidate could not be read for this component
	fps       map[int]*Fingerprint // asset index -> computed fingerprint (nil: could not be read)
	bySHA     map[string][]int
	byContent map[string][]int
	used      map[int]bool // assets matched by some component
}

// Match implements Matcher.
func (Default) Match(ctx context.Context, in Input) ([][]Result, error) {
	r := &run{ctx: ctx, in: in, failed: map[cref]bool{}, fps: map[int]*Fingerprint{},
		bySHA: map[string][]int{}, byContent: map[string][]int{}, used: map[int]bool{}}
	r.res = make([][]Result, len(in.Items))
	for i, it := range in.Items {
		r.res[i] = make([]Result, len(it.Components))
		for j := range it.Components {
			r.res[i][j] = Result{Level: None, Reason: ReasonNotFound}
		}
	}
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
		if res := &r.res[c.i][c.j]; res.Level == None && res.Reason == ReasonNotFound && r.failed[c] {
			res.Reason = ReasonLookupFailed
		}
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

// fingerprint returns the computed fingerprint of asset ai, reading it on first use.
func (r *run) fingerprint(ai int, c cref) *Fingerprint {
	fp, seen := r.fps[ai]
	if !seen {
		got, err := r.in.Fingerprint(r.ctx, r.in.Assets[ai])
		if err == nil {
			fp = &got
			if got.SHA256 != "" {
				r.bySHA[got.SHA256] = append(r.bySHA[got.SHA256], ai)
			}
			if k := contentKey(got.Content); k != "" {
				r.byContent[k] = append(r.byContent[k], ai)
			}
		}
		r.fps[ai] = fp
	}
	if fp == nil {
		r.failed[c] = true
	}
	return fp
}

func (r *run) exact(order []cref, bySize map[int64][]int, _, _ map[string][]int, reported bool) error {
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
		for _, ai := range bySize[r.comp(c).Entry.Size] {
			if fp := r.fingerprint(ai, c); fp != nil && fp.SHA256 == d {
				r.set(c, Exact, ReasonSameBytes, &Evidence{Algo: "sha256"}, ai)
				break
			}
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
	for _, c := range want { // read the name candidates first, then look every component up
		if err := r.ctx.Err(); err != nil {
			return err
		}
		for _, ai := range byStem[stemOf(normName(path.Base(r.comp(c).Entry.Path)))] {
			r.fingerprint(ai, c)
		}
	}
	if scan := r.in.ContentScan; scan != nil && len(want) > 0 {
		for ai, a := range r.in.Assets {
			if err := r.ctx.Err(); err != nil {
				return err
			}
			if _, read := r.fps[ai]; read || r.used[ai] || !scan(a) {
				continue
			}
			if r.fingerprint(ai, want[0]) == nil {
				for _, c := range want { // any of them might have been this file
					r.failed[c] = true
				}
			}
		}
	}
	for _, c := range want {
		cs := r.comp(c).Content
		if as := r.byContent[contentKey(cs)]; len(as) > 0 {
			algo := "content/" + cs.Algo + "/v" + strconv.Itoa(cs.Version)
			r.set(c, Content, ReasonSameMedia, &Evidence{Algo: algo}, as[0])
		}
	}
	return nil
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
