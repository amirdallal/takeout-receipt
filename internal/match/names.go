package match

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/target"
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
// lower case, "(n)" duplicate suffixes and edited suffixes removed, extension kept.
func normName(name string) string {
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
