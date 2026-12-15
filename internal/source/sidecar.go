package source

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"
)

// maxJSON bounds how much of a JSON entry is read. Real sidecars are about 1 KiB; a larger file
// is not parsed (and is then not a sidecar or album description).
const maxJSON = 1 << 20

var errTooLarge = errors.New("JSON entry larger than 1 MiB")

// Sidecar is the metadata Google writes next to a media file
// ("IMG.jpg.supplemental-metadata.json"). Only the fields the receipt can use are kept.
type Sidecar struct {
	Title          string
	Description    string
	CreationTime   time.Time // upload time, or the time the copy was added to an album
	PhotoTakenTime time.Time
	URL            string
	Favorited      bool
	Archived       bool
	HasGeo         bool // geoData or geoDataExif holds a non-zero position
	// BadDate is true when a timestamp field held something that is not a date the receipt can
	// write (not a number, or outside years 1 to 9999); that field reads as unknown (A-27).
	BadDate bool

	// digest is the SHA-256 of the whole document re-encoded with sorted keys, to compare two
	// sidecars. A fixed 32 bytes, not a copy of the document (A-31).
	digest [sha256.Size]byte
}

// Album is an album folder's description ("metadata.json").
type Album struct {
	Entry Entry
	Dir   string // archive-relative folder
	Title string // empty when the file could not be read
}

type tsField struct {
	Timestamp string `json:"timestamp"`
}

// Unix seconds of the first and last second the receipt can write (RFC 3339 years 1 to 9999).
var (
	minUnix = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	maxUnix = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC).Unix()
)

// time reads a timestamp field. Absent, empty or "0" is unknown. Dates before 1970 are kept (a
// scanned photo can be older); anything else that is not a writable date is unknown and bad.
func (t *tsField) time() (_ time.Time, bad bool) {
	if t == nil || t.Timestamp == "" || t.Timestamp == "0" {
		return time.Time{}, false
	}
	sec, err := strconv.ParseInt(t.Timestamp, 10, 64)
	if err != nil || sec < minUnix || sec > maxUnix {
		return time.Time{}, true
	}
	return time.Unix(sec, 0).UTC(), false
}

type geoField struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type sidecarDoc struct {
	Title          *string   `json:"title"`
	Description    string    `json:"description"`
	CreationTime   *tsField  `json:"creationTime"`
	PhotoTakenTime *tsField  `json:"photoTakenTime"`
	GeoData        *geoField `json:"geoData"`
	GeoDataExif    *geoField `json:"geoDataExif"`
	URL            string    `json:"url"`
	Favorited      bool      `json:"favorited"`
	Archived       bool      `json:"archived"`
	// Album descriptions carry these instead of the time fields.
	Access *string         `json:"access"`
	Date   json.RawMessage `json:"date"`
}

// readJSON reads at most maxJSON bytes of an entry.
func readJSON(e Entry) ([]byte, error) {
	rc, err := e.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxJSON+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxJSON {
		return nil, errTooLarge
	}
	return b, nil
}

// jsonKind classifies a JSON document: a media sidecar, an album description, or neither.
type jsonKind int

const (
	jsonOther jsonKind = iota
	jsonSidecar
	jsonAlbum
	jsonBroken // not valid JSON, or a field of the wrong type
)

func parseJSON(b []byte) (jsonKind, *Sidecar, string) {
	var d sidecarDoc
	if err := json.Unmarshal(b, &d); err != nil {
		return jsonBroken, nil, ""
	}
	if d.PhotoTakenTime != nil || d.CreationTime != nil {
		created, bad1 := d.CreationTime.time()
		taken, bad2 := d.PhotoTakenTime.time()
		sc := &Sidecar{
			Description:    d.Description,
			CreationTime:   created,
			PhotoTakenTime: taken,
			URL:            d.URL,
			Favorited:      d.Favorited,
			Archived:       d.Archived,
			HasGeo:         nonZero(d.GeoData) || nonZero(d.GeoDataExif),
			BadDate:        bad1 || bad2,
			digest:         sha256.Sum256(canonical(b)),
		}
		if d.Title != nil {
			sc.Title = *d.Title
		}
		return jsonSidecar, sc, ""
	}
	if d.Title != nil {
		return jsonAlbum, nil, *d.Title
	}
	return jsonOther, nil, ""
}

func nonZero(g *geoField) bool { return g != nil && (g.Latitude != 0 || g.Longitude != 0) }

// canonical re-encodes a JSON document with sorted keys, so two sidecars compare by content and
// not by formatting.
func canonical(b []byte) []byte {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return b
	}
	out, err := json.Marshal(v)
	if err != nil {
		return b
	}
	return out
}

// sameSidecar reports whether two sidecars hold the same document.
func sameSidecar(a, b *Sidecar) bool { return a.digest == b.digest }
