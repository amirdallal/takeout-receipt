// Command makedemo writes the synthetic data behind the README demo recording: a Google Takeout
// export in two zip parts, and the folder its photos were "copied" to, with one photo left out
// and one renamed and given another capture date.
//
// Every byte is synthetic (docs/DECISIONS.md D-006): the pictures are drawn in code and the
// sidecars are written from field names. Nothing comes from a real export or a real photo.
//
// Usage:
//
//	go run ./docs/demo/makedemo -out <folder>
//
// It writes <folder>/takeout/takeout-…-001.zip and -002.zip, and <folder>/My Photos.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/source/sourcetest"
	"github.com/amirdallal/takeout-receipt/internal/testimg"
)

const (
	// Stamp is the export's date stamp in the zip part names.
	Stamp = "20261216T090000Z"
	// Photos is the number of photos in the export; one video comes on top.
	Photos = 20
	// Items is what the export holds and what the demo types after --expect.
	Items = Photos + 1
	// Lost is the photo left out of the copied folder.
	Lost = "IMG_0107.jpg"
	// Renamed is the photo the copy renamed and re-dated; RenamedTo is its name in the folder.
	Renamed   = "IMG_0112.jpg"
	RenamedTo = "2023/2023-07-20_19-42-00.jpg"
	folder    = "Photos from 2023/"
	video     = "VID_0121.mp4"
)

var upload = time.Date(2026, 12, 16, 8, 30, 0, 0, time.UTC)

func main() {
	out := flag.String("out", "demo", "folder to write the export and the copied folder into")
	flag.Parse()
	if err := Write(*out); err != nil {
		fmt.Fprintln(os.Stderr, "makedemo:", err)
		os.Exit(1)
	}
}

// taken is the capture time of photo i (1-based): one every day from 1 July 2023, at 18:42.
func taken(i int) time.Time { return time.Date(2023, 7, i, 18, 42, 0, 0, time.UTC) }

func name(i int) string { return fmt.Sprintf("IMG_%04d.jpg", 100+i) }

func exifDate(t time.Time) string { return t.Format("2006:01:02 15:04:05") }

// Export returns the files of the synthetic export, in archive order.
func Export() []sourcetest.File {
	var files []sourcetest.File
	add := func(p string, b []byte) {
		files = append(files, sourcetest.File{Path: sourcetest.Root + folder + p, Data: b})
	}
	for i := 1; i <= Photos; i++ {
		n := name(i)
		add(n, testimg.WithExif(testimg.JPEG(i), exifDate(taken(i))))
		add(n+".supplemental-metadata.json", sourcetest.Sidecar(sourcetest.SidecarSpec{
			Title: n, Created: upload, Taken: taken(i), URL: "https://photos.example/" + n,
		}))
	}
	add(video, sourcetest.Bytes(video, "", 4096))
	add(video+".supplemental-metadata.json", sourcetest.Sidecar(sourcetest.SidecarSpec{
		Title: video, Created: upload, Taken: taken(21), URL: "https://photos.example/" + video,
	}))
	return files
}

// Copied returns the media files of the copied folder, relative to it: every photo and the
// video under "2023/", except Lost, and Renamed under RenamedTo with its capture date an hour
// later. Its picture data is unchanged, so only its content can match it.
func Copied() []sourcetest.File {
	var files []sourcetest.File
	for i := 1; i <= Photos; i++ {
		n := name(i)
		switch n {
		case Lost:
			continue
		case Renamed:
			files = append(files, sourcetest.File{Path: RenamedTo, Data: testimg.WithExif(testimg.JPEG(i), exifDate(taken(i).Add(time.Hour)))})
			continue
		}
		files = append(files, sourcetest.File{Path: "2023/" + n, Data: testimg.WithExif(testimg.JPEG(i), exifDate(taken(i)))})
	}
	return append(files, sourcetest.File{Path: "2023/" + video, Data: sourcetest.Bytes(video, "", 4096)})
}

// Write writes the export's two zip parts into dir/takeout and the copied folder into
// dir/My Photos. Both must not exist yet, so a second run never mixes old and new files.
func Write(dir string) error {
	zips, photos := filepath.Join(dir, "takeout"), filepath.Join(dir, "My Photos")
	for _, p := range []string{zips, photos} {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%s already exists; remove it first", p)
		}
	}
	if err := os.MkdirAll(zips, 0o755); err != nil {
		return err
	}
	if _, err := sourcetest.WriteZips(zips, Stamp, true, Export(), 2); err != nil {
		return err
	}
	if err := os.MkdirAll(photos, 0o755); err != nil {
		return err
	}
	return sourcetest.WriteFolder(photos, Copied())
}
