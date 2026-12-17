package render

import (
	"path"
	"strings"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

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
