package receipt

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"time"
)

// Redact returns a shareable copy of r (docs/RECEIPT-SPEC.md §9). r is not modified, and it works
// on any decoded v1 receipt, so a user can make a shareable copy of an old receipt without
// running the check again.
//
// The copy is built from allowed values, not by deleting known private ones: names, paths,
// album names, dates, digests, sizes, server names, target references, the run's times, platform
// and commit are removed; the run gets a fresh id; and every remaining free-form value (tool
// version, reason, extension, kind, role, check id and detail, capability, profile and rules
// versions, evidence algorithm) is kept only when it is one this version knows, else replaced by
// a generic label. Counts, statuses, levels and the verdict are unchanged.
func Redact(r *Receipt) *Receipt {
	out := *r
	out.Run.ID = newRunID()
	out.Run.Tool = Tool{Name: toolName, Version: allowedVersion(r.Run.Tool.Version)}
	out.Run.Platform = Platform{}
	out.Run.StartedAt, out.Run.FinishedAt = time.Time{}, time.Time{}
	out.Run.Redaction = RedactionShare
	out.Run.Options.Levels = slices.Clone(r.Run.Options.Levels)
	out.Run.Options.ImporterProfile = ImporterProfile{
		Name:         allowed(r.Run.Options.ImporterProfile.Name, shareImporters, otherLabel),
		RulesVersion: allowedRules(r.Run.Options.ImporterProfile.RulesVersion),
	}
	out.Run.Options.RulesVersion = allowedRules(r.Run.Options.RulesVersion)

	out.Checks = make([]Check, len(r.Checks))
	for i, c := range r.Checks {
		c.ID = allowed(c.ID, shareChecks, otherCheck)
		c.Detail = allowed(c.Detail, shareDetails, "")
		out.Checks[i] = c
	}

	out.Source.Name = ""
	out.Source.ExportStamp = ""
	out.Source.OtherSeriesParts = nil
	out.Source.Parts = make([]Part, len(r.Source.Parts))
	for i, p := range r.Source.Parts {
		out.Source.Parts[i] = Part{Number: p.Number, Status: p.Status}
	}

	out.Target = Target{Kind: allowed(r.Target.Kind, shareTargetKinds, otherLabel), AssetsTotal: r.Target.AssetsTotal,
		Capabilities: []string{}}
	for _, c := range r.Target.Capabilities {
		if shareCapabilities[c] && !slices.Contains(out.Target.Capabilities, c) {
			out.Target.Capabilities = append(out.Target.Capabilities, c)
		}
	}
	out.Totals.Bytes = 0

	out.Items = make([]Item, len(r.Items))
	for i, it := range r.Items {
		it.ID = fmt.Sprintf("i%d", i+1)
		it.Kind = allowed(it.Kind, shareKinds, otherLabel)
		it.TakenAt = nil
		it.Albums = nil
		comps := make([]Component, len(it.Components))
		for j, c := range it.Components {
			comps[j] = Component{
				Role:   allowed(c.Role, shareRoles, otherLabel),
				Status: c.Status,
				Ext:    allowed(c.Ext, shareExts, otherLabel),
				Match:  Match{Level: c.Match.Level, Reason: allowed(c.Match.Reason, shareReasons, otherLabel)},
			}
			if ev := c.Match.Evidence; ev != nil {
				comps[j].Match.Evidence = &Evidence{Algo: allowedAlgo(ev.Algo), Origin: ev.Origin}
			}
		}
		it.Components = comps
		out.Items[i] = it
	}
	return &out
}

const (
	toolName   = "takeout-receipt"
	otherLabel = "other"
	otherCheck = "other.check"
)

// The values a shareable copy may carry. A value missing here is shown as a generic label in a
// shareable copy, never dropped from the counts. Keep them in step with docs/RECEIPT-CODES.md.
var (
	shareReasons = setOf("same_bytes", "same_media_metadata_differs", "same_name_size_and_time", "not_found",
		"target_asset_already_claimed", "importer_unsupported_type", "importer_size_limit", "source_unreadable",
		"source_corrupt", "source_too_large", "target_lookup_failed", "run_incomplete", "level_not_available")
	shareChecks = setOf("archive.parts_sequence", "archive.parts_readable", "archive.orphan_sidecars",
		"archive.sidecar_pairing", "archive.user_count", "archive.other_series", "archive.metadata_readable",
		"archive.live_pairing", "archive.photos_scope", CheckHasItems, "run.target_reachable", "run.completed")
	shareDetails = setOf("trailing_parts_undetectable", "same_name_sidecars_differ", "sidecars_differ",
		"count_unreliable", "other_series_not_read", "ambiguous_live_pairs", "products_not_told_apart")
	shareCapabilities = setOf("digest:sha256", "digest:sha1", "bytes", "capture_time", "name", "state")
	shareKinds        = setOf("photo", "video", "live_photo", otherLabel)
	shareRoles        = setOf(RolePrimary, RoleMotion, RoleEdited)
	shareTargetKinds  = setOf("folder", "immich")
	shareImporters    = setOf("unknown")
	// shareExts are the photo and video extensions the counting rules know (internal/source).
	shareExts = setOf("jpg", "jpeg", "jpe", "heic", "heif", "png", "gif", "webp", "avif", "bmp", "tif", "tiff",
		"ico", "dng", "cr2", "cr3", "nef", "nrw", "arw", "orf", "raf", "rw2", "pef", "srw", "raw",
		"mp4", "m4v", "mov", "3gp", "3g2", "avi", "mkv", "mts", "m2ts", "wmv", "webm", "mpg", "mpeg", "mp",
		"flv", "vob", "asf", "divx")

	// A release or test version; a Go pseudo-version carries a commit and a time, so it is not one.
	shareVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc|test|dev)(\.?[0-9]+)?)?$`)
	shareRules   = regexp.MustCompile(`^[0-9]{1,4}$`)
	shareContent = regexp.MustCompile(`^content/sha256/v[0-9]{1,3}$`)
)

func setOf(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func allowed(v string, set map[string]bool, label string) string {
	if set[v] {
		return v
	}
	return label
}

func allowedVersion(v string) string {
	if v == "devel" || shareVersion.MatchString(v) {
		return v
	}
	return "unknown"
}

func allowedRules(v string) string {
	if shareRules.MatchString(v) {
		return v
	}
	return otherLabel
}

func allowedAlgo(a string) string {
	if a == "sha256" || a == "sha1" || shareContent.MatchString(a) {
		return a
	}
	return otherLabel
}

// newRunID returns a random UUID version 4.
func newRunID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("receipt: no randomness for a run id: %v", err)) // crypto/rand does not fail on supported platforms
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// The wire form of a shareable copy: the fields a share receipt must not carry have no place in
// it, so a zero value cannot be mistaken for a real one (schema: run_shared, source_shared,
// totals_shared).
type shareDoc struct {
	Format        string      `json:"format"`
	SchemaVersion string      `json:"schema_version"`
	Run           shareRun    `json:"run"`
	Source        shareSource `json:"source"`
	Target        Target      `json:"target"`
	Checks        []Check     `json:"checks"`
	Totals        shareTotals `json:"totals"`
	Verdict       Verdict     `json:"verdict"`
	Items         []Item      `json:"items"`
}

type shareRun struct {
	ID        string    `json:"id"`
	Tool      shareTool `json:"tool"`
	Completed bool      `json:"completed"`
	Redaction Redaction `json:"redaction"`
	Options   Options   `json:"options"`
}

type shareTool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type shareSource struct {
	Kind          SourceKind  `json:"kind"`
	PartsCount    int         `json:"parts_count"`
	Parts         []sharePart `json:"parts"`
	EntriesTotal  int         `json:"entries_total"`
	SidecarsTotal int         `json:"sidecars_total"`
}

type sharePart struct {
	Number int        `json:"number"`
	Status PartStatus `json:"status"`
}

type shareTotals struct {
	Items               int          `json:"items"`
	Components          int          `json:"components"`
	ByStatus            StatusCounts `json:"by_status"`
	ByLevel             LevelCounts  `json:"by_level"`
	NeedsReview         int          `json:"needs_review"`
	TargetAssetsMatched int          `json:"target_assets_matched"`
}

// shareWire is the wire envelope of a shareable copy r, with its items left out.
func shareWire(r *Receipt) shareDoc {
	parts := make([]sharePart, len(r.Source.Parts))
	for i, p := range r.Source.Parts {
		parts[i] = sharePart{Number: p.Number, Status: p.Status}
	}
	t := r.Totals
	return shareDoc{
		Format: r.Format, SchemaVersion: r.SchemaVersion,
		Run: shareRun{ID: r.Run.ID, Tool: shareTool{Name: r.Run.Tool.Name, Version: r.Run.Tool.Version},
			Completed: r.Run.Completed, Redaction: r.Run.Redaction, Options: r.Run.Options},
		Source: shareSource{Kind: r.Source.Kind, PartsCount: r.Source.PartsCount, Parts: parts,
			EntriesTotal: r.Source.EntriesTotal, SidecarsTotal: r.Source.SidecarsTotal},
		Target: r.Target, Checks: r.Checks,
		Totals: shareTotals{Items: t.Items, Components: t.Components, ByStatus: t.ByStatus, ByLevel: t.ByLevel,
			NeedsReview: t.NeedsReview, TargetAssetsMatched: t.TargetAssetsMatched},
		Verdict: r.Verdict, Items: []Item{},
	}
}
