package match

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
	"golang.org/x/text/unicode/norm"
)

func contentKey(c *source.ContentSum) string {
	if c == nil || c.Sum == "" {
		return ""
	}
	return c.Algo + "/" + c.Kind + "/" + strconv.Itoa(c.Version) + "/" + c.Sum
}

func assetName(a target.Asset) string {
	if a.Name != "" {
		return a.Name
	}
	return path.Base(a.Path)
}

var dupSuffix = regexp.MustCompile(`\(\d+\)$`)

// normName normalises a file name for the probable level (docs/RECEIPT-SPEC.md §5.2):
// Unicode NFC (macOS and some tools store names decomposed), lower case, "(n)" duplicate
// suffixes and edited suffixes removed, extension kept. It is a comparison key only; paths are
// opened and shown as stored.
func normName(name string) string {
	name = norm.NFC.String(name)
	ext := path.Ext(name)
	stem := strings.ToLower(dupSuffix.ReplaceAllString(name[:len(name)-len(ext)], ""))
	for _, s := range source.EditedSuffixes {
		if len(stem) > len(s) && strings.HasSuffix(stem, s) {
			stem = dupSuffix.ReplaceAllString(stem[:len(stem)-len(s)], "")
			break
		}
	}
	return stem + strings.ToLower(ext)
}

func stemOf(norm string) string { return norm[:len(norm)-len(path.Ext(norm))] }
