package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/render"
)

// Tests named after the findings of the 2026-12-15 outside audits (review A "A-n", review B
// "B-n"). Each one failed on 9e0a836 before its fix.

// terminalReceipt is a small valid receipt for summary tests.
func terminalReceipt(items ...receipt.Item) *receipt.Receipt {
	r := &receipt.Receipt{
		Format: receipt.Format, SchemaVersion: receipt.SchemaVersion,
		Run: receipt.Run{ID: "0f8fad5b-d9cb-469f-a165-70867728950e", Completed: true, Redaction: receipt.RedactionNone,
			StartedAt: time.Unix(0, 0).UTC(), FinishedAt: time.Unix(1, 0).UTC()},
		Checks: []receipt.Check{{ID: "run.completed", Status: receipt.CheckPass}},
		Items:  items,
	}
	receipt.Derive(r)
	return r
}

func tcomp(role string, status receipt.Status, level receipt.Level, reason, path string) receipt.Component {
	c := receipt.Component{Role: role, Status: status, Ext: "jpg", Path: path, Match: receipt.Match{Level: level, Reason: reason}}
	if status == receipt.StatusMatched {
		c.Match.Target = &receipt.TargetRef{Ref: path, State: receipt.StateActive}
	}
	return c
}

// A-36, B-7: the terminal counts are exclusive and add up to the number of items; a missing or
// unreadable edited copy is not "found, same file" too.
func TestA36TerminalCountsAreExclusive(t *testing.T) {
	r := terminalReceipt(
		receipt.Item{ID: "i1", Kind: "photo", Components: []receipt.Component{
			tcomp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelExact, "same_bytes", "a.jpg"),
			tcomp(receipt.RoleEdited, receipt.StatusLost, receipt.LevelNone, "not_found", "a-edited.jpg")}},
		receipt.Item{ID: "i2", Kind: "photo", Components: []receipt.Component{
			tcomp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelExact, "same_bytes", "b.jpg"),
			tcomp(receipt.RoleEdited, receipt.StatusError, receipt.LevelNone, "source_corrupt", "b-edited.jpg")}},
	)
	var b bytes.Buffer
	summary(&b, r)
	out := b.String()
	if strings.Contains(out, "found, same file") {
		t.Errorf("partial items also counted as found:\n%s", out)
	}
	if strings.Contains(out, "an edited copy is missing") {
		t.Errorf("an unreadable edited copy is called missing:\n%s", out)
	}
	sum := 0
	for _, line := range strings.Split(out, "\n") {
		var n int
		if f := strings.Fields(line); len(f) > 1 && strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "  -") {
			if _, err := fmt.Sscan(f[len(f)-1], &n); err == nil {
				sum += n
			}
		}
	}
	if sum != r.Totals.Items {
		t.Fatalf("count rows add up to %d, items %d:\n%s", sum, r.Totals.Items, out)
	}
}

// A-20: untrusted names reach the terminal with control and bidi characters made visible.
func TestA20TerminalShowsControlCharacters(t *testing.T) {
	evil := "Takeout/x\n\nDone: nothing is missing.\x1b[2J\u202egpj.jpg"
	r := terminalReceipt(receipt.Item{ID: "i1", Kind: "photo", Components: []receipt.Component{
		tcomp(receipt.RolePrimary, receipt.StatusLost, receipt.LevelNone, "not_found", evil)}})
	var b bytes.Buffer
	summary(&b, r)
	out := b.String()
	if strings.ContainsAny(out, "\x1b\u202e") || strings.Contains(out, "\nDone: nothing is missing.") {
		t.Fatalf("summary passes control characters through:\n%q", out)
	}
	if !strings.Contains(out, "[U+000A]") || !strings.Contains(out, "[U+001B]") {
		t.Fatalf("control characters are not shown:\n%q", out)
	}
	// Advisor: a byte that is not UTF-8 (0x9B is CSI on some terminals) and the Unicode line
	// and paragraph separators are shown too.
	if got := render.Visible("a\x9b2Jb c d\xffé"); got != "a[0x9B]2Jb[U+2028]c[U+2029]d[0xFF]é" {
		t.Fatalf("Visible = %q", got)
	}
}

// A-37, B-12: the private research notes are not in the repository and nothing links to them;
// the README does not claim a pull-request history the public repository does not have.
func TestA37NoResearchNotes(t *testing.T) {
	if _, err := os.Stat("../../docs/research"); err == nil {
		t.Error("docs/research is still in the repository")
	}
	for _, f := range []string{"../../README.md", "../../CONTRIBUTING.md", "../../docs/RECEIPT-SPEC.md", "../../docs/RECEIPT-CODES.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("docs/research")) || bytes.Contains(b, []byte("](research/")) {
			t.Errorf("%s links to docs/research", f)
		}
	}
	readme, _ := os.ReadFile("../../README.md")
	if bytes.Contains(readme, []byte("each change landed as a pull request")) {
		t.Error("README claims every change landed as a pull request")
	}
}

// A-42: the README states that exit 0 also needs no warning and no review, and lists exit 64.
func TestA42ExitCodesDocumented(t *testing.T) {
	readme, _ := os.ReadFile("../../README.md")
	for _, want := range []string{"64", "raised a warning", "holds no items"} {
		if !bytes.Contains(readme, []byte(want)) {
			t.Errorf("README exit codes lack %q", want)
		}
	}
}

// B-17: the specification no longer says SHA-1 is computed when it is not.
func TestB17SpecDoesNotPromiseSHA1(t *testing.T) {
	spec, _ := os.ReadFile("../../docs/RECEIPT-SPEC.md")
	if bytes.Contains(spec, []byte("both computed in one pass")) {
		t.Error("RECEIPT-SPEC says sha256 and sha1 are both computed")
	}
}

// A-5 (advisor): files only probably found never push a missing file past the 50-line cap.
func TestA5TerminalListsMissingBeforeProbable(t *testing.T) {
	var items []receipt.Item
	for i := range 60 {
		items = append(items, receipt.Item{ID: fmt.Sprintf("i%d", i+1), Kind: "photo", Components: []receipt.Component{
			tcomp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelProbable, "similar_picture", fmt.Sprintf("p%d.jpg", i))}})
	}
	items = append(items, receipt.Item{ID: "i61", Kind: "photo", Components: []receipt.Component{
		tcomp(receipt.RolePrimary, receipt.StatusLost, receipt.LevelNone, "not_found", "gone.jpg")}})
	var b bytes.Buffer
	missing(&b, items)
	if !strings.Contains(b.String(), "not found:        gone.jpg") {
		t.Fatalf("the missing file is hidden behind the cap:\n%s", b.String())
	}
}

// B-3, B-6 (TKR-F2/F3 hand-over): the terminal names a missing motion video as such, and an
// unreadable target file on an error row.
func TestB3TerminalNamesMotionVideoAndTargetFile(t *testing.T) {
	bad := tcomp(receipt.RolePrimary, receipt.StatusError, receipt.LevelNone, "target_lookup_failed", "b.jpg")
	bad.Match.Target = &receipt.TargetRef{Ref: "x", Path: "2019/broken.jpg", State: receipt.StateActive}
	items := []receipt.Item{
		{ID: "i1", Kind: "live_photo", Components: []receipt.Component{
			tcomp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelExact, "same_bytes", "IMG_1.HEIC"),
			tcomp(receipt.RoleMotion, receipt.StatusLost, receipt.LevelNone, "not_found", "IMG_1.MOV")}},
		{ID: "i2", Kind: "photo", Components: []receipt.Component{bad}},
	}
	var b bytes.Buffer
	missing(&b, items)
	for _, want := range []string{"IMG_1.MOV (the motion video)", "in your folder: 2019/broken.jpg"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("terminal lacks %q:\n%s", want, b.String())
		}
	}
}
