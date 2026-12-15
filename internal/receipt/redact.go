package receipt

import "slices"

// Redact returns a shareable copy of r (docs/RECEIPT-SPEC.md §9). It is a pure function: r is
// not modified, and it works on any decoded v1 receipt, so a user can make a shareable copy of
// an old receipt without running the check again. Names, paths, album names, dates, digests,
// sizes, server names and target references are removed; counts, statuses, levels, reasons,
// evidence, extensions and checks remain.
func Redact(r *Receipt) *Receipt {
	out := *r
	out.Run.Redaction = RedactionShare
	out.Run.Options.Levels = slices.Clone(r.Run.Options.Levels)
	out.Checks = slices.Clone(r.Checks)

	out.Source.Name = ""
	out.Source.ExportStamp = ""
	out.Source.Parts = slices.Clone(r.Source.Parts)
	for i := range out.Source.Parts {
		out.Source.Parts[i].Name = ""
	}

	out.Target.Name = ""
	out.Target.ServerVersion = ""
	out.Target.Capabilities = slices.Clone(r.Target.Capabilities)

	out.Items = make([]Item, len(r.Items))
	for i, it := range r.Items {
		it.TakenAt = nil
		it.Albums = nil
		comps := make([]Component, len(it.Components))
		for j, c := range it.Components {
			c.SizeBytes = nil
			c.Part = ""
			c.Path = ""
			c.AlsoIn = nil
			c.Digests = nil
			c.Content = nil
			if c.Match.Evidence != nil {
				ev := *c.Match.Evidence
				c.Match.Evidence = &ev
			}
			c.Match.Target = nil
			comps[j] = c
		}
		it.Components = comps
		out.Items[i] = it
	}
	return &out
}
