package capture

import (
	"bytes"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

func stamp(t *testing.T, e testimg.Exif) Stamp {
	t.Helper()
	s, ok := Read(bytes.NewReader(testimg.WithExifTags(testimg.JPEG(1), e)))
	if !ok {
		t.Fatalf("no time in %+v", e)
	}
	return s
}

// A-28: a DateTime (when the file was last changed) is not a capture time. It is only
// compared with another DateTime, never with a DateTimeOriginal.
func TestA28FallbackComparedOnlyWithLikeEvidence(t *testing.T) {
	orig := stamp(t, testimg.Exif{Original: "2019:07:04 18:30:05"})
	mod := stamp(t, testimg.Exif{DateTime: "2019:07:04 18:30:05"})
	if !orig.Original || mod.Original {
		t.Fatalf("tags: %+v %+v", orig, mod)
	}
	if _, _, ok := Comparable(orig, mod); ok {
		t.Error("DateTimeOriginal compared with DateTime")
	}
	if _, _, ok := Comparable(mod, mod); !ok {
		t.Error("two DateTime readings are not comparable")
	}
	both := stamp(t, testimg.Exif{Original: "2019:07:04 18:30:05", DateTime: "2024:01:01 00:00:00"})
	if !both.Original || !both.Wall.Equal(time.Date(2019, 7, 4, 18, 30, 5, 0, time.UTC)) {
		t.Errorf("DateTimeOriginal must win: %+v", both)
	}
}

// A-28: equal wall clocks recorded with different time-zone offsets are different instants.
func TestA28OffsetsCompared(t *testing.T) {
	paris := stamp(t, testimg.Exif{Original: "2019:07:04 18:30:05", OffsetOriginal: "+02:00"})
	nyc := stamp(t, testimg.Exif{Original: "2019:07:04 18:30:05", OffsetOriginal: "-04:00"})
	a, b, ok := Comparable(paris, nyc)
	if !ok {
		t.Fatal("not comparable")
	}
	if d := a.Sub(b).Abs(); d != 6*time.Hour {
		t.Errorf("difference %v, want 6h", d)
	}
	same := stamp(t, testimg.Exif{Original: "2019:07:04 12:30:05", OffsetOriginal: "-04:00"})
	if a, b, _ := Comparable(paris, same); !a.Equal(b) {
		t.Errorf("same instant in two zones: %v vs %v", a, b)
	}
	// One side without an offset: the wall clocks are compared, as before.
	plain := stamp(t, testimg.Exif{Original: "2019:07:04 18:30:05"})
	if a, b, ok := Comparable(paris, plain); !ok || !a.Equal(b) {
		t.Errorf("offset on one side only: %v %v %v", a, b, ok)
	}
}
