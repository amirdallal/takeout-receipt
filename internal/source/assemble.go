package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
)

// Counts are the typed-count buckets: how the files of an export add up to its items, so a
// person can reconcile the number they read off Google Photos (docs/research/tkr-01b-real-export.md).
//
// Two identities always hold:
//
//	Entries    = MediaFiles + Sidecars + AlbumMetadata + OtherFiles + Unreadable
//	MediaFiles = Items + AlbumCopies + OtherCopies + EditedCopies
type Counts struct {
	Entries       int // every entry assembled
	MediaFiles    int // entries that are not JSON, HTML or outside Google Photos
	AlbumCopies   int // extra byte-identical copies inside album folders
	OtherCopies   int // extra byte-identical copies outside album folders
	EditedCopies  int // edited copies attached to their original
	Items         int // the counting unit
	Archived      int // items that are archived (counted within Items)
	Sidecars      int // JSON sidecars, paired or not
	Orphans       int // sidecars that describe no file in the export (counted within Sidecars)
	AlbumMetadata int // album descriptions ("metadata.json")
	OtherFiles    int // HTML, other JSON, files outside Google Photos: not items
	Unreadable    int // JSON entries that could not be read
	// MetadataUncertain counts items whose sidecar cannot be trusted (D-027), within Items.
	MetadataUncertain int
}

// Unexplained is the number the user typed minus the items found: 0 when the export accounts
// for every item the person counted. It is not Google's count (docs/RECEIPT-SPEC.md §1).
func (c Counts) Unexplained(typed int) int { return typed - c.Items }

// Inventory is the result of Assemble.
type Inventory struct {
	Items   []Item
	Orphans []Entry // sidecars with no media, in path order
	Albums  []Album
	// Errors lists entries that could not be read while assembling. A media file that could not
	// be read is still an item of its own (never merged with another), so it is reported, not lost.
	Errors []*EntryError
	Counts Counts
}

// Options tunes Assemble.
type Options struct {
	// Digest returns the hex SHA-256 of an entry's bytes. Assemble calls it only for media files
	// that share a size (and zip CRC-32) with another one, to collapse byte-identical copies. The
	// engine passes its cached hasher; nil reads and hashes the entry.
	Digest func(ctx context.Context, e Entry) (string, error)
}

// photosFolders are the names of the Google Photos folder inside "Takeout/". Only the English
// name is confirmed; when none of these is present, every product folder is read as photos.
var photosFolders = map[string]bool{"Google Photos": true, "Google Fotos": true, "Google Foto": true}

// Assemble groups the entries of an export into items (docs/RECEIPT-SPEC.md §4): byte-identical
// copies (album copies) collapse into one item, an edited copy becomes a component of its
// original, sidecars attach to the media they describe, and the typed-count buckets are counted.
// It reads only JSON entries and, for possible duplicates, the bytes Options.Digest hashes.
func Assemble(ctx context.Context, entries []Entry, opt Options) (*Inventory, error) {
	if opt.Digest == nil {
		opt.Digest = digestEntry
	}
	es := append([]Entry(nil), entries...)
	sort.SliceStable(es, func(i, j int) bool {
		if es[i].Path != es[j].Path {
			return es[i].Path < es[j].Path
		}
		return es[i].Part < es[j].Part
	})
	inv := &Inventory{}
	inv.Counts.Entries = len(es)
	scope := photosScope(es)

	var media []*loc
	var sidecars []*sidecarFile
	albumTitle := map[string]string{}
	for _, e := range es {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir, base := dirBase(e.Path)
		lower := strings.ToLower(base)
		switch {
		case !scope(e.Path) || strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm"):
			inv.Counts.OtherFiles++
		case strings.HasSuffix(lower, ".json"):
			b, err := readJSON(e)
			if err != nil {
				inv.Counts.Unreadable++
				inv.Errors = append(inv.Errors, asEntryError(e, err))
				continue
			}
			kind, sc, title := parseJSON(b)
			sn, named := ParseSidecarName(base)
			switch {
			case kind == jsonSidecar && named:
				inv.Counts.Sidecars++
				sidecars = append(sidecars, &sidecarFile{e: e, dir: dir, name: sn, sc: sc})
			case kind == jsonAlbum:
				inv.Counts.AlbumMetadata++
				inv.Albums = append(inv.Albums, Album{Entry: e, Dir: dir, Title: title})
				if _, seen := albumTitle[dir]; !seen {
					albumTitle[dir] = title
				}
			default:
				inv.Counts.OtherFiles++
			}
		default:
			media = append(media, &loc{e: e, dir: dir, base: base})
		}
	}
	inv.Counts.MediaFiles = len(media)

	byDir := map[string]map[string]*loc{}
	for _, l := range media {
		_, l.album = albumTitle[l.dir]
		l.archive = !l.album && path.Base(l.dir) == "Archive"
		if byDir[l.dir] == nil {
			byDir[l.dir] = map[string]*loc{}
		}
		if byDir[l.dir][l.base] == nil {
			byDir[l.dir][l.base] = l
		}
	}
	for _, o := range pairSidecars(byDir, sidecars) {
		inv.Orphans = append(inv.Orphans, o.e)
	}
	inv.Counts.Orphans = len(inv.Orphans)
	flagSameNameGroups(byDir)

	groups, err := byteGroups(ctx, media, opt.Digest, inv)
	if err != nil {
		return nil, err
	}
	buildItems(inv, groups, byDir, albumTitle)
	return inv, nil
}

// byteGroups collapses byte-identical media files. Only files that share a size and a zip CRC-32
// (folder sources have none) with another file are hashed.
func byteGroups(ctx context.Context, media []*loc, digest func(context.Context, Entry) (string, error), inv *Inventory) ([][]*loc, error) {
	type key struct {
		size int64
		crc  uint32
	}
	cand := map[key][]*loc{}
	for _, l := range media {
		k := key{l.e.Size, l.e.CRC32}
		cand[k] = append(cand[k], l)
	}
	for _, ls := range cand {
		if len(ls) < 2 {
			continue
		}
		for _, l := range ls {
			sum, err := digest(ctx, l.e)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if err != nil {
				inv.Errors = append(inv.Errors, asEntryError(l.e, err))
				continue
			}
			l.sum = sum
		}
	}
	var groups [][]*loc
	bySum := map[string]int{}
	for _, l := range media {
		if l.sum != "" {
			if g, ok := bySum[l.sum]; ok {
				l.group = g
				groups[g] = append(groups[g], l)
				continue
			}
			bySum[l.sum] = len(groups)
		}
		l.group = len(groups)
		groups = append(groups, []*loc{l})
	}
	return groups, nil
}

func asEntryError(e Entry, err error) *EntryError {
	var ee *EntryError
	if errors.As(err, &ee) {
		return ee
	}
	return &EntryError{Path: e.Path, Reason: ReasonUnreadable, Err: err}
}

func digestEntry(_ context.Context, e Entry) (string, error) {
	rc, err := e.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// photosScope reports which paths belong to Google Photos: under "Takeout/<photos folder>/" when
// such a folder exists, else anything below "Takeout/<product>/" or outside a "Takeout/" root
// (a folder source opened inside the export). Files directly in "Takeout/" are never photos.
func photosScope(es []Entry) func(string) bool {
	known := false
	for _, e := range es {
		if p, ok := product(e.Path); ok && photosFolders[p] {
			known = true
			break
		}
	}
	return func(p string) bool {
		segs := strings.Split(p, "/")
		if segs[0] != "Takeout" {
			return true
		}
		if len(segs) < 3 {
			return false
		}
		return !known || photosFolders[segs[1]]
	}
}

func product(p string) (string, bool) {
	segs := strings.Split(p, "/")
	if len(segs) < 3 || segs[0] != "Takeout" {
		return "", false
	}
	return segs[1], true
}
