package receipt

import (
	"errors"
	"fmt"
	"strings"
)

// maxProblems caps how many invariant violations Validate reports.
const maxProblems = 20

// Validate checks the invariants of docs/RECEIPT-SPEC.md §7 that a JSON Schema cannot express:
// that every derived field agrees with the rows. It does not check the schema; Encode does both.
func Validate(r *Receipt) error {
	var p problems
	if r.Format != Format {
		p.addf("format is %q, want %q", r.Format, Format)
	}
	if !strings.HasPrefix(r.SchemaVersion, "1.") {
		p.addf("schema_version %q is not a 1.x version", r.SchemaVersion)
	}
	for i := range r.Items {
		it := &r.Items[i]
		if it.ID != fmt.Sprintf("i%d", i+1) {
			p.addf("item %d: id %q, want i%d", i, it.ID, i+1)
		}
		if _, ok := decidingComponent(it); !ok {
			p.addf("item %s: no primary component among %d", it.ID, len(it.Components))
		}
		for j, c := range it.Components {
			if (c.Status == StatusMatched) != (c.Match.Level != LevelNone) {
				p.addf("item %s component %d: status %s with level %s", it.ID, j, c.Status, c.Match.Level)
			}
			if c.Status == StatusPartial {
				p.addf("item %s component %d: partial is an item status only", it.ID, j)
			}
		}
		s, l, rv := deriveItem(it, rulesCurrent)
		// A shareable copy no longer carries the target state that can ask for review, so it
		// keeps the full receipt's flag: review may be set where its rows alone would not set it.
		reviewOK := it.Review == rv || (r.Run.Redaction == RedactionShare && it.Review)
		if it.Status != s || it.Level != l || !reviewOK {
			p.addf("item %s: status/level/review %s/%s/%t, derived %s/%s/%t",
				it.ID, it.Status, it.Level, it.Review, s, l, rv)
		}
	}
	want := deriveTotals(r.Items)
	got := r.Totals
	if r.Run.Redaction == RedactionShare {
		// Sizes and target references are gone; keep the values the full receipt carried.
		want.Bytes, want.TargetAssetsMatched = got.Bytes, got.TargetAssetsMatched
	}
	if got != want {
		p.addf("totals %+v, derived %+v", got, want)
	}
	if o := deriveOutcome(r, rulesCurrent); r.Verdict.Outcome != o {
		p.addf("verdict %s, derived %s", r.Verdict.Outcome, o)
	}
	return p.err()
}

type problems struct {
	list    []string
	dropped int
}

func (p *problems) addf(format string, args ...any) {
	if len(p.list) >= maxProblems {
		p.dropped++
		return
	}
	p.list = append(p.list, fmt.Sprintf(format, args...))
}

func (p *problems) err() error {
	if len(p.list) == 0 {
		return nil
	}
	msg := strings.Join(p.list, "; ")
	if p.dropped > 0 {
		msg += fmt.Sprintf("; and %d more", p.dropped)
	}
	return fmt.Errorf("%w: %s", ErrInvalid, msg)
}

// ErrInvalid is returned, wrapped, for any receipt that breaks the schema or an invariant.
var ErrInvalid = errors.New("receipt: invalid")
