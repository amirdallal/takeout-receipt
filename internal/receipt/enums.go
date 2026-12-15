package receipt

// Values of the enums that are frozen within a major version (docs/RECEIPT-SPEC.md §10).

// Status is the status of an item or a component. StatusPartial applies to items only.
type Status string

// Item and component statuses.
const (
	StatusMatched    Status = "matched"
	StatusPartial    Status = "partial"
	StatusLost       Status = "lost"
	StatusSkipped    Status = "skipped"
	StatusError      Status = "error"
	StatusNotChecked Status = "not_checked"
)

// Level is a match level, strongest first.
type Level string

// Match levels.
const (
	LevelExact    Level = "exact"
	LevelContent  Level = "content"
	LevelProbable Level = "probable"
	LevelNone     Level = "none"
)

// Outcome is the verdict of a receipt.
type Outcome string

// Verdict outcomes, in the order they are derived.
const (
	OutcomeIncomplete      Outcome = "incomplete"
	OutcomeItemsMissing    Outcome = "items_missing"
	OutcomeReviewNeeded    Outcome = "review_needed"
	OutcomeAllAccountedFor Outcome = "all_accounted_for"
)

// Redaction says whether the receipt is the full one or a shareable copy.
type Redaction string

// Redaction modes.
const (
	RedactionNone  Redaction = "none"
	RedactionShare Redaction = "share"
)

// CheckStatus is the status of a check.
type CheckStatus string

// Check statuses.
const (
	CheckPass   CheckStatus = "pass"
	CheckWarn   CheckStatus = "warn"
	CheckFail   CheckStatus = "fail"
	CheckNotRun CheckStatus = "not_run"
)

// PartStatus is the status of one zip part.
type PartStatus string

// Part statuses.
const (
	PartRead       PartStatus = "read"
	PartUnreadable PartStatus = "unreadable"
)

// SourceKind is the kind of Takeout input.
type SourceKind string

// Source kinds.
const (
	SourceZips   SourceKind = "takeout_zips"
	SourceFolder SourceKind = "takeout_folder"
)

// AssetState is the state of a matched target asset.
type AssetState string

// Target asset states.
const (
	StateActive   AssetState = "active"
	StateTrashed  AssetState = "trashed"
	StateArchived AssetState = "archived"
	StateOffline  AssetState = "offline"
)

// Origin says who produced a digest used as evidence.
type Origin string

// Evidence origins.
const (
	OriginComputed Origin = "computed"
	OriginReported Origin = "reported"
)

// Component roles. Additive within a major version.
const (
	RolePrimary = "primary"
	RoleMotion  = "motion"
	RoleEdited  = "edited"
)
