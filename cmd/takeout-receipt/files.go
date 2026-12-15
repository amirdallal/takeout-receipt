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
// old file is replaced only by a complete one.
func writeAtomic(path string, write func(io.Writer) error) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := write(f); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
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
	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintf(stderr, "takeout-receipt render: %v\n", err)
		return exitIncomplete
	}
	r, err := receipt.Decode(f)
	f.Close()
	if err != nil {
		fmt.Fprintf(stderr, "takeout-receipt render: %s is not a readable receipt: %v\n", *in, err)
		return exitIncomplete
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
