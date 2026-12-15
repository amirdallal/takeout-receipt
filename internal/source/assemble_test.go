package source_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

const stamp = "20261214T190939Z"

func collect(t *testing.T, src source.Source) ([]source.Entry, []error) {
	t.Helper()
	var es []source.Entry
	var errs []error
	for e, err := range src.Entries(context.Background()) {
		if err != nil {
			errs = append(errs, err)
			continue
		}
		es = append(es, e)
	}
	return es, errs
}

func openFolder(t *testing.T, files []sourcetest.File) source.Source {
	t.Helper()
	dir := t.TempDir()
	if err := sourcetest.WriteFolder(dir, files); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Close() })
	return src
}

func openZips(t *testing.T, files []sourcetest.File, parts int, series bool, drop ...int) source.Source {
	t.Helper()
	dir := t.TempDir()
	if _, err := sourcetest.WriteZips(dir, stamp, series, files, parts, drop...); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), filepath.Join(dir, sourcetest.PartFile(stamp, series, 1)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Close() })
	return src
}

func assemble(t *testing.T, src source.Source) *source.Inventory {
	t.Helper()
	es, errs := collect(t, src)
	if len(errs) > 0 {
		t.Fatalf("entry errors: %v", errs)
	}
	inv, err := source.Assemble(context.Background(), es, source.Options{})
	if err != nil {
		t.Fatal(err)
	}
	checkIdentities(t, inv.Counts)
	return inv
}

func checkIdentities(t *testing.T, c source.Counts) {
	t.Helper()
	if got := c.MediaFiles + c.Sidecars + c.AlbumMetadata + c.OtherFiles + c.Unreadable; got != c.Entries {
		t.Errorf("entry buckets add to %d, want %d: %+v", got, c.Entries, c)
	}
	if got := c.Items + c.AlbumCopies + c.OtherCopies + c.EditedCopies + c.MotionFiles; got != c.MediaFiles {
		t.Errorf("media buckets add to %d, want %d: %+v", got, c.MediaFiles, c)
	}
}

// TestRealShapedReconciliation reproduces the real export's typed-count reconciliation
// (42 media − 9 album copies − 1 edited copy = 32 items = the 32 the person counted) from both
// a zip part and an unpacked folder.
func TestRealShapedReconciliation(t *testing.T) {
	for name, src := range map[string]func() source.Source{
		"zip":    func() source.Source { return openZips(t, sourcetest.RealShaped(), 1, true) },
		"folder": func() source.Source { return openFolder(t, sourcetest.RealShaped()) },
	} {
		t.Run(name, func(t *testing.T) {
			c := assemble(t, src()).Counts
			want := source.Counts{
				Entries: sourcetest.RealEntries, MediaFiles: sourcetest.RealMedia,
				AlbumCopies: sourcetest.RealAlbumCopies, EditedCopies: sourcetest.RealEdited,
				Items: sourcetest.RealItems, Archived: sourcetest.RealArchived,
				Sidecars: sourcetest.RealSidecars, AlbumMetadata: sourcetest.RealAlbumMetadata,
				MetadataUncertain: sourcetest.RealUncertain,
			}
			if c != want {
				t.Errorf("counts\n got %+v\nwant %+v", c, want)
			}
			if u := c.Unexplained(32); u != 0 {
				t.Errorf("unexplained = %d, want 0", u)
			}
		})
	}
}

func itemAt(t *testing.T, inv *source.Inventory, suffix string) source.Item {
	t.Helper()
	for _, it := range inv.Items {
		if strings.HasSuffix(it.Components[0].Entry.Path, suffix) {
			return it
		}
	}
	t.Fatalf("no item at %q", suffix)
	return source.Item{}
}

func TestRealShapedItems(t *testing.T) {
	inv := assemble(t, openFolder(t, sourcetest.RealShaped()))

	shared := itemAt(t, inv, "/img_010.jpg")
	if !strings.Contains(shared.Components[0].Entry.Path, "Photos from ") {
		t.Errorf("img_010 primary = %s, want the year-folder copy", shared.Components[0].Entry.Path)
	}
	if !slices.Equal(shared.Albums, []string{"Album A", "Album B"}) || len(shared.Components[0].AlsoIn) != 2 {
		t.Errorf("img_010 albums %v, also_in %d", shared.Albums, len(shared.Components[0].AlsoIn))
	}
	if shared.Components[0].Digests["sha256"] == "" {
		t.Error("a collapsed copy should carry the SHA-256 that proved it")
	}

	edited := itemAt(t, inv, "/img_005.jpg")
	if len(edited.Components) != 2 || edited.Components[1].Role != source.RoleEdited ||
		!strings.HasSuffix(edited.Components[1].Entry.Path, "img_005-edited.jpg") {
		t.Errorf("img_005 components = %+v", edited.Components)
	}

	arch := itemAt(t, inv, "Archive/img_018.jpg")
	if !arch.Archived || arch.Sidecar == nil || !arch.Sidecar.Archived {
		t.Errorf("img_018 archived=%v sidecar=%+v", arch.Archived, arch.Sidecar)
	}
	if it := itemAt(t, inv, "/img_009.jpg"); it.TakenAt.Year() != 2012 {
		t.Errorf("img_009 taken %v, want 2012", it.TakenAt)
	}
	if it := itemAt(t, inv, "/img_007.jpg"); it.Sidecar == nil || !it.Sidecar.Favorited {
		t.Error("img_007 should be a favourite")
	}
	if it := itemAt(t, inv, "/gps.jpg"); it.Sidecar == nil || !it.Sidecar.HasGeo {
		t.Error("gps.jpg should have a position")
	}
	for _, n := range []string{"/תמונה.jpg", "/café.jpg", "/" + sourcetest.LongName, "/clip.mp4", "/phone.heic"} {
		if it := itemAt(t, inv, n); it.Sidecar == nil || it.MetadataUncertain {
			t.Errorf("%s: sidecar %v, uncertain %v", n, it.Sidecar != nil, it.MetadataUncertain)
		}
	}
	if k := itemAt(t, inv, "/clip.mp4").Kind; k != "video" {
		t.Errorf("clip.mp4 kind %q", k)
	}
}

// TestSameNameSwapIsFlagged: the name rule pairs IMG_0001.jpg with the sidecar of IMG_0001(1).jpg
// and the other way round. Neither pairing may be trusted.
func TestSameNameSwapIsFlagged(t *testing.T) {
	inv := assemble(t, openFolder(t, sourcetest.RealShaped()))
	a, b := itemAt(t, inv, "/IMG_0001.jpg"), itemAt(t, inv, "/IMG_0001(1).jpg")
	for _, it := range []source.Item{a, b} {
		if !it.MetadataUncertain {
			t.Errorf("%s: metadata trusted, want uncertain", it.Components[0].Entry.Path)
		}
		// Both sidecars agree on the capture time, so that much is still known.
		if !it.TakenAt.Equal(sourcetest.UploadA.Add(-4e9)) {
			t.Errorf("%s taken %v", it.Components[0].Entry.Path, it.TakenAt)
		}
	}
	if a.Components[0].Digests["sha256"] == b.Components[0].Digests["sha256"] {
		t.Error("the pair has the same size but different bytes: must stay two items")
	}
}

// TestSameNameIdenticalSidecarsTrusted: when the sidecars of a same-name group are identical,
// whichever pairing is right gives the same metadata, so nothing is flagged.
func TestSameNameIdenticalSidecarsTrusted(t *testing.T) {
	files := sourcetest.RealShaped()
	var first []byte
	second := -1
	for i, f := range files {
		switch {
		case strings.HasSuffix(f.Path, "IMG_0001.jpg.supplemental-metadata.json"):
			first = f.Data
		case strings.HasSuffix(f.Path, "IMG_0001.jpg.supplemental-metadata(1).json"):
			second = i
		}
	}
	files[second].Data = first
	c := assemble(t, openFolder(t, files)).Counts
	if c.MetadataUncertain != 0 {
		t.Errorf("uncertain = %d, want 0", c.MetadataUncertain)
	}
}

func TestExtras(t *testing.T) {
	inv := assemble(t, openFolder(t, sourcetest.Extras()))
	c := inv.Counts
	want := source.Counts{
		Entries: sourcetest.ExtraEntries, MediaFiles: sourcetest.ExtraMedia, Items: sourcetest.ExtraItems,
		OtherCopies: sourcetest.ExtraOtherCopies, Sidecars: sourcetest.ExtraSidecars,
		Orphans: sourcetest.ExtraOrphans, OtherFiles: sourcetest.ExtraOtherFiles,
	}
	if c != want {
		t.Errorf("counts\n got %+v\nwant %+v", c, want)
	}
	for _, n := range []string{sourcetest.ClassicName, sourcetest.CutName, sourcetest.ClassicLong} {
		if it := itemAt(t, inv, "/"+n); it.Sidecar == nil || it.TakenAt.Year() != 2015 {
			t.Errorf("%s: sidecar not attached (taken %v)", n, it.TakenAt)
		}
	}
	if len(inv.Orphans) != 1 || !strings.HasSuffix(inv.Orphans[0].Path, sourcetest.OrphanJSON) {
		t.Errorf("orphans = %v", inv.Orphans)
	}
	lonely := itemAt(t, inv, "/"+sourcetest.LonelyEdit)
	if len(lonely.Components) != 1 || lonely.Components[0].Role != source.RoleEdited {
		t.Errorf("an edited copy without its original is one item with role edited: %+v", lonely.Components)
	}
}

// TestZipEqualsFolder: the same export read as four zip parts and as a folder assembles the same.
func TestZipEqualsFolder(t *testing.T) {
	files := append(sourcetest.RealShaped(), sourcetest.Extras()...)
	z := assemble(t, openZips(t, files, 4, false)).Counts
	f := assemble(t, openFolder(t, files)).Counts
	if z != f {
		t.Errorf("zip %+v\nfolder %+v", z, f)
	}
	if z.Items != sourcetest.RealItems+sourcetest.ExtraItems {
		t.Errorf("items = %d", z.Items)
	}
}
