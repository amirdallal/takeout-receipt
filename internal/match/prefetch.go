package match

import (
	"path"
	"slices"

	"github.com/amirdallal/takeout-receipt/internal/target"
)

// The sets each level reads, handed to Input.Prefetch before the level reads them one by one.
// Each is exactly what the level goes on to ask for, so prefetching reads no file the serial
// order would not (docs/DECISIONS.md D-029: every target file at most once per run).

// prefetch passes the assets ais that are not read yet to Input.Prefetch, once each.
func (r *run) prefetch(ais []int, scan bool) {
	if r.in.Prefetch == nil || len(ais) == 0 {
		return
	}
	ais = slices.Compact(slices.Sorted(slices.Values(ais)))
	var assets []target.Asset
	for _, ai := range ais {
		if _, seen := r.fps[ai]; !seen {
			assets = append(assets, r.in.Assets[ai])
		}
	}
	if len(assets) > 0 {
		r.in.Prefetch(r.ctx, assets, scan)
	}
}

// exactReads lists the assets of every size bucket the exact level will read.
func (r *run) exactReads(order []cref, bySize map[int64][]int) []int {
	var out []int
	for _, c := range order {
		comp := r.comp(c)
		if comp.Digests["sha256"] == "" || r.sizes[comp.Entry.Size] != nil {
			continue
		}
		out = append(out, bySize[comp.Entry.Size]...)
	}
	return out
}

// stemReads lists the name candidates the content level reads for the components in want.
func (r *run) stemReads(want []cref, byStem map[string][]int) []int {
	var out []int
	for _, c := range want {
		out = append(out, byStem[stemOf(normName(path.Base(r.comp(c).Entry.Path)))]...)
	}
	return out
}

// scanReads lists the assets the content scan passes to Input.Scan: every one not matched.
func (r *run) scanReads() []int {
	var out []int
	for ai := range r.in.Assets {
		if !r.used[ai] {
			out = append(out, ai)
		}
	}
	return out
}
