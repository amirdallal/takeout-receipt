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
	Shared                   bool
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
		row := checkRow{Status: checkStatusEN[c.Status], Class: checkClass(c.Status), Text: visible(checkTextEN(c))}
		if c.Status == receipt.CheckFail {
			v.FailChecks = append(v.FailChecks, row)
		} else {
			v.Checks = append(v.Checks, row)
		}
	}
	v.Facts = facts(r, loc)
	return v
}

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

func sortAttention(rows []itemRow) {
	order := map[string]int{}
	for g, s := range groupEN {
		order[s] = int(g)
	}
	// Insertion sort: stable, and attention lists are short next to the found list.
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && order[rows[j].Group] < order[rows[j-1].Group]; j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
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
		if c.Role == receipt.RoleEdited && c.Status == receipt.StatusMatched && c.Role != dc.Role {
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
