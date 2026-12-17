package source_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

// B-10: edited copies named with the localized suffixes the gap memo cites fold into their
// original; an unconfirmed suffix stays its own item.
func TestB10LocalizedEditedSuffixes(t *testing.T) {
	for _, suf := range []string{"-edited", "-bearbeitet", "-modifié", "-modifié", "-modificato", "-bewerkt",
		"-edytowane", "-編集済み", "-editat", "-BEARBEITET"} {
		t.Run(suf, func(t *testing.T) {
			inv := assemble(t, openFolder(t, []sourcetest.File{media("IMG_1.jpg"), media("IMG_1" + suf + ".jpg")}))
			if inv.Counts.Items != 1 || inv.Counts.EditedCopies != 1 {
				t.Fatalf("counts %+v", inv.Counts)
			}
		})
	}
	inv := assemble(t, openFolder(t, []sourcetest.File{media("IMG_1.jpg"), media("IMG_1-editado.jpg")}))
	if inv.Counts.Items != 2 {
		t.Errorf("unconfirmed suffix: items = %d, want 2", inv.Counts.Items)
	}
}

// A-24: an edited still is never attached to a video that only shares its stem; it stays an item
// of its own. A cross-extension edit of the same kind (HEIC edited as JPEG) still attaches.
func TestA24EditedNeedsSameKind(t *testing.T) {
	inv := assemble(t, openFolder(t, []sourcetest.File{media("trip.mov"), media("trip-edited.jpg")}))
	if inv.Counts.Items != 2 || inv.Counts.EditedCopies != 0 {
		t.Fatalf("counts %+v", inv.Counts)
	}
	if it := itemAt(t, inv, "/trip-edited.jpg"); !slices.Equal(roles(it), []source.Role{source.RoleEdited}) {
		t.Errorf("edited still: %v", roles(it))
	}
	inv = assemble(t, openFolder(t, []sourcetest.File{media("IMG.heic"), media("IMG-edited.jpg")}))
	if inv.Counts.Items != 1 || inv.Counts.EditedCopies != 1 {
		t.Errorf("heic edited as jpeg: counts %+v", inv.Counts)
	}
}

// A-26: opened at the unpacked "Takeout" folder itself, other products are still out of scope;
// several unknown product folders make the scope unsure.
func TestA26ScopeAtTakeoutFolder(t *testing.T) {
	inv := assemble(t, openFolder(t, []sourcetest.File{
		{Path: "Google Photos/Photos from 2019/a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: "Drive/report.pdf", Data: sourcetest.Bytes("report.pdf", "", 0)},
		{Path: "archive_browser.html", Data: []byte("<html></html>")},
	}))
	if inv.Counts.Items != 1 || inv.ScopeUnsure {
		t.Fatalf("items %d (want 1), unsure %v", inv.Counts.Items, inv.ScopeUnsure)
	}
	inv = assemble(t, openFolder(t, []sourcetest.File{
		{Path: "Takeout/Fotos de Google/a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: "Takeout/Drive/report.pdf", Data: sourcetest.Bytes("report.pdf", "", 0)},
	}))
	if !inv.ScopeUnsure {
		t.Errorf("two unknown products: scope should be unsure (items %d)", inv.Counts.Items)
	}
	inv = assemble(t, openFolder(t, sourcetest.RealShaped()))
	if inv.ScopeUnsure {
		t.Error("the real-shaped export is scoped by its photos folder")
	}
	// The Photos folder itself given, with an album that happens to be called "Google Photos":
	// the year folders are still photos (advisor review of this fix).
	inv = assemble(t, openFolder(t, []sourcetest.File{
		{Path: "Photos from 2019/a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: "Google Photos/b.jpg", Data: sourcetest.Bytes("b.jpg", "", 0)},
	}))
	if inv.Counts.Items != 2 {
		t.Errorf("photos folder with a 'Google Photos' album: items %d, want 2", inv.Counts.Items)
	}
	// A known Photos folder at the top beside a folder holding media: scoped, but unsure.
	inv = assemble(t, openFolder(t, []sourcetest.File{
		{Path: "Google Photos/x/a.jpg", Data: sourcetest.Bytes("a.jpg", "", 0)},
		{Path: "Trip/b.jpg", Data: sourcetest.Bytes("b.jpg", "", 0)},
	}))
	if !inv.ScopeUnsure {
		t.Error("media left out of scope must make the scope unsure")
	}
}

// A-38: two names that differ only in an invalid UTF-8 byte stay distinct, valid UTF-8 paths.
func TestA38InvalidUTF8Names(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, sourcetest.PartFile(stamp, true, 1))
	if err := sourcetest.WriteZip(p, []sourcetest.File{
		{Path: dir15 + "a\xfe.png", Data: sourcetest.Bytes("a", "1", 0)},
		{Path: dir15 + "a\xff.png", Data: sourcetest.Bytes("a", "2", 0)},
	}); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	es, errs := collect(t, src)
	if len(errs) != 0 || len(es) != 2 {
		t.Fatalf("entries %d, errors %v", len(es), errs)
	}
	if es[0].Path == es[1].Path || !utf8.ValidString(es[0].Path) || !utf8.ValidString(es[1].Path) {
		t.Fatalf("paths %q %q", es[0].Path, es[1].Path)
	}
	if !strings.HasSuffix(es[0].Path, `a\xfe.png`) {
		t.Errorf("path %q, want the byte written as \\xfe", es[0].Path)
	}
}
