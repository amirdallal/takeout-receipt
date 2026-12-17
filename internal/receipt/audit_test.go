package receipt

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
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

// A-10, B-8: the shareable copy drops run times, byte totals, part sizes, platform and commit,
// and carries a fresh run id.
func TestA10RedactDropsRunFactsAndSizes(t *testing.T) {
	full := sampleReceipt()
	sh := Redact(full)
	b := encodeOK(t, sh)
	if err := validateWhole(t, b); err != nil {
		t.Fatalf("share receipt fails the schema: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	run := obj(m, "run")
	for _, k := range []string{"started_at", "finished_at", "platform"} {
		if _, ok := run[k]; ok {
			t.Errorf("share run keeps %q", k)
		}
	}
	if _, ok := obj(run, "tool")["commit"]; ok {
		t.Error("share run keeps tool.commit")
	}
	if run["id"] == full.Run.ID || !strings.Contains(string(b), `"id":"`) {
		t.Errorf("share run id %v is the original's", run["id"])
	}
	if _, ok := obj(m, "totals")["bytes"]; ok {
		t.Error("share totals keep bytes")
	}
	for _, p := range obj(m, "source")["parts"].([]any) {
		if _, ok := p.(map[string]any)["size_bytes"]; ok {
			t.Error("share part keeps size_bytes")
		}
	}
	if again := Redact(full); again.Run.ID == sh.Run.ID {
		t.Error("two shareable copies share a run id")
	}
}

// A-11: free-form or unknown values never reach a shareable copy; they become generic labels.
func TestA11RedactAllowListsValues(t *testing.T) {
	r := sampleReceipt()
	r.Run.Tool.Version = "jane.doe@example.com"
	r.Run.Options.ImporterProfile = ImporterProfile{Name: "janes_importer", RulesVersion: "jane-rules"}
	r.Run.Options.RulesVersion = "jane-rv"
	r.Target.Kind = "janeserver"
	r.Target.Capabilities = append(r.Target.Capabilities, "jane_cap")
	r.Checks = append(r.Checks, Check{ID: "jane.check", Status: CheckWarn, Detail: "jane_detail"})
	r.Items[3].Kind = "jane_kind"
	r.Items[3].Components[0].Ext = "janeext"
	r.Items[3].Components[0].Match.Reason = "jane_reason"
	r.Items[0].Components[0].Match.Evidence.Algo = "jane/algo"
	Derive(r)
	b := encodeOK(t, Redact(r))
	if bytes.Contains(bytes.ToLower(b), []byte("jane")) {
		t.Fatalf("share copy keeps a free-form value: %s", b)
	}
	sh := Redact(r)
	if sh.Run.Tool.Version != "unknown" || sh.Items[3].Kind != "other" || sh.Items[3].Components[0].Ext != "other" ||
		sh.Items[3].Components[0].Match.Reason != "other" {
		t.Fatalf("generic labels missing: version %q kind %q ext %q reason %q", sh.Run.Tool.Version,
			sh.Items[3].Kind, sh.Items[3].Components[0].Ext, sh.Items[3].Components[0].Match.Reason)
	}
	if sh.Verdict != r.Verdict || sh.Totals.ByStatus != r.Totals.ByStatus {
		t.Fatal("generic labels changed the result")
	}
	if v := Redact(sampleReceipt()).Run.Tool.Version; v != "0.0.0-test" {
		t.Fatalf("an allow-listed version was replaced: %q", v)
	}
}

// A-10: the schema itself refuses a share receipt that keeps a removed field, and a full
// receipt that lacks one.
func TestA10SchemaShareFields(t *testing.T) {
	valid := encodeOK(t, sampleReceipt())
	shared := encodeOK(t, Redact(sampleReceipt()))
	cases := map[string]struct {
		doc    []byte
		mutate func(m map[string]any)
	}{
		"share keeps started_at": {shared, func(m map[string]any) { obj(m, "run")["started_at"] = "2026-12-14T10:00:00Z" }},
		"share keeps platform":   {shared, func(m map[string]any) { obj(m, "run")["platform"] = map[string]any{"os": "linux", "arch": "amd64"} }},
		"share keeps commit":     {shared, func(m map[string]any) { obj(obj(m, "run"), "tool")["commit"] = "5623732" }},
		"share keeps bytes":      {shared, func(m map[string]any) { obj(m, "totals")["bytes"] = 1 }},
		"share keeps part size": {shared, func(m map[string]any) {
			obj(m, "source")["parts"].([]any)[0].(map[string]any)["size_bytes"] = 1
		}},
		"full lacks finished_at": {valid, func(m map[string]any) { delete(obj(m, "run"), "finished_at") }},
		"full lacks platform":    {valid, func(m map[string]any) { delete(obj(m, "run"), "platform") }},
		"full lacks bytes":       {valid, func(m map[string]any) { delete(obj(m, "totals"), "bytes") }},
		"full lacks part size": {valid, func(m map[string]any) {
			delete(obj(m, "source")["parts"].([]any)[0].(map[string]any), "size_bytes")
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(c.doc, &m); err != nil {
				t.Fatal(err)
			}
			c.mutate(m)
			b, _ := json.Marshal(m)
			if err := validateWhole(t, b); err == nil {
				t.Fatal("schema accepted it")
			}
		})
	}
}

// The schema version moved to 1.1 with the share-mode change, and to 1.2 with the reason code
// source_too_large.
func TestSchemaVersionIsMinorBump(t *testing.T) {
	if SchemaVersion != "1.2" {
		t.Fatalf("SchemaVersion %q, want 1.2", SchemaVersion)
	}
	r := sampleReceipt()
	r.Run.StartedAt = time.Time{}
	if err := Encode(&bytes.Buffer{}, r); err == nil {
		t.Fatal("a full receipt without started_at was written")
	}
}
