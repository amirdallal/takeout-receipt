# TKR-01b verdict

Moved here from [`gap-memo.md`](gap-memo.md); the text below is unchanged.

## TKR-01b verdict, 2026-12-14

**VERDICT: GO NARROW.** Build the plain-folder check within the three-chip cap (D-023..D-026).

Evidence: one real Takeout of 32 synthetic uploads (details in
[`tkr-01b-real-export.md`](tkr-01b-real-export.md)), the hash comparison in
[`payload-hash-vs-exiftool.md`](payload-hash-vs-exiftool.md), claims for the essay in
[`essay-fact-sheet.md`](essay-fact-sheet.md), and an unsent note in
[`immich-go-note-draft.md`](immich-go-note-draft.md).

Deciding reasons:

- **The plain-folder gap is real.** `immich-audit` checks against an Immich server only, and by
  SHA-1 of the whole file, so it would also miss a photo whose metadata a tool rewrote.
  `takeout-audit` compares with no target at all, and its sidecar rule (`name + ".json"`, 51
  characters) does not know `.supplemental-metadata.json`, the only form in this export: by its
  code it would call all 42 photos' sidecars missing (read, **not run**: it is an unvetted
  repository and was not executed here). Neither answers "is everything from my Takeout in this
  folder?".
- **The format supports payload and sidecar matching.** Every unedited file came back
  byte-identical; our payload hash matched all 41 to the right original and kept the edited copy
  and the two same-name images apart. After an ExifTool rewrite of every original, our hash and
  ExifTool's `ImageDataHash` both stayed equal on all 31 files ExifTool hashes and agree exactly on
  "same image"; ExifTool has no hash for GIF, ours stayed stable.
- **The typed count reconciles.** 42 media − 9 album duplicates − 1 edited copy = 32 items = the
  32 the library shows, 1 archived. Every bucket was computable from the export alone.
- **Name-based sidecar pairing is unsafe, which favours our design.** The two `IMG_0001.jpg`
  uploads came back with sidecars swapped against the images (by upload time). Matching presence
  by content, and flagging metadata of `(n)` pairs as uncertain, avoids that.
- **Demand passes the owner's rule: 7 threads from 7 people** (2 more borderline), each asking how
  to know a Google Photos move was complete, each a command-line user.

Against the verdict, stated so it is not lost:

- Only 2 counted threads (plus 1 borderline) are about a **plain folder**, all from before 2025.
  Every 2025–26 thread is about Immich, which `immich-audit` already serves. Reddit could not be
  searched by the tools here.
- Where the folder still holds Takeout's untouched files, `rclone check` or `hashdeep` by bytes
  would also work. Our edge is renamed, reorganised or rewritten folders, album duplicates and the
  bucketed count.
- Trash, Locked Folder, partner sharing, Live and Motion Photos, storage-saver items, other
  languages and multi-part exports were **not** in this export.

### Demand threads (item 4)

All opened through the GitHub API or forum page on 2026-12-14; first posts read.

| # | Thread | Date | Who | Target | Why it counts |
|---|---|---|---|---|---|
| 1 | https://github.com/immich-app/immich/discussions/27859 | 2026-04-16 | sonewtogithub | Immich | expected 9,000+, found 6,233 + 294; asks how to tell which were not uploaded; runs immich-go |
| 2 | https://github.com/simulot/immich-go/discussions/1382 | 2026-07-05 | lion-creek | Immich | 12,430 in the Takeout folder, 2,406 on the server; asks why the import is incomplete; CLI user |
| 3 | https://github.com/simulot/immich-go/discussions/923 | 2025-05-06 | MrScripter85 | Immich | importer counted ~156k, finished after ~81k; doubts everything arrived before deleting Google copies |
| 4 | https://github.com/simulot/immich-go/discussions/403 | 2024-07-26 | jacobstein123 | Immich | months missing after reruns; asks how to be sure every Takeout photo was uploaded |
| 5 | https://github.com/simulot/immich-go/issues/423 | 2024-08-04 | Algid | Immich | input 7,177 vs upload stats 6,234; asks whether the numbers should add up; ran `-dry-run` |
| 6 | https://github.com/TheLastGimbus/GooglePhotosTakeoutHelper/discussions/207 | 2023-05-08 | hidetheweed | **plain folder** | "How to verify that all photos are in the new folder?" after GPTH |
| 7 | https://github.com/TheLastGimbus/GooglePhotosTakeoutHelper/discussions/362 | 2024-12-18 | JonB451 | **plain folder** | asks whether anything checks the Takeout against the account for missing files |
| (8) | https://github.com/simulot/immich-go/issues/737 | 2025-02-20 | Ignaatious | Immich | borderline: report totals vs Immich don't match; asks what the total should be |
| (9) | https://forum.rclone.org/t/detecting-incomplete-file-download-from-google-photos/22697 | 2021-03-07 | timevortex | **local folder** | borderline: asks how to detect incomplete Google Photos downloads, but via the API, not Takeout |

Not counted: immich-go #1014, #1473, #1256 (bug reports, not "how do I check"), #1400, #1332,
#1050, #571, GPTH #205.

### Hash table (item 5)

See [`payload-hash-vs-exiftool.md`](payload-hash-vs-exiftool.md). Summary: JPEG, PNG, WebP, HEIC,
MP4 agree on all pairs, export and rewritten; GIF has no ExifTool hash; digest types MD5, SHA256,
SHA512 confirmed.
