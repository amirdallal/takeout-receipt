package engine

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/amirdallal/takeout-receipt/internal/match"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source"
)

// items builds one row per item of the inventory, then one error row per entry that could not
// be read at all (it would have been an item).
func (b *builder) items() []receipt.Item {
	out := []receipt.Item{}
	add := func(it receipt.Item) {
		it.ID = fmt.Sprintf("i%d", len(out)+1)
		out = append(out, it)
	}
	if b.inv != nil {
		for i, it := range b.inv.Items {
			row := receipt.Item{Kind: it.Kind, Albums: it.Albums}
			if !it.TakenAt.IsZero() {
				t := it.TakenAt.UTC()
				row.TakenAt = &t
			}
			for j, c := range it.Components {
				rc := componentRow(c)
				rc.Status, rc.Match = b.decide(c, cref{i, j})
				row.Components = append(row.Components, rc)
				if b.results != nil && b.results[i][j].MotionMissing && rc.Status == receipt.StatusMatched &&
					!hasMotion(it) {
					row.Components = append(row.Components, b.missingMotion(c))
				}
			}
			add(row)
		}
	}
	for _, e := range b.entryErrs {
		add(receipt.Item{Kind: "other", Components: []receipt.Component{{
			Role: receipt.RolePrimary, Status: receipt.StatusError, Ext: extOf(e.Path), Path: relPath(e.Path),
			Match: receipt.Match{Level: receipt.LevelNone, Reason: e.Reason},
		}}})
	}
	return out
}

// decide gives a component its status and match (docs/RECEIPT-SPEC.md §5.3).
func (b *builder) decide(c source.Component, r cref) (receipt.Status, receipt.Match) {
	none := func(reason string) receipt.Match { return receipt.Match{Level: receipt.LevelNone, Reason: reason} }
	if err := b.readErrs[r]; err != nil {
		reason := source.ReasonUnreadable
		var ee *source.EntryError
		if errors.As(err, &ee) {
			reason = ee.Reason
		}
		return receipt.StatusError, none(reason)
	}
	if b.results == nil {
		return receipt.StatusNotChecked, none(reasonRunIncomplete)
	}
	res := b.results[r.i][r.j]
	switch {
	case res.Level != match.None:
		m := receipt.Match{Level: receipt.Level(res.Level), Reason: res.Reason}
		if ev := res.Evidence; ev != nil {
			m.Evidence = &receipt.Evidence{Algo: ev.Algo, Origin: receipt.OriginComputed}
			if ev.Reported {
				m.Evidence.Origin = receipt.OriginReported
			}
		}
		if a := res.Asset; a != nil {
			m.Target = &receipt.TargetRef{Ref: a.Ref, Path: relPath(a.Path), State: receipt.AssetState(a.State)}
		}
		return receipt.StatusMatched, m
	case res.Reason == match.ReasonLevelNotAvailable:
		return receipt.StatusNotChecked, none(res.Reason)
	case res.Reason == match.ReasonLookupFailed:
		m := none(res.Reason)
		if a := res.Asset; a != nil { // the target file that could not be read
			m.Target = &receipt.TargetRef{Ref: a.Ref, Path: relPath(a.Path), State: receipt.AssetState(a.State)}
		}
		return receipt.StatusError, m
	}
	if reason, refused := b.prof.Refuses(c); refused {
		return receipt.StatusSkipped, none(reason)
	}
	if b.listErrs > 0 { // part of the target could not be listed: the file may be there
		return receipt.StatusError, none(match.ReasonLookupFailed)
	}
	return receipt.StatusLost, none(res.Reason)
}

// missingMotion is the row of a Motion Photo's embedded video when the target holds the still
// picture without it (B-3): a motion component at the primary's location, not found.
func (b *builder) missingMotion(c source.Component) receipt.Component {
	rc := receipt.Component{Role: receipt.RoleMotion, Ext: extOf(c.Entry.Path), Part: c.Entry.Part,
		Path: relPath(c.Entry.Path), Status: receipt.StatusLost,
		Match: receipt.Match{Level: receipt.LevelNone, Reason: match.ReasonNotFound}}
	if b.listErrs > 0 { // part of the target could not be listed: the video may be there
		rc.Status, rc.Match.Reason = receipt.StatusError, match.ReasonLookupFailed
	}
	return rc
}

// hasMotion reports whether an item already carries its video as a component of its own.
func hasMotion(it source.Item) bool {
	for _, c := range it.Components {
		if c.Role == source.RoleMotion {
			return true
		}
	}
	return false
}

func componentRow(c source.Component) receipt.Component {
	size := c.Entry.Size
	rc := receipt.Component{Role: string(c.Role), Ext: extOf(c.Entry.Path), SizeBytes: &size,
		Part: c.Entry.Part, Path: relPath(c.Entry.Path)}
	for _, e := range c.AlsoIn {
		rc.AlsoIn = append(rc.AlsoIn, receipt.Location{Part: e.Part, Path: relPath(e.Path)})
	}
	if d := c.Digests["sha256"]; d != "" {
		rc.Digests = &receipt.Digests{SHA256: d}
	}
	if cs := c.Content; cs != nil {
		rc.Content = &receipt.ContentHash{Algo: cs.Algo, Kind: cs.Kind, Version: cs.Version, Sum: cs.Sum}
	}
	return rc
}

var extRE = regexp.MustCompile(`^[a-z0-9]{0,10}$`)

// extOf is the lowercase extension without the dot, or "" when it is not a plain one.
func extOf(p string) string {
	e := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	if !extRE.MatchString(e) {
		return ""
	}
	return e
}

// relPath makes sure a path cannot read as absolute in a receipt.
func relPath(p string) string {
	if len(p) >= 2 && p[1] == ':' {
		p = p[2:]
	}
	return strings.TrimLeft(p, `/\`)
}
