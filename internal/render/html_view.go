package render

import (
	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// defaultRowCap is how many found items the HTML lists before it points to the JSON receipt.
const defaultRowCap = 1000

// group orders the items that need attention: what is worst comes first.
type group int

const (
	groupLost group = iota
	groupError
	groupPartial
	groupSkipped
	groupNotChecked
	groupReview
	groupNone
)

// view is everything the HTML template shows. Every string in it is plain text: the template
// escapes it, and visible() has already made control and bidi characters readable.
type view struct {
	Title, Outcome, Headline string
	Lead                     []string
	Shared, Empty            bool
	Items                    int
	Counts                   []countRow
	Flags                    []string
	FailChecks, Checks       []checkRow
	Attention                []itemRow
	Found                    []itemRow
	FoundMore, FoundTotal    int
	CannotSee                []string
	Facts                    []fact
}

type countRow struct {
	Label, Class string
	N            int
}

type checkRow struct{ Status, Class, Text string }

type itemRow struct{ Group, Name, Where, Kind, What string }

type fact struct{ Label, Value string }

func buildView(r *receipt.Receipt, o Options) *view {
	loc := location(o.TimeZone)
	shared := r.Run.Redaction == receipt.RedactionShare
	v := &view{
		Title: "Takeout Receipt", Outcome: string(r.Verdict.Outcome), Shared: shared,
		Items: r.Totals.Items, CannotSee: cannotSeeEN,
	}
	v.Headline = headlineEN[r.Verdict.Outcome]
	if v.Headline == "" {
		v.Headline = "Other outcome: " + visible(string(r.Verdict.Outcome))
	}
	if r.Verdict.Outcome == receipt.OutcomeAllAccountedFor {
		v.Lead = append(v.Lead, sprintf("All %d items in this export were found in %s.", r.Totals.Items, folderName(r)))
	}
	if r.Totals.Items == 0 {
		v.Empty = true
		v.Lead = append(v.Lead, emptyEN)
	}
	v.Lead = append(v.Lead, scopeEN, keepEN)
	if shared {
		v.Lead = append(v.Lead, sharedEN)
	}

	var buckets [8]int
	edited, dups, limit := 0, 0, rowCap(o)
	for i := range r.Items {
		it := &r.Items[i]
		buckets[bucket(it)]++
		if hasEditNextToOriginal(it) {
			edited++
		}
		if dc := deciding(it); len(dc.AlsoIn) > 0 {
			dups++
		}
		g := groupOf(it)
		row := itemRow{Name: itemName(it), Where: itemWhere(it), Kind: kindText(it.Kind), What: itemWhat(it, loc)}
		if g != groupNone {
			row.Group = groupEN[g]
			v.Attention = append(v.Attention, row)
		} else if len(v.Found) < limit {
			v.Found = append(v.Found, row)
		} else {
			v.FoundMore++
		}
	}
	v.FoundTotal = len(v.Found) + v.FoundMore
	sortAttention(v.Attention)
	classes := [...]string{"ok", "ok", "look", "look", "bad", "look", "bad", "look"}
	for i, n := range buckets {
		if n > 0 {
			v.Counts = append(v.Counts, countRow{Label: countLabelsEN[i], Class: classes[i], N: n})
		}
	}
	if edited > 0 {
		v.Flags = append(v.Flags, sprintf("Edited copies: %s an edited copy next to the original; "+
			"each was checked as one item with its original.", many(edited, "item has", "items have")))
	}
	if dups > 0 {
		v.Flags = append(v.Flags, sprintf("Duplicates: %s more than once in the export (in albums or as copies) "+
			"and counted once.", many(dups, "item appears", "items appear")))
	}

	for _, c := range r.Checks {
		row := checkRow{Status: checkStatusEN[c.Status], Class: checkClass(c.Status), Text: visible(checkTextEN(c)) + CheckNote(r, c)}
		if c.Status == receipt.CheckFail {
			v.FailChecks = append(v.FailChecks, row)
		} else {
			v.Checks = append(v.Checks, row)
		}
	}
	v.Facts = facts(r, loc, shared)
	return v
}
