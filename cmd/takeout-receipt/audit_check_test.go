package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// Tests named after the findings of the 2026-12-15 outside audits (review A "A-n", review B
// "B-n"). Each one failed on 9e0a836 before its fix. The check cases port review A's
// regression script (reviews/2026-12-15-review-A-regressions.py) for the findings this
// package owns.

// png1 is a 1x1 RGB PNG whose red channel is red.
func png1(red byte) []byte {
	chunk := func(name string, body []byte) []byte {
		var b bytes.Buffer
		binary.Write(&b, binary.BigEndian, uint32(len(body)))
		b.WriteString(name)
		b.Write(body)
		binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(name), body...)))
		return b.Bytes()
	}
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write([]byte{0, red, 0, 0})
	zw.Close()
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0})...)
	out = append(out, chunk("IDAT", z.Bytes())...)
	return append(out, chunk("IEND", nil)...)
}

// tiff1 is a 1x1 grayscale TIFF with a fixed TIFF DateTime: two of them differ in the pixel
// only, so they have the same name, size and capture time but not the same content.
func tiff1(gray byte) []byte {
	tags := [][4]uint32{{256, 4, 1, 1}, {257, 4, 1, 1}, {258, 3, 1, 8}, {259, 3, 1, 1}, {262, 3, 1, 1},
		{273, 4, 1, 142}, {278, 4, 1, 1}, {279, 4, 1, 1}, {306, 2, 20, 122}}
	var b bytes.Buffer
	b.WriteString("II*\x00")
	binary.Write(&b, binary.LittleEndian, uint32(8))
	binary.Write(&b, binary.LittleEndian, uint16(len(tags)))
	for _, tg := range tags {
		binary.Write(&b, binary.LittleEndian, uint16(tg[0]))
		binary.Write(&b, binary.LittleEndian, uint16(tg[1]))
		binary.Write(&b, binary.LittleEndian, tg[2])
		binary.Write(&b, binary.LittleEndian, tg[3])
	}
	b.Write(make([]byte, 4))
	b.WriteString("2023:03:12 01:30:00\x00")
	b.WriteByte(gray)
	return b.Bytes()
}

func writeTree(t *testing.T, dir string, files map[string][]byte) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// checkCase runs check in-process with outputs in a fresh folder and returns the exit code,
// the output folder and stdout.
func checkCase(t *testing.T, src, tgt string, extra ...string) (int, string, string) {
	t.Helper()
	out := t.TempDir()
	args := append([]string{"check", "--takeout", src, "--target", tgt, "--out", filepath.Join(out, "takeout-receipt.json")}, extra...)
	code, stdout, stderr := runArgs(t, args...)
	t.Logf("exit %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	return code, out, stdout
}

// Review A's "control" case: one photo on both sides is all found (exit 0).
func TestRegressionControl(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	if code, _, _ := checkCase(t, src, tgt); code != exitAllAccountedFor {
		t.Fatalf("exit %d, want 0", code)
	}
}

// A-8: an empty export is a failing check, exit 2, never "nothing is missing". Review A's
// "empty" case.
func TestA8EmptyExportFails(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), nil)
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	code, _, stdout := checkCase(t, src, tgt)
	if code != exitItemsMissing {
		t.Fatalf("exit %d, want %d", code, exitItemsMissing)
	}
	if strings.Contains(stdout, "nothing is missing") || !strings.Contains(stdout, "no photos or videos") {
		t.Fatalf("summary does not say the export is empty:\n%s", stdout)
	}
}

// A-5: a probable edited copy next to an exact original needs review (exit 1), and the summary
// names it. Review A's "weak_edit" case.
func TestA5ProbableEditExitsOne(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.tif": tiff1(9), "a-edited.tif": tiff1(1)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.tif": tiff1(9), "a-edited.tif": tiff1(2)})
	code, _, stdout := checkCase(t, src, tgt)
	if code != exitReviewNeeded {
		t.Fatalf("exit %d, want %d", code, exitReviewNeeded)
	}
	if !strings.Contains(stdout, "probably the same, please check: a-edited.tif") {
		t.Fatalf("summary does not name the probable edited copy:\n%s", stdout)
	}
}

// A-10, B-8: review A's "share" case on the real command: the share copy has no run times, no
// sizes, a fresh run id, and the HTML does not show the original's id.
func TestA10ShareCopyOnCheck(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	code, out, _ := checkCase(t, src, tgt, "--share")
	if code != exitAllAccountedFor {
		t.Fatalf("exit %d", code)
	}
	var full, shared map[string]any
	read := func(name string, v any) []byte {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if v != nil {
			if err := json.Unmarshal(b, v); err != nil {
				t.Fatal(err)
			}
		}
		return b
	}
	read("takeout-receipt.json", &full)
	read("takeout-receipt.share.json", &shared)
	page := read("takeout-receipt.share.html", nil)
	run, fullRun := shared["run"].(map[string]any), full["run"].(map[string]any)
	if _, ok := run["started_at"]; ok {
		t.Error("share keeps started_at")
	}
	if _, ok := run["finished_at"]; ok {
		t.Error("share keeps finished_at")
	}
	if run["id"] == fullRun["id"] || bytes.Contains(page, []byte(fullRun["id"].(string))) {
		t.Error("share copy carries the original run id")
	}
	if _, ok := shared["totals"].(map[string]any)["bytes"]; ok {
		t.Error("share keeps totals.bytes")
	}
}

// A-15: render refuses a receipt whose verdict contradicts its rows, or that has trailing data.
func TestA15RenderRefusesContradictions(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10), "b.png": png1(20)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	code, out, _ := checkCase(t, src, tgt)
	if code != exitItemsMissing {
		t.Fatalf("exit %d", code)
	}
	in := filepath.Join(out, "takeout-receipt.json")
	b, _ := os.ReadFile(in)
	cases := map[string]string{
		"verdict flipped": strings.Replace(string(b), `"outcome":"items_missing"`, `"outcome":"all_accounted_for"`, 1),
		"trailing value":  string(b) + `{"format":"takeout-receipt"}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "r.json")
			if err := os.WriteFile(p, []byte(doc), 0o644); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := runArgs(t, "render", "--in", p)
			if code == 0 {
				t.Fatalf("render accepted it (%s)", stderr)
			}
			if _, err := os.Stat(htmlPath(p)); err == nil {
				t.Fatal("render wrote a report")
			}
		})
	}
}

// A-35 (TKR-F3 hand-over): a run stopped by Ctrl-C still writes its incomplete receipt and
// report, within a bounded time, instead of failing to write because the context is cancelled.
func TestA35CancelledRunStillWritesReceipt(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	out := filepath.Join(t.TempDir(), "r.json")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var so, se bytes.Buffer
	code := run(ctx, []string{"check", "--takeout", src, "--target", tgt, "--out", out}, &so, &se)
	if code != exitIncomplete {
		t.Fatalf("exit %d, want %d (%s)", code, exitIncomplete, se.String())
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatalf("no receipt after a cancelled run: %v (%s)", err, se.String())
	}
	defer f.Close()
	r, err := receipt.Decode(f)
	if err != nil || r.Run.Completed {
		t.Fatalf("receipt: err %v, completed %v", err, r != nil && r.Run.Completed)
	}
	if _, err := os.Stat(htmlPath(out)); err != nil {
		t.Fatalf("no report after a cancelled run: %v", err)
	}
}
