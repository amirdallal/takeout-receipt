package source_test

// Tests for the 2026-12-15 audit findings on the Takeout source (TKR-F2). Each test is named
// after the finding it reproduces: A-n from review A, B-n from review B. Every byte is synthetic.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

const dir15 = sourcetest.Root + "Photos from 2015/"

func media(name string) sourcetest.File {
	return sourcetest.File{Path: dir15 + name, Data: sourcetest.Bytes(name, "", 0)}
}

func sidecarFor(name string, taken time.Time) sourcetest.File {
	return sourcetest.File{Path: dir15 + name + ".supplemental-metadata.json",
		Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: name, Created: taken, Taken: taken})}
}

func kinds(inv *source.Inventory) []string {
	var out []string
	for _, it := range inv.Items {
		out = append(out, it.Kind)
	}
	slices.Sort(out)
	return out
}

func roles(it source.Item) []source.Role {
	var out []source.Role
	for _, c := range it.Components {
		out = append(out, c.Role)
	}
	return out
}

// B-1: a second series with the same prefix and stamp next to the part given is never read, so
// it must be reported, naming its parts.
func TestB1OtherSeriesReported(t *testing.T) {
	dir := t.TempDir()
	one := []sourcetest.File{media("a.jpg")}
	two := []sourcetest.File{media("b.jpg")}
	if err := sourcetest.WriteZip(filepath.Join(dir, "takeout-"+stamp+"-1-001.zip"), one); err != nil {
		t.Fatal(err)
	}
	other := "takeout-" + stamp + "-2-001.zip"
	if err := sourcetest.WriteZip(filepath.Join(dir, other), two); err != nil {
		t.Fatal(err)
	}
	// Another export (other stamp) is not a series of this one.
	if err := sourcetest.WriteZip(filepath.Join(dir, "takeout-20250101T000000Z-1-001.zip"), two); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), filepath.Join(dir, "takeout-"+stamp+"-1-001.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	d := src.Describe()
	if len(src.Parts()) != 1 || !slices.Equal(d.OtherSeriesParts, []string{other}) {
		t.Fatalf("parts %v, other series %v", src.Parts(), d.OtherSeriesParts)
	}
}

// A-21: on a case-insensitive volume, the part named with other letter case is still the part
// the user gave, and its siblings are found.
func TestA21PartNameCase(t *testing.T) {
	dir := t.TempDir()
	if _, err := sourcetest.WriteZips(dir, stamp, true, []sourcetest.File{media("a.jpg"), media("b.jpg")}, 2); err != nil {
		t.Fatal(err)
	}
	given := filepath.Join(dir, "Takeout-"+stamp+"-1-001.ZIP")
	if _, err := os.Stat(given); err != nil {
		t.Skip("case-sensitive volume: the other spelling is another file")
	}
	src, err := source.Open(context.Background(), given)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if n := len(src.Parts()); n != 2 {
		t.Fatalf("parts found = %d, want 2", n)
	}
	if src.Parts()[0].Name != sourcetest.PartFile(stamp, true, 1) {
		t.Errorf("part 1 named %q, want its spelling on disk", src.Parts()[0].Name)
	}
}

// A-16 / B-2: a Live Photo exported as still + same-stem video is one live_photo item with a
// primary and a motion component; album copies of both stay one item.
func TestA16B2LivePhotoPaired(t *testing.T) {
	taken := time.Date(2023, 7, 5, 1, 30, 0, 0, time.UTC)
	album := sourcetest.Root + "Trip/"
	files := []sourcetest.File{
		media("IMG_1.HEIC"), sidecarFor("IMG_1.HEIC", taken), media("IMG_1.MOV"),
		media("PXL_2.jpg"), media("PXL_2.mp4"),
		media("IMG_3.jpeg"), media("IMG_3.m4v"),
		{Path: album + "metadata.json", Data: sourcetest.AlbumMetadata("Trip", taken)},
		{Path: album + "IMG_1.HEIC", Data: sourcetest.Bytes("IMG_1.HEIC", "", 0)},
		{Path: album + "IMG_1.MOV", Data: sourcetest.Bytes("IMG_1.MOV", "", 0)},
	}
	for name, src := range map[string]source.Source{"folder": openFolder(t, files), "zip": openZips(t, files, 2, true)} {
		t.Run(name, func(t *testing.T) {
			inv := assemble(t, src)
			if !slices.Equal(kinds(inv), []string{"live_photo", "live_photo", "live_photo"}) {
				t.Fatalf("kinds = %v", kinds(inv))
			}
			it := itemAt(t, inv, "/IMG_1.HEIC")
			if !slices.Equal(roles(it), []source.Role{source.RolePrimary, source.RoleMotion}) ||
				!strings.HasSuffix(it.Components[1].Entry.Path, "Photos from 2015/IMG_1.MOV") {
				t.Fatalf("components %+v", it.Components)
			}
			if len(it.Components[1].AlsoIn) != 1 || !it.TakenAt.Equal(taken) || !slices.Equal(it.Albums, []string{"Trip"}) {
				t.Errorf("motion also_in %v, taken %v, albums %v", it.Components[1].AlsoIn, it.TakenAt, it.Albums)
			}
			c := inv.Counts
			if c.Items != 3 || c.MotionFiles != 3 || c.AmbiguousLive != 0 {
				t.Errorf("counts %+v", c)
			}
		})
	}
}

// A-16 / B-2: two candidates for one pair are not paired, and are counted as ambiguous.
func TestA16B2LivePhotoAmbiguous(t *testing.T) {
	files := []sourcetest.File{
		media("IMG_1.HEIC"), media("IMG_1.MOV"), media("IMG_1.MP4"), // two videos for one still
		media("IMG_2.jpg"), media("IMG_2.heic"), media("IMG_2.mov"), // two stills for one video
		media("clip.mov"), media("other.jpg"), // different stems: never paired
	}
	inv := assemble(t, openFolder(t, files))
	if inv.Counts.Items != 8 || inv.Counts.MotionFiles != 0 || inv.Counts.AmbiguousLive != 2 {
		t.Fatalf("counts %+v, kinds %v", inv.Counts, kinds(inv))
	}
	if slices.Contains(kinds(inv), "live_photo") {
		t.Errorf("kinds = %v", kinds(inv))
	}
	// One byte group named both as a still and as a video: no file may drop out of every item.
	same := sourcetest.Bytes("same", "", 0)
	inv = assemble(t, openFolder(t, []sourcetest.File{
		media("H.jpg"), {Path: dir15 + "H.mov", Data: same}, {Path: dir15 + "K.jpg", Data: same}, media("K.mov"),
	}))
	seen := 0
	for _, it := range inv.Items {
		for _, c := range it.Components {
			seen += 1 + len(c.AlsoIn)
		}
	}
	if seen != 4 {
		t.Errorf("files in items = %d, want 4: %+v", seen, inv.Counts)
	}
}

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
