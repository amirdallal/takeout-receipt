package render

import (
	"bufio"
	"context"
	_ "embed"
	"html/template"
	"io"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

//go:embed html.tmpl
var htmlSource string

// htmlTemplate is parsed once. It is html/template, never text/template: file and album names
// are untrusted input and are escaped for the context they land in.
var htmlTemplate = template.Must(template.New("receipt").Parse(htmlSource))

// HTML writes the single-file report a non-technical reader can open: one file with inline CSS,
// no scripts, no images, no network loads (a Content-Security-Policy forbids them), light and
// dark by the reader's system setting, and a clean printout. It reads only the receipt, so it
// works the same on a shareable (redacted) copy, which simply has no names to show.
type HTML struct{}

// Name implements Renderer.
func (HTML) Name() string { return "html" }

// MediaType implements Renderer.
func (HTML) MediaType() string { return "text/html; charset=utf-8" }

// FileExt implements Renderer.
func (HTML) FileExt() string { return ".html" }

// Render implements Renderer. Options.Locale is accepted for the future; English is the only
// catalogue today. Options.TimeZone sets how dates are shown; Options.RowCap caps the list of
// found items (items that need a look are always listed in full).
func (HTML) Render(ctx context.Context, w io.Writer, r *receipt.Receipt, o Options) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bw := bufio.NewWriter(w)
	if err := htmlTemplate.Execute(bw, buildView(r, o)); err != nil {
		return err
	}
	return bw.Flush()
}
