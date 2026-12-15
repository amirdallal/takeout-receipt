package source

import (
	"strings"
	"time"
	"unicode/utf8"
)

// loc is one media file at one place in the export.
type loc struct {
	e         Entry
	dir, base string
	album     bool // the folder holds an album description
	archive   bool // the folder is the Archive folder
	sidecar   *Sidecar
	byRule    bool // the sidecar was paired by the name rule (not by a fallback)
	uncertain bool // the sidecar may describe another file (D-027, A-22, A-23)
	conflict  bool // two different sidecars name this file (A-22)
	cands     []*Sidecar
	groupTime time.Time // the capture time every candidate sidecar agrees on, when uncertain
	sum       string    // SHA-256 hex, when computed
	group     int       // index of its byte group
}

type sidecarFile struct {
	e    Entry
	dir  string
	name SidecarName
	sc   *Sidecar
}

// minCutName is the shortest media name a classic sidecar is believed to have cut short. Public
// reports put the cut at about 46 characters; a shorter classic name is taken as written.
const minCutName = 40

// pairSidecars attaches each sidecar to the media file it describes and returns the ones that
// describe no file in the export (orphans).
//
// The name rule comes first: "X.ext.supplemental-metadata(n).json" (or a classic "X.ext(n).json")
// describes "X(n).ext" in the same folder. Only sidecars it leaves unpaired try the fallbacks:
// the sidecar's own title, then a unique file whose name starts with a cut-short classic name.
//
// Every sidecar that names a file is a candidate for it. When a file has two candidates that
// differ ("x.jpg.json" and "x.jpg.supplemental-metadata.json", or a sidecar whose title names a
// file that already has one), which one describes it cannot be told: its metadata is uncertain
// and only the capture time they all agree on is kept (A-22).
func pairSidecars(byDir map[string]map[string]*loc, sidecars []*sidecarFile) (orphans []*sidecarFile) {
	var rest []*sidecarFile
	for _, s := range sidecars {
		l := byDir[s.dir][s.name.Target()]
		if l == nil {
			rest = append(rest, s)
			continue
		}
		l.attach(s.sc, true)
	}
	for _, s := range rest {
		l := fallbackPair(byDir[s.dir], s)
		if l == nil {
			orphans = append(orphans, s)
			continue
		}
		l.attach(s.sc, false)
	}
	for _, files := range byDir {
		for _, l := range files {
			if !l.conflict {
				continue
			}
			l.uncertain, l.groupTime = true, agreedTime(l.cands)
		}
	}
	return orphans
}

// attach adds a candidate sidecar to l. The first one is l's sidecar.
func (l *loc) attach(sc *Sidecar, byRule bool) {
	l.cands = append(l.cands, sc)
	if l.sidecar == nil {
		l.sidecar, l.byRule = sc, byRule
		return
	}
	if !sameSidecar(l.sidecar, sc) {
		l.conflict = true
	}
}

// agreedTime is the capture time all sidecars agree on, or zero when they do not.
func agreedTime(scs []*Sidecar) time.Time {
	if len(scs) == 0 {
		return time.Time{}
	}
	t := scs[0].PhotoTakenTime
	for _, sc := range scs[1:] {
		if !sc.PhotoTakenTime.Equal(t) {
			return time.Time{}
		}
	}
	return t
}

func fallbackPair(files map[string]*loc, s *sidecarFile) *loc {
	if s.name.N == 0 && s.sc.Title != "" {
		// A file that already has a sidecar still takes this one as a second candidate (A-22).
		if l := files[s.sc.Title]; l != nil {
			return l
		}
	}
	if s.name.Form != FormClassic || utf8.RuneCountInString(s.name.Media) < minCutName {
		return nil
	}
	var found *loc
	for name, l := range files {
		if l.sidecar != nil {
			continue
		}
		if _, ok := editedStem(name); ok {
			continue
		}
		base, n := sameNameBase(name)
		if n != s.name.N || !strings.HasPrefix(base, s.name.Media) {
			continue
		}
		if found != nil {
			return nil // more than one candidate: do not guess
		}
		found = l
	}
	return found
}

// flagSameNameGroups marks the files of a same-name group ("IMG.jpg", "IMG(1).jpg", … in one
// folder) whose rule-paired sidecars are not all identical. The real export showed the name rule
// pairing such sidecars the wrong way round, so none of them can be trusted (D-027). When the
// group's sidecars all agree on the capture time, that time is still known.
//
// A group where some file has no rule-paired sidecar is flagged too (A-23): the sidecar that
// survived may be the other file's, and nothing confirms it, so no capture time is kept.
func flagSameNameGroups(byDir map[string]map[string]*loc) {
	for _, files := range byDir {
		groups := map[string][]*loc{}
		for name, l := range files {
			base, _ := sameNameBase(name)
			groups[base] = append(groups[base], l)
		}
		for _, g := range groups {
			if len(g) < 2 {
				continue
			}
			var scs []*Sidecar
			for _, l := range g {
				if l.sidecar != nil && l.byRule {
					scs = append(scs, l.sidecar)
				}
			}
			if len(scs) == 0 {
				continue
			}
			incomplete := len(scs) < len(g)
			differ := false
			for _, sc := range scs[1:] {
				if !sameSidecar(scs[0], sc) {
					differ = true
				}
			}
			if !differ && !incomplete {
				continue
			}
			agreed := agreedTime(scs)
			if incomplete {
				agreed = time.Time{}
			}
			for _, l := range g {
				// Every file with any sidecar is flagged: a fallback pairing is no stronger
				// than the rule-paired sibling it may have swapped with.
				if l.sidecar == nil {
					continue
				}
				if l.conflict && !l.groupTime.Equal(agreed) {
					l.groupTime = time.Time{}
				} else if !l.conflict {
					l.groupTime = agreed
				}
				l.uncertain = true
			}
		}
	}
}

// findOriginal finds the file an edited copy was made from: same folder, its stem without the
// edited suffix, the same extension if there is one, else a single file of the same kind (photo
// or video) with another extension ("IMG.heic" for "IMG-edited.jpg"). A file of another kind
// that only shares the stem ("trip.mov" for "trip-edited.jpg") is never taken (A-24).
func findOriginal(files map[string]*loc, edited string) *loc {
	stem, ok := editedStem(edited)
	if !ok {
		return nil
	}
	_, ext := splitExt(edited)
	if l := files[stem+ext]; l != nil {
		return l
	}
	kind := kindOf(edited)
	var found *loc
	for name, l := range files {
		s, _ := splitExt(name)
		if s != stem || name == edited || kindOf(name) != kind {
			continue
		}
		if found != nil {
			return nil
		}
		found = l
	}
	return found
}
