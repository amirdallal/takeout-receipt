package engine

import (
	"crypto/rand"
	"fmt"
	"path"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/buildinfo"
	"github.com/amirdallal/takeout-receipt/internal/importer"
	"github.com/amirdallal/takeout-receipt/internal/match"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

// Check ids and details (docs/RECEIPT-CODES.md §2).
const (
	CheckPartsSequence  = "archive.parts_sequence"
	CheckPartsReadable  = "archive.parts_readable"
	CheckOrphanSidecars = "archive.orphan_sidecars"
	CheckSidecarPairing = "archive.sidecar_pairing"
	CheckUserCount      = "archive.user_count"
	CheckTargetReach    = "run.target_reachable"
	CheckRunCompleted   = "run.completed"
	// Added by the 2026-12-15 audit fixes (TKR-F2).
	CheckOtherSeries      = "archive.other_series"
	CheckMetadataReadable = "archive.metadata_readable"
	CheckLivePairing      = "archive.live_pairing"
	CheckPhotosScope      = "archive.photos_scope"

	detailTrailingParts   = "trailing_parts_undetectable"
	detailSameName        = "same_name_sidecars_differ"
	detailSidecarsDiffer  = "sidecars_differ"
	detailOtherSeries     = "other_series_not_read"
	detailCountUnreliable = "count_unreliable"
	detailAmbiguousLive   = "ambiguous_live_pairs"
	detailScopeUnsure     = "products_not_told_apart"
	reasonRunIncomplete   = "run_incomplete"
)

type cref struct{ i, j int }

// builder collects what a run learned and turns it into a receipt. Every field may be empty:
// a run that stops early still gets a receipt that says what it knew.
type builder struct {
	cfg       Config
	prof      importer.Profile
	levels    []receipt.Level
	started   time.Time
	desc      source.Description
	opened    bool // the source opened
	parts     []source.Part
	entries   int
	entryErrs []*source.EntryError // entries that could not be read at all
	inv       *source.Inventory
	readErrs  map[cref]error
	tdesc     target.Description
	tried     bool // the target was opened or listed
	reachable bool
	assets    int
	listErrs  int
	results   [][]match.Result
	completed bool
}

var safeName = regexp.MustCompile(`^[^/\\@?#:]+$`)

func (b *builder) build() *receipt.Receipt {
	bi := buildinfo.Get()
	r := &receipt.Receipt{
		Format: receipt.Format, SchemaVersion: receipt.SchemaVersion,
		Run: receipt.Run{
			ID:         uuid4(),
			Tool:       receipt.Tool{Name: buildinfo.Name, Version: bi.Version, Commit: bi.Commit},
			Platform:   receipt.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH},
			StartedAt:  b.started,
			FinishedAt: time.Now().UTC().Truncate(time.Second),
			Completed:  b.completed,
			Redaction:  receipt.RedactionNone,
			Options: receipt.Options{
				Levels:                       b.levels,
				ProbableTimeToleranceSeconds: b.cfg.ProbableToleranceSeconds,
				ImporterProfile:              receipt.ImporterProfile{Name: b.prof.Name(), RulesVersion: b.prof.RulesVersion()},
				RulesVersion:                 source.RulesVersion,
			},
		},
		Source: b.source(),
		Target: receipt.Target{Kind: b.tdesc.Kind, AssetsTotal: b.assets, Capabilities: []string{}},
		Checks: b.checks(),
		Items:  b.items(),
	}
	if r.Target.Kind == "" {
		r.Target.Kind = b.cfg.Target.Kind
	}
	if safeName.MatchString(b.tdesc.Name) {
		r.Target.Name = b.tdesc.Name
	}
	for _, c := range b.tdesc.Capabilities {
		r.Target.Capabilities = append(r.Target.Capabilities, string(c))
	}
	receipt.Derive(r)
	return r
}

func (b *builder) source() receipt.Source {
	s := receipt.Source{Kind: receipt.SourceKind(b.desc.Kind), Parts: []receipt.Part{}, EntriesTotal: b.entries}
	if s.Kind == "" {
		s.Kind = receipt.SourceZips
		if strings.HasSuffix(b.cfg.TakeoutPath, "/") || strings.HasSuffix(b.cfg.TakeoutPath, `\`) || path.Ext(b.cfg.TakeoutPath) == "" {
			s.Kind = receipt.SourceFolder
		}
	}
	if safeName.MatchString(b.desc.Name) {
		s.Name = b.desc.Name
	}
	s.ExportStamp = b.desc.ExportStamp
	for _, n := range b.desc.OtherSeriesParts {
		if safeName.MatchString(n) {
			s.OtherSeriesParts = append(s.OtherSeriesParts, n)
		}
	}
	for _, p := range b.parts {
		st := receipt.PartRead
		if !p.Readable {
			st = receipt.PartUnreadable
		}
		s.Parts = append(s.Parts, receipt.Part{Number: p.Number, Name: p.Name, SizeBytes: p.Size, Status: st})
	}
	s.PartsCount = len(s.Parts)
	if b.inv != nil {
		s.SidecarsTotal = b.inv.Counts.Sidecars
	}
	return s
}

func count(n int) *int64 { v := int64(n); return &v }

func (b *builder) checks() []receipt.Check {
	notRun := func(id string) receipt.Check { return receipt.Check{ID: id, Status: receipt.CheckNotRun} }
	var out []receipt.Check
	switch {
	case !b.opened || b.desc.Kind != source.KindZips:
		out = append(out, notRun(CheckPartsSequence), notRun(CheckPartsReadable))
	default:
		missing, highest := source.MissingParts(b.parts)
		seq := receipt.Check{ID: CheckPartsSequence, Status: receipt.CheckPass, Detail: detailTrailingParts,
			Observed: count(len(b.parts)), Expected: count(highest)}
		if len(missing) > 0 {
			seq.Status, seq.Detail = receipt.CheckFail, ""
		}
		unreadable := 0
		for _, p := range b.parts {
			if !p.Readable {
				unreadable++
			}
		}
		rd := receipt.Check{ID: CheckPartsReadable, Status: receipt.CheckPass, Observed: count(unreadable), Expected: count(0)}
		if unreadable > 0 {
			rd.Status = receipt.CheckFail
		}
		// Another series with the same prefix and stamp was not read (B-1): the receipt cannot
		// speak for it, so the export check fails. Its part names are in the source description.
		other := len(b.desc.OtherSeriesParts)
		series := receipt.Check{ID: CheckOtherSeries, Status: receipt.CheckPass, Observed: count(other), Expected: count(0)}
		if other > 0 {
			series.Status, series.Detail = receipt.CheckFail, detailOtherSeries
		}
		out = append(out, seq, rd, series)
	}
	if !b.opened || b.desc.Kind != source.KindZips {
		out = append(out, notRun(CheckOtherSeries))
	}
	if b.inv == nil {
		out = append(out, notRun(CheckOrphanSidecars), notRun(CheckSidecarPairing), notRun(CheckMetadataReadable),
			notRun(CheckLivePairing), notRun(CheckPhotosScope), notRun(CheckUserCount))
	} else {
		c := b.inv.Counts
		pairing := detailSameName
		if c.SidecarConflicts > 0 {
			pairing = detailSidecarsDiffer
		}
		scope := receipt.Check{ID: CheckPhotosScope, Status: receipt.CheckPass}
		if b.inv.ScopeUnsure {
			scope.Status, scope.Detail = receipt.CheckWarn, detailScopeUnsure
		}
		out = append(out,
			countCheck(CheckOrphanSidecars, c.Orphans, ""),
			countCheck(CheckSidecarPairing, c.MetadataUncertain, pairing),
			countCheck(CheckMetadataReadable, c.BadMetadata, ""),
			countCheck(CheckLivePairing, c.AmbiguousLive, detailAmbiguousLive),
			scope, b.userCount())
	}
	reach := notRun(CheckTargetReach)
	if b.tried {
		reach.Status = receipt.CheckFail
		if b.reachable {
			reach.Status = receipt.CheckPass
		}
	}
	done := receipt.Check{ID: CheckRunCompleted, Status: receipt.CheckPass}
	if !b.completed {
		done.Status = receipt.CheckFail
	}
	return append(out, reach, done)
}

// userCount compares the number the user entered with the receipt's own item count: every item
// of the inventory plus the error row of every entry that could not be read (rows.go), so the
// check and totals.items always agree (A-25). When entries or parts could not be read, the true
// count is not known: the check warns (detail count_unreliable) even if the numbers agree.
func (b *builder) userCount() receipt.Check {
	n := b.cfg.UserCount
	if n == nil {
		return receipt.Check{ID: CheckUserCount, Status: receipt.CheckNotRun}
	}
	items := len(b.inv.Items) + len(b.entryErrs)
	c := receipt.Check{ID: CheckUserCount, Status: receipt.CheckPass, Observed: count(items), Expected: count(int(*n))}
	if int64(items) != *n {
		c.Status = receipt.CheckWarn
	}
	missing, _ := source.MissingParts(b.parts)
	unreliable := len(b.entryErrs) > 0 || len(missing) > 0
	for _, p := range b.parts {
		unreliable = unreliable || !p.Readable
	}
	if unreliable {
		c.Status, c.Detail = receipt.CheckWarn, detailCountUnreliable
	}
	return c
}

// countCheck is pass at 0 and warn (with detail) above, observed n against expected 0.
func countCheck(id string, n int, detail string) receipt.Check {
	c := receipt.Check{ID: id, Status: receipt.CheckPass, Observed: count(n), Expected: count(0)}
	if n > 0 {
		c.Status, c.Detail = receipt.CheckWarn, detail
	}
	return c
}

func uuid4() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
