package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/match"
	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
	"github.com/amirdallal/takeout-receipt/internal/target/folder"
)

// run is the data flow of docs/ARCHITECTURE.md: discover, inventory, fingerprint, index the
// target, match. What it learns stays in b, so a run that stops still yields a receipt.
func (b *builder) run(ctx context.Context, obs Observer) error {
	emit(obs, PhaseStarted{PhaseDiscover})
	src, err := source.Open(ctx, b.cfg.TakeoutPath)
	if err != nil {
		return err
	}
	defer src.Close()
	b.opened, b.desc, b.parts = true, src.Describe(), src.Parts()

	var entries []source.Entry
	for e, err := range src.Entries(ctx) {
		var ee *source.EntryError
		switch {
		case errors.As(err, &ee):
			b.entries++
			if !notAnItem(ee.Path) {
				b.entryErrs = append(b.entryErrs, ee)
			}
		case err != nil:
			return err
		default:
			entries = append(entries, e)
		}
	}
	b.entries += len(entries)
	h := &sourceHasher{done: map[string]sums{}}
	inv, err := source.Assemble(ctx, entries, source.Options{Digest: h.digest})
	if err != nil {
		return err
	}
	b.inv = inv

	b.tried = true
	tgt, err := openTarget(ctx, b.cfg.Target)
	if err != nil {
		return err
	}
	defer tgt.Close()
	b.tdesc = tgt.Describe()

	emit(obs, PhaseStarted{PhaseFingerprint})
	if b.readErrs, err = h.fingerprintItems(ctx, inv.Items, b.cfg.Jobs, obs); err != nil {
		return err
	}

	emit(obs, PhaseStarted{PhaseIndex})
	assets, err := b.list(ctx, tgt, obs)
	if err != nil {
		return err
	}
	b.reachable = true

	emit(obs, PhaseStarted{PhaseMatch})
	in := match.Input{
		Items: inv.Items, Assets: assets, Capabilities: b.tdesc.Capabilities,
		ProbableTolerance: b.cfg.ProbableToleranceSeconds,
	}
	for _, l := range b.levels {
		in.Levels = append(in.Levels, match.Level(l))
	}
	tr := newTargetReader(tgt)
	caps := b.tdesc.Capabilities
	if slices.Contains(caps, target.CapBytes) {
		in.Fingerprint = tr.fingerprint
		in.CaptureTimes = tr.captureTimes
		if b.tdesc.Kind == folder.Kind { // local: reading every unmatched media file is fine (D-030)
			in.ContentScan = contentFormat
		}
	}
	if slices.Contains(caps, target.CapCaptureTime) {
		in.CaptureTimes = reportedTimes
	}
	if b.results, err = (match.Default{}).Match(ctx, in); err != nil {
		b.results = nil
		return err
	}
	emit(obs, PhaseStarted{PhaseCheck})
	b.completed = true
	return nil
}

// list reads the target's listing. A file that cannot be listed is counted (unmatched items
// then cannot be called lost); a failure of the whole listing ends the run.
func (b *builder) list(ctx context.Context, t target.Target, obs Observer) ([]target.Asset, error) {
	var out []target.Asset
	for a, err := range t.Assets(ctx) {
		var ae *target.AccessError
		switch {
		case errors.As(err, &ae):
			return nil, err
		case err != nil:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if b.listErrs++; b.listErrs == 1 {
				emit(obs, Warning{Code: WarnTargetPartial})
			}
			continue
		}
		out = append(out, a)
		b.assets++
		if b.assets%1000 == 0 {
			emit(obs, Progress{Phase: PhaseIndex, Done: int64(b.assets)})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// reportedTimes compares a sidecar's capture time with one the target reports: both absolute.
func reportedTimes(_ context.Context, it *source.Item, _ *source.Component, a target.Asset) (src, dst time.Time, ok bool) {
	return it.TakenAt, a.CapturedAt, !it.TakenAt.IsZero() && !a.CapturedAt.IsZero()
}

// contentExts are the extensions of the formats fingerprint.Content hashes (it detects the
// format by its bytes; the extension only decides which files are worth reading).
var contentExts = map[string]bool{
	"jpg": true, "jpeg": true, "jpe": true, "jfif": true, "png": true, "gif": true, "webp": true,
	"heic": true, "heif": true, "avif": true, "mp4": true, "m4v": true, "mov": true, "qt": true,
	"3gp": true, "3g2": true,
}

func contentFormat(a target.Asset) bool { return contentExts[extOf(a.Path)] }

// notAnItem reports whether an unreadable entry would not have been an item anyway.
func notAnItem(p string) bool {
	l := strings.ToLower(p)
	return strings.HasSuffix(l, ".json") || strings.HasSuffix(l, ".html") || strings.HasSuffix(l, ".htm")
}
