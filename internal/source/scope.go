package source

import (
	"strings"
	"unicode/utf8"
)

// photosFolders are the names of the Google Photos folder inside "Takeout/". Only the English
// name is confirmed; when none of these is present, every product folder is read as photos.
var photosFolders = map[string]bool{"Google Photos": true, "Google Fotos": true, "Google Foto": true}

// photosScope reports which paths belong to Google Photos, and whether that could not be told.
//
// The product level is found relative to either supported root (A-26): "Takeout/<product>/…"
// when the export, or the folder holding "Takeout", was given; "<product>/…" when the unpacked
// "Takeout" folder itself was given (recognised by a top folder with a known Photos name).
// Under a recognised product level only the Photos folder counts and files directly at that
// level are never photos. When no known Photos name is present every product folder is read as
// photos, as before; if there are several of them the scope is unsure. A folder opened inside
// the Photos folder ("Photos from 2019/…") has no product level: everything in it counts.
func photosScope(es []Entry) (scope func(string) bool, unsure bool) {
	takeoutKnown, rootKnown, photosContent := false, false, false
	products := map[string]bool{}
	for _, e := range es {
		segs := strings.Split(e.Path, "/")
		if len(segs) >= 3 && segs[0] == "Takeout" {
			products[segs[1]] = true
			takeoutKnown = takeoutKnown || photosFolders[segs[1]]
		}
		if len(segs) >= 2 && photosFolders[segs[0]] {
			rootKnown = true
		}
		if len(segs) >= 2 && strings.HasPrefix(segs[0], "Photos from ") {
			photosContent = true
		}
	}
	// A year folder at the top means the Photos folder itself was given: a top folder that
	// happens to be called "Google Photos" is then an album, not the product level.
	rootKnown = rootKnown && !photosContent
	unsure = !takeoutKnown && len(products) > 1
	if rootKnown {
		// Media left out by the product level is a sign it was guessed wrong: say so.
		for _, e := range es {
			segs := strings.Split(e.Path, "/")
			if segs[0] != "Takeout" && !photosFolders[segs[0]] && kindOf(e.Path) != "other" {
				unsure = true
				break
			}
		}
	}
	return func(p string) bool {
		segs := strings.Split(p, "/")
		switch {
		case segs[0] == "Takeout":
			if len(segs) < 3 {
				return false
			}
			return !takeoutKnown || photosFolders[segs[1]]
		case rootKnown:
			return len(segs) >= 2 && photosFolders[segs[0]]
		}
		return true
	}, unsure
}

// sidecarShaped reports whether a JSON name that parses as a sidecar name looks like one: the
// supplemental-metadata forms, or a classic name whose media part has a photo or video extension
// or is long enough to have been cut short. "print-subscriptions.json" is not.
func sidecarShaped(sn SidecarName) bool {
	return sn.Form != FormClassic || kindOf(sn.Media) != "other" || utf8.RuneCountInString(sn.Media) >= minCutName
}
