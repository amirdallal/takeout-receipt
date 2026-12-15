# Payload hash vs ExifTool `ImageDataHash` (TKR-01b, D-026)

Run 2026-12-14 on Windows 11, ExifTool 13.68 (`winget OliverBetz.ExifTool`), Go 1.27.4,
`internal/fingerprint` at origin/main `85d9fce` (unchanged). Inputs:

- **originals**: the 32 files uploaded to the throwaway Google account (the plain-folder target).
- **export**: the 42 media files in the real Takeout zip `takeout-20261214T190939Z-1-001.zip`
  (album duplicates and the edited copy included), each paired to its original by exact bytes,
  and `img_005-edited.jpg` paired to `img_005.jpg` by name.
- **rewritten**: a copy of the originals after one ExifTool write per file
  (`-XMP-dc:Description=… -AllDates=2001:01:01 00:00:00 -GPSLatitude/Longitude=10`), so every
  file's bytes changed while its pixels or samples did not. This is the case that matters: the
  Takeout copies were byte-identical to the originals, so on the export alone any byte hash would
  agree.

"Equal" means the hash of the copy equals the hash of its original. ExifTool was run three times,
with `-api ImageHashType=MD5`, `SHA256` and `SHA512`; the three always agreed with each other.

## Per format

| Format | Pairs (export / rewritten) | Bytes equal (export / rewritten) | Ours equal (export / rewritten) | ExifTool equal (export / rewritten) | Same-image verdicts agree? |
|---|---|---|---|---|---|
| JPEG | 36 / 27 | 36 / 0 | 36 / 27 | 36 / 27 | yes, all 63 |
| JPEG, edited copy (`img_005-edited` vs `img_005`) | 1 / – | 0 | **not equal** (correct: pixels changed) | **not equal** | yes |
| PNG | 1 / 1 | 1 / 0 | 1 / 1 | 1 / 1 | yes |
| WebP | 1 / 1 | 1 / 0 | 1 / 1 | 1 / 1 | yes |
| HEIC | 1 / 1 | 1 / 0 | 1 / 1 | 1 / 1 | yes |
| MP4 | 1 / 1 | 1 / 0 | 1 / 1 | 1 / 1 | yes |
| GIF (animated) | 1 / 1 | 1 / 0 | 1 / 1 | **no hash** (ExifTool 13.68 prints no `ImageDataHash` for GIF) | not comparable; ours stayed stable |

Equivalence check over all 106 files (32 originals, 42 export, 32 rewritten): our hash splits them
into 33 "same image" classes, ExifTool into 32. Restricted to the files ExifTool hashes (everything
but the 3 GIFs), the two partitions are **identical**. The extra class is the GIF.

Distinctness: the two different images both named `IMG_0001.jpg` got different hashes from both
tools, as did `img_005` and its edited copy. Neither tool merged two different images.

The hash **values** never match between the tools (ours is framed and tagged
`takeout-receipt/content/v1/…`, D-022). Only the "same image or not" verdicts are comparable.

## Digest options

`-api ImageHashType` accepted `MD5` (32 hex chars), `SHA256` (64) and `SHA512` (128). `SHA1` was
refused ("Invalid ImageHashType setting") and ExifTool fell back to MD5. Confirmed on this run.

## Mutation

One byte of `img_001.jpg` flipped inside the entropy-coded scan (offset 77914 of 78114): our
content hash changed (`ce2a96…` to `5bb07d…`) and ExifTool's changed (`bf9824…` to `5aaafe…`).
Both detect a pixel change.

## Limits

- 32 synthetic images, one ExifTool write per file. No GPTH, Immich, phone, `ffmpeg -movflags
  faststart` or rotation rewrite was tested. No Live Photo or Motion Photo (needs a real phone).
- AVIF and MOV were not in the set.
- Harness: a throwaway `main` package that called `fingerprint.Exact` and `fingerprint.Content`,
  plus Python joins; none of it is committed.
