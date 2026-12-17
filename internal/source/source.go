// Package source reads a Google Takeout export: a set of numbered zip parts, or the folder they
// were unpacked into. It never writes, never extracts to disk, and never turns an entry name into
// a filesystem path.
//
// A Source streams Entries (every file in the export). Assemble groups entries into Items, the
// counting unit of docs/RECEIPT-SPEC.md §4, and counts the typed-count buckets.
//
// The layout rules follow one real export (docs/research/tkr-01b-real-export.md); rules that
// export could not confirm (classic and cut-short sidecar names) are fallbacks.
package source

import (
	"context"
	"errors"
	"io"
	"iter"
	"sync/atomic"
	"time"
)

// Kind is the kind of Takeout input. Values match the receipt's source.kind.
type Kind string

// Source kinds.
const (
	KindZips   Kind = "takeout_zips"
	KindFolder Kind = "takeout_folder"
)

// Description holds facts about the export, never an absolute path.
type Description struct {
	Kind        Kind
	Name        string // export base name, e.g. "takeout-20261201T101500Z", or the folder base name
	ExportStamp string // "20261201T101500Z" when the part names carry one
	// OtherSeriesParts names the zip parts beside the one given that carry the same prefix and
	// stamp but another series number ("…Z-2-001.zip" next to "…Z-1-001.zip"). They are never
	// read: the same archive path can be a different file in each series, so merging them would
	// be a guess (B-1). Any name here fails the archive check.
	OtherSeriesParts []string
}

// Part is one numbered zip part found next to the others.
type Part struct {
	Number   int
	Name     string // base name, e.g. "takeout-20261201T101500Z-003.zip"
	Size     int64
	Readable bool
}

// Source is an opened Takeout export.
type Source interface {
	// Describe returns facts about the export.
	Describe() Description
	// Parts returns the zip parts found, in number order; empty for a folder.
	Parts() []Part
	// Entries streams every entry of the export. Within one part, entries come in on-disk order
	// so a spinning disk reads forward. A per-entry failure is yielded as an *EntryError and the
	// stream continues; only cancellation or a failure of the whole source ends it.
	Entries(ctx context.Context) iter.Seq2[Entry, error]
	// Close releases open files.
	Close() error
}

// Entry is one file in the export.
type Entry struct {
	Part    string // zip part base name; empty for a folder source
	Path    string // archive-relative, "/"-separated, exactly as stored
	Size    int64
	ModTime time.Time
	CRC32   uint32 // from the zip directory; 0 for a folder source
	open    func() (io.ReadCloser, error)
	id      uint64
}

// entryIDs numbers the entries NewEntry builds.
var entryIDs atomic.Uint64

// NewEntry builds an Entry whose bytes are read by open. Used by Source implementations.
func NewEntry(part, path string, size int64, mod time.Time, crc uint32, open func() (io.ReadCloser, error)) Entry {
	return Entry{Part: part, Path: path, Size: size, ModTime: mod, CRC32: crc, open: open, id: entryIDs.Add(1)}
}

// ID tells entries apart: every Entry NewEntry builds has its own, and copies keep it, so two
// zip members stored under one name are two IDs. It is 0 for an Entry built any other way (one
// that only names a file that could not be read). IDs hold within one process only.
func (e Entry) ID() uint64 { return e.id }

// Open streams the entry's bytes. Implementations bound the stream to Size (a zip-bomb guard).
func (e Entry) Open() (io.ReadCloser, error) {
	if e.open == nil {
		return nil, &EntryError{Path: e.Path, Reason: ReasonUnreadable, Err: errors.New("no opener")}
	}
	return e.open()
}

// Role is a component's role within an item.
type Role string

// Component roles.
const (
	RolePrimary Role = "primary"
	RoleMotion  Role = "motion"
	RoleEdited  Role = "edited"
)

// Item is one counting unit (docs/RECEIPT-SPEC.md §4).
type Item struct {
	Kind       string    // "photo", "video", "live_photo", "other"
	TakenAt    time.Time // from the sidecar; zero when unknown or when the sidecars disagree
	Albums     []string
	Components []Component
	// Archived is true when a copy is in the Archive folder, or a trusted sidecar says so.
	Archived bool
	// Sidecar is the metadata paired with the primary component, nil when there is none.
	Sidecar *Sidecar
	// MetadataUncertain is true when the item belongs to a same-name group ("IMG.jpg",
	// "IMG(1).jpg") whose sidecars differ: the name rule is known to swap such sidecars, so
	// which sidecar describes this item cannot be told (docs/DECISIONS.md D-027). Presence is
	// unaffected: it is decided by content, never by the sidecar.
	MetadataUncertain bool
}

// Component is one file of an item, with the fingerprints the engine computed for it.
type Component struct {
	Role    Role
	Entry   Entry
	AlsoIn  []Entry           // further locations with the same bytes
	Digests map[string]string // algorithm ("sha256", "sha1") to lowercase hex
	Content *ContentSum       // nil when fingerprint.Content does not support the format
}

// ContentSum is a media-payload hash as produced by fingerprint.Content.
type ContentSum struct {
	Algo    string
	Kind    string
	Version int
	Sum     string
}

// Reason codes carried by EntryError; they become receipt reason codes.
const (
	ReasonUnreadable = "source_unreadable"
	ReasonCorrupt    = "source_corrupt"
	// ReasonTooLarge is an entry not read because of its size: a zip entry whose declared size
	// does not fit an int64 or passes the expansion ceiling, or a JSON file over 1 MiB.
	ReasonTooLarge = "source_too_large"
)

// EntryError is a failure to read one entry. It becomes a receipt row, never a crash.
type EntryError struct {
	Path   string // archive-relative
	Reason string // ReasonUnreadable, ReasonCorrupt or ReasonTooLarge
	Err    error
}

func (e *EntryError) Error() string { return "source: " + e.Path + ": " + e.Err.Error() }
func (e *EntryError) Unwrap() error { return e.Err }
