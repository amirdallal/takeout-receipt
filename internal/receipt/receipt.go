// Package receipt is the wire contract of Takeout Receipt: the Go form of
// schema/receipt.v1.json, plus encoding, decoding, validation, derivation of totals and verdict,
// and redaction.
//
// The normative description is docs/RECEIPT-SPEC.md. This package imports nothing else from the
// module except the embedded schema, so renderers and future front ends can depend on it alone.
package receipt

import "time"

// Format is the value of the top-level "format" key.
const Format = "takeout-receipt"

// SchemaVersion is the MAJOR.MINOR schema version this package writes. 1.1 gave shareable
// copies their own shape (no run times, platform, commit or sizes; docs/RECEIPT-SPEC.md §9);
// 1.2 added the reason code source_too_large (docs/RECEIPT-SPEC.md §10).
const SchemaVersion = "1.2"

// Receipt is one complete receipt. Items is declared last so it is encoded as the last key,
// which lets readers stream rows.
type Receipt struct {
	Format        string  `json:"format"`
	SchemaVersion string  `json:"schema_version"`
	Run           Run     `json:"run"`
	Source        Source  `json:"source"`
	Target        Target  `json:"target"`
	Checks        []Check `json:"checks"`
	Totals        Totals  `json:"totals"`
	Verdict       Verdict `json:"verdict"`
	Items         []Item  `json:"items"`
}

// Run describes who produced the receipt, when, and with which options.
type Run struct {
	ID         string    `json:"id"`
	Tool       Tool      `json:"tool"`
	Platform   Platform  `json:"platform,omitzero"`    // absent in a shareable copy
	StartedAt  time.Time `json:"started_at,omitzero"`  // absent in a shareable copy
	FinishedAt time.Time `json:"finished_at,omitzero"` // absent in a shareable copy
	Completed  bool      `json:"completed"`
	Redaction  Redaction `json:"redaction"`
	Options    Options   `json:"options"`
}

// Tool identifies the program that wrote the receipt.
type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Platform is the operating system and architecture of the machine that ran the check.
type Platform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// Options are the run settings that change results.
type Options struct {
	Levels                       []Level         `json:"levels"`
	ProbableTimeToleranceSeconds int             `json:"probable_time_tolerance_seconds"`
	ImporterProfile              ImporterProfile `json:"importer_profile"`
	RulesVersion                 string          `json:"rules_version"`
}

// ImporterProfile names the importer rules that decided which files count as skipped.
type ImporterProfile struct {
	Name         string `json:"name"`
	RulesVersion string `json:"rules_version"`
}

// Source holds facts about the Takeout export. It never holds an absolute path.
type Source struct {
	Kind          SourceKind `json:"kind"`
	Name          string     `json:"name,omitempty"`
	ExportStamp   string     `json:"export_stamp,omitempty"`
	PartsCount    int        `json:"parts_count"`
	Parts         []Part     `json:"parts"`
	EntriesTotal  int        `json:"entries_total"`
	SidecarsTotal int        `json:"sidecars_total"`
	// OtherSeriesParts names the zip parts of another series found beside the part given and
	// not read (check archive.other_series). Full receipts only: a shareable copy drops it.
	OtherSeriesParts []string `json:"other_series_parts,omitempty"`
}

// Part is one numbered zip part of the export.
type Part struct {
	Number    int        `json:"number"`
	Name      string     `json:"name,omitempty"`
	SizeBytes int64      `json:"size_bytes"`
	Status    PartStatus `json:"status"`
}

// Target holds facts about where the photos went. It never holds a credential.
type Target struct {
	Kind          string   `json:"kind"`
	Name          string   `json:"name,omitempty"`
	ServerVersion string   `json:"server_version,omitempty"`
	Capabilities  []string `json:"capabilities"`
	AssetsTotal   int      `json:"assets_total"`
}

// Check is one archive or run check. ID values are listed in docs/RECEIPT-CODES.md §2.
type Check struct {
	ID       string      `json:"id"`
	Status   CheckStatus `json:"status"`
	Observed *int64      `json:"observed,omitempty"`
	Expected *int64      `json:"expected,omitempty"`
	Detail   string      `json:"detail,omitempty"`
}

// Totals repeats what the rows say; Validate checks that they agree.
type Totals struct {
	Items               int          `json:"items"`
	Components          int          `json:"components"`
	Bytes               int64        `json:"bytes"`
	ByStatus            StatusCounts `json:"by_status"`
	ByLevel             LevelCounts  `json:"by_level"`
	NeedsReview         int          `json:"needs_review"`
	TargetAssetsMatched int          `json:"target_assets_matched"`
}

// StatusCounts counts items by status.
type StatusCounts struct {
	Matched    int `json:"matched"`
	Partial    int `json:"partial"`
	Lost       int `json:"lost"`
	Skipped    int `json:"skipped"`
	Error      int `json:"error"`
	NotChecked int `json:"not_checked"`
}

// LevelCounts counts items by match level.
type LevelCounts struct {
	Exact    int `json:"exact"`
	Content  int `json:"content"`
	Probable int `json:"probable"`
	None     int `json:"none"`
}

// Verdict is the one outcome a reader sees first.
type Verdict struct {
	Outcome Outcome `json:"outcome"`
}

// Item is one counting unit: what a person would call one photo or one video.
type Item struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"`
	Status     Status      `json:"status"`
	Level      Level       `json:"level"`
	Review     bool        `json:"review"`
	TakenAt    *time.Time  `json:"taken_at,omitempty"`
	Albums     []string    `json:"albums,omitempty"`
	Components []Component `json:"components"`
}

// Component is one file of an item: the primary file, a motion video, or an edited copy.
type Component struct {
	Role      string       `json:"role"`
	Status    Status       `json:"status"`
	Ext       string       `json:"ext"`
	SizeBytes *int64       `json:"size_bytes,omitempty"`
	Part      string       `json:"part,omitempty"`
	Path      string       `json:"path,omitempty"`
	AlsoIn    []Location   `json:"also_in,omitempty"`
	Digests   *Digests     `json:"digests,omitempty"`
	Content   *ContentHash `json:"content,omitempty"`
	Match     Match        `json:"match"`
}

// Location is a further place in the export holding the same bytes.
type Location struct {
	Part string `json:"part,omitempty"`
	Path string `json:"path"`
}

// Digests are whole-file digests, lowercase hex.
type Digests struct {
	SHA256 string `json:"sha256,omitempty"`
	SHA1   string `json:"sha1,omitempty"`
}

// ContentHash is a hash of the media payload only, metadata excluded.
type ContentHash struct {
	Algo    string `json:"algo"`
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	Sum     string `json:"sum"`
}

// Match is the result of looking a component up in the target.
type Match struct {
	Level    Level      `json:"level"`
	Reason   string     `json:"reason"`
	Evidence *Evidence  `json:"evidence,omitempty"`
	Target   *TargetRef `json:"target,omitempty"`
}

// Evidence says which digest proved a match and who computed it.
type Evidence struct {
	Algo   string `json:"algo"`
	Origin Origin `json:"origin"`
}

// TargetRef points at the matched target asset.
type TargetRef struct {
	Ref   string     `json:"ref"`
	Path  string     `json:"path,omitempty"`
	State AssetState `json:"state"`
}
