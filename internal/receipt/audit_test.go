package receipt

import (
	"bytes"
	"testing"
)

// Tests named after the findings of the 2026-12-15 outside audits (review A "A-n", review B
// "B-n"). Each one failed on 9e0a836 before its fix.

// A-5: an exact primary must not hide a probable edited copy. Any probable component needs review.
func TestA5ProbableEditNeedsReview(t *testing.T) {
	r := sampleReceipt()
	primary := comp(RolePrimary, StatusMatched, LevelExact, "same_bytes", "a.tif", 143)
	primary.Match.Target = &TargetRef{Ref: "t1", State: StateActive}
	edit := comp(RoleEdited, StatusMatched, LevelProbable, "same_name_size_and_time", "a-edited.tif", 143)
	edit.Match.Target = &TargetRef{Ref: "t2", State: StateActive}
	r.Checks = []Check{{ID: "run.completed", Status: CheckPass}}
	r.Items = []Item{{ID: "i1", Kind: "photo", Components: []Component{primary, edit}}}
	Derive(r)
	if !r.Items[0].Review {
		t.Fatal("item with a probable edited copy is not flagged for review")
	}
	if r.Verdict.Outcome != OutcomeReviewNeeded {
		t.Fatalf("verdict %s, want review_needed", r.Verdict.Outcome)
	}
	if r.Items[0].Level != LevelExact || r.Items[0].Status != StatusMatched {
		t.Fatalf("item level/status %s/%s changed; only review should", r.Items[0].Level, r.Items[0].Status)
	}
}

// A-8: a completed run over an empty export is never all_accounted_for.
func TestA8EmptyExportIsNotAllAccountedFor(t *testing.T) {
	r := sampleReceipt()
	r.Checks = []Check{{ID: "run.completed", Status: CheckPass}}
	r.Items = []Item{}
	Derive(r)
	if r.Verdict.Outcome != OutcomeItemsMissing {
		t.Fatalf("empty export verdict %s, want items_missing", r.Verdict.Outcome)
	}
	if err := Encode(&bytes.Buffer{}, r); err != nil {
		t.Fatalf("an empty-export receipt must still be writable: %v", err)
	}
	r.Run.Completed = false
	Derive(r)
	if r.Verdict.Outcome != OutcomeIncomplete {
		t.Fatalf("stopped empty run verdict %s, want incomplete", r.Verdict.Outcome)
	}
}

// A-15: Decode refuses trailing data after the receipt.
func TestA15DecodeRefusesTrailingData(t *testing.T) {
	b := encodeOK(t, sampleReceipt())
	if _, err := Decode(bytes.NewReader(append(append([]byte{}, b...), " \n\t"...))); err != nil {
		t.Fatalf("trailing white space refused: %v", err)
	}
	for _, tail := range []string{`{"format":"takeout-receipt"}`, `x`, `[]`} {
		if _, err := Decode(bytes.NewReader(append(append([]byte{}, b...), tail...))); err == nil {
			t.Errorf("Decode accepted trailing %q", tail)
		}
	}
}

// A-15: a receipt whose stored verdict contradicts its rows is refused; stored totals are
// replaced by the ones the rows give.
func TestA15RecheckRefusesContradictingVerdict(t *testing.T) {
	r := sampleReceipt()
	r.Verdict.Outcome = OutcomeAllAccountedFor
	if _, _, err := Recheck(r); err == nil {
		t.Fatal("Recheck accepted all_accounted_for over a lost row")
	}
	r = sampleReceipt()
	r.Verdict.Outcome = "something_new"
	if _, _, err := Recheck(r); err == nil {
		t.Fatal("Recheck accepted an unknown outcome")
	}
	r = sampleReceipt()
	r.Totals.ByStatus.Lost = 0
	r.Totals.ByLevel.Exact = 99
	r.Items[3].Status = StatusMatched // a row whose own status disagrees with its component
	got, _, err := Recheck(r)
	if err != nil {
		t.Fatalf("Recheck refused a receipt whose verdict still holds: %v", err)
	}
	want := sampleReceipt()
	if got.Totals != want.Totals || got.Items[3].Status != StatusLost {
		t.Fatalf("Recheck kept stored values: totals %+v, item status %s", got.Totals, got.Items[3].Status)
	}
	if r.Items[3].Status != StatusMatched {
		t.Fatal("Recheck modified its input")
	}
	shared := Redact(sampleReceipt())
	if _, _, err := Recheck(shared); err != nil {
		t.Fatalf("Recheck refused a valid shareable copy: %v", err)
	}
}

// A-15 (advisor): a 1.0 receipt that was consistent under 1.0 rules is read, not refused, and
// its verdict is worked out again under the current rules.
func TestA15RecheckReadsOlderReceipt(t *testing.T) {
	r := &Receipt{Format: Format, SchemaVersion: "1.0", Run: Run{Completed: true}}
	derive(r, rules10)
	if r.Verdict.Outcome != OutcomeAllAccountedFor {
		t.Fatalf("1.0 rules gave %s for an empty export", r.Verdict.Outcome)
	}
	got, rederived, err := Recheck(r)
	if err != nil {
		t.Fatalf("Recheck refused a consistent 1.0 receipt: %v", err)
	}
	if !rederived || got.Verdict.Outcome != OutcomeItemsMissing || !hasCheck(got, CheckHasItems) {
		t.Fatalf("1.0 empty export: rederived %t, verdict %s, checks %+v", rederived, got.Verdict.Outcome, got.Checks)
	}
	r.SchemaVersion = SchemaVersion
	if _, _, err := Recheck(r); err == nil {
		t.Fatal("Recheck accepted a 1.1 receipt whose verdict only 1.0 rules give")
	}
}

// A-8 (advisor): an empty finished export gets a failing archive.has_items check; a stopped
// run does not, and neither does an export with items.
func TestA8EmptyExportHasFailingCheck(t *testing.T) {
	r := &Receipt{Format: Format, SchemaVersion: SchemaVersion, Run: Run{Completed: true}}
	Derive(r)
	if !hasCheck(r, CheckHasItems) || r.Checks[len(r.Checks)-1].Status != CheckFail {
		t.Fatalf("empty export checks %+v", r.Checks)
	}
	Derive(r)
	if n := len(r.Checks); n != 1 {
		t.Fatalf("Derive twice added the check %d times", n)
	}
	stopped := &Receipt{Format: Format, SchemaVersion: SchemaVersion}
	Derive(stopped)
	if hasCheck(stopped, CheckHasItems) {
		t.Fatal("a stopped run got archive.has_items")
	}
	full := sampleReceipt()
	if hasCheck(full, CheckHasItems) {
		t.Fatal("an export with items got archive.has_items")
	}
}
