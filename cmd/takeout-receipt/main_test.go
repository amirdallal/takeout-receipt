package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

func runArgs(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestCommands(t *testing.T) {
	tgt := t.TempDir()
	cases := []struct {
		name     string
		args     []string
		code     int
		inStdout string
		inStderr string
	}{
		{"no args", nil, exitUsage, "", "Usage:"},
		{"help", []string{"help"}, 0, "Usage:", ""},
		{"version", []string{"version"}, 0, "takeout-receipt ", ""},
		{"unknown", []string{"frobnicate"}, exitUsage, "", `unknown command "frobnicate"`},
		{"check help", []string{"check", "-h"}, 0, "", "--takeout"},
		{"check no takeout", []string{"check"}, exitUsage, "", "--takeout is required"},
		{"check no target", []string{"check", "--takeout", "x.zip"}, exitUsage, "", "--target is required"},
		{"bad importer", []string{"check", "--takeout", "x.zip", "--target", tgt, "--importer", "nope"}, exitUsage, "", "unknown --importer"},
		{"negative expect", []string{"check", "--takeout", "x.zip", "--target", tgt, "--expect", "-5"}, exitUsage, "", "--expect"},
		{"minus one is not an omitted count", []string{"check", "--takeout", "x.zip", "--target", tgt, "--expect", "-1"}, exitUsage, "", "--expect"},
		{"out inside target", []string{"check", "--takeout", "x.zip", "--target", tgt, "--out", filepath.Join(tgt, "r.json")}, exitUsage, "", "never writes there"},
		{"html inside target", []string{"check", "--takeout", "x.zip", "--target", tgt, "--html", filepath.Join(tgt, "r.html")}, exitUsage, "", "never writes there"},
		{"html same as out", []string{"check", "--takeout", "x.zip", "--target", tgt, "--out", "r.json", "--html", "r.json"}, exitUsage, "", "different files"},
		{"render help", []string{"render", "-h"}, 0, "", "--in"},
		{"render no input", []string{"render"}, exitUsage, "", "--in is required"},
		{"render missing file", []string{"render", "--in", filepath.Join(tgt, "nope.json")}, exitIncomplete, "", "takeout-receipt render:"},
		{"extra argument", []string{"check", "--takeout", "x.zip", "--target", tgt, "more"}, exitUsage, "", "unexpected argument"},
		{"old immich flag is gone", []string{"check", "--takeout", "x.zip", "--target", tgt, "--url", "https://h"}, exitUsage, "", "-url"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, stdout, stderr := runArgs(t, c.args...)
			if code != c.code {
				t.Errorf("exit code %d, want %d (stderr: %s)", code, c.code, stderr)
			}
			if !strings.Contains(stdout, c.inStdout) {
				t.Errorf("stdout %q does not contain %q", stdout, c.inStdout)
			}
			if !strings.Contains(stderr, c.inStderr) {
				t.Errorf("stderr %q does not contain %q", stderr, c.inStderr)
			}
		})
	}
}

func TestExitCodeCoversEveryOutcome(t *testing.T) {
	want := map[receipt.Outcome]int{
		receipt.OutcomeAllAccountedFor: 0,
		receipt.OutcomeReviewNeeded:    1,
		receipt.OutcomeItemsMissing:    2,
		receipt.OutcomeIncomplete:      3,
	}
	for o, code := range want {
		if got := exitCode(o); got != code {
			t.Errorf("exitCode(%s) = %d, want %d", o, got, code)
		}
	}
}

func TestWithin(t *testing.T) {
	d := t.TempDir()
	root, err := os.Stat(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d+"-other", 0o755); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{
		filepath.Join(d, "r.json"):              true,
		filepath.Join(d, "sub", "r.json"):       true,
		filepath.Join(d, "..", "r.json"):        false,
		filepath.Join(d+"-other", "r.json"):     false,
		filepath.Join(d, "..", "..x", "r.json"): false,
	} {
		got, err := within(file, root)
		if err != nil || got != want {
			t.Errorf("within(%q) = %v, %v; want %v", file, got, err, want)
		}
	}
}
