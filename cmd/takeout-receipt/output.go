package main

import (
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/engine"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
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
	fmt.Fprintln(w, "This compares this Takeout export only: it cannot see items Google did not include in it.")

	fmt.Fprintf(w, "\nItems in this export: %d\n", t.Items)
	rows := []struct {
		label string
		n     int
	}{
		{"found, same file", t.ByLevel.Exact},
		{"found, same picture with changed metadata", t.ByLevel.Content},
		{"probably the same, please check", t.ByLevel.Probable},
		{"partly found (an edited copy is missing)", t.ByStatus.Partial},
		{"not found", t.ByStatus.Lost},
		{"skipped by the importer", t.ByStatus.Skipped},
		{"could not be read", t.ByStatus.Error},
		{"not checked", t.ByStatus.NotChecked},
	}
	for _, row := range rows {
		if row.n > 0 {
			fmt.Fprintf(w, "  %-44s %d\n", row.label+":", row.n)
		}
	}
	checks(w, r.Checks)
	missing(w, r.Items)
}

func checks(w io.Writer, cs []receipt.Check) {
	var lines []string
	for _, order := range []receipt.CheckStatus{receipt.CheckFail, receipt.CheckWarn} {
		for _, c := range cs {
			if c.Status == order {
				lines = append(lines, checkText(c))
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
		return fmt.Sprintf("The export has %d items; the number you entered is %d.", n(c.Observed), n(c.Expected))
	case engine.CheckTargetReach:
		return "The target folder could not be read."
	case engine.CheckRunCompleted:
		return "The check was stopped before it finished."
	}
	return fmt.Sprintf("%s: %s", c.ID, c.Status)
}

// missing lists items not found or not readable, by their path in the export.
func missing(w io.Writer, items []receipt.Item) {
	const limit = 50
	var lines []string
	for _, it := range items {
		for _, c := range it.Components {
			switch c.Status {
			case receipt.StatusLost:
				lines = append(lines, "not found:        "+c.Path)
			case receipt.StatusError:
				lines = append(lines, "could not read:   "+c.Path+" ("+c.Match.Reason+")")
			case receipt.StatusSkipped:
				lines = append(lines, "skipped:          "+c.Path+" ("+c.Match.Reason+")")
			}
		}
	}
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
