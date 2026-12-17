package render

// The English message catalogue of the human-facing renderers. Every sentence a reader sees is
// composed here from codes, so the wording rules of docs/RECEIPT-CODES.md §5 are applied in one
// place and tested against every registered renderer (bannedPhrasesEN).

import "github.com/amirdallal/takeout-receipt/internal/receipt"

// Check ids (docs/RECEIPT-CODES.md §2). Spelled out here because render never imports engine.
const (
	checkPartsSequence  = "archive.parts_sequence"
	checkPartsReadable  = "archive.parts_readable"
	checkOrphanSidecars = "archive.orphan_sidecars"
	checkSidecarPairing = "archive.sidecar_pairing"
	checkUserCount      = "archive.user_count"
	checkOtherSeries    = "archive.other_series"
	checkMetadata       = "archive.metadata_readable"
	checkLivePairing    = "archive.live_pairing"
	checkPhotosScope    = "archive.photos_scope"
	checkHasItems       = "archive.has_items"
	checkTargetReach    = "run.target_reachable"
	checkRunCompleted   = "run.completed"
)

// bannedPhrasesEN may never appear in English output (docs/RECEIPT-CODES.md §5, rules 1, 6, 7).
var bannedPhrasesEN = []string{
	"safe to delete", "you can delete", "100%", "guaranteed", "all your photos",
	"all parts present", "google's count",
}

var headlineEN = map[receipt.Outcome]string{
	receipt.OutcomeAllAccountedFor: "Every item in this export was found.",
	receipt.OutcomeReviewNeeded:    "Nothing is reported missing, but some things need a look.",
	receipt.OutcomeItemsMissing:    "Some items were not found, or the export itself is incomplete.",
	receipt.OutcomeIncomplete:      "The check did not finish. This shows only what was checked.",
}

const (
	scopeEN = "This compares this Google Takeout export with the folder, and nothing else. " +
		"It cannot see photos or videos that Google left out of the export."
	keepEN   = "Keep your Takeout files until you have looked at every item this page lists."
	sharedEN = "This is a shareable copy: file names, folders, albums, dates and sizes were removed. " +
		"Items are shown by number and file type only."
	emptyEN = "The export holds no photos or videos, so nothing could be checked. " +
		"Make sure you gave the right zip part or folder."
)

// cannotSeeEN is the "what this receipt cannot see" list (RECEIPT-SPEC.md §1).
var cannotSeeEN = []string{
	"Photos and videos Google did not put in the export, for example from shared albums, partner sharing or the trash, or items Google failed to package.",
	"A missing last zip part: the part names do not say how many parts there are, so make sure you downloaded every part Google offered.",
	"Whether a file in the folder opens correctly. A match means the same picture is there, not that every program can show it.",
}

// countLabelsEN names the rows of the counts table, in display order.
var countLabelsEN = [...]string{
	"Found: the same file",
	"Found: the same picture, its details (like the date) changed",
	"Probably the same: please check",
	"Partly found: part of it is missing",
	"Not found",
	"Skipped: the importer does not take it",
	"Could not be read",
	"Not checked",
}

var reasonEN = map[string]string{
	"same_bytes":                   "Found: the same file.",
	"same_media_metadata_differs":  "Found: the same picture, its details changed.",
	"same_name_size_and_time":      "Probably the same: same name, size and time taken. Please check.",
	"not_found":                    "Not found in the folder.",
	"target_asset_already_claimed": "Not found: the only similar file was already matched to another item.",
	"importer_unsupported_type":    "Skipped: the importer does not take this type of file.",
	"importer_size_limit":          "Skipped: the file is too large for the importer.",
	"source_unreadable":            "Could not be read from the export.",
	"source_corrupt":               "The file in the export is damaged.",
	"source_too_large":             "Too large to check: the export gives it a size no photo or video comes near.",
	"target_lookup_failed":         "The folder could not be searched for it.",
	"run_incomplete":               "Not checked: the check stopped first.",
	"level_not_available":          "Not checked: this folder cannot be compared this way.",
}

var kindEN = map[string]string{
	"photo": "photo", "video": "video", "live_photo": "live photo", "other": "other file",
}

var roleEN = map[string]string{
	receipt.RolePrimary: "the file", receipt.RoleMotion: "the motion video", receipt.RoleEdited: "the edited copy",
}

var stateEN = map[receipt.AssetState]string{
	receipt.StateTrashed: "in the trash", receipt.StateArchived: "archived", receipt.StateOffline: "offline",
}

var checkStatusEN = map[receipt.CheckStatus]string{
	receipt.CheckPass: "OK", receipt.CheckWarn: "Look", receipt.CheckFail: "Problem", receipt.CheckNotRun: "Not checked",
}

var groupEN = map[group]string{
	groupLost: "Not found", groupError: "Could not be read", groupPartial: "Partly found",
	groupSkipped: "Skipped", groupNotChecked: "Not checked", groupReview: "Please check",
}

// checkTextEN says what one check found, in one or two plain sentences.
func checkTextEN(c receipt.Check) string {
	o, e := deref(c.Observed), deref(c.Expected)
	if c.Status == receipt.CheckNotRun {
		if c.ID == checkUserCount {
			return "You did not enter the number of items Google Photos showed you, so there was nothing to compare."
		}
		return "This was not checked in this run."
	}
	pass := c.Status == receipt.CheckPass
	switch c.ID {
	case checkPartsSequence:
		if pass {
			return "No gaps in the zip part numbers. A missing last part cannot be detected."
		}
		return sprintf("A zip part is missing: %s found, numbered up to %d.", many(o, "part", "parts"), e)
	case checkPartsReadable:
		if pass {
			return "Every zip part opened."
		}
		return sprintf("%s could not be opened.", many(o, "zip part", "zip parts"))
	case checkOrphanSidecars:
		if pass {
			return "Every metadata file belongs to a photo or video in the export."
		}
		return sprintf("%s: describes a photo or video that is not in the export.", many(o, "metadata file", "metadata files"))
	case checkSidecarPairing:
		if pass {
			return "Every metadata file was paired with its own photo or video."
		}
		if c.Detail == "sidecars_differ" {
			return sprintf("%s: more than one metadata file could describe it and they differ, so which date and "+
				"details belong to it cannot be told; the pictures themselves were still checked by their content.",
				many(o, "item", "items"))
		}
		return sprintf("%s: shares a file name with another (like IMG.jpg and IMG(1).jpg) and their metadata "+
			"files differ, so which date and details belong to which of them cannot be told; the pictures "+
			"themselves were still checked by their content.", many(o, "item", "items"))
	case checkUserCount:
		s := sprintf("The export has %d items, the same as the number you entered.", o)
		if o != e {
			s = sprintf("The export has %d items; the number you entered is %d. Google counts some things "+
				"differently, so look into it, but this alone does not mean photos are missing.", o, e)
		}
		if c.Detail == "count_unreliable" {
			s += " Some files or zip parts could not be read, so this count may be off."
		}
		return s
	case checkOtherSeries:
		if pass {
			return "No zip parts of another export were found next to the part you gave."
		}
		return sprintf("%s of another export with the same name and date %s next to the part you gave and "+
			"%s not read: check each export on its own.", many(o, "zip part", "zip parts"), wasWere(o), wasWere(o))
	case checkMetadata:
		if pass {
			return "Every metadata file could be read."
		}
		return sprintf("%s could not be read or understood, so some dates and details may be missing.",
			many(o, "metadata file", "metadata files"))
	case checkLivePairing:
		if pass {
			return "Every Live Photo still was paired with its video where it had one."
		}
		return sprintf("%s more than one possible partner, so the still and the video were left as "+
			"separate items: please check them.", many(o, "Live Photo had", "Live Photos had"))
	case checkPhotosScope:
		if pass {
			return "The Google Photos folder was told apart from other Google products."
		}
		return "The export holds folders of several Google products and none is named like Google Photos, " +
			"so all of them were read as photos: the item count may include files that are not photos."
	case checkHasItems:
		if pass {
			return "The export holds photos or videos."
		}
		return "The export holds no photos or videos, so nothing could be checked."
	case checkTargetReach:
		if pass {
			return "The folder could be read."
		}
		return "The folder could not be read."
	case checkRunCompleted:
		if pass {
			return "The check ran to the end."
		}
		return "The check was stopped before it finished."
	}
	return sprintf("Other check %q: %s.", c.ID, c.Status)
}
