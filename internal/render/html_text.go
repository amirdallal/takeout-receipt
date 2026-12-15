package render

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// facts is the "About this receipt" list. A shareable copy has no names, no date, no commit and
// no receipt number, so none are shown, even when an older shareable copy still carries them.
func facts(r *receipt.Receipt, loc *time.Location, shared bool) []fact {
	src := many(r.Source.PartsCount, "zip part", "zip parts")
	if r.Source.Kind == receipt.SourceFolder {
		src = "an unpacked folder"
	}
	var fs []fact
	if !shared {
		fs = append(fs, fact{"Checked", r.Run.FinishedAt.In(loc).Format("2 January 2006, 15:04 MST")})
	}
	export := sprintf("%s holding %s, of which %s", src, many(r.Source.EntriesTotal, "file", "files"),
		many(r.Source.SidecarsTotal, "metadata file", "metadata files"))
	if r.Source.Name != "" && !shared {
		export = visible(r.Source.Name) + ": " + export
	}
	fs = append(fs, fact{"Export", export},
		fact{"Folder", sprintf("%s, %s", folderName(r), many(r.Target.AssetsTotal, "file", "files"))})
	bi := visible(r.Run.Tool.Name + " " + r.Run.Tool.Version)
	if shared {
		return append(fs, fact{"Made by", bi})
	}
	if r.Run.Tool.Commit != "" {
		bi += " (" + visible(r.Run.Tool.Commit) + ")"
	}
	return append(fs, fact{"Made by", bi}, fact{"Receipt number", visible(r.Run.ID)})
}

func folderName(r *receipt.Receipt) string {
	if r.Target.Name == "" {
		return "the folder"
	}
	return "the folder “" + visible(r.Target.Name) + "”"
}

func reasonText(code string) string {
	if s, ok := reasonEN[code]; ok {
		return s
	}
	return sprintf("Other (%s).", visible(code))
}

func roleText(role string) string {
	if s, ok := roleEN[role]; ok {
		return s
	}
	return "other part " + visible(role)
}

func kindText(kind string) string {
	if s, ok := kindEN[kind]; ok {
		return s
	}
	return "other (" + visible(kind) + ")"
}

func checkClass(s receipt.CheckStatus) string {
	switch s {
	case receipt.CheckPass:
		return "ok"
	case receipt.CheckFail:
		return "bad"
	}
	return "look"
}

func rowCap(o Options) int {
	if o.RowCap > 0 {
		return o.RowCap
	}
	return defaultRowCap
}

// location resolves Options.TimeZone; an unknown or empty name means UTC.
func location(tz string) *time.Location {
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			return l
		}
	}
	return time.UTC
}

// Visible makes control and bidi characters readable for any human-facing output, the terminal
// included: "[U+000A]" instead of a line break, so an untrusted name cannot add lines, move
// the cursor or reorder the text around it.
func Visible(s string) string { return visible(s) }

// visible makes control characters and bidi controls readable instead of active, so a file name
// cannot hide or reorder the text around it (ARCHITECTURE.md, Security). HTML escaping is left
// to html/template.
// A byte that is not valid UTF-8 is shown as [0xHH]: a lone 0x9B is a control sequence
// introducer on some terminals.
func visible(s string) string {
	if utf8.ValidString(s) && strings.IndexFunc(s, hidden) < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, "[0x%02X]", s[i])
		case hidden(r):
			fmt.Fprintf(&b, "[U+%04X]", r)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

func hidden(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) ||
		r == 0x200b || r == 0xfeff || r == 0x2028 || r == 0x2029
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// many writes a count with its noun in the right number: many(1, "item", "items") is "1 item".
func many[N int | int64](n N, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

func sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }

func wasWere(n int64) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

// CheckNote is what a check's text adds from the rest of the receipt: the names of the zip
// parts of another series that were not read (review B, F-1). It is "" for every other check,
// and for a shareable copy, which carries no names. Names are made visible.
func CheckNote(r *receipt.Receipt, c receipt.Check) string {
	if c.ID != checkOtherSeries || c.Status == receipt.CheckPass || len(r.Source.OtherSeriesParts) == 0 {
		return ""
	}
	const limit = 10
	names := r.Source.OtherSeriesParts
	more := ""
	if len(names) > limit {
		more = sprintf(" and %d more", len(names)-limit)
		names = names[:limit]
	}
	return " Not read: " + visible(strings.Join(names, ", ")) + more + "."
}
