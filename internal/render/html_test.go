package render

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

func renderHTML(t *testing.T, r *receipt.Receipt, o Options) string {
	t.Helper()
	var b bytes.Buffer
	if err := (HTML{}).Render(context.Background(), &b, r, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/render -update)", err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("%s differs from the rendered output; run go test ./internal/render -update and review the diff", p)
	}
}

func TestHTMLGolden(t *testing.T) {
	full := sample(t)
	golden(t, "full.golden.html", renderHTML(t, full, Options{}))
	golden(t, "shared.golden.html", renderHTML(t, receipt.Redact(full), Options{}))
	golden(t, "all-found.golden.html", renderHTML(t, allFound(t), Options{}))
}

var external = regexp.MustCompile(`(?i)<script|<img|<link|<iframe|<object|<embed|\bsrc\s*=|\bhref\s*=|url\(|@import|https?:|//[a-z0-9]`)

// TestHTMLSelfContained: no scripts, no network, no external reference. The only "http" in the
// page is the http-equiv of the Content-Security-Policy that forbids loads.
func TestHTMLSelfContained(t *testing.T) {
	for name, r := range map[string]*receipt.Receipt{"full": sample(t), "shared": receipt.Redact(sample(t)), "all": allFound(t)} {
		out := renderHTML(t, r, Options{})
		if m := external.FindString(out); m != "" {
			t.Errorf("%s: external reference or script %q", name, m)
		}
		if n, eq := strings.Count(strings.ToLower(out), "http"), strings.Count(out, "http-equiv"); n != eq {
			t.Errorf("%s: %d occurrences of http, only %d are http-equiv", name, n, eq)
		}
		if !strings.Contains(out, `content="default-src 'none'`) {
			t.Errorf("%s: no strict Content-Security-Policy", name)
		}
	}
}

func TestHTMLEscapes(t *testing.T) {
	out := renderHTML(t, sample(t), Options{})
	for _, bad := range []string{"<script>alert", "<b>Photos", "<i>Family", "\xe2\x80\xae", "\x07"} {
		if strings.Contains(out, bad) {
			t.Errorf("output holds unescaped %q", bad)
		}
	}
	for _, want := range []string{"&lt;script&gt;alert(1)[U&#43;202E]gpj.exe[U&#43;0007].jpg", "My &lt;b&gt;Photos", "&lt;i&gt;Family&lt;/i&gt;"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks the escaped text %q", want)
		}
	}
}

// TestHTMLShared: a redacted receipt renders, says it is a shareable copy, and leaks nothing.
func TestHTMLShared(t *testing.T) {
	out := renderHTML(t, receipt.Redact(sample(t)), Options{})
	for _, leak := range []string{"IMG_0001", "Takeout/Google Photos", "takeout-20261201T101500Z", "My &lt;b&gt;", "Trip", "Family", "2019", "renamed.heic"} {
		if strings.Contains(out, leak) {
			t.Errorf("shared page leaks %q", leak)
		}
	}
	for _, want := range []string{"This is a shareable copy", "Item i4 (.jpg)", "the folder,"} {
		if !strings.Contains(out, want) {
			t.Errorf("shared page lacks %q", want)
		}
	}
}

// TestHTMLContent checks the promises a reader relies on, in order.
func TestHTMLContent(t *testing.T) {
	out := renderHTML(t, sample(t), Options{})
	order := []string{
		"Some items were not found",                               // verdict first
		"cannot see photos or videos that Google left out",        // scope sentence
		"A zip part is missing: 2 parts found, numbered up to 3.", // fail check before items
		"Items to look at (6)",
		"Not found", "Could not be read", "Partly found", "Not checked", "Please check",
		"which date and details belong to which of them cannot be told",
		"the number you entered is 9",
		"What this receipt cannot see",
		"Items found (1)",
	}
	at := 0
	for _, s := range order {
		i := strings.Index(out[at:], s)
		if i < 0 {
			t.Fatalf("%q missing or out of order", s)
		}
		at += i
	}
	for _, s := range []string{"the motion video (.mov): Not found in the folder.", "Probably the same", "Its edited copy was found too.", "Also in 1 more place in the export", "Edited copies: 1 item has an edited copy", "Too large to check: the export gives it a size no photo or video comes near."} {
		if !strings.Contains(out, s) {
			t.Errorf("page lacks %q", s)
		}
	}
	all := renderHTML(t, allFound(t), Options{})
	if !strings.Contains(all, "All 1 items in this export were found in the folder “My &lt;b&gt;Photos”.") {
		t.Error("all-found page lacks the rule-1 sentence")
	}
}

func TestHTMLRowCap(t *testing.T) {
	r := allFound(t)
	out := renderHTML(t, r, Options{RowCap: 1})
	if strings.Contains(out, "more found items") {
		t.Error("cap of 1 with 1 found item says there are more")
	}
	r.Items = append(r.Items, r.Items[0])
	r.Items[1].ID = "i2"
	receipt.Derive(r)
	out = renderHTML(t, r, Options{RowCap: 1})
	if !strings.Contains(out, "Items found (1 of 2)") || !strings.Contains(out, "1 more found items are listed in the receipt file") {
		t.Error("row cap not applied")
	}
}

var (
	styleBlock = regexp.MustCompile(`(?s)<style>.*?</style>`)
	tag        = regexp.MustCompile(`<[^>]*>`)
)

// readerText is what a reader sees: the stylesheet (whose "width:100%" is not a claim) and
// tags removed. Plain-text output passes through unchanged.
func readerText(s string) string {
	return tag.ReplaceAllString(styleBlock.ReplaceAllString(s, ""), " ")
}

// TestBannedPhrases runs every registered renderer over the sample receipts against the English
// banned-phrase list (docs/RECEIPT-CODES.md §5).
func TestBannedPhrases(t *testing.T) {
	for _, name := range Names() {
		rr, _ := Lookup(name)
		for _, r := range []*receipt.Receipt{sample(t), receipt.Redact(sample(t)), allFound(t)} {
			var b bytes.Buffer
			if err := rr.Render(context.Background(), &b, r, Options{}); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			low := strings.ToLower(readerText(b.String()))
			for _, p := range bannedPhrasesEN {
				if strings.Contains(low, p) {
					t.Errorf("%s renderer says %q", name, p)
				}
			}
		}
	}
}
