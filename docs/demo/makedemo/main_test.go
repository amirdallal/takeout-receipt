package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/engine"
	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

// TestDemoStory writes the demo data and checks it with the engine, so the recording's story
// stays true: Items items, Lost not found, Renamed found by its content under RenamedTo, and
// the rest found as the same file.
func TestDemoStory(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir); err == nil {
		t.Fatal("a second Write into the same folder did not fail")
	}
	part := filepath.Join(dir, "takeout", sourcetest.PartFile(Stamp, true, 1))
	if _, err := os.Stat(filepath.Join(dir, "takeout", sourcetest.PartFile(Stamp, true, 2))); err != nil {
		t.Fatalf("part 2: %v", err)
	}

	n := int64(Items)
	cfg := engine.Config{TakeoutPath: part, Target: engine.FolderTarget(filepath.Join(dir, "My Photos")), ProbableToleranceSeconds: 2, UserCount: &n}
	if _, err := engine.Preflight(context.Background(), cfg); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	r, err := engine.Run(context.Background(), cfg, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if r.Verdict.Outcome != receipt.OutcomeItemsMissing || r.Totals.Items != Items || r.Totals.ByStatus.Lost != 1 {
		t.Fatalf("verdict %s, totals %+v", r.Verdict.Outcome, r.Totals)
	}
	var lost, renamed, exact int
	for _, it := range r.Items {
		for _, c := range it.Components {
			switch {
			case strings.HasSuffix(c.Path, "/"+Lost):
				if it.Status != receipt.StatusLost {
					t.Errorf("%s: %s", Lost, it.Status)
				}
				lost++
			case strings.HasSuffix(c.Path, "/"+Renamed):
				if c.Match.Level != receipt.LevelContent || c.Match.Target.Path != RenamedTo {
					t.Errorf("%s: %+v", Renamed, c.Match)
				}
				renamed++
			case c.Match.Level == receipt.LevelExact:
				exact++
			}
		}
	}
	if lost != 1 || renamed != 1 || exact != Items-2 {
		t.Fatalf("lost %d, renamed %d, exact %d", lost, renamed, exact)
	}
}
