package engine

import (
	"bufio"
	"context"
	"io"
	"sync"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/capture"
	"github.com/amirdallal/takeout-receipt/internal/fingerprint"
	"github.com/amirdallal/takeout-receipt/internal/match"
	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
)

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
