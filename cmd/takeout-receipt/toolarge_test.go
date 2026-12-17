package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// An export file rejected for its size is listed as too large to check, not as unreadable, and
// still counts as a file to look at.
func TestTerminalSourceTooLarge(t *testing.T) {
	items := []receipt.Item{
		{ID: "i1", Kind: "video", Components: []receipt.Component{
			tcomp(receipt.RolePrimary, receipt.StatusError, receipt.LevelNone, reasonTooLarge, "huge.mp4")}},
		{ID: "i2", Kind: "photo", Components: []receipt.Component{
			tcomp(receipt.RolePrimary, receipt.StatusError, receipt.LevelNone, "source_corrupt", "bad.jpg")}},
	}
	var b bytes.Buffer
	missing(&b, items)
	out := b.String()
	for _, want := range []string{"Files to look at (2)", "too large to check: huge.mp4", "could not read:   bad.jpg (source_corrupt)"} {
		if !strings.Contains(out, want) {
			t.Errorf("terminal lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "could not read:   huge.mp4") {
		t.Errorf("a file too large to check is called unreadable:\n%s", out)
	}
}
