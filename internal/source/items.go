package source

import (
	"strings"
)

var (
	photoExts = setOf("jpg", "jpeg", "jpe", "heic", "heif", "png", "gif", "webp", "avif", "bmp",
		"tif", "tiff", "ico", "dng", "cr2", "cr3", "nef", "nrw", "arw", "orf", "raf", "rw2", "pef", "srw", "raw")
	videoExts = setOf("mp4", "m4v", "mov", "3gp", "3g2", "avi", "mkv", "mts", "m2ts", "wmv",
		"webm", "mpg", "mpeg", "mp", "flv", "vob", "asf", "divx")
)

func setOf(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// kindOf is the item kind for a file name, by extension.
func kindOf(name string) string {
	_, ext := splitExt(name)
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	switch {
	case photoExts[ext]:
		return "photo"
	case videoExts[ext]:
		return "video"
	}
	return "other"
}

// primaryLoc is the location an item is reported at: the first outside an album folder (a year
// folder or Archive), else the first album copy.
func primaryLoc(g []*loc) *loc {
	for _, l := range g {
		if !l.album {
			return l
		}
	}
	return g[0]
}

func isEditedGroup(g []*loc) bool {
	for _, l := range g {
		if _, ok := editedStem(l.base); !ok {
			return false
		}
	}
	return true
}

func component(role Role, g []*loc) Component {
	p := primaryLoc(g)
	c := Component{Role: role, Entry: p.e}
	for _, l := range g {
		if l != p {
			c.AlsoIn = append(c.AlsoIn, l.e)
		}
	}
	if p.sum != "" {
		c.Digests = map[string]string{"sha256": p.sum}
	}
	return c
}

// countCopies adds a group's extra locations to the copy buckets.
func countCopies(c *Counts, g []*loc) {
	p := primaryLoc(g)
	for _, l := range g {
		switch {
		case l == p:
		case l.album:
			c.AlbumCopies++
		default:
			c.OtherCopies++
		}
	}
}

// buildItems turns byte groups into items. An edited group whose original is found becomes an
// "edited" component of the original's item; one without an original is an item of its own.
func buildItems(inv *Inventory, groups [][]*loc, byDir map[string]map[string]*loc, albumTitle map[string]string) {
	editedOf := map[int][]int{} // original group -> edited groups
	attached := map[int]bool{}
	for gi, g := range groups {
		if !isEditedGroup(g) {
			continue
		}
		for _, l := range g {
			o := findOriginal(byDir[l.dir], l.base)
			if o == nil || o.group == gi || isEditedGroup(groups[o.group]) {
				continue
			}
			editedOf[o.group] = append(editedOf[o.group], gi)
			attached[gi] = true
			break
		}
	}
	for gi, g := range groups {
		if attached[gi] {
			inv.Counts.EditedCopies++
			countCopies(&inv.Counts, g)
			continue
		}
		role := RolePrimary
		if isEditedGroup(g) {
			role = RoleEdited // its original is not in the export
		}
		it := Item{Kind: kindOf(primaryLoc(g).base), Components: []Component{component(role, g)}}
		p := primaryLoc(g)
		all := []*loc{p}
		for _, l := range g {
			if l != p {
				all = append(all, l)
			}
		}
		for _, ei := range editedOf[gi] {
			it.Components = append(it.Components, component(RoleEdited, groups[ei]))
			all = append(all, groups[ei]...)
		}
		describe(&it, all, albumTitle)
		countCopies(&inv.Counts, g)
		inv.Counts.Items++
		if it.Archived {
			inv.Counts.Archived++
		}
		if it.MetadataUncertain {
			inv.Counts.MetadataUncertain++
		}
		inv.Items = append(inv.Items, it)
	}
}

// describe fills an item's albums, sidecar, capture time and archived flag from all its
// locations. A sidecar paired without doubt is preferred over one from a same-name group.
func describe(it *Item, all []*loc, albumTitle map[string]string) {
	seen := map[string]bool{}
	var chosen *loc
	for _, l := range all {
		if l.album {
			t := albumTitle[l.dir]
			if t == "" {
				_, t = dirBase(l.dir)
			}
			if !seen[t] {
				seen[t] = true
				it.Albums = append(it.Albums, t)
			}
		}
		if l.archive {
			it.Archived = true
		}
		if l.sidecar != nil && (chosen == nil || (chosen.uncertain && !l.uncertain)) {
			chosen = l
		}
	}
	if chosen == nil {
		return
	}
	it.Sidecar = chosen.sidecar
	if chosen.uncertain {
		it.MetadataUncertain = true
		it.TakenAt = chosen.groupTime
		return
	}
	it.TakenAt = chosen.sidecar.PhotoTakenTime
	it.Archived = it.Archived || chosen.sidecar.Archived
}
