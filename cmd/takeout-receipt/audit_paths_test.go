package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Tests named after the findings of the 2026-12-15 outside audits (review A "A-n", review B
// "B-n"). Each one failed on 9e0a836 before its fix.

// A-1: the temporary file is new and private to this write; an existing *.tmp next to the
// output is neither truncated nor removed, and a failed write leaves nothing behind.
func TestA1TempFileNeverTouchesExistingFiles(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "r.json")
	bystander := out + ".tmp"
	if err := os.WriteFile(bystander, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(out, func(w io.Writer) error { _, err := w.Write([]byte("new")); return err }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(bystander); string(b) != "precious" {
		t.Fatalf("existing %s now holds %q", filepath.Base(bystander), b)
	}
	if b, _ := os.ReadFile(out); string(b) != "new" {
		t.Fatalf("output holds %q", b)
	}
	boom := errors.New("boom")
	if err := writeAtomic(filepath.Join(dir, "x.json"), func(w io.Writer) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("error %v, want boom", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("folder holds %v after one good and one failed write", names)
	}
}

// A-2: an output can never replace an input: a file of an unpacked export, a zip part, or the
// receipt render reads. Review A's "source_preserved" case.
func TestA2OutputNeverReplacesAnInput(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	photo := filepath.Join(src, "a.png")
	safe := filepath.Join(t.TempDir(), "r.json")
	for _, args := range [][]string{{"--out", photo}, {"--out", safe, "--html", photo}} {
		flagName := args[len(args)-2]
		code, _, stderr := runArgs(t, append([]string{"check", "--takeout", src, "--target", tgt}, args...)...)
		if code != exitUsage || !strings.Contains(stderr, "--takeout") {
			t.Errorf("%s inside the export: exit %d (%s)", flagName, code, stderr)
		}
	}
	code, _, _ := runArgs(t, "check", "--takeout", src, "--target", tgt, "--out", filepath.Join(src, "sub", "r.json"))
	if code != exitUsage {
		t.Errorf("--out below the export folder: exit %d", code)
	}
	if b, _ := os.ReadFile(photo); !bytes.Equal(b, png1(10)) {
		t.Fatal("the export's photo changed")
	}

	zdir := t.TempDir()
	part1 := filepath.Join(zdir, "takeout-20261214T190939Z-1-001.zip")
	part2 := filepath.Join(zdir, "takeout-20261214T190939Z-1-002.zip")
	for _, p := range []string{part1, part2} {
		if err := os.WriteFile(p, []byte("PK\x05\x06"+strings.Repeat("\x00", 18)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, out := range []string{part1, part2} {
		if code, _, stderr := runArgs(t, "check", "--takeout", part1, "--target", tgt, "--out", out); code != exitUsage {
			t.Errorf("--out %s (a zip part): exit %d (%s)", filepath.Base(out), code, stderr)
		}
	}
	if code, _, stderr := runArgs(t, "check", "--takeout", part1, "--target", tgt, "--html", part2, "--out", filepath.Join(zdir, "r.json")); code != exitUsage {
		t.Errorf("--html on a zip part: exit %d (%s)", code, stderr)
	}

	in := filepath.Join(t.TempDir(), "r.json")
	if err := os.WriteFile(in, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runArgs(t, "render", "--in", in, "--out", in); code != exitUsage {
		t.Errorf("render --out equal to --in: exit %d (%s)", code, stderr)
	}
	if b, _ := os.ReadFile(in); string(b) != "{}" {
		t.Fatal("render replaced its input")
	}
}

// A-2: the four outputs of check --share must be four different files.
func TestA2OutputsAreDistinct(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	out := filepath.Join(root, "r.json")
	code, _, stderr := runArgs(t, "check", "--takeout", src, "--target", tgt, "--out", out, "--share", "--html", filepath.Join(root, "r.share.json"))
	if code != exitUsage || !strings.Contains(stderr, "different files") {
		t.Fatalf("--html on the share receipt: exit %d (%s)", code, stderr)
	}
}

// A-3: an unpacked export and the target may not be the same folder, or one inside the other.
// Review A's "overlap" case.
func TestA3OverlappingRootsRefused(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	cases := map[string][2]string{
		"same folder":          {src, src},
		"target is a parent":   {src, root},
		"export is a parent":   {root, src},
		"same, other spelling": {src, filepath.Join(src, ".", "..", "export")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			code, _, stderr := runArgs(t, "check", "--takeout", c[0], "--target", c[1], "--out", filepath.Join(t.TempDir(), "r.json"))
			if code != exitUsage || !strings.Contains(stderr, "overlap") {
				t.Fatalf("exit %d (%s)", code, stderr)
			}
		})
	}
}

// B-9: the guard resolves case aliases (Windows, macOS) and symbolic links before comparing.
func TestB9OutputGuardResolvesAliases(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "Photos"), map[string][]byte{"a.png": png1(10)})
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		out := filepath.Join(root, "PHOTOS", "r.json")
		if code, _, stderr := runArgs(t, "check", "--takeout", src, "--target", tgt, "--out", out); code != exitUsage {
			t.Errorf("case alias of the target: exit %d (%s)", code, stderr)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(tgt, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatalf("symlink: %v", err)
		}
		// Creating a symbolic link needs a privilege on Windows; a junction does not.
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, tgt).CombinedOutput(); err != nil {
			t.Skipf("neither a symbolic link nor a junction could be made: %v %s", err, out)
		}
	}
	if code, _, stderr := runArgs(t, "check", "--takeout", src, "--target", tgt, "--out", filepath.Join(link, "r.json")); code != exitUsage {
		t.Errorf("symbolic link into the target: exit %d (%s)", code, stderr)
	}
	if code, _, stderr := runArgs(t, "check", "--takeout", src, "--target", link, "--out", filepath.Join(tgt, "r.json")); code != exitUsage {
		t.Errorf("target given through a link: exit %d (%s)", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(tgt, "r.json")); err == nil {
		t.Fatal("a receipt was written inside the target")
	}
}

// A-2 (advisor): an output that cannot be written is refused before the check runs, not after
// it, and on Windows a ':' in a file name (an alternate data stream) is refused.
func TestA2UnwritableOutputRefusedFirst(t *testing.T) {
	root := t.TempDir()
	src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
	tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
	outDir := t.TempDir()
	bad := [][]string{
		{"--out", outDir},
		{"--out", filepath.Join(outDir, "no-such-folder", "r.json")},
	}
	if runtime.GOOS == "windows" {
		bad = append(bad, []string{"--out", filepath.Join(outDir, "r.json:hidden")})
	}
	for _, args := range bad {
		code, _, stderr := runArgs(t, append([]string{"check", "--takeout", src, "--target", tgt}, args...)...)
		if code != exitUsage {
			t.Errorf("check %v: exit %d, want %d (%s)", args, code, exitUsage, stderr)
		}
	}
	in := filepath.Join(outDir, "r.json")
	if code, _, stderr := runArgs(t, "check", "--takeout", src, "--target", tgt, "--out", in); code != exitAllAccountedFor {
		t.Fatalf("check: exit %d (%s)", code, stderr)
	}
	code, _, stderr := runArgs(t, "render", "--in", in, "--out", filepath.Join(outDir, "nope", "r.html"))
	if code != exitUsage {
		t.Errorf("render to a missing folder: exit %d (%s)", code, stderr)
	}
	entries, _ := os.ReadDir(outDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".takeout-receipt-probe-") {
			t.Errorf("probe file left behind: %s", e.Name())
		}
	}
}
