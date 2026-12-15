package sourcetest

import (
	"strings"
	"time"
)

// Expected buckets of RealShaped, the same as the real export's reconciliation
// (docs/research/tkr-01b-real-export.md): 42 media − 9 album copies − 1 edited copy = 32 items.
const (
	RealEntries       = 85
	RealMedia         = 42
	RealAlbumCopies   = 9
	RealEdited        = 1
	RealItems         = 32
	RealArchived      = 1
	RealSidecars      = 41
	RealAlbumMetadata = 2
	// RealUncertain is the two files of the swapped same-name pair.
	RealUncertain = 2
)

// Upload times of the swapped same-name pair: dupA went up first, dupB about 15 s later.
var (
	UploadA = time.Date(2026, 12, 14, 19, 4, 20, 0, time.UTC)
	UploadB = time.Date(2026, 12, 14, 19, 4, 35, 0, time.UTC)
	upload  = time.Date(2026, 12, 14, 19, 4, 16, 0, time.UTC)
)

// LongName is the 82-character media name of the real export, rebuilt synthetically.
var LongName = func() string {
	n := "a_very_long_file_name_for_testing_takeout_receipt_handling"
	for len(n) < 82-len("_2023.jpg") {
		n += "_x"
	}
	return n[:82-len("_2023.jpg")] + "_2023.jpg"
}()

type media struct {
	folder string // under Root
	name   string
	taken  time.Time
	spec   func(*SidecarSpec)
}

func year(y int) time.Time { return time.Date(y, 6, 1, 12, 0, 0, 0, time.UTC) }

// RealShaped returns a synthetic export shaped like the real one: 11 year folders, Archive, two
// albums sharing img_010, an edited copy, the swapped same-name pair, an 82-character name and
// Hebrew and accented names. 85 entries.
func RealShaped() []File {
	var ms []media
	years := []int{2014, 2016, 2018, 2019, 2020, 2024}
	for i, n := range []int{1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15, 16, 17, 19, 20} {
		ms = append(ms, media{folder: folderYear(years[i%len(years)]), name: imgName(n), taken: year(years[i%len(years)])})
	}
	ms = append(ms,
		media{folder: folderYear(2012), name: "img_009.jpg", taken: time.Date(2012, 10, 10, 16, 15, 0, 0, time.UTC)},
		media{folder: folderYear(2023), name: LongName, taken: year(2023)},
		media{folder: folderYear(2021), name: "תמונה.jpg", taken: year(2021)},
		media{folder: folderYear(2021), name: "café.jpg", taken: year(2021)},
		media{folder: folderYear(2026), name: "no-exif.jpg", taken: upload},
		media{folder: folderYear(2026), name: "diagram.png", taken: upload},
		media{folder: folderYear(2026), name: "anim.gif", taken: upload},
		media{folder: folderYear(2026), name: "sticker.webp", taken: upload},
		media{folder: folderYear(2019), name: "gps.jpg", taken: year(2019), spec: func(s *SidecarSpec) { s.Lat, s.Lon = 48.8584, 2.2945 }},
		media{folder: folderYear(2022), name: "clip.mp4", taken: time.Date(2022, 5, 1, 12, 0, 0, 0, time.UTC)},
		media{folder: folderYear(2023), name: "phone.heic", taken: time.Date(2023, 7, 5, 1, 30, 0, 0, time.UTC)},
	)
	var files []File
	add := func(p string, b []byte) { files = append(files, File{Path: Root + p, Data: b}) }
	for _, m := range ms {
		s := SidecarSpec{Title: m.name, Created: upload, Taken: m.taken, URL: "https://photos.example/" + m.name}
		switch m.name {
		case "img_007.jpg":
			s.Favorited = true
		case "img_008.jpg":
			s.Description = "Test description for takeout receipt"
		}
		if m.spec != nil {
			m.spec(&s)
		}
		add(m.folder+"/"+m.name, Bytes(m.name, "", 0))
		add(m.folder+"/"+m.name+".supplemental-metadata.json", Sidecar(s))
	}
	// The edited copy: other bytes, no sidecar of its own.
	for _, m := range ms {
		if m.name == "img_005.jpg" {
			add(m.folder+"/img_005-edited.jpg", Bytes("img_005.jpg", "edited", 0))
		}
	}

	// The same-name pair. Both files have the same size, so only their bytes tell them apart.
	// The sidecars are numbered the other way round from the files, as in the real export.
	pair := folderYear(2026) + "/"
	add(pair+"IMG_0001.jpg", Bytes("IMG_0001.jpg", "dupA", 900))
	add(pair+"IMG_0001(1).jpg", Bytes("IMG_0001.jpg", "dupB", 900))
	add(pair+"IMG_0001.jpg.supplemental-metadata.json", Sidecar(SidecarSpec{Title: "IMG_0001.jpg", Created: UploadB, Taken: upload, URL: "https://photos.example/dupB"}))
	add(pair+"IMG_0001.jpg.supplemental-metadata(1).json", Sidecar(SidecarSpec{Title: "IMG_0001.jpg", Created: UploadA, Taken: upload, URL: "https://photos.example/dupA"}))

	// Archived: only in Archive/.
	add("Archive/img_018.jpg", Bytes("img_018.jpg", "", 0))
	add("Archive/img_018.jpg.supplemental-metadata.json", Sidecar(SidecarSpec{Title: "img_018.jpg", Created: upload, Taken: year(2024), Archived: true}))

	// Two albums sharing img_010: full byte copies, each with its own sidecar.
	added := time.Date(2026, 12, 14, 19, 6, 0, 0, time.UTC)
	for _, al := range []struct {
		name string
		imgs []int
	}{{"Album A", []int{10, 1, 2, 3, 4}}, {"Album B", []int{10, 11, 12, 13}}} {
		add(al.name+"/metadata.json", AlbumMetadata(al.name, added))
		for _, n := range al.imgs {
			name := imgName(n)
			add(al.name+"/"+name, Bytes(name, "", 0))
			add(al.name+"/"+name+".supplemental-metadata.json", Sidecar(SidecarSpec{Title: name, Created: added, Taken: takenOf(ms, name), URL: "https://photos.example/" + al.name + "/" + name}))
		}
	}
	return files
}

func folderYear(y int) string { return "Photos from " + itoa(y) }

func imgName(n int) string {
	s := itoa(n)
	return "img_" + strings.Repeat("0", 3-len(s)) + s + ".jpg"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func takenOf(ms []media, name string) time.Time {
	for _, m := range ms {
		if m.name == name {
			return m.taken
		}
	}
	return time.Time{}
}

// Extra file names, for tests.
const (
	ClassicName = "old.jpg"
	CutName     = "medium_name_photo.jpg"
	OrphanJSON  = "ghost.jpg.supplemental-metadata.json"
	LonelyEdit  = "lonely-edited.jpg"
)

// ClassicLong is a media name long enough for a classic sidecar name to be cut short.
var ClassicLong = "a_long_classic_name_from_an_older_export_" + strings.Repeat("y", 15) + ".jpg"

// Expected buckets of Extras alone.
const (
	ExtraEntries     = 14
	ExtraMedia       = 6 // old, cut, long, lonely-edited, twin x2
	ExtraItems       = 5 // the twin copies collapse
	ExtraOtherCopies = 1
	ExtraSidecars    = 4 // classic, cut, cut-long, orphan
	ExtraOrphans     = 1
	ExtraOtherFiles  = 4 // archive_browser.html, a Drive file, print-subscriptions.json, an index.html
)

// Extras returns rules the real export did not show but public reports describe: a classic
// "IMG.jpg.json" sidecar, a cut-short "supplemental-met" sidecar, a classic sidecar whose media
// name is cut short, an orphan sidecar, an edited copy without its original, the same bytes in
// two year folders, and files that are not items. 14 entries.
func Extras() []File {
	t := year(2015)
	dir := Root + "Photos from 2015/"
	return []File{
		{Path: dir + ClassicName, Data: Bytes(ClassicName, "", 0)},
		{Path: dir + ClassicName + ".json", Data: Sidecar(SidecarSpec{Title: ClassicName, Created: upload, Taken: t})},
		{Path: dir + CutName, Data: Bytes(CutName, "", 0)},
		{Path: dir + CutName + ".supplemental-met.json", Data: Sidecar(SidecarSpec{Title: CutName, Created: upload, Taken: t})},
		{Path: dir + ClassicLong, Data: Bytes(ClassicLong, "", 0)},
		{Path: dir + string([]rune(ClassicLong)[:46]) + ".json", Data: Sidecar(SidecarSpec{Title: "", Created: upload, Taken: t})},
		{Path: dir + OrphanJSON, Data: Sidecar(SidecarSpec{Title: "ghost.jpg", Created: upload, Taken: t})},
		{Path: dir + LonelyEdit, Data: Bytes(LonelyEdit, "", 0)},
		{Path: dir + "twin.jpg", Data: Bytes("twin.jpg", "", 0)},
		{Path: Root + "Photos from 2017/twin.jpg", Data: Bytes("twin.jpg", "", 0)},
		{Path: Root + "print-subscriptions.json", Data: []byte(`{"subscriptions": []}`)},
		{Path: Root + "index.html", Data: []byte("<html></html>")},
		{Path: "Takeout/archive_browser.html", Data: []byte("<html></html>")},
		{Path: "Takeout/Google Drive/notes.txt", Data: Bytes("notes.txt", "", 0)},
	}
}
