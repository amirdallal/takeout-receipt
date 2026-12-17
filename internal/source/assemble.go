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
//	MediaFiles = Items + AlbumCopies + OtherCopies + EditedCopies + MotionFiles
type Counts struct {
	Entries      int // every entry assembled
	MediaFiles   int // entries that are not JSON, HTML or outside Google Photos
	AlbumCopies  int // extra byte-identical copies inside album folders
	OtherCopies  int // extra byte-identical copies outside album folders
	EditedCopies int // edited copies attached to their original
	MotionFiles  int // Live Photo videos attached to their still (one per live_photo item)
	// AmbiguousLive counts stills and videos left unpaired because a stem had more than one
	// possible partner ("IMG_1.HEIC" with both "IMG_1.MOV" and "IMG_1.MP4"): one per distinct
	// set of files left unpaired.
	AmbiguousLive int
	Items         int // the counting unit
	Archived      int // items that are archived (counted within Items)
	Sidecars      int // JSON sidecars, paired or not
	Orphans       int // sidecars that describe no file in the export (counted within Sidecars)
	AlbumMetadata int // album descriptions ("metadata.json")
	OtherFiles    int // HTML, other JSON, files outside Google Photos: not items
	Unreadable    int // JSON entries that could not be read
	// MetadataUncertain counts items whose sidecar cannot be trusted (D-027), within Items.
	MetadataUncertain int
	// SidecarConflicts counts the items, within MetadataUncertain, made uncertain because two
	// different sidecars name the same file (A-22) rather than by a same-name group.
	SidecarConflicts int
	// BadMetadata counts JSON entries that could not be read, sidecar-shaped JSON that does not
	// parse, and sidecars holding a date the receipt cannot write (A-14, A-27). It overlaps
	// Unreadable and the other buckets: it is a warning count, not a bucket.
	BadMetadata int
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
	// ScopeUnsure is true when the export holds several product folders and none has a known
	// Google Photos name, so every one of them was read as photos (A-26).
	ScopeUnsure bool
}

// Options tunes Assemble.
type Options struct {
	// Digest returns the hex SHA-256 of an entry's bytes. Assemble calls it only for media files
	// that share a size (and zip CRC-32) with another one, to collapse byte-identical copies. The
	// engine passes its cached hasher; nil reads and hashes the entry.
	Digest func(ctx context.Context, e Entry) (string, error)
}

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
	scope, unsure := photosScope(es)
	inv.ScopeUnsure = unsure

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
				// Unreadable or too large: whatever it described is unknown (A-14).
				inv.Counts.Unreadable++
				inv.Counts.BadMetadata++
				inv.Errors = append(inv.Errors, asEntryError(e, err))
				continue
			}
			kind, sc, title := parseJSON(b)
			sn, named := ParseSidecarName(base)
			switch {
			case kind == jsonSidecar && named:
				inv.Counts.Sidecars++
				if sc.BadDate {
					inv.Counts.BadMetadata++
				}
				sidecars = append(sidecars, &sidecarFile{e: e, dir: dir, name: sn, sc: sc})
			case kind == jsonBroken && named && sidecarShaped(sn):
				// Named like a sidecar but does not parse: counted, never dropped silently (A-14).
				inv.Counts.OtherFiles++
				inv.Counts.BadMetadata++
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
	if errors.Is(err, errTooLarge) {
		return &EntryError{Path: e.Path, Reason: ReasonTooLarge, Err: err}
	}
	return &EntryError{Path: e.Path, Reason: ReasonUnreadable, Err: err}
}

func digestEntry(ctx context.Context, e Entry) (string, error) {
	rc, err := e.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, ctxReader{ctx, rc}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ctxReader stops a copy at the next read once ctx is done, so a long entry does not hold a
// cancelled run (A-19).
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
