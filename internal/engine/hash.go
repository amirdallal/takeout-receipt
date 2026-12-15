package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/capture"
	"github.com/amirdallal/takeout-receipt/internal/fingerprint"
	"github.com/amirdallal/takeout-receipt/internal/match"
	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

// contentVersion is the version of fingerprint.Content sums (docs/DECISIONS.md D-022).
const contentVersion = 1

// sums is what one read of a file gives.
type sums struct {
	sha256  string
	content *source.ContentSum
	err     error
}

// hashReader reads r once: the SHA-256 of every byte and the content hash in the same pass.
func hashReader(r io.Reader) sums {
	h := sha256.New()
	tee := io.TeeReader(r, h)
	sum, kind, ok, err := fingerprint.Content(tee)
	if err != nil {
		return sums{err: err}
	}
	if _, err := io.Copy(io.Discard, tee); err != nil { // Content may stop early
		return sums{err: err}
	}
	s := sums{sha256: hex.EncodeToString(h.Sum(nil))}
	if ok {
		s.content = &source.ContentSum{Algo: "sha256", Kind: kind, Version: contentVersion, Sum: sum}
	}
	return s
}

func hashEntry(e source.Entry) sums {
	rc, err := e.Open()
	if err != nil {
		return sums{err: err}
	}
	defer rc.Close()
	s := hashReader(rc)
	if s.err != nil {
		s.err = &source.EntryError{Path: e.Path, Reason: source.ReasonUnreadable, Err: s.err}
	}
	return s
}

// sourceHasher hashes source entries, each at most once: Assemble asks for the SHA-256 of
// possible duplicates, and the fingerprint phase reuses those reads.
type sourceHasher struct {
	mu   sync.Mutex
	done map[string]sums
}

func entryKey(e source.Entry) string { return e.Part + "\x00" + e.Path }

func (h *sourceHasher) get(e source.Entry) sums {
	h.mu.Lock()
	s, ok := h.done[entryKey(e)]
	h.mu.Unlock()
	if ok {
		return s
	}
	s = hashEntry(e)
	h.mu.Lock()
	h.done[entryKey(e)] = s
	h.mu.Unlock()
	return s
}

// digest is source.Options.Digest.
func (h *sourceHasher) digest(_ context.Context, e source.Entry) (string, error) {
	s := h.get(e)
	return s.sha256, s.err
}

// fingerprintItems fills every component's digests and content hash. A zip part is read by one
// worker at a time; parts are read in parallel, and a folder's files are spread over the
// workers. It returns the read errors by component.
func (h *sourceHasher) fingerprintItems(ctx context.Context, items []source.Item, jobs int, obs Observer) (map[cref]error, error) {
	if jobs <= 0 {
		jobs = min(4, runtime.GOMAXPROCS(0))
	}
	lanes := map[string][]cref{}
	var order []string
	var total, bytesTotal int64
	for i, it := range items {
		for j, c := range it.Components {
			key := "zip:" + c.Entry.Part
			if c.Entry.Part == "" { // a folder source: spread files over the workers
				key = "folder:" + strconv.Itoa(i%jobs)
			}
			if _, ok := lanes[key]; !ok {
				order = append(order, key)
			}
			lanes[key] = append(lanes[key], cref{i, j})
			total++
			bytesTotal += c.Entry.Size
		}
	}
	work := make(chan []cref)
	errs := map[cref]error{}
	var mu sync.Mutex
	var done, bytesDone atomic.Int64
	var wg sync.WaitGroup
	for range jobs {
		wg.Go(func() {
			for lane := range work {
				for _, r := range lane {
					if ctx.Err() != nil {
						return
					}
					c := &items[r.i].Components[r.j]
					s := h.get(c.Entry)
					if s.err != nil {
						mu.Lock()
						errs[r] = s.err
						mu.Unlock()
					} else {
						c.Digests = map[string]string{"sha256": s.sha256}
						c.Content = s.content
					}
					emit(obs, Progress{Phase: PhaseFingerprint, Done: done.Add(1), Total: total,
						Bytes: bytesDone.Add(c.Entry.Size), BytesTotal: bytesTotal})
				}
			}
		})
	}
send:
	for _, k := range order {
		select {
		case work <- lanes[k]:
		case <-ctx.Done():
			break send
		}
	}
	close(work)
	wg.Wait()
	return errs, ctx.Err()
}

// targetReader computes target-side fingerprints and capture times, each asset read at most
// once per kind of read, and only when the matcher asks (candidates only).
type targetReader struct {
	t     target.Target
	mu    sync.Mutex
	fps   map[string]sums
	times map[string]timeOK
	src   map[string]timeOK
}

type timeOK struct {
	t  time.Time
	ok bool
}

func newTargetReader(t target.Target) *targetReader {
	return &targetReader{t: t, fps: map[string]sums{}, times: map[string]timeOK{}, src: map[string]timeOK{}}
}

func (r *targetReader) fingerprint(ctx context.Context, a target.Asset) (match.Fingerprint, error) {
	r.mu.Lock()
	s, ok := r.fps[a.Ref]
	r.mu.Unlock()
	if !ok {
		rc, err := r.t.Open(ctx, a.Ref)
		if err != nil {
			s = sums{err: err}
		} else {
			s = hashReader(rc)
			rc.Close()
		}
		r.mu.Lock()
		r.fps[a.Ref] = s
		r.mu.Unlock()
	}
	return match.Fingerprint{SHA256: s.sha256, Content: s.content}, s.err
}

// captureTimes reads the capture time recorded in the files on both sides (EXIF), so both
// are wall-clock readings of the same kind (internal/capture).
func (r *targetReader) captureTimes(ctx context.Context, _ *source.Item, c *source.Component, a target.Asset) (time.Time, time.Time, bool) {
	src := r.cached(r.src, entryKey(c.Entry), func() (io.ReadCloser, error) { return c.Entry.Open() })
	dst := r.cached(r.times, a.Ref, func() (io.ReadCloser, error) { return r.t.Open(ctx, a.Ref) })
	return src.t, dst.t, src.ok && dst.ok
}

func (r *targetReader) cached(m map[string]timeOK, key string, open func() (io.ReadCloser, error)) timeOK {
	r.mu.Lock()
	v, ok := m[key]
	r.mu.Unlock()
	if ok {
		return v
	}
	if rc, err := open(); err == nil {
		v.t, v.ok = capture.Time(rc)
		rc.Close()
	}
	r.mu.Lock()
	m[key] = v
	r.mu.Unlock()
	return v
}

func emit(obs Observer, e Event) {
	if obs != nil {
		obs.Event(e)
	}
}
