package source

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParsePartName(t *testing.T) {
	cases := []struct {
		in     string
		ok     bool
		series string
		n      int
	}{
		{"takeout-20261214T190939Z-1-001.zip", true, "1", 1},
		{"takeout-20261201T101500Z-014.zip", true, "", 14},
		{"takeout-20261201T101500Z-2-003.ZIP", true, "2", 3},
		{"takeout-20261201T101500Z-000.zip", false, "", 0},
		{"takeout-20261201T101500Z.zip", false, "", 0},
		{"takeout-20261201T101500Z-001.tgz", false, "", 0},
		{"photos.zip", false, "", 0},
	}
	for _, c := range cases {
		p, ok := ParsePartName(c.in)
		if ok != c.ok || (ok && (p.Series != c.series || p.Number != c.n || p.Prefix != "takeout")) {
			t.Errorf("%s: %+v %v", c.in, p, ok)
		}
	}
}

func TestParseSidecarName(t *testing.T) {
	cases := []struct {
		in, target string
		form       SidecarForm
	}{
		{"IMG_0001.jpg.supplemental-metadata.json", "IMG_0001.jpg", FormSupplemental},
		{"IMG_0001.jpg.supplemental-metadata(1).json", "IMG_0001(1).jpg", FormSupplemental},
		{"IMG_0001.jpg.supplemental-met.json", "IMG_0001.jpg", FormSupplementalCut},
		{"IMG_0001.jpg.s(2).json", "IMG_0001(2).jpg", FormSupplementalCut},
		{"IMG_0001.jpg.json", "IMG_0001.jpg", FormClassic},
		{"IMG_0001.jpg(1).json", "IMG_0001(1).jpg", FormClassic},
		{"photo(1).jpg.supplemental-metadata.json", "photo(1).jpg", FormSupplemental},
		{"café.jpg.supplemental-metadata.json", "café.jpg", FormSupplemental},
		{"noext.json", "noext", FormClassic},
	}
	for _, c := range cases {
		s, ok := ParseSidecarName(c.in)
		if !ok || s.Target() != c.target || s.Form != c.form {
			t.Errorf("%s: %+v target %q ok %v", c.in, s, s.Target(), ok)
		}
	}
	for _, bad := range []string{".json", "x.txt", "(1).json", "..json", "json"} {
		if s, ok := ParseSidecarName(bad); ok {
			t.Errorf("%q parsed as %+v", bad, s)
		}
	}
}

func TestEditedStem(t *testing.T) {
	for in, want := range map[string]string{"img_005-edited.jpg": "img_005", "IMG(1)-EDITED.HEIC": "IMG(1)", "x-edited": "x"} {
		if got, ok := editedStem(in); !ok || got != want {
			t.Errorf("%s: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"-edited.jpg", "edited.jpg", "img.jpg"} {
		if _, ok := editedStem(in); ok {
			t.Errorf("%s is not an edited copy", in)
		}
	}
}

func FuzzParsePartName(f *testing.F) {
	f.Add("takeout-20261214T190939Z-1-001.zip")
	f.Add("takeout-20261201T101500Z-014.zip")
	f.Add("a-b-20261201T101500Z-99-123456.zip")
	f.Fuzz(func(t *testing.T, s string) {
		p, ok := ParsePartName(s)
		if !ok {
			return
		}
		if p.Number < 1 || p.Prefix == "" || len(p.Stamp) != 16 {
			t.Fatalf("%q: %+v", s, p)
		}
		if !strings.HasPrefix(s, p.Export()+"-") {
			t.Fatalf("%q does not start with %q", s, p.Export())
		}
	})
}

func FuzzParseSidecarName(f *testing.F) {
	for _, s := range []string{"IMG_0001.jpg.supplemental-metadata(1).json", "a.jpg.json", "a.jpg(3).json", "x.supp.json", "תמונה.jpg.supplemental-metadata.json"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		sn, ok := ParseSidecarName(s)
		if !ok {
			return
		}
		if sn.Media == "" || sn.N < 0 || sn.Form < FormSupplemental || sn.Form > FormClassic {
			t.Fatalf("%q: %+v", s, sn)
		}
		if utf8.ValidString(s) && !utf8.ValidString(sn.Target()) {
			t.Fatalf("%q: target %q is not UTF-8", s, sn.Target())
		}
		// Writing the name back in its full form parses to the same pairing.
		back := sn.Media + ".supplemental-metadata"
		if sn.N > 0 {
			back += "(" + itoa(sn.N) + ")"
		}
		again, ok := ParseSidecarName(back + ".json")
		if !ok || again.Target() != sn.Target() {
			t.Fatalf("%q -> %q -> %+v %v", s, back, again, ok)
		}
	})
}

func FuzzCheckName(f *testing.F) {
	for _, s := range []string{"Takeout/a.jpg", "../x", "/x", `a\b`, "C:x", "a/./b", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if CheckName(safePath(s)) != nil {
			t.Fatalf("safePath(%q) = %q is unsafe", s, safePath(s))
		}
		if CheckName(s) != nil {
			return
		}
		for _, seg := range strings.Split(s, "/") {
			if seg == ".." {
				t.Fatalf("%q accepted with ..", s)
			}
		}
		if strings.HasPrefix(s, "/") || strings.Contains(s, `\`) || (len(s) > 1 && s[1] == ':') {
			t.Fatalf("%q accepted", s)
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
