package match

import (
	"path"
	"strconv"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source"
)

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
