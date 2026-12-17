# Decisions

An append-only log of the decisions that shape Takeout Receipt. Entries are never edited or
deleted; a later entry that changes course names the one it supersedes.

Status: **accepted** (decided by the maintainer) or **proposed** (recommended in a design document,
waiting for the maintainer's confirmation).

---

## D-001 · What a receipt promises — 2026-12-14 · accepted

A receipt proves that the photos and videos in a Google Takeout export reached a target, and
checks the export against itself: missing numbered zip parts, sidecar files with no media, and a
count the user types in from Google. It never claims to know Google's own count, because the
export can omit items the tool cannot see.

## D-002 · CLI first, one core — 2026-12-14 · accepted

The first front end is a command-line tool for people who self-host. The report it writes must be
readable by non-technical family members. A desktop or local-page version follows later and reuses
the same core library; no logic lives only in a front end.

## D-003 · Three match levels; lost versus skipped; no "safe to delete" — 2026-12-14 · accepted

Matches are graded: identical bytes (`exact`); the same image or video with metadata rewritten,
judged by a hash of the media payload only (`content`); and `probable`, judged by name, size and
capture time. An item that is not found is either *lost* or *intentionally skipped* by the
importer. The report never says "safe to delete".

## D-004 · MIT licence, clean-room — 2026-12-14 · accepted

The project is MIT-licensed. immich-go and Immich are AGPL-3.0: their source is never read,
copied or paraphrased. Immich is reached only through its public HTTP API as described in its
public documentation.

## D-005 · Read-only and local — 2026-12-14 · accepted

The tool never modifies the user's files. Zips are streamed, never extracted to disk. Everything
runs locally; the only network call is a read-only call to an Immich server the user names.

## D-006 · Test data — 2026-12-14 · accepted

Test data is synthetic or public domain only. No personal photos, no files of unknown licence.

## D-007 · Install channels from day one — 2026-12-14 · accepted

Releases ship through GitHub Releases, a Homebrew tap, winget, `go install`, and a Docker image
from the first public version.

## D-008 · Design for the long run — 2026-12-14 · accepted

More targets and report formats will follow. Prefer the most robust, future-proof design with the
least technical debt and the best user experience, even when a shortcut would ship sooner.

---

The entries below come from the first architecture pass (`ARCHITECTURE.md`, `RECEIPT-SPEC.md`),
after an independent design review aimed at rework when adding a third target or a desktop UI.

## D-009 · The receipt JSON is the only seam — 2026-12-14 · proposed

The engine produces a receipt; renderers and every front end consume only the receipt. Renderers
import nothing but `internal/receipt`, so any old receipt can be re-rendered by a newer tool, and a
desktop UI needs no engine internals to show results. The receipt carries facts and codes, never
English sentences; renderers compose text through per-locale catalogues.

## D-010 · A receipt that breaks the schema cannot be written — 2026-12-14 · proposed

`receipt.Encode` validates the envelope and each item row against the embedded
`schema/receipt.v1.json` and checks the totals and verdict invariants before writing a byte. This
adds one dependency, `github.com/santhosh-tekuri/jsonschema/v6`. Rows are validated one at a time,
so memory does not grow with the document.

## D-011 · Schema compatibility — 2026-12-14 · proposed

Status, level, outcome, check status, redaction and asset-state values, all field types, and the
invariants are frozen within a major version. Reason codes, check ids, capability tokens, digest
algorithms, kinds and roles may grow in a minor version. Producers are strict
(`additionalProperties: false`); consumers ignore unknown fields and show unknown codes as
"other". `items` is always the last key, so readers can stream rows.

## D-012 · "Skipped" belongs to an importer profile, not to a target — 2026-12-14 · proposed

The same server can be filled by different importers. The user names an importer profile; the
default `unknown` skips nothing, so a missing file is reported as lost unless a documented rule
says otherwise. Every rule cites the importer's public documentation, never its source code.

## D-013 · Match evidence — 2026-12-14 · proposed

The first read of every file computes SHA-256, SHA-1 and the content hash together, so a target
that publishes SHA-1 (Immich) never forces a second pass over 200 GB. Each match records which
digest proved it and whether the target reported it or we computed it. `probable` requires the
same normalised name **and** size **and** capture time within a tolerance, and claims a target
asset at most once.

## D-014 · Counting unit — 2026-12-14 · proposed

One item is what Google Photos shows as one photo or video. Album copies and duplicates collapse
into one item; a Live/Motion photo's still and video, and an edited copy with its original, are
components of one item; RAW + JPEG are two items; each burst frame is an item; sidecars are not
items. A file not recognised as media is an item of kind `other`, so nothing is silently dropped.
A run that stops early marks unprocessed items `not_checked`, never lost.

## D-015 · Share mode is a pure function — 2026-12-14 · proposed

The engine always produces the full receipt. `receipt.Redact` makes a shareable copy from any
receipt, including an old one read from disk. It removes names, paths, album names, dates,
digests, exact sizes, server names and target references. Receipts never hold absolute paths, in
any mode.

## D-016 · Resumable cache without a database — 2026-12-14 · proposed

Fingerprints are cached in append-only JSON-lines files in the user's cache folder, keyed by file
identity and per algorithm. A crash loses at most one line; adding an algorithm adds records
instead of invalidating the cache. Content hashes of downloaded target assets are cached the
same way.

## D-017 · Secrets — 2026-12-14 · proposed

The Immich API key comes from an environment variable or a no-echo prompt, never from a flag. It
travels as `target.Secret`, which prints `[redacted]` through every formatting, JSON and logging
path. Where the API exposes key permissions, keys that can write are refused.

## D-018 · Command line and exit codes — 2026-12-14 · proposed

The standard `flag` package, no CLI framework. The exit code is derived only from the verdict:
0 all accounted for, 1 review needed, 2 items missing, 3 incomplete, 64 usage error.

## D-019 · Engine API — 2026-12-14 · proposed

`engine.Preflight` (fast, before a long run) and `engine.Run` (with a context for cancellation and
a non-blocking, concurrency-safe `Observer` for typed progress events). Targets describe their
own inputs (`Factory.Spec`, with secret fields marked) so a desktop UI builds its forms without
per-target code.

## D-020 · Toolchain and CI — 2026-12-14 · proposed

Go 1.27. `staticcheck` is pinned through a `tool` directive in `go.mod` and run as
`go tool staticcheck`. CI runs on GitHub-hosted runners only: one matrix job on Ubuntu, macOS and
Windows (vet, `go test -race`, build; gofmt, `go mod tidy`, staticcheck on Ubuntu), with actions
pinned by commit SHA and module caching on.

## D-021 · D-009 to D-020 accepted — 2026-12-14 · accepted

The maintainer delegated reversible design calls before the first release. D-009 to D-020 are
accepted as written. Any of them can still be superseded by a later entry before v1.0 of the
receipt schema is published.

## D-022 · Content hashes carry a version — 2026-12-14 · accepted

The payload hashes from `internal/fingerprint` are version 1. Every content sum the source reports
records `Version: 1`, so a later change to which bytes are hashed bumps the version instead of
silently breaking matches against a cache or an older receipt.

---

The entries below narrow the scope after the gap memo (`docs/research/gap-memo.md`, kept in the private takeout-receipt-dev repository).

## D-023 · Plain-folder target only — 2026-12-14 · accepted

Supersedes the Immich parts of D-001 and D-005 and the "more targets will follow" in D-008.
The tool checks a Takeout against a plain folder only. Typed-count buckets, zip-part gaps, orphan
sidecars and the readable receipt stay. No Immich target is built: `immich-audit` already compares
a Takeout with Immich by checksum. The target interface (D-019) stays, so a target can be added later
if there is evidence it is needed. Until then the tool makes no network calls at all.

## D-024 · No desktop version planned — 2026-12-14 · accepted

Supersedes the "desktop or local-page version follows later" in D-002. The command line is the
only front end. Keeping logic out of the front end (D-002, D-009) still holds.

## D-025 · Install channels: GitHub Releases and `go install` — 2026-12-14 · accepted

Supersedes D-007. v0.1 ships through GitHub Releases (with checksums) and `go install`. Homebrew,
winget and a Docker image wait for evidence that people use the tool.

## D-026 · Payload hash checked against ExifTool before release — 2026-12-14 · accepted

Before release, the payload hash (D-022) is compared with ExifTool's `ImageDataHash` on a sample of
a real Takeout, and the result is recorded per format. The hashing code stays in `internal/`. A
standalone package is considered only if it matches ExifTool on a test corpus and covers HEIC and
video. Prior art: immich-go discussion #250 (strip metadata with exiftool, hash the rest) and
`bencevans/image-data-hash` (JPEG payload hashing, built to agree with ExifTool).

## D-027 · Same-name sidecars are never paired by name when they differ — 2026-12-14 · proposed

Context: in the real export (`docs/research/tkr-01b-real-export.md` in the private takeout-receipt-dev repository, "Same-name pair") the name
rule `X(n).ext` ↔ `X.ext.supplemental-metadata(n).json` attached each of two `IMG_0001.jpg`
sidecars to the other image. Nothing in the spec or codes could say "this metadata may belong to
another file", and the public promise is that the tool pairs each sidecar correctly.

Decision: in one folder, files whose names differ only by a `(n)` suffix form a same-name group.
When two or more of the group's sidecars are not identical documents (compared as parsed JSON,
so formatting does not count but every field does, `creationTime` and `url` included: two
separate uploads almost always differ),
`internal/source` marks every file of the group that has a sidecar `MetadataUncertain`. Their
metadata is not taken from the name rule: the capture time is kept only when all the group's
sidecars agree on it, and a sidecar's `archived` flag is not used (the `Archive/` folder still
is). Presence is unaffected: items are matched by content, never by sidecar.

The receipt reports it with one new check, `archive.sidecar_pairing` (`RECEIPT-CODES.md` §2):
`pass` when no item is affected, `warn` with detail `same_name_sidecars_differ` and
`observed` = affected items otherwise. Check ids and details are additive within a major
version (`RECEIPT-SPEC.md` §10) and the schema already accepts the id and detail by pattern, so
receipt schema v1 is unchanged. Because it is `warn`, an export with such a group gets verdict
`review_needed` even when every item is found. Naming the affected items in their rows (an
optional item field) is left for later, if a renderer needs it.

## D-028 · D-027 accepted — 2026-12-14 · accepted

The maintainer accepted D-027 as written, including its consequence: an export with a same-name
group whose sidecars differ ends in `review_needed` even when every item is found.

## D-029 · v0.1 ships without resume — 2026-12-14 · proposed

Narrows D-016 for v0.1. There is no `internal/cache`: a run reads every file it needs once per
run, and an interrupted run starts again from the beginning (it still writes an `incomplete`
receipt). The `--cache-dir` and `--no-cache` flags are gone until a cache exists. Within one run
each export file and each target file is still read at most once. A resumable cache is added
when a real library shows that a rerun takes too long; D-016's design (append-only JSON lines,
keyed per part and per algorithm, outside the user's folders) stands for when it does.

## D-030 · Folder target: content candidates are all unmatched supported files — 2026-12-14 · proposed

Refines `ARCHITECTURE.md` data flow step 4 under D-023. Step 4 computes target-side content hashes
only for candidates (same name stem or capture time) so that a remote library is never
downloaded whole. With a local folder as the only target there is nothing to download, and the
candidate rule reported a photo as lost when it had been renamed (by date, say) *and* had its
metadata rewritten, which breaks the promise "matches by image, not name". So, for the folder
target, the content level reads every target file that is still unmatched after the exact level
and has the extension of a format `fingerprint.Content` handles (JPEG, PNG, GIF, WebP,
HEIC/HEIF/AVIF, MP4/MOV/3GP). The levels keep their order; each file is still read at most once,
with both hashes from that one read; memory holds hash-to-file maps, never file contents. If one of
those files cannot be read, the items still unmatched are reported `error`
(`target_lookup_failed`), not `lost`. The name-stem rule stays for any future remote target
(`match.Input.ContentScan` is nil there).

## D-031 · Probable compares capture times read the same way on both sides — 2026-12-14 · proposed

A sidecar's `photoTakenTime` is an absolute UTC instant; an EXIF `DateTimeOriginal` is a
wall-clock reading with no time zone. Comparing one with the other would fail for every photo not
taken in UTC. So for a target that does not report capture times (the folder), the probable level
reads EXIF `DateTimeOriginal` (else `DateTime`) from the export file and from the target file
alike (`internal/capture`), and only for candidates that already share the normalised name and
the size. A target that reports capture times is compared with the sidecar time instead.
Consequence: on the folder target, probable applies only to files with EXIF (JPEG and TIFF-based
raw files); other formats are found at the exact or content level or not at all.

## D-032 · D-029, D-030 and D-031 accepted — 2026-12-14 · accepted

The maintainer accepted D-029 (v0.1 ships without resume), D-030 (folder target: every unmatched
supported file is a content candidate) and D-031 (probable compares capture times read the same
way on both sides) as written, including D-030's consequence that one unreadable target file turns
the remaining unmatched items into `error` rather than `lost`. ARCHITECTURE step 4 is refined by
D-030 for the folder target.

## D-033 to D-046 · Fixes from two outside audits — 2026-12-15 · accepted

Two outside code reviews of `9e0a836` returned "do not ship". The maintainer asked for the findings
to be fixed; the orchestrator ruled on the open choices and the fixes landed as #1 (source), #2
(matching, target, fingerprint) and #3 (outputs, receipt, render). Each entry below is one decision,
accepted under that request; the maintainer may revisit any of them.

- **D-033 · Content sum v2** (supersedes the v1 tag of D-022). PNG `pHYs` with equal X and Y is
  metadata; a still WebP's canvas is hashed; a HEIF item needs resolved data, with an extent cap;
  MP4 nesting must be legal and carry sample data; a Motion Photo JPEG also has a still-only sum.
  v1 and v2 sums never compare equal. (#2)
- **D-034 · The folder content scan sniffs bytes** (refines D-030). Every unmatched file whose first
  bytes are a format the fingerprint reads is a content candidate, whatever its extension. (#2)
- **D-035 · Like with like for capture times** (refines D-031). `DateTimeOriginal` is compared only
  with `DateTimeOriginal` and `DateTime` only with `DateTime`; with offsets on both sides, instants
  are compared. (#2)
- **D-036 · Links inside the target are not followed.** One that resolves inside the folder is
  skipped; any other is a listing error, so an item behind it is never called lost. The target
  root itself may be a link and is resolved. (#2)
- **D-037 · A Motion Photo whose video was stripped is partial:** the still matches by its
  still-only sum, the motion component is reported missing. (#2)
- **D-038 · Live and Motion Photos are paired by stem in one folder:** a `jpg/jpeg/heic/heif` still
  and a same-stem `mov/mp4/m4v` are one `live_photo` item; an ambiguous pair stays two items with
  the `archive.live_pairing` warning. (#1)
- **D-039 · Another series of the same export fails** `archive.other_series` and is never read or
  merged, because one archive path can be a different file in each series. (#1)
- **D-040 · Uncertain metadata** (extends D-027): with two sidecars for one file, or an incomplete
  same-name group, only a capture time every candidate agrees on is kept. (#1)
- **D-041 · Zip expansion ceiling:** an entry may declare at most 256 MiB + 100 x its compressed
  size; beyond that it is an `error` row without being read. (#1)
- **D-042 · Edited suffixes, RulesVersion 2:** localised suffixes are added only where a source is
  cited; others stay their own item. (#1)
- **D-043 · Outputs never land among the inputs:** refused (exit 64) inside either input tree, on a
  zip part or `render --in`, when two outputs are one file, or when the location cannot be
  resolved; compared by file identity. A `--takeout` folder and `--target` that overlap are refused
  too. (#3)
- **D-044 · Share copies are built from allow-lists,** never by deleting fields: no run times,
  sizes, platform or commit, a fresh run id, and generic labels for unknown values. (#3)
- **D-045 · Schema 1.1 is a one-time non-additive minor,** accepted because the format had no
  outside reader yet; a 1.0 receipt still renders, with its verdict worked out again. Later minors
  stay additive. (#3)
- **D-046 · An empty export fails** `archive.has_items`, and `render` re-derives the verdict from
  the rows instead of trusting the stored one. (#3)
- **D-047 · Schema 1.2 adds the reason code `source_too_large`** (level `none`, status `error`)
  for an export entry not read because of its declared size (the D-041 expansion ceiling, or a size
  that does not fit int64), instead of `source_corrupt`, so the report says "too large to check".
  An additive minor: same derivation rules as 1.1; a 1.1 reader shows it as "other". (#9)
