// Package match decides, for every component of every item, whether the target holds it and how
// sure that is.
//
// The rules a Matcher must follow are in docs/RECEIPT-SPEC.md §5.2: levels are tried strongest
// first (exact, content, probable), only with evidence the target's capabilities allow, and a
// probable match claims a target asset at most once. Default is the matcher every run uses.
package match

import (
	"context"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

// Level is a match level. Values match the receipt's match.level.
type Level string

// Match levels, strongest first.
const (
	Exact    Level = "exact"
	Content  Level = "content"
	Probable Level = "probable"
	None     Level = "none"
)

// Reason codes a Matcher reports (docs/RECEIPT-CODES.md §1).
const (
	ReasonSameBytes         = "same_bytes"
	ReasonSameMedia         = "same_media_metadata_differs"
	ReasonSameNameSizeTime  = "same_name_size_and_time"
	ReasonNotFound          = "not_found"
	ReasonAlreadyClaimed    = "target_asset_already_claimed"
	ReasonLookupFailed      = "target_lookup_failed"
	ReasonLevelNotAvailable = "level_not_available"
)

// Fingerprint is what the engine computed from a target asset's bytes.
type Fingerprint struct {
	SHA256  string
	Content *source.ContentSum // nil when the format is not supported
}

// Input is everything a Matcher needs. Source components carry their fingerprints already.
type Input struct {
	Items        []source.Item
	Assets       []target.Asset
	Capabilities []target.Capability
	Levels       []Level // enabled levels, strongest first
	// ProbableTolerance is the capture-time tolerance for Probable, in seconds.
	ProbableTolerance int
	// Fingerprint reads a target asset's bytes once and returns its SHA-256 and content hash,
	// memoised. Nil when the target cannot stream bytes. A Matcher calls it only for candidates.
	Fingerprint func(ctx context.Context, a target.Asset) (Fingerprint, error)
	// ContentScan, when set, widens the content level's candidates: every asset still unmatched
	// after the exact level for which it returns true is read, whatever its name. Nil keeps the
	// name-stem candidates only (a remote target must not be downloaded whole).
	ContentScan func(a target.Asset) bool
	// CaptureTimes returns the two capture times Probable compares, read the same way on both
	// sides; ok is false when either is unknown. Nil when capture times cannot be had.
	CaptureTimes func(ctx context.Context, it *source.Item, c *source.Component, a target.Asset) (src, dst time.Time, ok bool)
}

// Evidence says which digest proved a match and whether the target reported it.
type Evidence struct {
	Algo     string // "sha256", "content/sha256/v1"
	Reported bool   // true when the target reported the digest, false when we computed it
}

// Result is the outcome for one component. Status (lost versus skipped) is decided after
// matching, by the importer profile; a Matcher only reports levels and reasons.
type Result struct {
	Level    Level
	Reason   string    // a code from docs/RECEIPT-CODES.md §1
	Evidence *Evidence // nil for Probable and None
	Asset    *target.Asset
}

// Matcher matches every component. Results[i][j] belongs to Items[i].Components[j].
type Matcher interface {
	Match(ctx context.Context, in Input) (Results [][]Result, err error)
}
