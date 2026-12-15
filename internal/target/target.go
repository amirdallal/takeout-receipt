// Package target defines where photos were moved to: the Target interface, the input spec a
// front end builds its form or flags from, capability tokens, and the registry. Each target is a
// sub-package that registers a Factory; target/folder is the only one (docs/DECISIONS.md D-023).
//
// Targets are read-only. A target never decides whether a missing file was skipped; that is an
// importer.Profile (docs/ARCHITECTURE.md, "Adding a target").
package target

import (
	"context"
	"errors"
	"io"
	"iter"
	"time"
)

// Capability is a token from docs/RECEIPT-CODES.md §3. The set is open: new targets may
// declare new tokens.
type Capability string

// Capability tokens defined in v1.
const (
	CapDigestSHA256 Capability = "digest:sha256"
	CapDigestSHA1   Capability = "digest:sha1"
	CapBytes        Capability = "bytes"
	CapCaptureTime  Capability = "capture_time"
	CapName         Capability = "name"
	CapState        Capability = "state"
)

// State is a target asset's state. Values match the receipt's match.target.state.
type State string

// Asset states.
const (
	StateActive   State = "active"
	StateTrashed  State = "trashed"
	StateArchived State = "archived"
	StateOffline  State = "offline"
)

// Description holds facts about an opened target. Name never holds a credential.
type Description struct {
	Kind          string
	Name          string // folder base name or server host name
	ServerVersion string
	Capabilities  []Capability
}

// Asset is one file in the target.
type Asset struct {
	Ref        string // the target's own identifier
	Path       string // target-relative path, when the target has one
	Name       string // original file name, when known
	Size       int64
	CapturedAt time.Time
	State      State
	Digests    map[string]string // digests the target reported, algorithm to lowercase hex
}

// Target is an opened target.
type Target interface {
	// Describe returns facts and capabilities.
	Describe() Description
	// Assets streams every asset. A per-asset failure is yielded as an error and the stream
	// continues; a failure of the whole listing ends it.
	Assets(ctx context.Context) iter.Seq2[Asset, error]
	// Open streams an asset's original bytes. Only valid when Describe declares CapBytes.
	Open(ctx context.Context, ref string) (io.ReadCloser, error)
	// Close releases connections.
	Close() error
}

// FieldKind is the kind of input a target needs.
type FieldKind string

// Field kinds.
const (
	FieldPath FieldKind = "path"
	FieldURL  FieldKind = "url"
	FieldText FieldKind = "text"
)

// Field describes one input a target needs. Front ends build flags or forms from it.
type Field struct {
	Name      string // flag-style name, e.g. "url", "path"
	LabelCode string // message-catalogue key for the label
	Kind      FieldKind
	Required  bool
	Secret    bool // collected without echo and never logged; no v1 target has such a field
}

// Values are the inputs a front end collected for a target.
type Values struct {
	Plain map[string]string
}

// Factory opens a target of one kind.
type Factory interface {
	Kind() string
	Spec() []Field
	Open(ctx context.Context, v Values) (Target, error)
}

// AccessError means the target as a whole could not be used: unreachable, the key refused, or a
// key with write permissions refused by policy. Reason is a receipt-safe code; Err is for the
// person running the tool and may hold details that must not go into a receipt.
type AccessError struct {
	Reason string
	Err    error
}

func (e *AccessError) Error() string { return "target: " + e.Reason + ": " + e.Err.Error() }
func (e *AccessError) Unwrap() error { return e.Err }

// ErrUnknownKind is returned by Lookup callers when no factory is registered for a kind.
var ErrUnknownKind = errors.New("target: unknown kind")
