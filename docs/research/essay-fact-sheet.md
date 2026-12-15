# Essay fact sheet (TKR-01b)

Every claim the launch essay might make about Takeout loss, immich-go and the neighbours. One row
per claim. "Verified" means opened and read on the date shown; GitHub facts were read through the
GitHub API (`gh api`). Clean-room: no immich-go or Immich source was opened, only issues and docs.

**Rule for the essay: cite only rows marked "yes", and use the wording in the "Safe wording"
column. Rows marked "no" or "partly" stay out.**

## Takeout itself

| # | Claim | Source | Verified | Checked | Safe wording |
|---|---|---|---|---|---|
| T1 | Takeout contains no manifest of parts or item totals | real export, 2026-12-14 (`tkr-01b-real-export.md`); https://support.google.com/accounts/answer/3024190 | yes (one export; help page names none) | 2026-12-14 | "The export carries no list of what it should contain." |
| T2 | Archives are split at a size the user picks (50 GB named), expire in about 7 days, 5 downloads each | https://support.google.com/accounts/answer/3024190 | yes | 2026-12-14 | as stated |
| T3 | Google acknowledged a 2019 Takeout bug (21–25 Nov 2019) that gave some users incomplete archives and other people's videos; under 0.01% of Photos Takeout users | https://9to5google.com/2020/02/03/google-photos-video-strangers/ | yes | 2026-12-14 | "In 2019 Google confirmed some exports were incomplete." Do not imply it happens today |
| T4 | Since 2026-06 Takeout offers scheduled Photos exports every 2 months for a year; later ones hold only new or edited items | https://9to5google.com/2026/06/01/google-photos-schedule-export/ | yes | 2026-12-14 | as stated; whether deletions are carried: unknown |
| T5 | No third-party tool can count a user's whole Google Photos library: since 2025-03-31 the Library API lists only media the app created and `photoslibrary.readonly` is removed | https://developers.google.com/photos/support/updates | yes | 2026-12-14 | as stated |
| T6 | Album photos are exported as full extra copies (one per album plus the year folder) | real export | yes, this export | 2026-12-14 | "In our test export, a photo in two albums came out three times." Older reports say some exports hold JSON only in album folders: do not generalise |
| T7 | How Takeout treats trashed photos | real export | **no**: nothing was in the trash (answer-key error, corrected by the orchestrator) | 2026-12-14 | do not claim anything about trash |
| T7b | Two different photos with the same name: the export numbered the images in upload order and the sidecars the other way round, so pairing by name gives each image the other's metadata | real export + orchestrator's upload order | yes, one pair in one export | 2026-12-14 | "In our test, two photos with the same name got each other's metadata files." Not a general claim |
| T8 | Takeout truncates long sidecar names to 51 characters | GPTH/immich-go reports | **no**: the real export did not truncate an 82-character name | 2026-12-14 | do not claim; at most "older exports were reported to truncate" |
| T9 | Original-quality uploads come back byte-identical | real export, 41 of 41 non-edited files | yes, this export | 2026-12-14 | "In our test, every unedited photo came back bit for bit." |
| T10 | An edited photo comes back as two files, the original and `-edited`, with one metadata file | real export | yes, this export (English) | 2026-12-14 | as stated |

## immich-go (cite as "the importer's own reports can be wrong", never as blame)

| # | Claim | Source | Verified | Checked | Safe wording |
|---|---|---|---|---|---|
| I1 | With two Takeout series, different files with the same path are dropped as duplicates and their sidecars mixed up; the summary shows nothing wrong. Reporter: 138 missing of 9,859 (v0.32.0) | https://github.com/simulot/immich-go/issues/1473 (open, opened 2026-10-18 by Olexandr1904, 5 comments) | yes | 2026-12-14 | "An open immich-go issue reports files silently dropped when two export series share a path." |
| I2 | The Asset Tracking Report overstated "pending" (115,825 vs about 2,817) | https://github.com/simulot/immich-go/issues/1319 (open, 2026-03-08, perelin) | yes | 2026-12-14 | **a miscount, not lost files**: "the importer's own summary can be wrong" |
| I3 | Album had 620 photos in Google, 493 in Immich | https://github.com/simulot/immich-go/issues/1014 (open, 2025-07-19, lueckem) | yes (title, state, date); counts from TKR-01a | 2026-12-14 | "a user found 127 photos missing from one album" |
| I4 | 46,162 assets, about 38,001 flagged duplicates the user says are not | https://github.com/simulot/immich-go/issues/1256 (**closed** 2025-12-21, Nurul9615) | partly: closed 4 days after opening; resolution not read | 2026-12-14 | leave out, or say it was closed |
| I5 | Folder upload, trashed items not reported | https://github.com/simulot/immich-go/issues/1159 (closed 2025-11-16) | yes, but it is a **folder** upload, not a Takeout | 2026-12-14 | leave out of Takeout claims |
| I6 | Indexed sidecars `(n)` not matched with edited images | https://github.com/simulot/immich-go/issues/1419 (open, 2026-08-14) | title and state only | 2026-12-14 | optional |
| I7 | immich-go: AGPL-3.0, about 7.3k stars, last push 2026-11-14, latest release v0.32.0 (2026-06-25) | `gh api repos/simulot/immich-go`, `gh release view` | yes | 2026-12-14 | as stated |
| I8 | immich-go's docs tell users to compare source and destination counts by hand | `docs/best-practices.md` (TKR-01a) | no, not re-read today | 2026-12-14 | re-read before citing |

## Users asking

| # | Claim | Source | Verified | Checked | Safe wording |
|---|---|---|---|---|---|
| U1 | A user with 14 zips (~50 GB) expected 9,000+ photos, immich-go found 6,233 photos + 294 videos, and asked how to tell which were not uploaded | https://github.com/immich-app/immich/discussions/27859 (2026-04-16, sonewtogithub) | yes | 2026-12-14 | as stated |
| U2 | Other public threads asking how to verify a migration | gap memo, "TKR-01b verdict" thread table | see that table | 2026-12-14 | cite only threads marked "counts" |

## Neighbours (credit them; never call them weak)

| # | Claim | Source | Verified | Checked | Safe wording |
|---|---|---|---|---|---|
| N1 | `sethboyd09/immich-audit` (MIT, Python, 1 star, pushed 2026-12-08) compares a Takeout with **Immich** by SHA-1 of the whole file | README via `gh api` | yes | 2026-12-14 | "If you moved to Immich, immich-audit already does this check." |
| N2 | immich-audit has no plain-folder target | README | yes (README names only an Immich server as target) | 2026-12-14 | as stated |
| N3 | `DangTruong96/takeout-audit` (MIT, Python, 0 stars, pushed 2026-12-07) audits a Takeout offline (parts, CRC, duplicates, sidecar pairing) and compares with **no** target | README and source via `gh api` | yes | 2026-12-14 | as stated |
| N4 | takeout-audit's sidecar rule (`name + ".json"`, 51-character cap) does not recognise `.supplemental-metadata.json`, so on our real export it would report every photo's sidecar missing | `takeout_audit.py` lines 52–54, 697–715, read 2026-12-14; tool **not run** | partly: by reading, not by running | 2026-12-14 | do not publish as a criticism; if anything, open an issue with them first |
