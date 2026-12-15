package receipt

import (
	"strings"
	"time"
)

// Synthetic test data only (docs/DECISIONS.md D-006). Every field the schema knows is set at
// least once, so a field dropped from the Go types or given the wrong type fails a test.

func ptr[T any](v T) *T { return &v }

func hex(c byte, n int) string { return strings.Repeat(string(c), n) }

func comp(role string, status Status, level Level, reason, path string, size int64) Component {
	return Component{
		Role: role, Status: status, Ext: path[strings.LastIndexByte(path, '.')+1:],
		SizeBytes: ptr(size), Part: "takeout-20261201T101500Z-001.zip",
		Path:  "Takeout/Google Photos/Photos from 2019/" + path,
		Match: Match{Level: level, Reason: reason},
	}
}

func sampleReceipt() *Receipt {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	exact := comp(RolePrimary, StatusMatched, LevelExact, "same_bytes", "IMG_0001.jpg", 2048)
	exact.AlsoIn = []Location{{Part: "takeout-20261201T101500Z-002.zip", Path: "Takeout/Google Photos/Trip/IMG_0001.jpg"}}
	exact.Digests = &Digests{SHA256: hex('a', 64), SHA1: hex('b', 40)}
	exact.Content = &ContentHash{Algo: "sha256", Kind: "jpeg", Version: 1, Sum: hex('c', 64)}
	exact.Match.Evidence = &Evidence{Algo: "sha1", Origin: OriginReported}
	exact.Match.Target = &TargetRef{Ref: "asset-1", Path: "library/2019/IMG_0001.jpg", State: StateActive}

	still := comp(RolePrimary, StatusMatched, LevelContent, "same_media_metadata_differs", "IMG_0002.heic", 3000)
	still.Match.Evidence = &Evidence{Algo: "content/sha256/v1", Origin: OriginComputed}
	still.Match.Target = &TargetRef{Ref: "asset-2", State: StateActive}
	motion := comp(RoleMotion, StatusLost, LevelNone, "not_found", "IMG_0002.mov", 9000)

	probable := comp(RolePrimary, StatusMatched, LevelProbable, "same_name_size_and_time", "IMG_0003.png", 512)
	probable.Match.Target = &TargetRef{Ref: "asset-3", State: StateTrashed}

	lost := comp(RolePrimary, StatusLost, LevelNone, "not_found", "IMG_0004.jpg", 100)
	skipped := comp(RolePrimary, StatusSkipped, LevelNone, "importer_unsupported_type", "clip.mts", 700)
	broken := comp(RolePrimary, StatusError, LevelNone, "source_corrupt", "IMG_0005.jpg", 0)
	edited := comp(RoleEdited, StatusNotChecked, LevelNone, "run_incomplete", "IMG_0006-edited.jpg", 64)

	r := &Receipt{
		Format:        Format,
		SchemaVersion: SchemaVersion,
		Run: Run{
			ID:         "0f8fad5b-d9cb-469f-a165-70867728950e",
			Tool:       Tool{Name: "takeout-receipt", Version: "0.0.0-test", Commit: "5623732"},
			Platform:   Platform{OS: "linux", Arch: "amd64"},
			StartedAt:  t0,
			FinishedAt: t0.Add(90 * time.Second),
			Completed:  true,
			Redaction:  RedactionNone,
			Options: Options{
				Levels:                       []Level{LevelExact, LevelContent, LevelProbable},
				ProbableTimeToleranceSeconds: 2,
				ImporterProfile:              ImporterProfile{Name: "unknown", RulesVersion: "0"},
				RulesVersion:                 "1",
			},
		},
		Source: Source{
			Kind: SourceZips, Name: "takeout-20261201T101500Z", ExportStamp: "20261201T101500Z",
			PartsCount: 2,
			Parts: []Part{
				{Number: 1, Name: "takeout-20261201T101500Z-001.zip", SizeBytes: 1 << 30, Status: PartRead},
				{Number: 2, Name: "takeout-20261201T101500Z-002.zip", SizeBytes: 1 << 20, Status: PartUnreadable},
			},
			EntriesTotal: 12, SidecarsTotal: 5,
		},
		Target: Target{
			Kind: "immich", Name: "photos.example.org", ServerVersion: "2.4.0",
			Capabilities: []string{"digest:sha1", "bytes", "capture_time", "name", "state"},
			AssetsTotal:  40,
		},
		Checks: []Check{
			{ID: "archive.parts_sequence", Status: CheckPass, Observed: ptr[int64](2), Expected: ptr[int64](2), Detail: "trailing_parts_undetectable"},
			{ID: "archive.parts_readable", Status: CheckFail, Observed: ptr[int64](1), Expected: ptr[int64](0)},
			{ID: "archive.user_count", Status: CheckWarn, Observed: ptr[int64](7), Expected: ptr[int64](9)},
			{ID: "run.completed", Status: CheckPass},
		},
		Items: []Item{
			{ID: "i1", Kind: "photo", TakenAt: ptr(t0.Add(-24 * time.Hour)), Albums: []string{"Trip"}, Components: []Component{exact}},
			{ID: "i2", Kind: "live_photo", Components: []Component{still, motion}},
			{ID: "i3", Kind: "photo", Components: []Component{probable}},
			{ID: "i4", Kind: "photo", Components: []Component{lost}},
			{ID: "i5", Kind: "other", Components: []Component{skipped}},
			{ID: "i6", Kind: "photo", Components: []Component{broken}},
			{ID: "i7", Kind: "photo", Components: []Component{edited}},
		},
	}
	Derive(r)
	return r
}
