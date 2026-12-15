package source

import (
	"fmt"
	"sort"
	"strings"
)

// Live and Motion Photos exported as a still plus a video (docs/RECEIPT-SPEC.md §4; A-16, B-2).
var (
	liveStillExts  = setOf("jpg", "jpeg", "heic", "heif")
	liveMotionExts = setOf("mov", "mp4", "m4v")
)

// pairLive pairs each still group with the video group of the same stem in the same folder
// ("IMG_1.HEIC" + "IMG_1.MOV"; the stem's case is ignored), and returns still group -> video
// group. A pair is made only when every folder holding either side agrees on exactly one partner
// for each. A stem with two possible partners ("IMG_1.MOV" and "IMG_1.MP4", or "IMG_1.JPG" and
// "IMG_1.HEIC"), or folders that disagree, leave the files unpaired; Counts.AmbiguousLive counts
// each distinct set of files left so. Edited groups never pair.
func pairLive(groups [][]*loc, byDir map[string]map[string]*loc, c *Counts) map[int]int {
	type side struct{ stills, motions map[int]bool }
	ambiguous := map[int]bool{}
	sets := map[string]bool{}
	mark := func(stills, motions map[int]bool) {
		var ids []int
		for g := range stills {
			ambiguous[g] = true
			ids = append(ids, g)
		}
		for g := range motions {
			ambiguous[g] = true
			ids = append(ids, g)
		}
		sort.Ints(ids)
		sets[fmt.Sprint(ids)] = true
	}
	stillTo := map[int]map[int]bool{}
	motionTo := map[int]map[int]bool{}
	link := func(m map[int]map[int]bool, a, b int) {
		if m[a] == nil {
			m[a] = map[int]bool{}
		}
		m[a][b] = true
	}
	for _, files := range byDir {
		stems := map[string]*side{}
		for name, l := range files {
			stem, ext := splitExt(name)
			ext = strings.ToLower(strings.TrimPrefix(ext, "."))
			still, motion := liveStillExts[ext], liveMotionExts[ext]
			if (!still && !motion) || isEditedGroup(groups[l.group]) {
				continue
			}
			k := strings.ToLower(stem)
			if stems[k] == nil {
				stems[k] = &side{map[int]bool{}, map[int]bool{}}
			}
			if still {
				stems[k].stills[l.group] = true
			} else {
				stems[k].motions[l.group] = true
			}
		}
		for _, s := range stems {
			switch {
			case len(s.stills) == 0 || len(s.motions) == 0:
			case len(s.stills) > 1 || len(s.motions) > 1:
				mark(s.stills, s.motions)
			default:
				for gs := range s.stills {
					for gm := range s.motions {
						link(stillTo, gs, gm)
						link(motionTo, gm, gs)
					}
				}
			}
		}
	}
	// Folders that disagree (one still group with two videos across folders) are ambiguous too.
	for gs, ms := range stillTo {
		if len(ms) > 1 {
			mark(map[int]bool{gs: true}, ms)
		}
	}
	for gm, ss := range motionTo {
		if len(ss) > 1 {
			mark(ss, map[int]bool{gm: true})
		}
	}
	pairs := map[int]int{}
	for gs, ms := range stillTo {
		if ambiguous[gs] {
			continue
		}
		for gm := range ms {
			if !ambiguous[gm] && gm != gs {
				pairs[gs] = gm
			}
		}
	}
	// A byte group holding both a still name and a video name could be a still in one pair and
	// the motion of another; such pairs are dropped rather than lose a file.
	isMotion := map[int]bool{}
	for _, gm := range pairs {
		isMotion[gm] = true
	}
	var drop []int
	for gs := range pairs {
		if isMotion[gs] {
			drop = append(drop, gs) // gs is also some pair's motion: drop both pairs
			for gs2, gm2 := range pairs {
				if gm2 == gs {
					drop = append(drop, gs2)
				}
			}
		}
	}
	for _, gs := range drop {
		delete(pairs, gs)
	}
	c.AmbiguousLive = len(sets)
	return pairs
}
