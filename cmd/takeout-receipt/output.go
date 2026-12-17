package main

import (
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/engine"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/render"
)

// progress prints run progress to stderr. Event is called from worker goroutines.
type progress struct {
	mu   sync.Mutex
	w    io.Writer
	last time.Time
}

func newProgress(w io.Writer) *progress { return &progress{w: w} }

func (p *progress) plan(pl *engine.Plan) {
	p.mu.Lock()
	defer p.mu.Unlock()
	what := "an unpacked Takeout folder"
	if pl.SourceKind == "takeout_zips" {
		what = fmt.Sprintf("%d zip part(s)", pl.PartsFound)
	}
	fmt.Fprintf(p.w, "Export: %s, %d files, %s to read\n", what, pl.Entries, mib(pl.BytesToHash))
}

var phaseText = map[engine.Phase]string{
	engine.PhaseDiscover:    "Reading the export's file list",
	engine.PhaseFingerprint: "Reading every photo and video in the export",
	engine.PhaseIndex:       "Listing the target folder",
	engine.PhaseMatch:       "Looking for each item in the target folder",
	engine.PhaseCheck:       "Writing the receipt",
}

// Event implements engine.Observer.
func (p *progress) Event(e engine.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch e := e.(type) {
	case engine.PhaseStarted:
		fmt.Fprintf(p.w, "%s...\n", phaseText[e.Phase])
	case engine.Progress:
		if e.Phase != engine.PhaseFingerprint || (time.Since(p.last) < 2*time.Second && e.Done != e.Total) {
			return
		}
		p.last = time.Now()
		fmt.Fprintf(p.w, "  %d of %d files, %s of %s\n", e.Done, e.Total, mib(e.Bytes), mib(e.BytesTotal))
	case engine.Warning:
		if e.Code == engine.WarnTargetPartial {
			fmt.Fprintln(p.w, "  Warning: part of the target folder could not be read; items not found there are marked as errors, not lost.")
		}
	}
}

func (p *progress) finish() {}

func mib(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }

var outcomeText = map[receipt.Outcome]string{
	receipt.OutcomeAllAccountedFor: "Done: nothing is missing.",
	receipt.OutcomeReviewNeeded:    "No item is reported missing, but some things need a look.",
	receipt.OutcomeItemsMissing:    "Some items are missing, or the export itself is incomplete.",
	receipt.OutcomeIncomplete:      "The check did not finish. The receipt shows what was checked.",
}

// summary prints the outcome in plain words, then the counts, the checks that need attention
// and every item that was not found, by name (docs/RECEIPT-CODES.md §5).
func summary(w io.Writer, r *receipt.Receipt) {
	t := r.Totals
	fmt.Fprintf(w, "\n%s\n", outcomeText[r.Verdict.Outcome])
	if r.Verdict.Outcome == receipt.OutcomeAllAccountedFor {
		fmt.Fprintf(w, "All %d items in this export were found in the target folder.\n", t.Items)
	}
	if t.Items == 0 {
		fmt.Fprintln(w, "The export holds no photos or videos, so nothing could be checked. Make sure you gave the right zip part or folder.")
	}
	fmt.Fprintln(w, "This compares this Takeout export only: it cannot see items Google did not include in it.")

	fmt.Fprintf(w, "\nItems in this export: %d\n", t.Items)
	// The same exclusive rows as the HTML report, so they add up to the number of items
	// (review A F-36, review B F-7).
	var n [render.Buckets]int
	for i := range r.Items {
		n[render.Bucket(&r.Items[i])]++
	}
	for i, label := range bucketLabels {
		if n[i] > 0 {
			fmt.Fprintf(w, "  %-44s %d\n", label+":", n[i])
		}
	}
	checks(w, r)
	missing(w, r.Items)
}

// bucketLabels name render.Bucket's rows, in its order.
var bucketLabels = [render.Buckets]string{
	"found, same file",
	"found, same picture with changed metadata",
	"probably the same, please check",
	"partly found (part of it is missing or unread)",
	"not found",
	"skipped by the importer",
	"could not be read",
	"not checked",
}

func checks(w io.Writer, r *receipt.Receipt) {
	cs := r.Checks
	var lines []string
	for _, order := range []receipt.CheckStatus{receipt.CheckFail, receipt.CheckWarn} {
		for _, c := range cs {
			if c.Status == order {
				lines = append(lines, checkText(c)+render.CheckNote(r, c))
			}
		}
	}
	for _, c := range cs {
		if c.ID == engine.CheckPartsSequence && c.Status == receipt.CheckPass {
			lines = append(lines, "No gaps in the zip part numbers (a missing last part cannot be detected).")
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Fprintln(w, "\nAbout the export:")
	for _, l := range lines {
		fmt.Fprintf(w, "  - %s\n", l)
	}
}

func checkText(c receipt.Check) string {
	n := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	switch c.ID {
	case engine.CheckPartsSequence:
		return fmt.Sprintf("A zip part is missing: %d part(s) found, numbered up to %d.", n(c.Observed), n(c.Expected))
	case engine.CheckPartsReadable:
		return fmt.Sprintf("%d zip part(s) could not be opened.", n(c.Observed))
	case engine.CheckOrphanSidecars:
		return fmt.Sprintf("%d metadata file(s) describe a photo that is not in the export.", n(c.Observed))
	case engine.CheckSidecarPairing:
		return fmt.Sprintf("%d item(s) share a name with another, and their metadata files differ: which metadata belongs to which cannot be told.", n(c.Observed))
	case engine.CheckUserCount:
		s := fmt.Sprintf("The export has %d items; the number you entered is %d.", n(c.Observed), n(c.Expected))
		if c.Detail == "count_unreliable" {
			s += " Some files or zip parts could not be read, so this count may be off."
		}
		return s
	case "archive.other_series":
		return fmt.Sprintf("%d zip part(s) of another export with the same name and date were not read: check each export on its own.", n(c.Observed))
	case "archive.metadata_readable":
		return fmt.Sprintf("%d metadata file(s) could not be read or understood, so some dates may be missing.", n(c.Observed))
	case "archive.live_pairing":
		return fmt.Sprintf("%d Live Photo(s) had more than one possible partner and were left as separate items.", n(c.Observed))
	case "archive.photos_scope":
		return "Folders of several Google products and none named like Google Photos: all were read as photos."
	case receipt.CheckHasItems:
		return "The export holds no photos or videos."
	case engine.CheckTargetReach:
		return "The target folder could not be read."
	case engine.CheckRunCompleted:
		return "The check was stopped before it finished."
	}
	return render.Visible(fmt.Sprintf("%s: %s", c.ID, c.Status))
}

// reasonTooLarge is the reason of an export file not read because of its size
// (docs/RECEIPT-CODES.md §1).
const reasonTooLarge = "source_too_large"

// missing lists the files to look at by their path in the export: not found, not readable,
// skipped, or only probably found. Every untrusted value goes through render.Visible, so a name
// cannot add lines or send control sequences to the terminal (review A, F-20).
func missing(w io.Writer, items []receipt.Item) {
	const limit = 50
	// Files not found, unread or skipped come first, so the cap never hides one behind the
	// files that were only probably found.
	var lines, probable []string
	for _, it := range items {
		for _, c := range it.Components {
			p, why := render.Visible(c.Path), render.Visible(c.Match.Reason)
			if c.Role == receipt.RoleMotion {
				// A Live or Motion Photo whose video is missing says so (TKR-F2 hand-over).
				p += " (the motion video)"
			}
			switch {
			case c.Status == receipt.StatusLost:
				lines = append(lines, "not found:        "+p)
			case c.Status == receipt.StatusError && c.Match.Reason == reasonTooLarge:
				lines = append(lines, "too large to check: "+p)
			case c.Status == receipt.StatusError:
				if t := c.Match.Target; t != nil && t.Path != "" {
					why += "; in your folder: " + render.Visible(t.Path)
				}
				lines = append(lines, "could not read:   "+p+" ("+why+")")
			case c.Status == receipt.StatusSkipped:
				lines = append(lines, "skipped:          "+p+" ("+why+")")
			case c.Status == receipt.StatusMatched && c.Match.Level == receipt.LevelProbable:
				probable = append(probable, "probably the same, please check: "+p)
			}
		}
	}
	lines = append(lines, probable...)
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(w, "\nFiles to look at (%d):\n", len(lines))
	for i, l := range lines {
		if i == limit {
			fmt.Fprintf(w, "  ... and %d more, listed in the receipt\n", len(lines)-limit)
			break
		}
		fmt.Fprintf(w, "  %s\n", l)
	}
}
