package receipt

import (
	"fmt"
	"slices"
)

// CheckHasItems is the check Derive adds to a finished run whose export holds no item: it
// fails, because nothing in an empty export proves anything arrived (docs/RECEIPT-CODES.md §2).
const CheckHasItems = "archive.has_items"

// Derive fills every derived field of r from its rows and checks: each item's status, level and
// review flag, the totals, the archive.has_items check of an empty export, and the verdict
// (docs/RECEIPT-SPEC.md §5.3, §7, §8). Producers call it once, after the rows are final and
// before Encode. It must not be called on a redacted receipt, whose rows no longer carry sizes
// and target references (Recheck handles those).
func Derive(r *Receipt) { derive(r, rulesCurrent) }

// rules selects the derivation rules of a schema minor version.
type rules int

const (
	rules10      rules = iota // 1.0: only the deciding component's level asks for review; no empty-export rule
	rulesCurrent              // 1.1 and later (1.2 only added a reason code)
)

func derive(r *Receipt, rs rules) {
	for i := range r.Items {
		it := &r.Items[i]
		it.Status, it.Level, it.Review = deriveItem(it, rs)
	}
	if rs >= rulesCurrent && r.Run.Completed && len(r.Items) == 0 && !hasCheck(r, CheckHasItems) {
		zero := int64(0)
		r.Checks = append(slices.Clip(r.Checks), Check{ID: CheckHasItems, Status: CheckFail, Observed: &zero})
	}
	r.Totals = deriveTotals(r.Items)
	r.Verdict = Verdict{Outcome: deriveOutcome(r, rs)}
}

func hasCheck(r *Receipt, id string) bool {
	return slices.ContainsFunc(r.Checks, func(c Check) bool { return c.ID == id })
}

// Recheck is for a receipt read from a file. It returns a copy whose item fields, totals and
// verdict are derived again from the rows (docs/RECEIPT-SPEC.md §7, §8), so what is shown never
// rests on what the file claims, and it refuses a receipt whose stored verdict its rows do not
// give, so a hand-edited or damaged receipt is never shown as a success. r is not modified.
//
// A receipt written under older rules (schema 1.0) whose verdict its rows give under those
// rules is accepted: the copy carries the verdict under the current rules, and rederived
// reports that it differs from the stored one. A shareable copy keeps its stored byte total,
// matched-asset count and review flags, which its rows no longer carry the evidence for.
func Recheck(r *Receipt) (out *Receipt, rederived bool, err error) {
	at := func(rs rules) *Receipt {
		c := *r
		c.Checks = slices.Clone(r.Checks)
		c.Items = slices.Clone(r.Items)
		derive(&c, rs)
		if c.Run.Redaction == RedactionShare {
			for i := range c.Items {
				c.Items[i].Review = c.Items[i].Review || r.Items[i].Review
			}
			c.Totals = deriveTotals(c.Items)
			c.Totals.Bytes, c.Totals.TargetAssetsMatched = r.Totals.Bytes, r.Totals.TargetAssetsMatched
			c.Verdict = Verdict{Outcome: deriveOutcome(&c, rs)}
		}
		return &c
	}
	cur := at(rulesCurrent)
	if cur.Verdict == r.Verdict {
		return cur, false, nil
	}
	if r.SchemaVersion == "1.0" && at(rules10).Verdict == r.Verdict {
		return cur, true, nil
	}
	return nil, false, fmt.Errorf("%w: the receipt says %q but its rows give %q", ErrInvalid, r.Verdict.Outcome, cur.Verdict.Outcome)
}

// decidingComponent returns the component that decides an item's level: the primary one, or the
// only component when there is no primary (an edited copy whose original is absent).
func decidingComponent(it *Item) (int, bool) {
	for i, c := range it.Components {
		if c.Role == RolePrimary {
			return i, true
		}
	}
	if len(it.Components) == 1 {
		return 0, true
	}
	return 0, false
}

func deriveItem(it *Item, rs rules) (Status, Level, bool) {
	d, ok := decidingComponent(it)
	if !ok {
		return StatusError, LevelNone, true
	}
	dc := it.Components[d]
	status, level := dc.Status, dc.Match.Level
	if status == StatusMatched {
		for i, c := range it.Components {
			if i != d && c.Status != StatusMatched {
				status = StatusPartial
				break
			}
		}
	}
	review := level == LevelProbable ||
		status == StatusPartial || status == StatusSkipped || status == StatusNotChecked
	for _, c := range it.Components {
		// Any probable component needs a person, not only the deciding one: an exact original
		// must not hide an edited copy that was only probably found (review A, F-5).
		if rs >= rulesCurrent && c.Match.Level == LevelProbable {
			review = true
		}
		if c.Status == StatusMatched && c.Match.Target != nil && c.Match.Target.State != StateActive {
			review = true
		}
	}
	return status, level, review
}

func deriveTotals(items []Item) Totals {
	var t Totals
	refs := make(map[string]struct{})
	t.Items = len(items)
	for _, it := range items {
		switch it.Status {
		case StatusMatched:
			t.ByStatus.Matched++
		case StatusPartial:
			t.ByStatus.Partial++
		case StatusLost:
			t.ByStatus.Lost++
		case StatusSkipped:
			t.ByStatus.Skipped++
		case StatusError:
			t.ByStatus.Error++
		case StatusNotChecked:
			t.ByStatus.NotChecked++
		}
		switch it.Level {
		case LevelExact:
			t.ByLevel.Exact++
		case LevelContent:
			t.ByLevel.Content++
		case LevelProbable:
			t.ByLevel.Probable++
		case LevelNone:
			t.ByLevel.None++
		}
		if it.Review {
			t.NeedsReview++
		}
		for _, c := range it.Components {
			t.Components++
			if c.SizeBytes != nil {
				t.Bytes += *c.SizeBytes
			}
			if c.Status == StatusMatched && c.Match.Target != nil {
				refs[c.Match.Target.Ref] = struct{}{}
			}
		}
	}
	t.TargetAssetsMatched = len(refs)
	return t
}

func deriveOutcome(r *Receipt, rs rules) Outcome {
	if !r.Run.Completed {
		return OutcomeIncomplete
	}
	warn := false
	for _, c := range r.Checks {
		switch c.Status {
		case CheckFail:
			return OutcomeItemsMissing
		case CheckWarn:
			warn = true
		}
	}
	// An export with no item proves nothing arrived; it is never a success (review A, F-8). The
	// archive.has_items check says so too; this holds even for a receipt without it.
	empty := rs >= rulesCurrent && r.Totals.Items == 0
	if empty || r.Totals.ByStatus.Lost > 0 || r.Totals.ByStatus.Error > 0 {
		return OutcomeItemsMissing
	}
	if r.Totals.NeedsReview > 0 || warn {
		return OutcomeReviewNeeded
	}
	return OutcomeAllAccountedFor
}
