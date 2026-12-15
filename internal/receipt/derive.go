package receipt

import "fmt"

// Derive fills every derived field of r from its rows and checks: each item's status, level and
// review flag, the totals, and the verdict (docs/RECEIPT-SPEC.md §5.3, §7, §8). Producers call it
// once, after the rows are final and before Encode. It must not be called on a redacted receipt,
// whose rows no longer carry sizes and target references.
func Derive(r *Receipt) {
	for i := range r.Items {
		it := &r.Items[i]
		it.Status, it.Level, it.Review = deriveItem(it)
	}
	r.Totals = deriveTotals(r.Items)
	r.Verdict = Verdict{Outcome: deriveOutcome(r)}
}

// Recheck is for a receipt read from a file: it returns a copy whose item fields, totals and
// verdict are derived again from the rows (docs/RECEIPT-SPEC.md §7, §8), and refuses the receipt
// when its stored verdict differs from the derived one, so a hand-edited or damaged receipt can
// never be shown as a success. r is not modified. A shareable copy keeps its stored byte total
// and matched-asset count, which its rows can no longer give.
func Recheck(r *Receipt) (*Receipt, error) {
	out := *r
	out.Items = make([]Item, len(r.Items))
	copy(out.Items, r.Items)
	Derive(&out)
	if out.Run.Redaction == RedactionShare {
		out.Totals.Bytes, out.Totals.TargetAssetsMatched = r.Totals.Bytes, r.Totals.TargetAssetsMatched
	}
	if out.Verdict != r.Verdict {
		return nil, fmt.Errorf("%w: the receipt says %q but its rows give %q", ErrInvalid, r.Verdict.Outcome, out.Verdict.Outcome)
	}
	return &out, nil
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

func deriveItem(it *Item) (Status, Level, bool) {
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
		if c.Match.Level == LevelProbable {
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

func deriveOutcome(r *Receipt) Outcome {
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
	// An export with no item proves nothing arrived; it is never a success (review A, F-8).
	if r.Totals.Items == 0 || r.Totals.ByStatus.Lost > 0 || r.Totals.ByStatus.Error > 0 {
		return OutcomeItemsMissing
	}
	if r.Totals.NeedsReview > 0 || warn {
		return OutcomeReviewNeeded
	}
	return OutcomeAllAccountedFor
}
