// Package render turns a finished receipt into bytes: JSON (the contract itself) and the
// single-file HTML report. A renderer depends only on package receipt, so any receipt written by
// any earlier version can be re-rendered, and it receives an already-redacted receipt when the
// user asked for a shareable copy, so it cannot leak what it never sees.
//
// Human-facing renderers follow the wording rules of docs/RECEIPT-CODES.md §5.
package render

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// Options adjust how a receipt is presented. They never change what it says.
type Options struct {
	Locale   string // BCP 47 tag, e.g. "en", "de"; "" means "en"
	TimeZone string // IANA name used to show times; "" means UTC
	RowCap   int    // matched rows embedded before the report points to the JSON; 0 means default
}

// Renderer writes one presentation of a receipt.
type Renderer interface {
	Name() string      // registered name, e.g. "json", "html"
	MediaType() string // e.g. "application/json"
	FileExt() string   // e.g. ".json"
	Render(ctx context.Context, w io.Writer, r *receipt.Receipt, o Options) error
}

var (
	mu        sync.RWMutex
	renderers = map[string]Renderer{}
)

func init() {
	Register(JSON{})
	Register(HTML{})
}

// Register makes a renderer available. It panics on a duplicate name.
func Register(r Renderer) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := renderers[r.Name()]; dup {
		panic(fmt.Sprintf("render: %q registered twice", r.Name()))
	}
	renderers[r.Name()] = r
}

// Lookup returns the renderer registered under name.
func Lookup(name string) (Renderer, bool) {
	mu.RLock()
	defer mu.RUnlock()
	r, ok := renderers[name]
	return r, ok
}

// Names returns the registered renderer names, sorted.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(renderers))
	for n := range renderers {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// JSON writes the receipt itself, validated by receipt.Encode.
type JSON struct{}

// Name implements Renderer.
func (JSON) Name() string { return "json" }

// MediaType implements Renderer.
func (JSON) MediaType() string { return "application/json" }

// FileExt implements Renderer.
func (JSON) FileExt() string { return ".json" }

// Render implements Renderer.
func (JSON) Render(_ context.Context, w io.Writer, r *receipt.Receipt, _ Options) error {
	return receipt.Encode(w, r)
}
