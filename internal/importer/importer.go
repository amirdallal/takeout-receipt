// Package importer decides which missing files were intentionally skipped rather than lost.
//
// The same target can be filled by different importers with different rules, so "skipped" is a
// property of the importer the user names, not of the target. Every rule in a Profile is taken
// from the importer's public documentation and cites it; no rule is derived from an importer's
// source code (docs/DECISIONS.md D-004).
package importer

import "github.com/amirdallal/takeout-receipt/internal/source"

// Reason codes a Profile may return (docs/RECEIPT-CODES.md §1).
const (
	ReasonUnsupportedType = "importer_unsupported_type"
	ReasonSizeLimit       = "importer_size_limit"
)

// Profile is one importer's documented rules.
type Profile interface {
	// Name is the profile's registered name, written into the receipt.
	Name() string
	// RulesVersion changes whenever a rule changes, so old receipts say which rules they used.
	RulesVersion() string
	// Refuses reports whether the importer would not have imported c, and why.
	Refuses(c source.Component) (reason string, refused bool)
}

// Lookup returns the profile registered under name; "" means Unknown. Unknown is the only
// profile in v1: a profile needs rules taken from an importer's public documentation.
func Lookup(name string) (Profile, bool) {
	switch name {
	case "", Unknown{}.Name():
		return Unknown{}, true
	}
	return nil, false
}

// Unknown is the default profile. It refuses nothing, so without a named importer no file is
// ever reported as skipped: a missing file is reported as lost.
type Unknown struct{}

// Name implements Profile.
func (Unknown) Name() string { return "unknown" }

// RulesVersion implements Profile.
func (Unknown) RulesVersion() string { return "0" }

// Refuses implements Profile.
func (Unknown) Refuses(source.Component) (string, bool) { return "", false }
