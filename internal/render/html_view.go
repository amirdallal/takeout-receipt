package render

import (
	"path"
	"strings"
	"time"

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

// Buckets is the number of rows of the counts table.
const Buckets = len(countLabelsEN)

// Bucket places an item in exactly one row of the counts table, so the rows add up to the
// number of items: 0 found exact, 1 found content, 2 probable, 3 partial, 4 lost, 5 skipped,
// 6 error, 7 not checked. A partial item is counted as partial only. Every human-facing
// presentation of the counts uses it (the HTML report and the terminal summary).
func Bucket(it *receipt.Item) int { return bucket(it) }

// bucket places an item in one row of the counts table (countLabelsEN), so the rows add up.
func bucket(it *receipt.Item) int {
	switch it.Status {
	case receipt.StatusMatched:
		switch it.Level {
		case receipt.LevelExact:
			return 0
		case receipt.LevelContent:
			return 1
		}
		return 2
	case receipt.StatusPartial:
		return 3
	case receipt.StatusLost:
		return 4
	case receipt.StatusSkipped:
		return 5
	case receipt.StatusError:
		return 6
	}
	return 7
}

func groupOf(it *receipt.Item) group {
	switch it.Status {
	case receipt.StatusLost:
		return groupLost
	case receipt.StatusError:
		return groupError
	case receipt.StatusPartial:
		return groupPartial
	case receipt.StatusSkipped:
		return groupSkipped
	case receipt.StatusMatched:
		if it.Review {
			return groupReview
		}
		return groupNone
	}
	return groupNotChecked
}

// sortAttention orders rows worst group first, keeping the order within a group. It is one pass
// into a list per group and one concatenation: a failure report can hold every item.
func sortAttention(rows []itemRow) {
	order := make(map[string]group, len(groupEN))
	for g, s := range groupEN {
		order[s] = g
	}
	var by [groupNone + 1][]itemRow
	for _, r := range rows {
		g, ok := order[r.Group]
		if !ok {
			g = groupNone
		}
		by[g] = append(by[g], r)
	}
	i := 0
	for _, list := range by {
		i += copy(rows[i:], list)
	}
}

func hasEditNextToOriginal(it *receipt.Item) bool {
	primary, edited := false, false
	for _, c := range it.Components {
		primary = primary || c.Role == receipt.RolePrimary
		edited = edited || c.Role == receipt.RoleEdited
	}
	return primary && edited
}

// deciding returns the component that decides an item (RECEIPT-SPEC.md §5.1).
func deciding(it *receipt.Item) receipt.Component {
	for _, c := range it.Components {
		if c.Role == receipt.RolePrimary {
			return c
		}
	}
	if len(it.Components) > 0 {
		return it.Components[0]
	}
	return receipt.Component{}
}

func itemName(it *receipt.Item) string {
	c := deciding(it)
	if c.Path == "" {
		return sprintf("Item %s (.%s)", visible(it.ID), visible(c.Ext))
	}
	return visible(path.Base(c.Path))
}

func itemWhere(it *receipt.Item) string {
	c := deciding(it)
	if c.Path == "" {
		return ""
	}
	w := path.Dir(c.Path)
	if c.Part != "" {
		w += ", in " + c.Part
	}
	if len(it.Albums) > 0 {
		w += "; albums: " + strings.Join(it.Albums, ", ")
	}
	return visible(w)
}

func itemWhat(it *receipt.Item, loc *time.Location) string {
	dc := deciding(it)
	var parts []string
	switch {
	case it.Status == receipt.StatusPartial:
		parts = append(parts, "Found, but not all of it:")
		for _, c := range it.Components {
			if c.Status != receipt.StatusMatched {
				parts = append(parts, sprintf("%s (.%s): %s", roleText(c.Role), visible(c.Ext), reasonText(c.Match.Reason)))
			}
		}
	default:
		parts = append(parts, reasonText(dc.Match.Reason))
	}
	for _, c := range it.Components {
		if t := c.Match.Target; c.Status == receipt.StatusMatched && t != nil {
			if s, ok := stateEN[t.State]; ok {
				parts = append(parts, sprintf("In the folder it is %s: please check.", s))
			}
			if c.Role == dc.Role && t.Path != "" {
				parts = append(parts, "In the folder: "+visible(t.Path))
			}
		}
		if t := c.Match.Target; c.Status == receipt.StatusError && t != nil && t.Path != "" {
			// The receipt names the file in the folder that could not be read (review B, F-6).
			parts = append(parts, "The file in your folder that could not be read: "+visible(t.Path))
		}
		other := c.Role != dc.Role && c.Status == receipt.StatusMatched
		switch {
		case other && c.Match.Level == receipt.LevelProbable:
			// Say which part was only probably found (review A, F-5).
			parts = append(parts, sprintf("%s (.%s): %s", roleText(c.Role), visible(c.Ext), reasonText(c.Match.Reason)))
		case other && c.Role == receipt.RoleEdited:
			parts = append(parts, "Its edited copy was found too.")
		}
	}
	if n := len(dc.AlsoIn); n > 0 {
		parts = append(parts, sprintf("Also in %s in the export.", many(n, "more place", "more places")))
	}
	if it.TakenAt != nil {
		parts = append(parts, "Taken "+it.TakenAt.In(loc).Format("2 Jan 2006")+".")
	}
	return strings.Join(parts, " ")
}
