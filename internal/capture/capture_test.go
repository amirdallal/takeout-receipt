package capture

import (
	"bytes"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

func TestTime(t *testing.T) {
	jpg := testimg.JPEG(1)
	want := time.Date(2019, 7, 4, 18, 30, 5, 0, time.UTC)
	cases := []struct {
		name string
		in   []byte
		ok   bool
	}{
		{"jpeg with exif", testimg.WithExif(jpg, "2019:07:04 18:30:05"), true},
		{"tiff", testimg.WithExif(jpg, "2019:07:04 18:30:05")[12:], true}, // the TIFF data after "Exif\0\0"
		{"jpeg without exif", jpg, false},
		{"blank date", testimg.WithExif(jpg, "    :  :     :  :  "), false},
		{"not an image", []byte("hello, world"), false},
		{"empty", nil, false},
		{"truncated", testimg.WithExif(jpg, "2019:07:04 18:30:05")[:30], false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := Time(bytes.NewReader(c.in))
			if ok != c.ok {
				t.Fatalf("ok = %v, want %v", ok, c.ok)
			}
			if ok && !got.Equal(want) {
				t.Fatalf("time = %v, want %v", got, want)
			}
		})
	}
}

func FuzzTime(f *testing.F) {
	f.Add(testimg.WithExif(testimg.JPEG(2), "2020:01:01 00:00:00"))
	f.Add([]byte("II*\x00\x08\x00\x00\x00\xff\xff"))
	f.Fuzz(func(t *testing.T, b []byte) {
		Time(bytes.NewReader(b)) // must not panic
	})
}
