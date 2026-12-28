package source_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/source"
	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
)

// TestOpenRejectsFolderOfZipParts: a folder that holds the zip parts themselves is not an
// unpacked export. Read as one, each zip was counted as an item and reported "not found".
func TestOpenRejectsFolderOfZipParts(t *testing.T) {
	for _, unpackedToo := range []bool{false, true} {
		dir := t.TempDir()
		if _, err := sourcetest.WriteZips(dir, stamp, true, sourcetest.RealShaped(), 2); err != nil {
			t.Fatal(err)
		}
		if unpackedToo { // the parts were unpacked where they are
			if err := sourcetest.WriteFolder(dir, sourcetest.RealShaped()); err != nil {
				t.Fatal(err)
			}
		}
		src, err := source.Open(context.Background(), dir)
		if !errors.Is(err, source.ErrFolderOfParts) {
			if src != nil {
				src.Close()
			}
			t.Fatalf("unpacked too = %v: err = %v, want ErrFolderOfParts", unpackedToo, err)
		}
		if want := sourcetest.PartFile(stamp, true, 1); !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name a part to give (%s): %v", want, err)
		}
	}
}

// TestOpenFolderKeepsOtherZips: only names of the Takeout part form at the top of the folder are
// refused; an unpacked export that has some other zip in it still opens.
func TestOpenFolderKeepsOtherZips(t *testing.T) {
	dir := t.TempDir()
	if err := sourcetest.WriteFolder(dir, sourcetest.RealShaped()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "holiday.zip"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	src.Close()
}
