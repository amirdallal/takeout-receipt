package render

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// Synthetic test data only (docs/DECISIONS.md D-006). Names are hostile on purpose: markup,
// a bidi override and a control character must reach the page as harmless text.

const hostile = "<script>alert(1)\xe2\x80\xaegpj.exe\x07.jpg"

func ptr[T any](v T) *T { return &v }

func comp(role string, status receipt.Status, level receipt.Level, reason, name string, size int64) receipt.Component {
	return receipt.Component{
		Role: role, Status: status, Ext: name[strings.LastIndexByte(name, '.')+1:],
		SizeBytes: ptr(size), Part: "takeout-20261201T101500Z-001.zip",
		Path:  "Takeout/Google Photos/Photos from 2019/" + name,
		Match: receipt.Match{Level: level, Reason: reason},
	}
}

func found(c receipt.Component, ref, targetPath string) receipt.Component {
	c.Match.Evidence = &receipt.Evidence{Algo: "sha256", Origin: receipt.OriginComputed}
	c.Match.Target = &receipt.TargetRef{Ref: ref, Path: targetPath, State: receipt.StateActive}
	return c
}

// sample is a complete receipt that touches every status, level, role and check outcome.
func sample(t *testing.T) *receipt.Receipt {
	t.Helper()
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	exact := found(comp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelExact, "same_bytes", "IMG_0001.jpg", 2048), "f1", "2019/IMG_0001.jpg")
	exact.AlsoIn = []receipt.Location{{Part: "takeout-20261201T101500Z-002.zip", Path: "Takeout/Google Photos/Trip/IMG_0001.jpg"}}
	editedOK := found(comp(receipt.RoleEdited, receipt.StatusMatched, receipt.LevelExact, "same_bytes", "IMG_0001-edited.jpg", 2100), "f2", "2019/IMG_0001-edited.jpg")
	content := found(comp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelContent, "same_media_metadata_differs", "IMG_0002.heic", 3000), "f3", "2019/renamed.heic")
	motion := comp(receipt.RoleMotion, receipt.StatusLost, receipt.LevelNone, "not_found", "IMG_0002.mov", 9000)
	probable := found(comp(receipt.RolePrimary, receipt.StatusMatched, receipt.LevelProbable, "same_name_size_and_time", "IMG_0003.jpg", 512), "f4", "2019/IMG_0003.jpg")
	lost := comp(receipt.RolePrimary, receipt.StatusLost, receipt.LevelNone, "not_found", hostile, 100)
	broken := comp(receipt.RolePrimary, receipt.StatusError, receipt.LevelNone, "source_corrupt", "IMG_0005.jpg", 0)
	pending := comp(receipt.RoleEdited, receipt.StatusNotChecked, receipt.LevelNone, "run_incomplete", "IMG_0006-edited.jpg", 64)
	tooLarge := comp(receipt.RolePrimary, receipt.StatusError, receipt.LevelNone, "source_too_large", "VID_0007.mp4", 0)

	r := &receipt.Receipt{
		Format: receipt.Format, SchemaVersion: receipt.SchemaVersion,
		Run: receipt.Run{
			ID:        "0f8fad5b-d9cb-469f-a165-70867728950e",
			Tool:      receipt.Tool{Name: "takeout-receipt", Version: "0.1.0-test", Commit: "5623732"},
			Platform:  receipt.Platform{OS: "linux", Arch: "amd64"},
			StartedAt: t0, FinishedAt: t0.Add(90 * time.Second), Completed: true, Redaction: receipt.RedactionNone,
			Options: receipt.Options{
				Levels:                       []receipt.Level{receipt.LevelExact, receipt.LevelContent, receipt.LevelProbable},
				ProbableTimeToleranceSeconds: 2,
				ImporterProfile:              receipt.ImporterProfile{Name: "unknown", RulesVersion: "0"},
				RulesVersion:                 "1",
			},
		},
		Source: receipt.Source{
			Kind: receipt.SourceZips, Name: "takeout-20261201T101500Z", ExportStamp: "20261201T101500Z", PartsCount: 2,
			Parts: []receipt.Part{
				{Number: 1, Name: "takeout-20261201T101500Z-001.zip", SizeBytes: 1 << 30, Status: receipt.PartRead},
				{Number: 2, Name: "takeout-20261201T101500Z-002.zip", SizeBytes: 1 << 20, Status: receipt.PartRead},
			},
			EntriesTotal: 14, SidecarsTotal: 6,
		},
		Target: receipt.Target{Kind: "folder", Name: "My <b>Photos", Capabilities: []string{"bytes", "name"}, AssetsTotal: 40},
		Checks: []receipt.Check{
			{ID: checkPartsSequence, Status: receipt.CheckFail, Observed: ptr[int64](2), Expected: ptr[int64](3)},
			{ID: checkPartsReadable, Status: receipt.CheckPass, Observed: ptr[int64](0), Expected: ptr[int64](0)},
			{ID: checkOrphanSidecars, Status: receipt.CheckWarn, Observed: ptr[int64](1), Expected: ptr[int64](0)},
			{ID: checkSidecarPairing, Status: receipt.CheckWarn, Observed: ptr[int64](2), Expected: ptr[int64](0), Detail: "same_name_sidecars_differ"},
			{ID: checkUserCount, Status: receipt.CheckWarn, Observed: ptr[int64](6), Expected: ptr[int64](9)},
			{ID: checkTargetReach, Status: receipt.CheckPass},
			{ID: checkRunCompleted, Status: receipt.CheckPass},
		},
		Items: []receipt.Item{
			{ID: "i1", Kind: "photo", TakenAt: ptr(t0.Add(-24 * time.Hour)), Albums: []string{"Trip"}, Components: []receipt.Component{exact, editedOK}},
			{ID: "i2", Kind: "live_photo", Components: []receipt.Component{content, motion}},
			{ID: "i3", Kind: "photo", Components: []receipt.Component{probable}},
			{ID: "i4", Kind: "photo", Albums: []string{"<i>Family</i>"}, Components: []receipt.Component{lost}},
			{ID: "i5", Kind: "photo", Components: []receipt.Component{broken}},
			{ID: "i6", Kind: "photo", Components: []receipt.Component{pending}},
			{ID: "i7", Kind: "video", Components: []receipt.Component{tooLarge}},
		},
	}
	receipt.Derive(r)
	if err := receipt.Encode(io.Discard, r); err != nil {
		t.Fatalf("sample receipt is not valid: %v", err)
	}
	return r
}

// allFound is a receipt whose verdict is all_accounted_for, from a folder source.
func allFound(t *testing.T) *receipt.Receipt {
	t.Helper()
	r := sample(t)
	r.Source = receipt.Source{Kind: receipt.SourceFolder, Name: "Takeout", Parts: []receipt.Part{}, EntriesTotal: 2, SidecarsTotal: 1}
	r.Checks = []receipt.Check{
		{ID: checkPartsSequence, Status: receipt.CheckNotRun},
		{ID: checkUserCount, Status: receipt.CheckPass, Observed: ptr[int64](1), Expected: ptr[int64](1)},
		{ID: checkRunCompleted, Status: receipt.CheckPass},
	}
	r.Items = r.Items[:1]
	r.Items[0].Components = r.Items[0].Components[:1]
	receipt.Derive(r)
	if r.Verdict.Outcome != receipt.OutcomeAllAccountedFor {
		t.Fatalf("allFound outcome %s", r.Verdict.Outcome)
	}
	return r
}
