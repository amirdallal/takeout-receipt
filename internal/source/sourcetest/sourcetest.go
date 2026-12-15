// Package sourcetest writes synthetic Google Takeout exports for tests: zip part sets and
// unpacked folders, shaped like the real export in docs/research/tkr-01b-real-export.md.
//
// Every byte is synthetic (docs/DECISIONS.md D-006). Nothing here comes from a real export or a
// real photo: file contents are generated text, sidecars are written from the field names the
// research note lists.
package sourcetest

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// File is one entry of a synthetic export.
type File struct {
	Path string // archive-relative, "/"-separated
	Data []byte
}

// Root is the Google Photos folder of every synthetic export.
const Root = "Takeout/Google Photos/"

// Mod is the modification time written for every entry.
var Mod = time.Date(2026, 12, 14, 19, 9, 39, 0, time.UTC)

// Bytes returns deterministic synthetic content for a file. Different names or variants give
// different bytes; the size is size when size > 0.
func Bytes(name, variant string, size int) []byte {
	seed := "synthetic:" + name + ":" + variant + ";"
	if size <= 0 {
		size = 300 + len(seed)*7
	}
	var b strings.Builder
	for b.Len() < size {
		b.WriteString(seed)
	}
	return []byte(b.String()[:size])
}

// SidecarSpec describes a sidecar document.
type SidecarSpec struct {
	Title       string
	Description string
	Created     time.Time // creationTime: upload time, or time added to an album
	Taken       time.Time // photoTakenTime
	URL         string
	Lat, Lon    float64 // non-zero adds geoDataExif
	Favorited   bool
	Archived    bool
}

// Sidecar renders a sidecar document with the fields the real export carries.
func Sidecar(s SidecarSpec) []byte {
	ts := func(t time.Time) string {
		return fmt.Sprintf(`{"timestamp": "%d", "formatted": "%s"}`, t.Unix(), t.UTC().Format("Jan 2, 2006, 3:04:05 PM UTC"))
	}
	geo := fmt.Sprintf(`{"latitude": %g, "longitude": %g, "altitude": 0.0, "latitudeSpan": 0.0, "longitudeSpan": 0.0}`, s.Lat, s.Lon)
	var b strings.Builder
	fmt.Fprintf(&b, "{\n  \"title\": %s,\n  \"description\": %s,\n  \"imageViews\": \"0\",\n", strconv.Quote(s.Title), strconv.Quote(s.Description))
	fmt.Fprintf(&b, "  \"creationTime\": %s,\n  \"photoTakenTime\": %s,\n  \"geoData\": %s,\n", ts(s.Created), ts(s.Taken), geo)
	if s.Lat != 0 || s.Lon != 0 {
		fmt.Fprintf(&b, "  \"geoDataExif\": %s,\n", geo)
	}
	fmt.Fprintf(&b, "  \"url\": %s,\n", strconv.Quote(s.URL))
	b.WriteString("  \"googlePhotosOrigin\": {\"webUpload\": {\"computerUpload\": {}}}")
	if s.Favorited {
		b.WriteString(",\n  \"favorited\": true")
	}
	if s.Archived {
		b.WriteString(",\n  \"archived\": true")
	}
	b.WriteString("\n}\n")
	return []byte(b.String())
}

// AlbumMetadata renders an album folder's "metadata.json".
func AlbumMetadata(title string, date time.Time) []byte {
	return fmt.Appendf(nil, "{\n  \"title\": %s,\n  \"description\": \"\",\n  \"access\": \"protected\",\n  \"date\": {\"timestamp\": \"%d\", \"formatted\": \"%s\"}\n}\n",
		strconv.Quote(title), date.Unix(), date.UTC().Format("Jan 2, 2006, 3:04:05 PM UTC"))
}

// WriteFolder writes files under dir as an unpacked export. Test use only: the paths are the
// synthetic ones above.
func WriteFolder(dir string, files []File) error {
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// PartFile names part n of an export: the series form "takeout-<stamp>-1-001.zip" when series
// is true, else the older "takeout-<stamp>-001.zip".
func PartFile(stamp string, series bool, n int) string {
	if series {
		return fmt.Sprintf("takeout-%s-1-%03d.zip", stamp, n)
	}
	return fmt.Sprintf("takeout-%s-%03d.zip", stamp, n)
}

// WriteZips splits files, in order, into parts consecutive chunks and writes each as a zip part
// in dir. Parts listed in drop are not written (a missing part). It returns the paths written.
func WriteZips(dir, stamp string, series bool, files []File, parts int, drop ...int) ([]string, error) {
	skip := map[int]bool{}
	for _, d := range drop {
		skip[d] = true
	}
	per := (len(files) + parts - 1) / parts
	var out []string
	for n := 1; n <= parts; n++ {
		lo, hi := min((n-1)*per, len(files)), min(n*per, len(files))
		if skip[n] {
			continue
		}
		p := filepath.Join(dir, PartFile(stamp, series, n))
		if err := WriteZip(p, files[lo:hi]); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// WriteZip writes one zip file holding files, with names exactly as given (including unsafe ones,
// for tests of the reader's checks).
func WriteZip(path string, files []File) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	for _, e := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.Path, Method: zip.Deflate, Modified: Mod})
		if err != nil {
			f.Close()
			return err
		}
		if _, err := w.Write(e.Data); err != nil {
			f.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
