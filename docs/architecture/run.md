# Architecture: how a run behaves

Part of the [architecture](../ARCHITECTURE.md).

## Data flow of one `check` run

1. **Discover.** `source.Open` looks at the input. For zips it finds every part that shares the
   export's prefix (`takeout-20261201T101500Z-001.zip` … `-014.zip`), reads each central
   directory, and records the set of part numbers it found. For a folder it walks the tree.
2. **Inventory.** The source streams `Entry` values (archive-relative path, size, mod time, zip
   CRC-32, opener). `source.Assemble` groups them into `Item`s — the counting unit defined in
   `RECEIPT-SPEC.md` §4: album copies of the same bytes collapse into one item, a Live/Motion
   photo's still and video become two components of one item, an `-edited` copy is a component
   of its original, and JSON sidecars attach to the media they describe (unattached sidecars feed
   an archive check).
3. **Fingerprint.** For each component the engine reads the bytes once and takes everything it
   needs from that pass: SHA-256, `fingerprint.Content` (with a Motion Photo JPEG's still-picture
   sum) and the EXIF time `internal/capture` reads from the first 256 KiB. Two zip entries stored
   under one name are hashed apart, never through one cached digest (each is then read for the
   inventory and again for the fingerprint).
4. **Index the target.** The folder target resolves the folder it was given once (it may itself
   be a link), then streams `Asset`s (ref, target path, name, size, state). Links, junctions and
   other reparse points inside it are not followed. One that resolves inside the folder is skipped
   (its target is listed under its own path); any other is reported as a part that could not be
   listed, so an unmatched item is then `error`, not `lost`. Opening a listed file checks that it
   is still the regular file that was listed (identity, size, modification time). The engine
   builds lookup maps by size and digest and by normalised name (Unicode NFC, lower case). Target
   files are read only when needed, each at most once, both hashes and the EXIF time from that one
   read: for the exact level, every file of a size an unmatched component has, indexed by digest
   per size; for the content level, every still-unmatched file whose first bytes are a format
   `fingerprint.Content` reads, whatever its name or extension (D-030; the start of other files is
   looked at and the rest is not read). A future remote target would hash only name-stem
   candidates instead, so a library is never downloaded whole.
5. **Match.** For each component the matcher tries the levels in order — exact, content,
   probable — using only the capabilities the target declared. `probable` claims a target asset at
   most once (`RECEIPT-SPEC.md` §5.2). A component with no match is then offered to the
   **importer profile**: if the profile says the importer would have refused it, it is *skipped*
   with an `importer_*` reason; otherwise it is *lost*. The default profile `unknown` refuses
   nothing, so without a profile nothing is ever called skipped.
6. **Check.** Archive checks (missing numbered parts, unreadable parts, orphaned sidecars,
   same-name sidecars that cannot be paired (D-027), the count the user typed in) and run checks (target reachable, run finished) are evaluated.
7. **Receipt.** The engine builds the full `receipt.Receipt` and calls `receipt.Derive` to fill
   totals, `review` flags and the verdict. It never redacts.
8. **Write.** The front end calls `receipt.Redact` if the user asked for a shareable copy (a pure
   function that also works on an old receipt read from disk), then `receipt.Encode`, which
   validates the envelope and every row against the schema and checks the invariants before a byte
   reaches the writer. A receipt that fails validation is a bug: nothing is written.
9. **Render.** The front end hands the receipt (and the shareable copy, if any) to the HTML
   renderer, which writes the report next to the JSON.

## Streaming and memory bounds

* **Zips are never extracted.** `archive/zip` reads the central directory through
  `io.ReaderAt` on the opened part; each entry is streamed through its decompressor straight
  into the hashers. For the exact digests the peak buffer per worker is the decompressor window
  plus hash blocks (~ 64 KiB), independent of file size. `fingerprint.Content` takes an
  `io.Reader` and may buffer container metadata (an MP4 `moov` box, HEIC item tables) up to a cap
  its package documents; the engine budgets memory per worker as that cap plus 64 KiB.
* **One reader per part.** Within one zip part entries are hashed one at a time, in the
  inventory's order (by archive path, not by local-header offset, so the reads are not strictly
  forward on disk). Parallelism is *across* parts, not within one; an extracted folder's files
  are spread over the workers. `--jobs` sets the workers, capped at the number of parts (or
  folder lanes) and at 64. The target side uses the same number of workers: before each level
  reads, the matcher hands the engine the files that level will ask for (`match.Input.Prefetch`),
  the workers read them, and the matcher then takes the kept reads one by one in its own order,
  so results do not depend on timing. Every export file and every target file is opened once per
  run (D-029). A cancelled run stops at its next read and is never marked completed.
* **What stays in memory** is the inventory: one compact record per component (path, size,
  times, fingerprints) — budget ≤ 512 bytes per component, so a 500 000-photo library stays under
  ~ 256 MiB. The fingerprint bytes themselves are not kept beyond the record.
* **The receipt** is held as Go structs (no generic JSON tree). `receipt.Encode` validates the
  envelope once and then each row on its own against `$defs/item` (or `$defs/item_shared`), writing
  rows as it goes, so validation memory is one row, not the document. `items` is always the last
  key, so a streaming decoder (added to `receipt` when a reader needs it; `Decode` reads whole
  documents today) and any other tool can read rows one at a time instead of loading a document of
  several hundred MiB.
* **The HTML report** lists every item that needs attention (lost, skipped, error, not checked,
  partly found, needing review) in full; found items are listed up to `render.Options.RowCap`
  (default 1000) and the rest are left to the JSON receipt, which the report names.

## Resume

v0.1 has no cache and no resume (D-029): a run reads every file it needs once, and an
interrupted run writes an `incomplete` receipt and starts again from the beginning next time.
When a real library shows that a rerun takes too long, a resumable hash cache is added as D-016
describes (append-only JSON lines keyed per part and per algorithm, outside the user's folders,
holding hashes and archive-relative paths only).

## Concurrency

* A worker pool of `min(4, GOMAXPROCS)` by default (`--jobs` overrides) hashes components; one
  part is owned by one worker at a time (sequential I/O, above).
* Matching starts after the source side is complete; it reads target files only as the levels
  need them (data flow step 4), over the same worker limit.
* Everything takes a `context.Context`; Ctrl-C cancels, workers finish the entry they are on, and
  the CLI writes an *incomplete* receipt (verdict `incomplete`) so the user
  sees what was checked.
* The engine reports progress through `engine.Observer` (a small interface, nil-safe); it never
  writes to stdout itself.

## Error model

Four classes, each with a defined landing place:

| Class | Example | Where it lands |
|---|---|---|
| **Per-entry** | a corrupt zip entry, a file that cannot be read, a target file that cannot be read | a receipt row with `status: "error"` and a reason code; the run continues |
| **Per-check** | a missing numbered zip part, sidecars with no media | a check with `status: "fail"`/`"warn"`; the run continues |
| **Never started** | no Takeout found at the path, target folder missing or unreadable | the engine returns an empty receipt **and** an `*engine.NotStartedError`; the CLI writes no file, so an earlier receipt and report stay as they were, says so on stderr and exits 3 |
| **Fatal to the run** | cancellation, a target folder that disappears during the run | the engine returns a partial receipt **and** an error; the CLI writes the receipt with verdict `incomplete` and exits 3 |

A run has started once the export and the target folder have both been opened. Opening a folder
includes listing its top level, so one that cannot be read is refused before the export is
fingerprinted. Cancellation is always the second kind, however early it comes.

Errors are values. Packages return wrapped errors with `%w`; sentinel errors and typed errors
(`*source.EntryError`, `*target.AccessError`) carry the reason code that ends up in the receipt.
Raw error strings from the OS or a server are **not** copied into the receipt (they can contain
absolute paths); the receipt carries a reason code, and the CLI prints the full
error to stderr for the person running it.

CLI exit codes are derived from the verdict, never computed separately: `0` all accounted for,
`1` review needed, `2` items missing, `3` incomplete, `64` usage error (`RECEIPT-CODES.md` §4).
