package engine

import (
	"context"
	"sync"

	"github.com/amirdallal/takeout-receipt/internal/target"
)

// prefetcher is match.Input.Prefetch: it reads the target assets the matcher is about to ask
// for over the same number of workers as the export side (B-16), and keeps each read in r. The
// matcher then asks for them one by one in its own order and gets the kept reads, so each asset
// is still opened once and the results do not depend on which worker finished first.
func (r *targetReader) prefetcher(jobs int) func(context.Context, []target.Asset, bool) {
	jobs = jobCount(jobs)
	return func(ctx context.Context, assets []target.Asset, scan bool) {
		n := workers(jobs, len(assets))
		if n == 0 {
			return
		}
		work := make(chan target.Asset)
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() {
				for a := range work {
					if ctx.Err() != nil {
						continue // drain: the matcher sees the cancellation itself
					}
					if scan {
						r.scan(ctx, a)
					} else {
						r.full(ctx, a)
					}
				}
			})
		}
	send:
		for _, a := range assets {
			select {
			case work <- a:
			case <-ctx.Done():
				break send
			}
		}
		close(work)
		wg.Wait()
	}
}
