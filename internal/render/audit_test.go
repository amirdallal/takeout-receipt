package render

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// Tests named after the findings of the 2026-12-15 outside audits (review A "A-n", review B
// "B-n"). Each one failed on 9e0a836 before its fix.

// canaryReceipt puts a distinct canary in every private or free-form field of a full receipt.
// Strings all contain "canary"; numbers, years and hex digests are listed in canaryNumbers.
func canaryReceipt(t *testing.T) *receipt.Receipt {
	t.Helper()
	r := sample(t)
	r.Run.ID = "c4a7e1d0-0000-4000-8000-00000000ca11"
	r.Run.Tool = receipt.Tool{Name: "takeout-receipt", Version: "canaryversion", Commit: "cafe123"}
	r.Run.Platform = receipt.Platform{OS: "canaryos", Arch: "canaryarch"}
	r.Run.StartedAt = time.Date(2033, 3, 3, 3, 3, 3, 0, time.UTC)
	r.Run.FinishedAt = time.Date(2034, 4, 4, 4, 4, 4, 0, time.UTC)
	r.Run.Options.ImporterProfile = receipt.ImporterProfile{Name: "canary_importer", RulesVersion: "canary-rules"}
	r.Run.Options.RulesVersion = "canary-rv"
	r.Source.Name, r.Source.ExportStamp = "canarysource", "20311111T111111Z"
	for i := range r.Source.Parts {
		r.Source.Parts[i].Name = fmt.Sprintf("canarypart-%03d.zip", i+1)
		r.Source.Parts[i].SizeBytes = int64(7310001 + i)
	}
	r.Target = receipt.Target{Kind: "canarykind", Name: "canarytarget", ServerVersion: "canaryserver",
		Capabilities: []string{"bytes", "canary_cap"}, AssetsTotal: 40}
	r.Checks = append(r.Checks, receipt.Check{ID: "canary.check", Status: receipt.CheckPass, Detail: "canary_detail"},
		receipt.Check{ID: checkOtherSeries, Status: receipt.CheckFail, Observed: ptr[int64](1), Detail: "other_series_not_read"})
	r.Source.OtherSeriesParts = []string{"canaryseries-001.zip"}
	taken := time.Date(2029, 9, 9, 9, 9, 9, 0, time.UTC)
	for i := range r.Items {
		it := &r.Items[i]
		it.TakenAt = &taken
		it.Albums = []string{"canaryalbum"}
		for j := range it.Components {
			c := &it.Components[j]
			c.SizeBytes = ptr(int64(9100003 + 10*i + j))
			c.Part = "canaryzip.zip"
			c.Path = fmt.Sprintf("Takeout/canarypath/%d-%d.jpg", i, j)
			c.AlsoIn = []receipt.Location{{Part: "canaryalsozip.zip", Path: "Takeout/canaryalso.jpg"}}
			c.Digests = &receipt.Digests{SHA256: strings.Repeat("ca11ab1e", 8)}
			c.Content = &receipt.ContentHash{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: strings.Repeat("0ddba110", 8)}
			if c.Match.Target != nil {
				c.Match.Target = &receipt.TargetRef{Ref: "canaryref", Path: "canarytargetpath/x.jpg", State: c.Match.Target.State}
			}
			if c.Match.Evidence != nil {
				c.Match.Evidence = &receipt.Evidence{Algo: "canary/algo", Origin: receipt.OriginComputed}
			}
		}
	}
	r.Items[3].Kind = "canary_kind"
	r.Items[3].Components[0].Ext = "canaryx"
	r.Items[3].Components[0].Match.Reason = "canary_reason"
	extra := found(comp("canary_role", receipt.StatusMatched, receipt.LevelExact, "same_bytes", "x.jpg", 9100999), "canaryref", "canarytargetpath/y.jpg")
	extra.Part, extra.Path = "canaryzip.zip", "Takeout/canarypath/extra.jpg"
	r.Items[0].Components = append(r.Items[0].Components, extra)
	receipt.Derive(r)
	return r
}

// canaryNumbers are the non-string canaries: years, sizes, the byte total and digests.
func canaryNumbers(r *receipt.Receipt) []string {
	out := []string{"2029", "2031", "2033", "2034", "7310001", "7310002", "ca11ab1e", "0ddba110", "cafe123", "c4a7e1d0",
		fmt.Sprint(r.Totals.Bytes)}
	for _, it := range r.Items {
		for _, c := range it.Components {
			out = append(out, fmt.Sprint(*c.SizeBytes))
		}
	}
	return out
}

// A-10, A-11, A-39, B-8: no private field of the full receipt reaches the shareable JSON or HTML.
func TestA39ShareCanaries(t *testing.T) {
	full := canaryReceipt(t)
	shared := receipt.Redact(full)
	var js, page bytes.Buffer
	if err := (JSON{}).Render(context.Background(), &js, shared, Options{}); err != nil {
		t.Fatalf("share JSON: %v", err)
	}
	if err := (HTML{}).Render(context.Background(), &page, shared, Options{}); err != nil {
		t.Fatalf("share HTML: %v", err)
	}
	for name, out := range map[string]string{"json": js.String(), "html": page.String()} {
		low := strings.ToLower(out)
		if strings.Contains(low, "canary") {
			i := strings.Index(low, "canary")
			t.Errorf("share %s leaks a canary string near %q", name, out[max(0, i-40):min(len(out), i+40)])
		}
		for _, n := range canaryNumbers(full) {
			if strings.Contains(low, n) {
				t.Errorf("share %s leaks %q", name, n)
			}
		}
	}
	// The full report does show them, so the canaries are wired to fields that render.
	fullPage := renderHTML(t, full, Options{})
	for _, want := range []string{"canarypath", "canarytarget", "c4a7e1d0", "2034", "Not read: canaryseries-001.zip"} {
		if !strings.Contains(fullPage, want) {
			t.Errorf("full report lacks %q: the canary proves nothing", want)
		}
	}
}

// A-5: the report says which part of an item was only probably found.
func TestA5HTMLNamesProbableEdit(t *testing.T) {
	r := allFound(t)
	edit := found(comp(receipt.RoleEdited, receipt.StatusMatched, receipt.LevelProbable, "same_name_size_and_time", "IMG_0001-edited.jpg", 2100), "f9", "2019/IMG_0001-edited.jpg")
	r.Items[0].Components = append(r.Items[0].Components, edit)
	receipt.Derive(r)
	out := renderHTML(t, r, Options{})
	if strings.Contains(out, "Every item in this export was found.") || strings.Contains(out, "Its edited copy was found too.") {
		t.Error("a probable edited copy is reported as found")
	}
	for _, want := range []string{"Items to look at (1)", "the edited copy (.jpg): Probably the same"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
}

// A-8: an empty export says so instead of reading like a success.
func TestA8HTMLEmptyExport(t *testing.T) {
	r := allFound(t)
	r.Items = []receipt.Item{}
	receipt.Derive(r)
	out := renderHTML(t, r, Options{})
	if !strings.Contains(out, "The export holds no photos or videos") {
		t.Error("empty-export report does not say the export is empty")
	}
	if strings.Contains(out, "None: every item was found.") {
		t.Error("empty-export report says every item was found")
	}
}

// The checks TKR-F2 added (archive.other_series, metadata_readable, live_pairing, photos_scope)
// and its new details are worded, in every status, never "Other check".
func TestNewChecksAreWorded(t *testing.T) {
	two := ptr[int64](2)
	cases := []receipt.Check{
		{ID: checkOtherSeries, Status: receipt.CheckPass}, {ID: checkOtherSeries, Status: receipt.CheckFail, Observed: two, Detail: "other_series_not_read"},
		{ID: checkMetadata, Status: receipt.CheckPass}, {ID: checkMetadata, Status: receipt.CheckWarn, Observed: two},
		{ID: checkLivePairing, Status: receipt.CheckPass}, {ID: checkLivePairing, Status: receipt.CheckWarn, Observed: two, Detail: "ambiguous_live_pairs"},
		{ID: checkPhotosScope, Status: receipt.CheckPass}, {ID: checkPhotosScope, Status: receipt.CheckWarn, Detail: "products_not_told_apart"},
		{ID: checkSidecarPairing, Status: receipt.CheckWarn, Observed: two, Detail: "sidecars_differ"},
		{ID: checkUserCount, Status: receipt.CheckWarn, Observed: two, Expected: two, Detail: "count_unreliable"},
	}
	for _, c := range cases {
		s := checkTextEN(c)
		if strings.HasPrefix(s, "Other check") || strings.Contains(strings.ToLower(s), "google's count") {
			t.Errorf("%s/%s/%s: %q", c.ID, c.Status, c.Detail, s)
		}
	}
	if s := checkTextEN(cases[len(cases)-1]); !strings.Contains(s, "may be off") || !strings.Contains(s, "the same as the number you entered") {
		t.Errorf("user_count with an unreliable count: %q", s)
	}
	if s := checkTextEN(cases[len(cases)-2]); !strings.Contains(s, "more than one metadata file") {
		t.Errorf("sidecar_pairing sidecars_differ: %q", s)
	}
}

// B-18: a failed check is listed once, in the section before the items.
func TestB18FailCheckListedOnce(t *testing.T) {
	out := renderHTML(t, sample(t), Options{})
	if n := strings.Count(out, "A zip part is missing"); n != 1 {
		t.Fatalf("failed check printed %d times", n)
	}
}

// A-33: ordering the attention list is linear, not an insertion sort.
func TestA33SortAttentionScales(t *testing.T) {
	const n = 100_000
	rows := make([]itemRow, 0, 2*n)
	for i := range n {
		rows = append(rows, itemRow{Group: groupEN[groupReview], Name: fmt.Sprint("r", i)})
	}
	for i := range n {
		rows = append(rows, itemRow{Group: groupEN[groupLost], Name: fmt.Sprint("l", i)})
	}
	start := time.Now()
	sortAttention(rows)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("sorting %d rows took %v", 2*n, d)
	}
	if rows[0].Name != "l0" || rows[n-1].Name != fmt.Sprint("l", n-1) || rows[n].Name != "r0" {
		t.Fatalf("order wrong or unstable: %q %q %q", rows[0].Name, rows[n-1].Name, rows[n].Name)
	}
}

// B-6 (TKR-F3 hand-over): an error row whose target file could not be read names that file.
func TestB6ErrorRowNamesTargetFile(t *testing.T) {
	r := allFound(t)
	c := comp(receipt.RolePrimary, receipt.StatusError, receipt.LevelNone, "target_lookup_failed", "IMG_0009.jpg", 900)
	c.Match.Target = &receipt.TargetRef{Ref: "f99", Path: "2019/broken.jpg", State: receipt.StateActive}
	r.Items[0].Components = []receipt.Component{c}
	receipt.Derive(r)
	out := renderHTML(t, r, Options{})
	if !strings.Contains(out, "The file in your folder that could not be read: 2019/broken.jpg") {
		t.Error("error row does not name the unreadable file in the folder")
	}
}
