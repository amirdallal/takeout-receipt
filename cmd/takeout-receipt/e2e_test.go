package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
	"github.com/amirdallal/takeout-receipt/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// TestEndToEnd builds the command, runs it on a synthetic export and a target folder missing
// one photo, and validates both receipts it writes against schema/receipt.v1.json as a whole.
func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "takeout-receipt")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	files := sourcetest.RealShaped()
	parts, err := sourcetest.WriteZips(t.TempDir(), "20261214T190939Z", true, files, 3)
	if err != nil {
		t.Fatal(err)
	}
	tgt := filepath.Join(t.TempDir(), "My Photos")
	var media []sourcetest.File
	for _, f := range files {
		rel, ok := strings.CutPrefix(f.Path, sourcetest.Root)
		if ok && !strings.HasSuffix(rel, ".json") && !strings.HasSuffix(rel, "/img_006.jpg") {
			media = append(media, sourcetest.File{Path: rel, Data: f.Data})
		}
	}
	if err := sourcetest.WriteFolder(tgt, media); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "receipt.json")
	cmd := exec.Command(bin, "check", "--takeout", parts[0], "--target", tgt, "--out", out, "--share", "--expect", "32")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != exitItemsMissing {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	t.Logf("stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())

	for _, want := range []string{"img_006.jpg", "Takeout export only", "No gaps in the zip part numbers"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q", want)
		}
	}
	for _, banned := range []string{"safe to delete", "100%", "all your photos", "all parts present", "Google's count"} {
		if strings.Contains(strings.ToLower(stdout.String()+stderr.String()), strings.ToLower(banned)) {
			t.Errorf("output says %q", banned)
		}
	}

	sch := compile(t)
	for _, p := range []string{out, sharePathFor(out)} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(doc); err != nil {
			t.Fatalf("%s does not validate: %v", filepath.Base(p), err)
		}
		r, err := receipt.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if r.Verdict.Outcome != receipt.OutcomeItemsMissing || r.Totals.ByStatus.Lost != 1 || r.Totals.Items != sourcetest.RealItems {
			t.Fatalf("%s: verdict %s, totals %+v", filepath.Base(p), r.Verdict.Outcome, r.Totals)
		}
		if strings.Contains(string(b), tgt) || strings.Contains(string(b), filepath.ToSlash(tgt)) {
			t.Fatalf("%s holds an absolute path", filepath.Base(p))
		}
	}
	if b, _ := os.ReadFile(sharePathFor(out)); bytes.Contains(b, []byte("img_006")) {
		t.Fatal("the shareable copy names a file")
	}

	page, err := os.ReadFile(htmlPath(out))
	if err != nil {
		t.Fatalf("no HTML report next to the receipt: %v", err)
	}
	for _, want := range []string{"Some items were not found", "img_006.jpg", "Items to look at (1)", "the same as the number you entered"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("report lacks %q", want)
		}
	}
	if bytes.Contains(page, []byte(tgt)) || bytes.Contains(page, []byte(filepath.ToSlash(tgt))) {
		t.Error("report holds an absolute path")
	}
	shared, err := os.ReadFile(shareHTMLPath(out))
	if err != nil || bytes.Contains(shared, []byte("img_006")) || !bytes.Contains(shared, []byte("shareable copy")) {
		t.Errorf("shareable report missing or names a file (err %v)", err)
	}

	// render turns the receipt written above into the same report again.
	again := filepath.Join(dir, "again.html")
	if code, _, stderr := runArgs(t, "render", "--in", out, "--out", again); code != 0 {
		t.Fatalf("render exit %d: %s", code, stderr)
	}
	if b, _ := os.ReadFile(again); !bytes.Equal(b, page) {
		t.Error("render output differs from the report check wrote")
	}
}

func sharePathFor(out string) string { return sharePath(out) }

func compile(t *testing.T) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.ReceiptV1))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource(schema.ReceiptV1ID, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(schema.ReceiptV1ID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
