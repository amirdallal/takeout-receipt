# Decisions from D-033 (2026-12-15 onward)

Part of the [decision log](../DECISIONS.md). Entries are never edited or deleted.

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

## D-048 · A run that never started writes nothing — 2026-12-28 · accepted

When the export or the target folder cannot be opened, `check` writes no receipt, report or share
copy, whether or not earlier ones exist, says so on stderr and exits 3. A run that is cancelled, or
fails after both were opened, still writes its `incomplete` receipt. A folder that cannot be listed
counts as not opened. (#15)
