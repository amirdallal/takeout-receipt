# Gap memo (desk half): is there a gap for Takeout Receipt?

TKR-01a. Desk research only: no tool was run and no export was opened. Every URL below was
accessed **2026-12-14**. Every format fact is **to confirm in TKR-01b on a real export**.

Clean-room: no source file of immich-go or Immich (both AGPL-3.0) was opened. Facts about them
come from their READMEs, docs, release notes and issues. Other projects (MIT/Apache) were read
only through docs and issues, except GPTH/GPTH_Neo (Apache-2.0), whose code was read for format facts.

## Verdict first

**Recommendation: pivot, not go as scoped. The owner decides.** Let TKR-01b's real export settle
the go/kill question (see (f)).

- **The kill test as the chip framed it fails.** immich-go's report plus Immich's integrity jobs
  do *not* answer "did every photo make it?". immich-go counts what it tried, and on Takeout
  imports it has dropped files without reporting them (#1473, open) and overstated "pending"
  (#1319, open). Immich's integrity jobs compare Immich with its own disk, so they cannot see a
  photo that was never uploaded.
- **A threat the brief did not name: the core idea shipped six days ago.**
  [`sethboyd09/immich-audit`](https://github.com/sethboyd09/immich-audit) (MIT, created
  2026-12-08) matches Takeout zips against Immich by SHA-1, read-only, and reports
  `missing`, metadata drift, album gaps and orphan sidecars. Its README opens with our question:
  "Did all my Google Photos actually make it into Immich?"
  [`DangTruong96/takeout-audit`](https://github.com/DangTruong96/takeout-audit) (MIT, v0.2.2)
  already detects missing numbered parts. Both projects have 0–1 stars and no users we can see.
- **"Nobody does this" is now false.** A go decision has to be "do it better and for more
  people", not "do the first one". The open question is in (f).

## (a) Neighbours

| Tool | What it checks | What it misses for us | Licence | Last activity | Source |
|---|---|---|---|---|---|
| **immich-audit** (sethboyd09) | Takeout zips or a folder vs Immich, by SHA-1 content. Reports `missing`, `metadata_differs` (date, GPS, favourite, archived), `album_missing`, `takeout_duplicate`, `server_duplicate`, `media_without_sidecar`, `sidecar_orphan`, `invalid_input`, `not_inspected`. Reads split zips without extracting. JSON report, exit codes 0–4 | Immich only, on a deliberately pinned and tested range of 3.2–3.4 (other versions refused). No plain-folder target. Series-aware, because the user labels each zip with its export (`--takeout export1=…`), but it says nothing about detecting missing numbered parts. No expected count entered by the user. Output is JSON plus a one-line summary, not something a non-technical reader can use. Needs Python 3.12. **Not gaps:** it accepts extracted folders, has an immich-go profile, and already says completion "never authorizes deleting originals". It looks agent-built and could add an HTML view quickly. 1 star, 1 release | MIT | created and pushed 2026-12-08 | https://github.com/sethboyd09/immich-audit |
| **takeout-audit** (DangTruong96) | Offline. Missing parts in a `-001…-NNN` run, CRC per zip, inventory per service, duplicates across parts, sidecar pairing across the set | No target comparison of any kind. No expected count. Sidecar rule is simple (name + `.json`, 51-char cap). No HTML report yet (its README lists one as to come). 0 stars | MIT | v0.2.2, pushed 2026-12-07 | https://github.com/DangTruong96/takeout-audit |
| immich-go | Importer. End-of-run counters: scanned image/video/sidecar, discarded, duplicated in input, missing metadata, uploaded, upload error, server has same/better asset. Newer builds print an "Asset Tracking Report" (Total/Processed/Discarded/Errors/Pending). Has `--log-file`, an error journal, `--dry-run`, and a checksum check against the server before upload | No independent check after upload; its own `docs/best-practices.md` says to compare source and destination counts by hand. On Takeout imports, files with the same path in two series are dropped silently (#1473, open), and "pending" was reported as 115,825 against about 2,817 real (#1319, open). #1159 (closed in 9 days) is a folder upload, not a Takeout: trashed items were not reported. By default it skips unmatched, trashed, archived and partner media, and `--manage-raw-jpeg Keep*` drops one file of each pair. No missing-part check | AGPL-3.0 | push 2026-11-14, v0.32.0 2026-06-25, about 7.3k stars | https://github.com/simulot/immich-go/tree/main/docs · /issues/1159 · /issues/1319 |
| Immich integrity jobs | **Shipped in v3.0.0** (2026-07-02, PR #24205). Checks untracked files (on disk, not in the DB), missing files (in the DB, not on disk) and checksum mismatches. Runs nightly | Knows nothing about the source, so a photo that never arrived is invisible to it | AGPL-3.0 | v3.0.0, 2026-07-02 | https://docs.immich.app/administration/system-integrity · https://github.com/immich-app/immich/pull/24205 |
| skatsubo/immich-library-check | Immich DB vs disk, written to `library.mismatch.tsv` and `library.tsv`. Author calls it a proof of concept | Same blind spot as the integrity jobs, and now superseded by them | none stated | 2025-12-13 | https://github.com/skatsubo/immich-library-check |
| takepair (automa-tan) | Media ↔ JSON pairing in an extracted folder. Its non-goals say it does not verify archive completeness or compare binary content | No target. Archived 2026-07-23 and moved to git.meowc.at (returned 403) | MIT | v0.1.0, 2026-07-18 | https://codeberg.org/automa-tan/takepair |
| kamatama1228/takeout-audit | Counts media matched to sidecars before import, writes a CSV | Says its rules are untested on a real Takeout. 1 commit | MIT | 2026-10-11 | https://github.com/kamatama1228/takeout-audit |
| coltenkrauter gist | Gaps between the first and last `takeout-*.tgz` | `.tgz` only, so it never sees zips. Cannot detect a missing *last* part. Nothing inside the archive | n/a | 2023-09-20 | https://gist.github.com/coltenkrauter/88a39b19ef67debdd3284e7af0845924 |
| GPTH Neo (Xentraxx) | Organises and dates an extracted Takeout and logs skipped/merged files | A log, not a reconciliation, and no target check. One album mode deletes album-only files | Apache-2.0 | v6.4.4, 2026-12-12 | https://github.com/Xentraxx/GooglePhotosTakeoutHelper_Neo |
| Ente Takeout import | Imports zips/folders and matches JSON; on retry it skips files already uploaded | No documented report of missing files. Its docs warn that a photo and its JSON split across zips may not match | AGPL-3.0 | active | https://ente.com/help/photos/migration/from-google-photos/ |
| rclone check (+ archive backend) | One-way compare by size and hash; `--missing-on-dst` lists what is missing. Can read zips read-only | Path-based: breaks once Takeout is renamed or flattened. Cannot query Immich. Knows nothing of sidecars, album duplicates, parts or edited/Live copies. **The strongest "you don't need this" case for a plain-folder target that kept Takeout's paths** | MIT | 2026-12-11 | https://rclone.org/commands/rclone_check/ |
| hashdeep | Hash manifest and audit. Audit mode reportedly matches by hash and reports moved files (unverified today) | Needs extracted files. No Immich, no Takeout semantics | public domain | 2025-09-20 | https://github.com/jessek/hashdeep |
| czkawka, fclones, rmlint, jdupes | Find duplicate content by hash across two trees (not examined today) | Find duplicates rather than reconcile two trees. Any byte-hash tool fails once GPTH or exiftool has rewritten EXIF in the target | various | not checked | not checked |

**Context: Google's API is closed.** Since 2025-03-31 the Photos Library API can list only media
the calling app created; the `photoslibrary.readonly` scope is gone. No third-party tool can count
a user's whole Google library. A count the user types in is the only independent figure. Source:
https://developers.google.com/photos/support/updates

## (b) Takeout format facts (all to confirm in TKR-01b)

Confidence: **D** documented by Google · **R** reported in issues/blogs · **G** guess.
Google does not document the Photos layout; immich-go's docs say so too.

| Fact | Claim | Source | Source date | Conf. |
|---|---|---|---|---|
| Folder layout | `Takeout/<Google Photos>/Photos from YYYY/` plus one folder per album; also `Failed Videos` and localized untitled/auto folders | https://github.com/simulot/immich-go/blob/main/docs/misc/google-takeout.md | 2025-09 | R |
| Localization | The top folder and year prefix follow the account language (`Google Fotos`, `Fotos von`, `Foto da`, …). Some exports put an odd space in `Photos from` | same; GPTH issues /461 /472 /473 /480 (github.com/TheLastGimbus/GooglePhotosTakeoutHelper) | 2025-12 to 2026-04 | R |
| Archive / Trash / Locked | Localized special folders (`Trash`/`Corbeille`/`Papierkorb`…, `Locked Folder`), plus flags in the sidecar (trashed, `inLockedFolder`) | GPTH_Neo `constants.dart`; https://github.com/simulot/immich-go/issues/945 | 2025-06 | R |
| Album metadata | One localized `metadata.json` per album folder (`métadonnées.json`, `Metadaten.json`, …); its title may be empty | immich-go google-takeout.md | 2025-09 | R |
| Sidecar, classic | `IMG_1234.jpg.json` | same | before 2024 | R |
| Sidecar, new | `IMG_1234.jpg.supplemental-metadata.json`, first reported 2024-10. Both styles appear in 2025–26 exports | https://github.com/TheLastGimbus/GooglePhotosTakeoutHelper/issues/353 · https://gist.github.com/AkuEgor/41f758cdf305d6c97608cd5f06a140fc | 2024-10 to 2026-04 | R |
| Truncation | **51 characters for the whole sidecar name, `.json` included**, which leaves suffixes like `.supplemental-metada.json`, `.suppl.json`, or no suffix at all. Whether the count is bytes, UTF-16 units or code points: G | GPTH `json_extractor.dart`; GPTH_Neo matcher (`maxLength: 51`); AkuEgor gist | 2020 to 2026 | R (51) / G (unit) |
| `(n)` numbering | Old style: `IMG(1).jpg` ↔ `IMG.jpg(1).json`. New style: `IMG.jpg.supplemental-metadata(1).json`, with `(n)` added after truncation, so the name can exceed 51 | immich-go google-takeout.md; https://github.com/simulot/immich-go/issues/1419 | 2026 | R |
| Edited suffix | `-edited` en, `-bearbeitet` de, `-modifié` fr, `-modificato` it, `-bewerkt` nl, `-edytowane` pl, `-編集済み` ja, `-editat` ca. es/pt `-editado` is **unconfirmed** (`-editada` and `-ha editado` reported). The edited copy has no JSON of its own and uses the original's | GPTH `extras.dart`; immich-go google-takeout.md (confirms fr/de/it only) | 2025–26 | R / G (es, pt, others) |
| Album duplication | **Inconsistent.** Older exports hold the same bytes in both the album folder and the year folder. Some 2025–26 exports have album folders with only JSON. Counting bytes twice is not a safe assumption either way | immich-go google-takeout.md; https://github.com/simulot/immich-go/issues/1014; https://github.com/Xentraxx/GooglePhotosTakeoutHelper_Neo/issues/133 | 2024-07 to 2026-07 | R |
| Live Photos (iPhone) | `IMG_x.HEIC` + `IMG_x.MP4`/`.MOV` with the same stem; usually only the still has a JSON | https://github.com/simulot/immich-go/issues/1321 · /issues/1473 | 2026 | R |
| Motion Photos (Pixel) | `PXL_….MP.jpg`: a JPEG with the MP4 appended inside it. Older exports have separate `.MP`/`.MV` files | GPTH_Neo README; https://github.com/immich-app/immich/issues/31801 | 2023 to 2026-09 | R |
| Split archives | Older names `takeout-YYYYMMDDTHHMMSSZ-NNN.zip`; newer `takeout-…Z-S-NNN.zip` with a **series** number S. `(n)` numbering restarts per series, so **two different files can share one path across series** (136 collisions in one export) | immich-go google-takeout.md; https://github.com/simulot/immich-go/issues/1473 | 2026-10 | R |
| Format and size | Zip or tgz, split past the chosen size (Google's help page names 50 GB); links expire after about 7 days, 5 downloads each | https://support.google.com/accounts/answer/3024190 | 2026-12 | D |
| Manifest | **No documented manifest** of the part count or item totals inside the archive | same | 2026-12 | D (absence) |
| Incremental Takeout | Since about 2026-06: Photos-only exports every 2 months, holding only new or edited items. Whether deletions are carried is not stated | https://9to5google.com/2026/06/01/google-photos-schedule-export/ | 2026-06 | D + R |
| Sidecar fields | `title`, `photoTakenTime.timestamp`, `creationTime`, `geoData`/`geoDataExif`, `googlePhotosOrigin` (incl. `fromPartnerSharing`). There is no official schema | immich-go google-takeout.md | 2025–26 | R |
| Takeout's own loss | A 2019 incident (incomplete archives, and other users' videos included), which Google acknowledged. No confirmed 2025–26 zero-byte reports found | https://9to5google.com/2020/02/03/google-photos-video-strangers/ | 2020-02 | R |

Format hazards for our own matcher: matching only on media↔sidecar pairs at 51 characters reached
95.2% on one 52k-file export (AkuEgor gist). Storage-saver items are recompressed but keep
their extension, so "identical bytes" against camera originals will fail by design.

## (c) Immich API facts for a read-only target

Sources are static archived docs (v1.140/v1.142) plus release notes and the v3 migration guide,
because api.immich.app renders only with JavaScript. **Re-check against the current v3.4 docs in TKR-02.**

| Need | Answer | Source | Conf. |
|---|---|---|---|
| List assets | `POST /api/search/metadata` (`searchAssets`). `/sync/full-sync` and `/sync/delta-sync` were removed in v3. `/sync/stream` stores ack checkpoints, so it is probably not read-only (G) | https://v1.142.1.archive.immich.app/docs/api/search-assets · https://immich.app/blog/v3-migration | D |
| Checksum | `checksum` on `AssetResponseDto`, a "base64 encoded sha1 hash" | https://v1.140.1.archive.immich.app/docs/api/search-assets | D (v1.140) |
| Paging | `page` (≥1) and `size` (1–1000); loop until `assets.nextPage` is null. Since v3, omitting `visibility` returns every visibility except locked | same · v3-migration | D |
| Read-only key | Yes. Scoped permissions since v1.113.0, selectable in the UI since v1.135.0. Reading needs `asset.read` (plus `album.read` and `user.read` for albums and owner); immich-audit uses exactly those three | `gh release view v1.113.0/v1.135.0 -R immich-app/immich`; https://v1.140.1.archive.immich.app/docs/api/create-api-key | D |
| Bulk checksum check | `POST /assets/bulk-upload-check` exists but **requires `asset.upload`**, so we do not use it. Page through `search/metadata` and match on our side | https://v1.142.1.archive.immich.app/docs/api/check-bulk-upload | D |
| Useful fields | `originalFileName`, `fileCreatedAt`, `localDateTime`, `exifInfo.fileSizeInByte`, `livePhotoVideoId`, `stack`, `duplicateId`, `isTrashed`, `visibility`, `isOffline` | search-assets page | D |
| Version churn | v4.0.0-rc.1 (2026-12-07) removes deprecated fields. Any Immich target needs a stated, tested version range and must refuse others, as immich-audit does | https://github.com/immich-app/immich/releases | D |

## (d) awesome-selfhosted eligibility

**Not eligible.** It lists network services, and its rules exclude a command-line application
"which relies on a separate file synchronisation/server program"
([CONTRIBUTING](https://github.com/awesome-selfhosted/awesome-selfhosted-data/blob/master/CONTRIBUTING.md)).
The same file requires a first release "more than 4 months ago" and bans LLM-written
submissions, so any later entry would have to be written by a person. The better fit is the official
[awesome.immich.app](https://immich.app/blog/immich-awesome) list (a PR to `immich-app/static-pages`),
which already lists immich-go and other tools.

## (e) Evidence of demand

| Thread | Date | What it says |
|---|---|---|
| https://github.com/immich-app/immich/discussions/27859 | 2026-04-16 | 14 zips; the user expected >9,000 photos and immich-go found 6,233 photos + 294 videos with 1,608 assets missing metadata. Asks how to tell which ones are missing. **One user, not a family.** |
| https://www.dreamhost.com/guides/immich/google-photos-to-immich/ | 2026-10-22 | A migration guide citing the same thread: "Nobody in the thread worked out why." |
| https://github.com/simulot/immich-go/issues/1014 | 2025-07-19 | Album has 620 photos in Google, 493 in Immich |
| https://github.com/simulot/immich-go/issues/1473 | 2026-10-18 | Different photos with the same path in two series silently dropped as duplicates; the summary shows nothing wrong |
| https://github.com/simulot/immich-go/issues/1256 | 2025-12-17 | 46,162 assets: 7,380 uploaded, about 38,001 "duplicates" the user says are not duplicates |
| https://aicybr.com/blog/google-photos-to-immich-migration-guide | 2026-09-01 | Its verification step says to compare counts and hash originals, and names no tool |

This evidence is weak:
- **Thin.** Six links, and two of them (the discussion and the DreamHost guide) are one case.
  Reddit was blocked for the fetcher.
- **Immich-only.** **No** thread asks for a plain-folder check.
- **Silence cuts both ways.** Both competitors sit at 0–1 stars. That is evidence of little pull,
  not only of weak rivals.
- **A free check already exists.** Re-running immich-go with `--dry-run` against the server reports
  "server has same asset" per file. For many users that may be good enough, though it inherits
  immich-go's matching blind spots (#1473).
- **Distribution unproven.** awesome-selfhosted is out (see (d)), and awesome.immich.app is the
  only channel identified.
- **Proposed kill threshold for TKR-01b:** fewer than 5 independent threads (hand-fetched from
  r/immich and r/selfhosted, 2025–26) asking how to verify a Takeout migration.

## (f) Kill test

**The thing none of them does:** reconcile a count the user types in from Google against the
Takeout's own files, in named buckets (trash, archive, partner, edited copies, Live pairs, album
duplicates), and against what actually landed, matched on the media payload so that EXIF rewrites
do not break it. Then hand back a receipt a non-technical family member can read.

Each half has a limit:
- **The Takeout check is partial.** With no manifest, a missing *last* part cannot be detected
  (the same flaw the memo charges the gist with). The typed count is the only backstop, and
  whether it can be reconciled is unknown until a real export is examined.
- **The other pieces are small.** A part check, an HTML view and a single binary are each a small
  PR to immich-audit (MIT).

The one piece that is genuinely ours is payload-only hashing, owner decision 3's second match
level. No neighbour has it, and it is the only way to verify a plain folder after GPTH or exiftool
has rewritten EXIF.

**Case against:** immich-audit covers the Immich half today, iterates fast, and handles series
better than we assumed. Contributing to it is a real option.

**Case for:** a plain-folder target matched by payload hash, the bucketed count reconciliation,
and a receipt written for family readers.

**Gate:** TKR-01b should test on the owner's export whether the Google Photos UI count can be
reconciled to Takeout files within named buckets, and should apply the demand threshold in (e).
If both pass, build only the completeness-plus-receipt layer (standalone or contributed). If
either fails, kill.

### Advisor critique

Fable advisor's strongest objection: "The memo's own facts say Takeout completeness is
unprovable, yet the differentiator promises proof."

Answer: accepted. The draft said "prove" and "any Immich version"; both are gone. The Takeout half
now promises only checks with stated limits: a missing last part is called undetectable, and the
typed count is a reconciliation in named buckets, never a claim about Google's own count (owner
decision 1). Whether that reconciliation works at all is now the TKR-01b gate, not an assumption.
The advisor also recommended pivot; we adopted that as the verdict and adopted its corrections
on #1159, on immich-audit's scope, and on the weak demand evidence.

## Re-verification, 2026-12-14 (orchestrator, GitHub API)

| Item | Checked | Result |
|---|---|---|
| `sethboyd09/immich-audit` | repo metadata + README | 1 star, created and last pushed 2026-12-08, not archived, MIT. Takeout (split zips read in place, or a folder) vs Immich by SHA-1; reports missing, metadata drift (date, GPS, description, favourite, archived), album gaps, duplicates on both sides, sidecar orphans, invalid input, not inspected. Read-only, key never in the report. Live-tested on Immich 3.2.4, 3.3.6 and 3.4.2. Its README is careful and complete; treat it as a capable tool, not a weak one. |
| `DangTruong96/takeout-audit` | repo metadata + README | 0 stars, last pushed 2026-12-07, not archived, MIT. Offline audit of a Takeout set: completeness of numbered parts, inventory, duplicates across parts, sidecar pairing across parts, and an optional unified deduplicated folder. No target comparison. |
| immich-go #1473 | issue read in full | Open, 2026-10-18. With two Takeout series, different files with the same path are dropped as duplicates and their sidecars overwrite each other; "the summary doesn't show anything wrong". The reporter found 138 missing of 9,859 media files (v0.32.0, Immich 3.3.1). Supports the silent-loss claim. |
| immich-go #1319 | issue read in full | Open, 2026-03-08. The Asset Tracking Report overstated "pending" (115,825 reported against about 2,817 real); the reporter says the import itself was correct. This is a **miscount in the report, not lost files**: cite it only as "the importer's own report can be wrong", never as data loss. |

Demand gate counting rule (owner, 2026-12-14): at least 5 threads from different people, each
asking how to check that a migration was complete, each from someone who could run a command-line
tool. Threads from non-technical Mac users do not count. TKR-01b lists them here with links.

## TKR-01b verdict, 2026-12-14

Moved to [`tkr-01b-verdict.md`](tkr-01b-verdict.md) (verdict: **GO NARROW**).
