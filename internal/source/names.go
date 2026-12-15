package source

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// PartName is a parsed zip part name.
//
// Two forms are known: the older "takeout-20261201T101500Z-003.zip" and the series form
// "takeout-20261214T190939Z-1-001.zip" seen in a real export (docs/research/tkr-01b-real-export.md).
type PartName struct {
	Prefix string // "takeout"
	Stamp  string // "20261214T190939Z"
	Series string // "1" in the series form, "" in the older form
	Number int    // the part number, from 1
}

// Export is the export base name without the part number: "takeout-20261214T190939Z".
func (p PartName) Export() string { return p.Prefix + "-" + p.Stamp }

// key identifies the parts of one export: same prefix, stamp and series.
func (p PartName) key() string { return p.Prefix + "\x00" + p.Stamp + "\x00" + p.Series }

var partRE = regexp.MustCompile(`^(.+)-(\d{8}T\d{6}Z)-(?:(\d{1,4})-)?(\d{3,6})\.[zZ][iI][pP]$`)

// ParsePartName parses a zip part's base name. It reports false for anything else.
func ParsePartName(base string) (PartName, bool) {
	m := partRE.FindStringSubmatch(base)
	if m == nil {
		return PartName{}, false
	}
	n, err := strconv.Atoi(m[4])
	if err != nil || n < 1 {
		return PartName{}, false
	}
	return PartName{Prefix: m[1], Stamp: m[2], Series: m[3], Number: n}, true
}

// SidecarForm says how a sidecar's name was written.
type SidecarForm int

// Sidecar name forms.
const (
	// FormSupplemental is "IMG.jpg.supplemental-metadata.json" (seen in the real export).
	FormSupplemental SidecarForm = iota + 1
	// FormSupplementalCut is the same with "supplemental-metadata" cut short ("IMG.jpg.supp.json").
	FormSupplementalCut
	// FormClassic is "IMG.jpg.json" (older exports, public reports), possibly with the media
	// name itself cut short.
	FormClassic
)

const supplemental = "supplemental-metadata"

// SidecarName is a parsed sidecar base name.
type SidecarName struct {
	Media string // the media name the sidecar names, before numbering: "IMG_0001.jpg"
	N     int    // the "(n)" number, 0 when there is none
	Form  SidecarForm
}

// Target is the media name the name rule pairs this sidecar with: Media for N == 0, else Media
// with "(N)" before its extension ("IMG_0001(1).jpg").
func (s SidecarName) Target() string { return withNumber(s.Media, s.N) }

var trailingN = regexp.MustCompile(`\((\d{1,6})\)$`)

// ParseSidecarName parses the base name of a JSON file as a sidecar name. It reports false when
// the name cannot name a media file. A file whose name parses may still turn out not to be a
// sidecar once its content is read.
func ParseSidecarName(base string) (SidecarName, bool) {
	if len(base) < len(".json")+1 || !strings.EqualFold(base[len(base)-5:], ".json") {
		return SidecarName{}, false
	}
	rest := base[:len(base)-5]
	n := 0
	if m := trailingN.FindStringSubmatchIndex(rest); m != nil {
		v, err := strconv.Atoi(rest[m[2]:m[3]])
		if err != nil || v < 1 {
			return SidecarName{}, false
		}
		n, rest = v, rest[:m[0]]
	}
	form := FormClassic
	if i := strings.LastIndexByte(rest, '.'); i > 0 {
		suf := rest[i+1:]
		if suf != "" && strings.HasPrefix(supplemental, strings.ToLower(suf)) {
			form = FormSupplementalCut
			if len(suf) == len(supplemental) {
				form = FormSupplemental
			}
			rest = rest[:i]
		}
	}
	if rest == "" || rest == "." || rest == ".." {
		return SidecarName{}, false
	}
	return SidecarName{Media: rest, N: n, Form: form}, true
}

// withNumber puts "(n)" before the extension of name; n == 0 returns name.
func withNumber(name string, n int) string {
	if n == 0 {
		return name
	}
	stem, ext := splitExt(name)
	return stem + "(" + strconv.Itoa(n) + ")" + ext
}

// splitExt splits "IMG.jpg" into "IMG" and ".jpg". A leading dot is not an extension.
func splitExt(name string) (stem, ext string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return name, ""
	}
	return name[:i], name[i:]
}

// sameNameBase removes a trailing "(n)" from the stem: "IMG_0001(1).jpg" -> "IMG_0001.jpg", 1.
func sameNameBase(name string) (string, int) {
	stem, ext := splitExt(name)
	m := trailingN.FindStringSubmatchIndex(stem)
	if m == nil {
		return name, 0
	}
	v, err := strconv.Atoi(stem[m[2]:m[3]])
	if err != nil || v < 1 {
		return name, 0
	}
	return stem[:m[0]] + ext, v
}

// EditedSuffixes lists the suffixes Google adds to an edited copy's stem, in lower case. English
// "-edited" is confirmed by the real export (tkr-01b); the others are the ones the gap memo
// (takeout-receipt-dev docs/research/gap-memo.md, "Edited suffix") cites a public source for: de,
// fr, it, nl, pl, ja, ca. Spanish and Portuguese ("-editado") are unconfirmed there and are left
// out: an unrecognised suffix keeps the copy an item of its own. Changing this list changes
// RulesVersion.
var EditedSuffixes = []string{
	"-edited", "-bearbeitet", "-modifié", "-modificato", "-bewerkt", "-edytowane", "-編集済み", "-editat",
}

// RulesVersion is the version of the counting rules (docs/RECEIPT-SPEC.md §2.1
// run.options.rules_version), including EditedSuffixes and the sidecar pairing rules.
//
// "2" (2026-12-15 audit fixes): localized edited suffixes, Live Photo pairing, edits attach only
// to an original of the same kind, conflicting and incomplete sidecar groups are uncertain, dates
// before 1970 are kept, product scoping at an unpacked Takeout folder.
const RulesVersion = "2"

// editedStem reports the original's stem for an edited copy: "img_005-edited.jpg" -> "img_005".
// Case is ignored, and "é" matches written either as one code point or as "e" plus a combining
// accent (a folder unpacked on macOS can hold either), without a Unicode normalization table.
func editedStem(name string) (string, bool) {
	stem, _ := splitExt(name)
	for _, s := range EditedSuffixes {
		for _, form := range []string{s, strings.ReplaceAll(s, "é", "é")} {
			// Every suffix letter has an upper case of the same byte length, so comparing the
			// last len(form) bytes of the stem case-insensitively is exact.
			if cut := len(stem) - len(form); cut > 0 && strings.EqualFold(stem[cut:], form) {
				return stem[:cut], true
			}
		}
	}
	return "", false
}

// ErrUnsafeName is the error inside an *EntryError for an entry name that could escape a folder
// if it were ever joined onto one: absolute, with a drive letter, a ".." segment, a backslash or
// a NUL byte.
var ErrUnsafeName = errors.New("unsafe entry name")

// CheckName reports whether an archive entry name is safe and well formed.
func CheckName(name string) error {
	if name == "" || strings.ContainsAny(name, "\x00\\") || name[0] == '/' {
		return ErrUnsafeName
	}
	if len(name) >= 2 && name[1] == ':' {
		return ErrUnsafeName
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." || seg == "." {
			return ErrUnsafeName
		}
	}
	return nil
}

// safePath turns any entry name into a relative "/"-separated path that holds no "..", no
// drive and no leading separator, for reporting an unsafe entry without repeating its danger.
func safePath(name string) string {
	name = strings.ReplaceAll(strings.ReplaceAll(name, "\\", "/"), "\x00", "")
	var keep []string
	for _, seg := range strings.Split(name, "/") {
		for len(seg) >= 2 && seg[1] == ':' {
			seg = seg[2:]
		}
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		keep = append(keep, seg)
	}
	if len(keep) == 0 {
		return "unnamed"
	}
	return strings.Join(keep, "/")
}

// escapeInvalid writes each byte of name that is not part of valid UTF-8 as the four characters
// `\xHH` (A-38). The receipt is JSON, whose encoder turns every invalid byte into U+FFFD, so two
// names differing only there would print the same. A backslash is escaped too (`\x5c`; only a
// folder source on Linux can hold one, CheckName refuses it in a zip), so a backslash in a
// reported path always starts an escape and the original bytes can be told back.
func escapeInvalid(name string) string {
	if utf8.ValidString(name) && !strings.Contains(name, `\`) {
		return name
	}
	var b strings.Builder
	for i := 0; i < len(name); {
		r, n := utf8.DecodeRuneInString(name[i:])
		if (r == utf8.RuneError && n == 1) || r == '\\' {
			fmt.Fprintf(&b, `\x%02x`, name[i])
		} else {
			b.WriteString(name[i : i+n])
		}
		i += n
	}
	return b.String()
}

// dirBase splits an archive path into its folder and base name.
func dirBase(p string) (dir, base string) {
	dir, base = path.Split(p)
	return strings.TrimSuffix(dir, "/"), base
}
