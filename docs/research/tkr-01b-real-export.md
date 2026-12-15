# TKR-01b: what a real Takeout export contains

One real Google Photos Takeout, requested 2026-12-14 19:09:39Z from a throwaway account holding 32
synthetic images (no real people). Answer key and originals: kept outside the repo by the
orchestrator. The export is **one zip part, 85 entries, ~3 MB**, every entry name flagged UTF-8.
Extracted into an empty directory with a path-escape check; nothing from it is committed. Every
fact below was read from that export on 2026-12-14, unless marked otherwise.

Small sample, one account language (English), one export date, web uploads only. A fact confirmed
here is confirmed **for this export**, not for every Takeout.

## Inventory

| Folder | Media | Sidecars | Other |
|---|---|---|---|
| `Takeout/Google Photos/Photos from 2012` … `Photos from 2026` (11 year folders) | 32 (31 items + 1 edited copy) | 31 | – |
| `Takeout/Google Photos/Archive` | 1 (`img_018`) | 1 | – |
| `Takeout/Google Photos/Album A` | 5 | 5 | `metadata.json` |
| `Takeout/Google Photos/Album B` | 4 | 4 | `metadata.json` |
| **Total (85 entries)** | **42** | **41** | **2** |

No `archive_browser.html`, no top-level manifest, no `Trash` or `Bin` folder, no `Failed Videos`.

Every one of the 41 exported media files that is not the edited copy is **byte-identical** to the
file that was uploaded (SHA-256 of the whole file). Original-quality uploads come back untouched.

## Section (b) format facts, checked

Status: **confirmed**, **corrected** (the export shows something else), **not observable** (this
export cannot say).

| Fact (gap memo (b)) | Status | What the export shows |
|---|---|---|
| Folder layout | **corrected (partly)** | `Takeout/Google Photos/Photos from YYYY/` plus one folder per album, as claimed. Archived items get their **own `Archive` folder and are not in a year folder**. No `Failed Videos` or untitled folder here |
| Localization | not observable | English account only |
| Archive / Trash / Locked | **corrected** | Archive: `Archive/` folder **and** `"archived": true` in the sidecar. Trash: **not observable** (nothing was in the trash; see "Trashed item" below). Locked Folder: not tested |
| Album metadata | **confirmed** | `metadata.json` (English name) per album: `title`, `description`, `access` (`"protected"`), `date` |
| Sidecar, classic `IMG.jpg.json` | **not observed** | none in this export |
| Sidecar, new `.supplemental-metadata.json` | **confirmed** | all 41 sidecars use it |
| Truncation at 51 characters | **corrected for this export** | No truncation. The 82-character name kept its full media name and a **109-character** sidecar name (`a_very_long_file_name_…_2023.jpg.supplemental-metadata.json`). The 51-character rule may still hold for other exports or older ones; it did not apply here |
| `(n)` numbering | **confirmed (new style)** | Same-name uploads became `IMG_0001.jpg` and `IMG_0001(1).jpg`; sidecars `IMG_0001.jpg.supplemental-metadata.json` and `IMG_0001.jpg.supplemental-metadata(1).json` (`(n)` after `supplemental-metadata`). Whether each sidecar pairs with the right image: see "Same-name pair" below |
| Edited suffix | **confirmed (en)** | `img_005-edited.jpg` next to `img_005.jpg`, **no sidecar of its own**. Bytes differ from the original (79,546 vs 80,204); not byte- or payload-equal to it. Other languages not observable |
| Album duplication | **confirmed: full byte copies** | `img_010` exists 3 times (year folder, Album A, Album B), byte-identical. Every album file is a full copy of the year-folder file, **with its own sidecar** whose `creationTime` (time added to the album) and `url` differ from the year-folder sidecar's. The "album folders hold only JSON" variant did not occur |
| Live Photos / Motion Photos | not observable | no phone media in the set |
| Split archives | **confirmed (name)** | one part named `takeout-20261214T190939Z-1-001.zip`, i.e. the **series** form `…Z-S-NNN` with S=1. Multi-part behaviour not observable |
| Format and size | confirmed (zip) | zip, one part |
| Manifest | **confirmed (absence)** | no file anywhere states a part count or an item total |
| Incremental Takeout | not observable | one-off export |
| Sidecar fields | **confirmed, plus fields** | `title`, `description`, `imageViews`, `creationTime` (upload or album-add time), `photoTakenTime`, `geoData`, `geoDataExif` (only when the file had GPS), `url`, `googlePhotosOrigin.webUpload.computerUpload`, and when set: `favorited: true`, `archived: true` |
| Takeout's own loss | not observable | nothing was missing from this export (all 32 uploads present) |

### Per test file

| Test | Result |
|---|---|
| `img_005` edited ("Enhance", saved) | original kept as `img_005.jpg` (byte-identical) plus `img_005-edited.jpg`; one sidecar, named for the original |
| `img_007` favourite | `"favorited": true` in the sidecar |
| `img_008` description | `"description": "Test description for takeout receipt"` |
| `img_009` date changed to 2012-10-10 09:15 | sidecar `photoTakenTime` = 2012-10-10 16:15:00 UTC (09:15 in the account's US Pacific zone); **file moved to `Photos from 2012`**; file bytes unchanged, so its EXIF still says 2024 |
| `img_010` in two albums | 3 byte-identical copies, 3 sidecars |
| `img_018` archived | only in `Archive/`, `"archived": true` |
| `img_019` ("trashed" in the first answer key) | never trashed; an ordinary photo in `Photos from 2024`. Trash not tested, see below |
| Two `IMG_0001.jpg` | see below |
| 82-char name | not truncated (media or sidecar) |
| `תמונה.jpg`, `café.jpg` | names kept, stored NFC, UTF-8 flag set; sidecar names keep them too |
| `no-exif.jpg`, `diagram.png`, `anim.gif`, `sticker.webp` | `photoTakenTime` = upload time (2026-12-14 19:04:16Z); all in `Photos from 2026` |
| `gps.jpg` | `geoData` and `geoDataExif` both 48.8584, 2.2945; other files have zeros in `geoData` and no `geoDataExif` |
| EXIF times without zone | read as the account's zone: EXIF 2016-02-02 10:15:01 became 18:15:01 UTC (UTC−8) |
| `clip.mp4` (creation_time 2022-05-01T12:00Z) | `photoTakenTime` 2022-05-01 12:00:00 UTC, unshifted |
| `phone.heic` | byte-identical, `photoTakenTime` 2023-07-05 01:30 UTC |
| HEIC / MP4 / GIF / WebP / PNG | all exported byte-identical, each with a sidecar |

### Trashed item

**Not tested.** The answer key said `img_019` was trashed. The orchestrator re-checked the account
live on 2026-12-14: the click had only dismissed Google's first-time trash explainer, Trash is
empty, and `img_019` is an ordinary library photo. Its presence in `Photos from 2024` with no flag
is therefore correct and says nothing about how Takeout treats trash. Whether trashed items are
exported, and how they are marked, remains **not proven**.

### Same-name pair

**Finding: pairing by name attaches each sidecar to the other image.**

Upload order, from the orchestrator: `dupA/IMG_0001.jpg` went up first, as one file of a 30-file
browser upload at about 19:04:16–20Z; `dupB/IMG_0001.jpg` went up alone about 10–15 s later.

| Export file | Bytes are (SHA-256 match) | Sidecar it pairs with by name | That sidecar's `creationTime` (upload) |
|---|---|---|---|
| `IMG_0001.jpg` | `dupA` (82,655 bytes, uploaded first) | `IMG_0001.jpg.supplemental-metadata.json` | **19:04:35Z** (the time of `dupB`'s upload) |
| `IMG_0001(1).jpg` | `dupB` (83,382 bytes, uploaded second) | `IMG_0001.jpg.supplemental-metadata(1).json` | **19:04:20Z** (the time of `dupA`'s upload) |

Both sidecars carry the same `title` (`IMG_0001.jpg`) and the same `photoTakenTime`; only
`creationTime` and `url` differ. The media files were numbered in upload order, the sidecars the
other way round, so the name rule (`X(n).ext` ↔ `X.ext.supplemental-metadata(n).json`) swaps them.
Evidence is one pair and the upload times; this is an observation about one export, not a claim
about how Google numbers files in general.

What it means for us: any metadata read from a same-name sidecar (date, GPS, description,
favourite) can belong to the other image. Presence is unaffected when items are matched by
content hash, which does not use the sidecar. The receipt should say "metadata uncertain" for a
`(n)` pair whose sidecars differ, rather than trust the name rule.

## Typed-count reconciliation (item 3)

The user's typed count: **32** items in the Google Photos library, 1 of them archived (the answer
key first said 31 with one trashed; the orchestrator corrected it after checking the account live,
see "Trashed item"). This is the number a person reads off Google's UI. It is **not** a count
Google publishes for the export, and nothing below claims it is.

| Bucket | Files | Running total of items |
|---|---|---|
| Media files in the export | 42 | |
| − album duplicates (byte-identical to a year-folder or Archive file) | −9 | |
| − edited copies (`-edited`, no own sidecar) | −1 | |
| = distinct items in the export | | **32** |
| of which archived (`Archive/`, `archived: true`) | 1 | counted in the 32 |
| trashed | 0 (none in the library) | |
| Sidecars | 41 = 32 items + 9 album copies | not items |
| Album `metadata.json` | 2 | not items |
| **Typed count** | | **32** |
| **Unexplained** | | **0** |

**The reconciliation closes exactly**, and every bucket could be computed from the export alone:
album duplicates by byte identity (or by album folder), the edited copy by its `-edited` suffix and
missing sidecar, archived items by folder and flag. All 32 distinct items also matched the plain
folder by exact bytes and by payload hash.

Limits, stated plainly: one part, English, no trash, no partner sharing, no Live or Motion Photos,
no storage-saver items, 32 files. The trash, partner and Live buckets remain untested. The first
answer key's mistake shows the other limit: the typed count is only as good as what the person
reads off the screen.
