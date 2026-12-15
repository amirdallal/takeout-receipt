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
	uncertain bool // the sidecar may describe another file of a same-name group (D-027)
	groupTime time.Time
	sum       string // SHA-256 hex, when computed
	group     int    // index of its byte group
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
func pairSidecars(byDir map[string]map[string]*loc, sidecars []*sidecarFile) (orphans []*sidecarFile) {
	var rest []*sidecarFile
	for _, s := range sidecars {
		l := byDir[s.dir][s.name.Target()]
		if l == nil {
			rest = append(rest, s)
			continue
		}
		if l.sidecar == nil {
			l.sidecar, l.byRule = s.sc, true
		}
	}
	for _, s := range rest {
		l := fallbackPair(byDir[s.dir], s)
		if l == nil {
			orphans = append(orphans, s)
			continue
		}
		l.sidecar = s.sc
	}
	return orphans
}

func fallbackPair(files map[string]*loc, s *sidecarFile) *loc {
	if s.name.N == 0 && s.sc.Title != "" {
		if l := files[s.sc.Title]; l != nil && l.sidecar == nil {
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
			differ := false
			for _, sc := range scs[min(1, len(scs)):] {
				if !sameSidecar(scs[0], sc) {
					differ = true
				}
			}
			if !differ {
				continue
			}
			agreed := scs[0].PhotoTakenTime
			for _, sc := range scs[1:] {
				if !sc.PhotoTakenTime.Equal(agreed) {
					agreed = time.Time{}
				}
			}
			for _, l := range g {
				if l.sidecar != nil && l.byRule {
					l.uncertain, l.groupTime = true, agreed
				}
			}
		}
	}
}

// findOriginal finds the file an edited copy was made from: same folder, its stem without the
// edited suffix, the same extension if there is one, else a single file with another extension.
func findOriginal(files map[string]*loc, edited string) *loc {
	stem, ok := editedStem(edited)
	if !ok {
		return nil
	}
	_, ext := splitExt(edited)
	if l := files[stem+ext]; l != nil {
		return l
	}
	var found *loc
	for name, l := range files {
		s, _ := splitExt(name)
		if s != stem || name == edited {
			continue
		}
		if found != nil {
			return nil
		}
		found = l
	}
	return found
}
