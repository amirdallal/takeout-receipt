package engine

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
const contentVersion = fingerprint.Version

// maxJobs caps the hashing workers, whatever --jobs asks for.
const maxJobs = 64

// sums is what one read of a file gives: both hashes and the capture time, so no file is read
// twice for them (docs/DECISIONS.md D-029).
type sums struct {
	sha256  string
	content *source.ContentSum
	still   string        // a Motion Photo's still-picture sum
	stamp   capture.Stamp // the time recorded in the file
	stampOK bool
	partial bool // only the start was read (a scanned file in no format the content hash reads)
	err     error
}

// ctxReader stops a read as soon as ctx is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// headBuffer keeps the first capture.MaxScan bytes written to it.
type headBuffer struct{ bytes.Buffer }

func (h *headBuffer) Write(p []byte) (int, error) {
	if room := capture.MaxScan - h.Len(); room > 0 {
		h.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// hashReader reads r once: the SHA-256 of every byte, the content hash and the capture time in
// the same pass.
func hashReader(ctx context.Context, r io.Reader) sums {
	h := sha256.New()
	var head headBuffer
	tee := io.TeeReader(ctxReader{ctx, r}, io.MultiWriter(h, &head))
	res, err := fingerprint.Sums(tee)
	if err != nil {
		return sums{err: err}
	}
	if _, err := io.Copy(io.Discard, tee); err != nil { // Content may stop early
		return sums{err: err}
	}
	s := sums{sha256: hex.EncodeToString(h.Sum(nil)), still: res.Still}
	if res.OK {
		s.content = &source.ContentSum{Algo: "sha256", Kind: res.Kind, Version: contentVersion, Sum: res.Sum}
	}
	s.stamp, s.stampOK = capture.Read(bytes.NewReader(head.Bytes()))
	return s
}

func hashEntry(ctx context.Context, e source.Entry) sums {
	rc, err := e.Open()
	if err != nil {
		return sums{err: err}
	}
	defer rc.Close()
	s := hashReader(ctx, rc)
	if s.err != nil && ctx.Err() == nil {
		s.err = &source.EntryError{Path: e.Path, Reason: source.ReasonUnreadable, Err: s.err}
	}
	return s
}

func cancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// sourceHasher hashes source entries, each at most once: Assemble asks for the SHA-256 of
// possible duplicates, and the fingerprint phase reuses those reads. Entries whose part and
// path are shared with another entry (a zip storing one name twice) are never cached by that
// key: each is hashed on its own.
type sourceHasher struct {
	ctx  context.Context
	mu   sync.Mutex
	done map[string]sums
	dup  map[string]bool            // entry keys held by more than one entry
	comp map[*source.Component]sums // what the fingerprint phase read, per component
}

func newSourceHasher(ctx context.Context, entries []source.Entry) *sourceHasher {
	h := &sourceHasher{ctx: ctx, done: map[string]sums{}, dup: map[string]bool{}, comp: map[*source.Component]sums{}}
	seen := map[string]bool{}
	for _, e := range entries {
		k := entryKey(e)
		if seen[k] {
			h.dup[k] = true
		}
		seen[k] = true
	}
	return h
}

func entryKey(e source.Entry) string { return e.Part + "\x00" + e.Path }

func (h *sourceHasher) get(e source.Entry) sums {
	k := entryKey(e)
	h.mu.Lock()
	s, ok := h.done[k]
	dup := h.dup[k]
	h.mu.Unlock()
	if ok {
		return s
	}
	s = hashEntry(h.ctx, e)
	if !dup && !cancelled(s.err) {
		h.mu.Lock()
		h.done[k] = s
		h.mu.Unlock()
	}
	return s
}

// digest is source.Options.Digest.
func (h *sourceHasher) digest(_ context.Context, e source.Entry) (string, error) {
	s := h.get(e)
	return s.sha256, s.err
}

// of returns what the fingerprint phase read for component c.
func (h *sourceHasher) of(c *source.Component) (sums, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.comp[c]
	return s, ok
}

// stillSum is match.Input.StillSum.
func (h *sourceHasher) stillSum(c *source.Component) string {
	s, _ := h.of(c)
	return s.still
}

// workers is how many hashing goroutines to start: never more than the lanes to read, nor than
// maxJobs.
func workers(jobs, lanes int) int { return max(0, min(jobs, lanes, maxJobs)) }

// fingerprintItems fills every component's digests and content hash. A zip part is read by one
// worker at a time; parts are read in parallel, and a folder's files are spread over the
// workers. It returns the read errors by component.
func (h *sourceHasher) fingerprintItems(ctx context.Context, items []source.Item, jobs int, obs Observer) (map[cref]error, error) {
	if jobs <= 0 {
		jobs = min(4, runtime.GOMAXPROCS(0))
	}
	jobs = min(jobs, maxJobs)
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
	errs := map[cref]error{}
	n := workers(jobs, len(order))
	if n == 0 {
		return errs, ctx.Err()
	}
	work := make(chan []cref)
	var mu sync.Mutex
	var done, bytesDone atomic.Int64
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			for lane := range work {
				for _, r := range lane {
					if ctx.Err() != nil {
						return
					}
					c := &items[r.i].Components[r.j]
					s := h.get(c.Entry)
					h.mu.Lock()
					h.comp[c] = s
					h.mu.Unlock()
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
// once, and only when the matcher asks (candidates only).
type targetReader struct {
	t   target.Target
	src *sourceHasher
	mu  sync.Mutex
	fps map[string]sums
}

func newTargetReader(t target.Target, src *sourceHasher) *targetReader {
	return &targetReader{t: t, src: src, fps: map[string]sums{}}
}

func (r *targetReader) cached(ref string) (sums, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.fps[ref]
	return s, ok
}

func (r *targetReader) store(ref string, s sums) sums {
	if !cancelled(s.err) { // a read cut short by cancellation says nothing about the file
		r.mu.Lock()
		r.fps[ref] = s
		r.mu.Unlock()
	}
	return s
}

func toMatch(s sums) (match.Fingerprint, error) {
	return match.Fingerprint{SHA256: s.sha256, Content: s.content, Still: s.still}, s.err
}

// full returns the sums of a whole read of asset a.
func (r *targetReader) full(ctx context.Context, a target.Asset) sums {
	if s, ok := r.cached(a.Ref); ok && !s.partial {
		return s
	}
	rc, err := r.t.Open(ctx, a.Ref)
	if err != nil {
		return r.store(a.Ref, sums{err: err})
	}
	defer rc.Close()
	return r.store(a.Ref, hashReader(ctx, rc))
}

// fingerprint is match.Input.Fingerprint.
func (r *targetReader) fingerprint(ctx context.Context, a target.Asset) (match.Fingerprint, error) {
	return toMatch(r.full(ctx, a))
}

// scan is match.Input.Scan for a local folder: it looks at the first bytes and reads the rest
// only of a file in a format the content hash reads, whatever its name (B-5). Of a file whose
// start is a format capture times are read from, it keeps that time.
func (r *targetReader) scan(ctx context.Context, a target.Asset) (match.Fingerprint, error) {
	if s, ok := r.cached(a.Ref); ok {
		return toMatch(s)
	}
	rc, err := r.t.Open(ctx, a.Ref)
	if err != nil {
		return toMatch(r.store(a.Ref, sums{err: err}))
	}
	defer rc.Close()
	br := bufio.NewReaderSize(ctxReader{ctx, rc}, 64<<10)
	head, err := br.Peek(16)
	if err != nil && err != io.EOF {
		return toMatch(r.store(a.Ref, sums{err: err}))
	}
	if fingerprint.Detect(head) {
		return toMatch(r.store(a.Ref, hashReader(ctx, br)))
	}
	s := sums{partial: true}
	if capture.Detect(head) {
		s.stamp, s.stampOK = capture.Read(br)
	}
	s.err = ctx.Err()
	return toMatch(r.store(a.Ref, s))
}

// captureTimes reads the times recorded in the files on both sides (EXIF), from the reads that
// hashed them, and compares only like with like (capture.Comparable, docs/DECISIONS.md D-031).
func (r *targetReader) captureTimes(ctx context.Context, _ *source.Item, c *source.Component, a target.Asset) (time.Time, time.Time, bool) {
	src, ok := r.src.of(c)
	if !ok || !src.stampOK {
		return time.Time{}, time.Time{}, false
	}
	dst, ok := r.cached(a.Ref)
	if !ok {
		dst = r.full(ctx, a)
	}
	if !dst.stampOK {
		return time.Time{}, time.Time{}, false
	}
	return capture.Comparable(src.stamp, dst.stamp)
}

func emit(obs Observer, e Event) {
	if obs != nil {
		obs.Event(e)
	}
}
