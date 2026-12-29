// Package engine runs one check. It is the core library the command line calls. It never
// prints, never exits, never parses flags and never reads environment variables; everything it
// needs arrives in Config, and everything it reports leaves through the returned receipt, the
// error, and the Observer.
package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/importer"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
	"github.com/amirdallal/takeout-receipt/internal/target/folder"
)

// Config is everything one run needs.
type Config struct {
	TakeoutPath string // a zip part (siblings are found by name) or an extracted folder
	Target      TargetConfig
	Levels      []receipt.Level // enabled match levels; empty means all three
	// ProbableToleranceSeconds is the capture-time tolerance for probable matches.
	ProbableToleranceSeconds int
	Importer                 string // importer profile name; "" means "unknown"
	UserCount                *int64 // the number the user entered from Google, if any
	Jobs                     int    // hashing workers; 0 means min(4, GOMAXPROCS)
}

// TargetConfig selects and configures the target.
type TargetConfig struct {
	Kind   string // a registered target kind; "" means "folder"
	Values target.Values
}

// FolderTarget is the TargetConfig for a plain folder.
func FolderTarget(path string) TargetConfig {
	return TargetConfig{Kind: folder.Kind, Values: target.Values{Plain: map[string]string{folder.FieldPath: path}}}
}

// Plan is the preflight result, shown before a long run starts.
type Plan struct {
	SourceKind  source.Kind
	PartsFound  int
	PartGaps    []int // missing part numbers between 1 and the highest found
	Entries     int
	BytesToHash int64 // bytes of every entry that is not JSON or HTML
	TargetKind  string
}

// Phase names a stage of the run.
type Phase string

// Run phases.
const (
	PhaseDiscover    Phase = "discover"
	PhaseFingerprint Phase = "fingerprint"
	PhaseIndex       Phase = "index_target"
	PhaseMatch       Phase = "match"
	PhaseCheck       Phase = "check"
)

// Event is one progress event. The concrete types are below.
type Event interface{ event() }

// PhaseStarted is sent when a phase begins.
type PhaseStarted struct{ Phase Phase }

// Progress is sent within a phase. Totals are 0 when unknown.
type Progress struct {
	Phase             Phase
	Done, Total       int64
	Bytes, BytesTotal int64
}

// ItemResolved is sent when an item's status is final.
type ItemResolved struct {
	ItemID string
	Status receipt.Status
}

// Warning is a non-fatal problem worth showing now, as a receipt-safe code.
type Warning struct{ Code string }

func (PhaseStarted) event() {}
func (Progress) event()     {}
func (ItemResolved) event() {}
func (Warning) event()      {}

// Observer receives progress events. The engine calls Event from worker goroutines:
// implementations must be safe for concurrent use and must not block.
type Observer interface {
	Event(Event)
}

// WarnTargetPartial is sent when part of the target could not be listed.
const WarnTargetPartial = "target_listing_partial"

// ErrConfig wraps a configuration the engine cannot run with (no receipt is produced).
var ErrConfig = errors.New("engine: bad configuration")

// NotStartedError wraps the error of a run that could not open the export or the target, so it
// checked nothing. A cancelled run never returns one. Its text is the wrapped error's.
type NotStartedError struct{ Err error }

func (e *NotStartedError) Error() string { return e.Err.Error() }
func (e *NotStartedError) Unwrap() error { return e.Err }

// notStarted marks an error from opening an input, unless opening was only interrupted.
func notStarted(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return &NotStartedError{Err: err}
}

// Preflight runs the fast check before a long run: parts and gaps, entries and bytes to hash,
// and whether the target can be opened. It reads zip directories and folder listings only.
func Preflight(ctx context.Context, cfg Config) (*Plan, error) {
	src, err := source.Open(ctx, cfg.TakeoutPath)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	p := &Plan{SourceKind: src.Describe().Kind, PartsFound: len(src.Parts())}
	p.PartGaps, _ = source.MissingParts(src.Parts())
	for e, err := range src.Entries(ctx) {
		if err != nil {
			var ee *source.EntryError
			if errors.As(err, &ee) {
				continue
			}
			return nil, err
		}
		p.Entries++
		if l := strings.ToLower(e.Path); !strings.HasSuffix(l, ".json") && !strings.HasSuffix(l, ".html") {
			p.BytesToHash += e.Size
		}
	}
	t, err := openTarget(ctx, cfg.Target)
	if err != nil {
		return nil, err
	}
	p.TargetKind = t.Describe().Kind
	return p, t.Close()
}

// Run performs the check and returns the full (never redacted) receipt with totals and verdict
// derived. On a fatal error or cancellation it returns an incomplete receipt and the error; the
// error is a *NotStartedError when the export or the target could not be opened. A
// configuration error returns no receipt and an error wrapping ErrConfig. obs may be nil.
func Run(ctx context.Context, cfg Config, obs Observer) (*receipt.Receipt, error) {
	prof, ok := importer.Lookup(cfg.Importer)
	if !ok {
		return nil, fmt.Errorf("%w: unknown importer profile %q", ErrConfig, cfg.Importer)
	}
	levels, err := levelsOf(cfg.Levels)
	if err != nil {
		return nil, err
	}
	b := &builder{cfg: cfg, prof: prof, levels: levels, started: time.Now().UTC().Truncate(time.Second)}
	if err := b.run(ctx, obs); err != nil {
		return b.build(), err
	}
	r := b.build()
	for _, it := range r.Items {
		emit(obs, ItemResolved{ItemID: it.ID, Status: it.Status})
	}
	return r, nil
}

func levelsOf(ls []receipt.Level) ([]receipt.Level, error) {
	all := []receipt.Level{receipt.LevelExact, receipt.LevelContent, receipt.LevelProbable}
	if len(ls) == 0 {
		return all, nil
	}
	var out []receipt.Level
	for _, l := range all { // keep the strongest-first order, drop duplicates
		for _, x := range ls {
			if x == l {
				out = append(out, l)
				break
			}
		}
	}
	for _, x := range ls {
		if x != receipt.LevelExact && x != receipt.LevelContent && x != receipt.LevelProbable {
			return nil, fmt.Errorf("%w: unknown match level %q", ErrConfig, x)
		}
	}
	return out, nil
}

func openTarget(ctx context.Context, tc TargetConfig) (target.Target, error) {
	kind := tc.Kind
	if kind == "" {
		kind = folder.Kind
	}
	f, ok := target.Lookup(kind)
	if !ok {
		return nil, fmt.Errorf("%w: %w %q", ErrConfig, target.ErrUnknownKind, kind)
	}
	return f.Open(ctx, tc.Values)
}
