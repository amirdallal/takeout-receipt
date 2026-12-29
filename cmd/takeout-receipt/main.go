// Command takeout-receipt tells you whether every photo in a Google Takeout export made it to
// the folder you moved it to. It writes a receipt (JSON) that says, for every item, whether it
// was found, how sure that is, and what is wrong with the export itself.
//
// Usage:
//
//	takeout-receipt check --takeout <zip part or folder> --target <folder>
//	takeout-receipt render --in <receipt.json>
//	takeout-receipt version
//
// check writes the receipt (takeout-receipt.json by default) and, next to it, the report to
// open in a browser (takeout-receipt.html; --html names another file).
//
// It only reads: it never changes, moves or deletes a file, and makes no network calls.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/buildinfo"
	"github.com/amirdallal/takeout-receipt/internal/engine"
	"github.com/amirdallal/takeout-receipt/internal/importer"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/render"
)

// Exit codes (docs/RECEIPT-CODES.md §4).
const (
	exitAllAccountedFor = 0
	exitReviewNeeded    = 1
	exitItemsMissing    = 2
	exitIncomplete      = 3
	exitUsage           = 64
)

const usage = `takeout-receipt checks that every photo in a Google Takeout export reached its new folder.

Usage:
  takeout-receipt check [flags]   compare a Takeout export with a folder
  takeout-receipt render [flags]  turn a receipt (JSON) into the report (HTML)
  takeout-receipt version         print the version
  takeout-receipt help            show this help

Run "takeout-receipt check -h" for the check flags.

It only reads. It never changes, moves or deletes a file, and it never says a file is safe to
delete: it tells you what it found, and how sure it is.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is main without the process: testable, and the only place that maps results to exit codes.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "check":
		return runCheck(ctx, args[1:], stdout, stderr)
	case "render":
		return runRender(ctx, args[1:], stdout, stderr)
	case "version", "--version":
		bi := buildinfo.Get()
		fmt.Fprintf(stdout, "%s %s", buildinfo.Name, bi.Version)
		if bi.Commit != "" {
			fmt.Fprintf(stdout, " (%s)", bi.Commit)
		}
		fmt.Fprintf(stdout, " %s/%s\n", runtime.GOOS, runtime.GOARCH)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return exitUsage
	}
}

type checkFlags struct {
	takeout, target, out, html, importer string
	expect                               int64
	share                                bool
	jobs, tolerance                      int
}

func runCheck(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var f checkFlags
	fs.StringVar(&f.takeout, "takeout", "", "one Takeout zip part (the others are found next to it) or the unpacked Takeout folder")
	fs.StringVar(&f.target, "target", "", "the folder the photos were copied to")
	fs.Int64Var(&f.expect, "expect", 0, "the number of items you counted in Google Photos, to compare with the export")
	fs.StringVar(&f.out, "out", "takeout-receipt.json", "where to write the receipt (JSON)")
	fs.StringVar(&f.html, "html", "", "where to write the report to open in a browser (default: next to --out, .html)")
	fs.BoolVar(&f.share, "share", false, "also write a shareable copy (<out>.share.json and .share.html) with no names, paths, dates or sizes")
	fs.StringVar(&f.importer, "importer", "unknown", "the importer you used, so files it refuses are reported as skipped, not lost")
	fs.IntVar(&f.jobs, "jobs", 0, "files hashed at once (0 = automatic)")
	fs.IntVar(&f.tolerance, "time-tolerance", 2, "seconds two capture times may differ for a probable match")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: takeout-receipt check --takeout <zip part or folder> --target <folder> [flags]\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUsage
	}
	switch {
	case fs.NArg() > 0:
		return usageError(stderr, fs, "unexpected argument %q", fs.Arg(0))
	case f.takeout == "":
		return usageError(stderr, fs, "--takeout is required")
	case f.target == "":
		return usageError(stderr, fs, "--target is required: the folder the photos were copied to")
	case f.out == "":
		return usageError(stderr, fs, "--out must name a file")
	case f.jobs < 0 || f.tolerance < 0:
		return usageError(stderr, fs, "--jobs and --time-tolerance cannot be negative")
	case f.expect < 0:
		return usageError(stderr, fs, "--expect cannot be negative")
	}
	if _, ok := importer.Lookup(f.importer); !ok {
		return usageError(stderr, fs, "unknown --importer %q (known: unknown)", f.importer)
	}
	if f.html == "" {
		f.html = htmlPath(f.out)
	}
	outs := []string{f.out, f.html}
	if f.share {
		outs = append(outs, sharePath(f.out), shareHTMLPath(f.out))
	}
	if msg := guardCheck(f.takeout, f.target, outs); msg != "" {
		return usageError(stderr, fs, "%s", render.Visible(msg))
	}
	cfg := engine.Config{
		TakeoutPath: f.takeout, Target: engine.FolderTarget(f.target), Importer: f.importer,
		Jobs: f.jobs, ProbableToleranceSeconds: f.tolerance,
	}
	// A count of zero is meaningful; only an omitted flag skips the count check.
	fs.Visit(func(opt *flag.Flag) {
		if opt.Name == "expect" {
			cfg.UserCount = &f.expect
		}
	})

	p := newProgress(stderr)
	if plan, err := engine.Preflight(ctx, cfg); err == nil {
		p.plan(plan)
	}
	r, err := engine.Run(ctx, cfg, p)
	p.finish()
	if err != nil {
		// Engine errors can quote names from the export: show their control characters.
		fmt.Fprintf(stderr, "takeout-receipt: %s\n", render.Visible(err.Error()))
	}
	// A run that never opened its inputs has nothing to report: a typing slip in a path must not
	// replace the report of an earlier good run.
	var ns *engine.NotStartedError
	if errors.As(err, &ns) {
		fmt.Fprintf(stderr, "takeout-receipt: %s\n", notStartedNote)
		return exitIncomplete
	}
	if r == nil {
		return exitIncomplete
	}
	// The outputs are written even after Ctrl-C, so a stopped run leaves its incomplete receipt
	// and report (review A, F-35); a second bound keeps a stuck write from hanging the tool.
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer wcancel()
	if werr := writeReceipt(f.out, r); werr != nil {
		fmt.Fprintf(stderr, "takeout-receipt: writing the receipt: %v\n", werr)
		return exitIncomplete
	}
	if werr := writeHTML(wctx, f.html, r); werr != nil {
		fmt.Fprintf(stderr, "takeout-receipt: writing the report: %v\n", werr)
		return exitIncomplete
	}
	summary(stdout, r)
	fmt.Fprintf(stdout, "\nReport to open in a browser: %s\nReceipt (JSON): %s\n", f.html, f.out)
	if f.share {
		shared := receipt.Redact(r)
		sp, sh := sharePath(f.out), shareHTMLPath(f.out)
		if werr := writeReceipt(sp, shared); werr != nil {
			fmt.Fprintf(stderr, "takeout-receipt: writing the shareable copy: %v\n", werr)
			return exitIncomplete
		}
		if werr := writeHTML(wctx, sh, shared); werr != nil {
			fmt.Fprintf(stderr, "takeout-receipt: writing the shareable report: %v\n", werr)
			return exitIncomplete
		}
		fmt.Fprintf(stdout, "Shareable copy (no names, paths, dates or sizes): %s and %s\n", sh, sp)
	}
	return exitCode(r.Verdict.Outcome)
}

// writeTimeout bounds writing the outputs once the run is over.
const writeTimeout = 2 * time.Minute

// notStartedNote is the stderr line for a run that could not open the export or the target.
const notStartedNote = "nothing was checked, so nothing was written; any earlier receipt and report are unchanged"

func usageError(stderr io.Writer, fs *flag.FlagSet, format string, args ...any) int {
	fmt.Fprintf(stderr, "takeout-receipt check: "+format+"\n\n", args...)
	fs.Usage()
	return exitUsage
}

// exitCode maps a verdict to the process exit code. It is the only mapping.
func exitCode(o receipt.Outcome) int {
	switch o {
	case receipt.OutcomeAllAccountedFor:
		return exitAllAccountedFor
	case receipt.OutcomeReviewNeeded:
		return exitReviewNeeded
	case receipt.OutcomeItemsMissing:
		return exitItemsMissing
	default:
		return exitIncomplete
	}
}
