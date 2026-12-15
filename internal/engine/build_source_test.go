package engine

// Tests of the archive checks build.go writes from the source (TKR-F2, audit 2026-12-15).

import (
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
	"github.com/amirdallal/takeout-receipt/internal/source"
)

func checksOf(b *builder) map[string]receipt.Check {
	out := map[string]receipt.Check{}
	for _, c := range b.checks() {
		out[c.ID] = c
	}
	return out
}

func zipBuilder(inv *source.Inventory) *builder {
	return &builder{
		opened: true, completed: true, inv: inv,
		desc:  source.Description{Kind: source.KindZips},
		parts: []source.Part{{Number: 1, Name: "takeout-20261214T190939Z-1-001.zip", Readable: true}},
	}
}

func oneItem() *source.Inventory {
	return &source.Inventory{Items: []source.Item{{Kind: "photo"}}, Counts: source.Counts{Items: 1, MediaFiles: 1}}
}

// B-1: another series of the same export beside the part given fails the archive check.
func TestB1OtherSeriesCheckFails(t *testing.T) {
	b := zipBuilder(oneItem())
	if c := checksOf(b)[CheckOtherSeries]; c.Status != receipt.CheckPass {
		t.Fatalf("no other series: %+v", c)
	}
	b.desc.OtherSeriesParts = []string{"takeout-20261214T190939Z-2-001.zip", "takeout-20261214T190939Z-2-002.zip", "takeout-20261214T190939Z-3-001.zip"}
	c := checksOf(b)[CheckOtherSeries]
	if c.Status != receipt.CheckFail || *c.Observed != 3 || *c.Expected != 0 || c.Detail != detailOtherSeries {
		t.Fatalf("%+v", c)
	}
	b.desc.Kind = source.KindFolder
	if c := checksOf(b)[CheckOtherSeries]; c.Status != receipt.CheckNotRun {
		t.Fatalf("folder: %+v", c)
	}
}

// A-25: the typed count is compared with the receipt's own item count, which includes a row for
// every entry that could not be read, and an unreadable entry makes the count unreliable.
func TestA25UserCountUsesReceiptItems(t *testing.T) {
	one := int64(1)
	b := zipBuilder(oneItem())
	b.cfg.UserCount = &one
	if c := checksOf(b)[CheckUserCount]; c.Status != receipt.CheckPass || *c.Observed != 1 {
		t.Fatalf("clean: %+v", c)
	}
	b.entryErrs = []*source.EntryError{{Path: "Takeout/Google Photos/b.jpg", Reason: source.ReasonCorrupt}}
	c := checksOf(b)[CheckUserCount]
	if c.Status != receipt.CheckWarn || *c.Observed != 2 || c.Detail != detailCountUnreliable {
		t.Fatalf("with an unreadable entry: %+v", c)
	}
	two := int64(2)
	b.cfg.UserCount = &two
	if c := checksOf(b)[CheckUserCount]; c.Status != receipt.CheckWarn || c.Detail != detailCountUnreliable {
		t.Fatalf("equal but unreliable: %+v", c)
	}
}

// A-14, A-27, A-16/B-2, A-26: the source's doubts reach the receipt as warnings.
func TestSourceDoubtsWarn(t *testing.T) {
	inv := oneItem()
	b := zipBuilder(inv)
	for _, id := range []string{CheckMetadataReadable, CheckLivePairing, CheckPhotosScope} {
		if c := checksOf(b)[id]; c.Status != receipt.CheckPass {
			t.Fatalf("%s clean: %+v", id, c)
		}
	}
	inv.Counts.BadMetadata, inv.Counts.AmbiguousLive, inv.ScopeUnsure = 2, 1, true
	cs := checksOf(b)
	if c := cs[CheckMetadataReadable]; c.Status != receipt.CheckWarn || *c.Observed != 2 {
		t.Errorf("metadata: %+v", c)
	}
	if c := cs[CheckLivePairing]; c.Status != receipt.CheckWarn || *c.Observed != 1 || c.Detail != detailAmbiguousLive {
		t.Errorf("live: %+v", c)
	}
	if c := cs[CheckPhotosScope]; c.Status != receipt.CheckWarn || c.Detail != detailScopeUnsure {
		t.Errorf("scope: %+v", c)
	}
	b.inv = nil
	cs = checksOf(b)
	for _, id := range []string{CheckMetadataReadable, CheckLivePairing, CheckPhotosScope} {
		if c := cs[id]; c.Status != receipt.CheckNotRun {
			t.Errorf("%s without an inventory: %+v", id, c)
		}
	}
}

// A-22: an item whose metadata is uncertain for a reason other than a same-name group gets the
// generic detail.
func TestA22PairingDetail(t *testing.T) {
	inv := oneItem()
	inv.Counts.MetadataUncertain, inv.Counts.SidecarConflicts = 3, 0
	if c := checksOf(zipBuilder(inv))[CheckSidecarPairing]; c.Detail != detailSameName {
		t.Fatalf("%+v", c)
	}
	inv.Counts.SidecarConflicts = 1
	if c := checksOf(zipBuilder(inv))[CheckSidecarPairing]; c.Status != receipt.CheckWarn || c.Detail != detailSidecarsDiffer {
		t.Fatalf("%+v", c)
	}
}
