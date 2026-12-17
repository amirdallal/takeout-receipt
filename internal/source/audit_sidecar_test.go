package source_test

// Sidecar tests for the 2026-12-15 audit findings (TKR-F2); helpers are in audit_test.go.

import (
	"strings"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

// A-22: two sidecars that both name one file and disagree make its metadata uncertain; when they
// agree, nothing is flagged.
func TestA22TwoSidecarsForOneFile(t *testing.T) {
	t1, t2 := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2016, 1, 1, 0, 0, 0, 0, time.UTC)
	classic := func(taken time.Time) sourcetest.File {
		return sourcetest.File{Path: dir15 + "x.jpg.json",
			Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: "x.jpg", Created: taken, Taken: taken})}
	}
	inv := assemble(t, openFolder(t, []sourcetest.File{media("x.jpg"), sidecarFor("x.jpg", t1), classic(t2)}))
	it := itemAt(t, inv, "/x.jpg")
	if !it.MetadataUncertain || !it.TakenAt.IsZero() || inv.Counts.MetadataUncertain != 1 || inv.Counts.SidecarConflicts != 1 {
		t.Fatalf("uncertain %v, taken %v, counts %+v", it.MetadataUncertain, it.TakenAt, inv.Counts)
	}
	inv = assemble(t, openFolder(t, []sourcetest.File{media("x.jpg"), sidecarFor("x.jpg", t1), {
		Path: dir15 + "x.jpg.json", Data: sidecarFor("x.jpg", t1).Data}}))
	if it := itemAt(t, inv, "/x.jpg"); it.MetadataUncertain || !it.TakenAt.Equal(t1) {
		t.Errorf("identical sidecars: uncertain %v, taken %v", it.MetadataUncertain, it.TakenAt)
	}
	// A sidecar whose title names an already paired file is a second candidate too.
	inv = assemble(t, openFolder(t, []sourcetest.File{media("x.jpg"), sidecarFor("x.jpg", t1), {
		Path: dir15 + "renamed.jpg.supplemental-metadata.json",
		Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: "x.jpg", Created: t2, Taken: t2})}}))
	if it := itemAt(t, inv, "/x.jpg"); !it.MetadataUncertain || !it.TakenAt.IsZero() {
		t.Errorf("title fallback: uncertain %v, taken %v", it.MetadataUncertain, it.TakenAt)
	}
}

// A-23: a same-name group ("IMG.jpg", "IMG(1).jpg") where only one sidecar survived is not
// trusted either: the lone sidecar may be the other file's.
func TestA23LoneSidecarInSameNameGroup(t *testing.T) {
	taken := time.Date(2015, 3, 3, 0, 0, 0, 0, time.UTC)
	inv := assemble(t, openFolder(t, []sourcetest.File{media("IMG_0001.jpg"), media("IMG_0001(1).jpg"), sidecarFor("IMG_0001.jpg", taken)}))
	it := itemAt(t, inv, "/IMG_0001.jpg")
	if !it.MetadataUncertain || !it.TakenAt.IsZero() {
		t.Fatalf("uncertain %v, taken %v", it.MetadataUncertain, it.TakenAt)
	}
	// The other file's sidecar came by title fallback: it is no more trusted than the rule pair.
	inv = assemble(t, openFolder(t, []sourcetest.File{media("IMG_0001.jpg"), media("IMG_0001(1).jpg"),
		sidecarFor("IMG_0001.jpg", taken), {Path: dir15 + "renamed.json",
			Data: sourcetest.Sidecar(sourcetest.SidecarSpec{Title: "IMG_0001(1).jpg", Created: taken, Taken: taken})}}))
	if it := itemAt(t, inv, "/IMG_0001(1).jpg"); !it.MetadataUncertain || !it.TakenAt.IsZero() {
		t.Errorf("fallback-paired sibling: uncertain %v, taken %v", it.MetadataUncertain, it.TakenAt)
	}
}

// A-14: a damaged or oversized sidecar is counted, never dropped silently.
func TestA14DamagedSidecarCounted(t *testing.T) {
	files := []sourcetest.File{
		media("a.png"),
		{Path: dir15 + "missing.jpg.supplemental-metadata.json", Data: []byte("{")},
		{Path: dir15 + "old.jpg.json", Data: []byte(`{"title": "old.jpg", "photoTakenTime": `)},
		{Path: dir15 + "big.jpg.supplemental-metadata.json", Data: []byte(`{"title": "` + strings.Repeat("x", 1<<20) + `"}`)},
		// Not sidecar-shaped: unrelated JSON stays an other file, even when damaged.
		{Path: sourcetest.Root + "print-subscriptions.json", Data: []byte("{")},
	}
	inv := assemble(t, openFolder(t, files))
	if inv.Counts.BadMetadata != 3 {
		t.Fatalf("bad metadata = %d, want 3: %+v", inv.Counts.BadMetadata, inv.Counts)
	}
	// The oversized one is too large, not unreadable (source_too_large).
	found := false
	for _, ee := range inv.Errors {
		if strings.HasSuffix(ee.Path, "/big.jpg.supplemental-metadata.json") {
			found = true
			if ee.Reason != source.ReasonTooLarge {
				t.Errorf("%s: reason %q, want %q", ee.Path, ee.Reason, source.ReasonTooLarge)
			}
		}
	}
	if !found {
		t.Errorf("the oversized sidecar is not among the entry errors: %+v", inv.Errors)
	}
}

// A-27: dates before 1970 are kept; a date the receipt cannot write is dropped and counted.
func TestA27SidecarDates(t *testing.T) {
	old := time.Date(1960, 5, 1, 12, 0, 0, 0, time.UTC)
	far := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	inv := assemble(t, openFolder(t, []sourcetest.File{
		media("scan.jpg"), sidecarFor("scan.jpg", old),
		media("far.jpg"), sidecarFor("far.jpg", far),
	}))
	if it := itemAt(t, inv, "/scan.jpg"); !it.TakenAt.Equal(old) {
		t.Errorf("1960 photo taken %v", it.TakenAt)
	}
	if it := itemAt(t, inv, "/far.jpg"); !it.TakenAt.IsZero() {
		t.Errorf("year 10000 kept: %v", it.TakenAt)
	}
	if inv.Counts.BadMetadata != 1 {
		t.Errorf("bad metadata = %d, want 1", inv.Counts.BadMetadata)
	}
}
