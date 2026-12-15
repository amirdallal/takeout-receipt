package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/render"
)

// writeAtomic writes through a temporary file, so a failed write leaves nothing behind and an
// old file is replaced only by a complete one. The temporary file is a new one that
// os.CreateTemp made in the destination folder, readable by its owner only: no existing file,
// and nothing a link points to, is ever opened for writing or removed (review A, F-1).
func writeAtomic(path string, write func(io.Writer) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	if err := write(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writeReceipt validates and writes r: a receipt that fails validation is never written.
func writeReceipt(path string, r *receipt.Receipt) error {
	return writeAtomic(path, func(w io.Writer) error { return receipt.Encode(w, r) })
}

// writeHTML writes the single-file report of r.
func writeHTML(ctx context.Context, path string, r *receipt.Receipt) error {
	return writeAtomic(path, func(w io.Writer) error { return render.HTML{}.Render(ctx, w, r, render.Options{}) })
}

func stem(out string) string { return strings.TrimSuffix(out, filepath.Ext(out)) }

func sharePath(out string) string { return stem(out) + ".share.json" }

// htmlPath is where the report goes when --html is not given: next to the receipt.
func htmlPath(out string) string { return stem(out) + ".html" }

func shareHTMLPath(out string) string { return stem(out) + ".share.html" }

const renderUsage = `Usage: takeout-receipt render --in <receipt.json> [--out <report.html>] [--share]

Turns a receipt written earlier (by this or an older version) into the HTML report.
The counts and the verdict are worked out again from the receipt's rows; a receipt whose
verdict disagrees with them is refused. The receipt is read whole into memory.
With --share it first removes names, paths, dates and sizes, like check --share.

`

// runRender turns an existing receipt JSON into HTML.
func runRender(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("in", "", "the receipt (JSON) to read")
	out := fs.String("out", "", "where to write the report (default: next to --in, .html)")
	share := fs.Bool("share", false, "make the report from a shareable copy: no names, paths, dates or sizes")
	fs.Usage = func() {
		fmt.Fprint(stderr, renderUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	if fs.NArg() > 0 || *in == "" {
		fmt.Fprintf(stderr, "takeout-receipt render: --in is required and takes one file\n\n")
		fs.Usage()
		return exitUsage
	}
	dst := *out
	if dst == "" {
		dst = htmlPath(*in)
		if *share {
			dst = shareHTMLPath(*in)
		}
	}
	same, err := sameFile(dst, *in)
	msg := ""
	switch {
	case err != nil:
		msg = fmt.Sprintf("cannot tell whether --out is the receipt it reads (--in): %v", err)
	case same:
		msg = "--out must not be the receipt it reads (--in)"
	default:
		msg = writable(dst)
	}
	if msg != "" {
		fmt.Fprintf(stderr, "takeout-receipt render: %s\n\n", render.Visible(msg))
		fs.Usage()
		return exitUsage
	}
	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintf(stderr, "takeout-receipt render: %s\n", render.Visible(err.Error()))
		return exitIncomplete
	}
	r, err := receipt.Decode(f)
	f.Close()
	rederived := false
	if err == nil {
		// Counts and verdict are taken from the rows, never from what the file claims (review
		// A, F-15): a receipt whose stored verdict disagrees with its rows is refused.
		r, rederived, err = receipt.Recheck(r)
	}
	if err != nil {
		fmt.Fprintf(stderr, "takeout-receipt render: %s is not a readable receipt: %s\n", render.Visible(*in), render.Visible(err.Error()))
		return exitIncomplete
	}
	if rederived {
		fmt.Fprintf(stderr, "takeout-receipt render: %s was written by an older version; its verdict was worked out again under the current rules\n", render.Visible(*in))
	}
	if *share {
		r = receipt.Redact(r)
	}
	if err := writeHTML(ctx, dst, r); err != nil {
		fmt.Fprintf(stderr, "takeout-receipt render: writing %s: %v\n", dst, err)
		return exitIncomplete
	}
	fmt.Fprintf(stdout, "Report: %s\n", dst)
	return 0
}
