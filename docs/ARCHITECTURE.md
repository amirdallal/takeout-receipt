# Architecture

Takeout Receipt answers one question for one person: *after I moved my photos out of Google
Photos, did every photo make it?* It reads a Google Takeout export (the numbered zip parts, or
the folder they were unpacked into), reads the plain folder the photos went to (D-023), and
writes a **receipt**: one JSON document that follows [`RECEIPT-SPEC.md`](RECEIPT-SPEC.md),
rendered as a single-file HTML page a non-technical relative can read.

This document is the map every later change builds on. Decisions behind it are logged in
[`DECISIONS.md`](DECISIONS.md).

## Promises the design must keep

| Promise | What it forces in the design |
|---|---|
| Read-only on the user's files | No package opens a user file for writing. Zips are read in place through `io.ReaderAt`; nothing is extracted to disk. The only files written are the receipt and its HTML report, never inside the target folder. |
| Fully local | No telemetry, no update check, no network calls at all (D-023). |
| Honest scope | The receipt proves *Takeout → target* completeness and checks the Takeout export against itself. It never claims to know Google's own count, and never says "safe to delete". |
| Survives 200+ GB | Streaming reads, bounded memory, each file read at most once per run. An interrupted run writes an `incomplete` receipt; v0.1 has no resume (D-029). |
| A broken file is a row, not a crash | Every per-file failure becomes a receipt row with a reason. Only failures that make the whole run meaningless (no source at all, target unreachable) stop the run, and even then a receipt is written that says so. |
| Clean-room MIT | No code, structure or text from AGPL projects. |

## Layers

```mermaid
flowchart LR
  CLI["cmd/takeout-receipt<br/>(CLI front end)"] --> ENG
  ENG["internal/engine<br/>(run orchestration)"] --> SRC["internal/source<br/>(Takeout zips / folder)"]
  ENG --> TGT["internal/target<br/>(folder)"]
  ENG --> MAT["internal/match<br/>(levels: exact / content / probable)"]
  ENG --> REC["internal/receipt + internal/render<br/>(contract, JSON / HTML)"]
```

1. **Core library** (`internal/engine` and everything under it). Pure Go, no `os.Exit`, no
   printing, no flag parsing, no reading of environment variables. Two calls:
   * `engine.Preflight(ctx, cfg) (*Plan, error)` — a fast check: parts found and gaps, files and
     bytes to read. The CLI prints it as the first lines.
   * `engine.Run(ctx, cfg, obs) (*receipt.Receipt, error)` — the run. Cancellation through `ctx`;
     progress through `obs`.

   `engine.Observer` receives typed events: `PhaseStarted{Phase}`, `Progress{Phase, Done, Total,
   Bytes, BytesTotal}`, `ItemResolved{ItemID, Status}`, `Warning{Code}`. The engine calls it from
   worker goroutines, so an implementation MUST be safe for concurrent use and MUST NOT block (a
   UI forwards events to its own channel and drops or coalesces under pressure).
2. **Front end.** The CLI (`cmd/takeout-receipt`) is the only one (D-024). It owns argument
   parsing, progress display and choosing output files; it calls `engine.Preflight` and
   `engine.Run` and holds no matching logic, so another front end could be added without moving
   any. Each target describes its own inputs with its factory's `Spec()`.
3. **Renderers** (`internal/render`). Take a finished receipt and write bytes. They import only
   `internal/receipt`, never the engine, so a renderer can be pointed at a receipt JSON file
   written months ago by an older version.

The receipt JSON is the seam between all three: nothing about a run is available to a renderer
that is not in the receipt, which is why `takeout-receipt render` can rebuild the HTML report
from a receipt written earlier.

## Package map

| Package | Owns | Imports (internal) |
|---|---|---|
| `cmd/takeout-receipt` | flags, `--help`, subcommands `check`, `render` and `version`, exit codes, terminal progress | `engine`, `render`, `receipt`, `buildinfo` |
| `internal/buildinfo` | tool name, version, commit (set by `-ldflags` at release, read from `debug.ReadBuildInfo` otherwise) | — |
| `internal/engine` | `Preflight` and `Run`: open source and target, read every file once, assemble items, match, run checks, build and validate the receipt | `source`, `target`, `importer`, `match`, `receipt`, `fingerprint` |
| `internal/source` | Takeout inputs: zip-part set and extracted folder; part discovery and numbering; streaming entries; grouping entries into **items** (the counting unit) | — |
| `internal/target` | the `Target` interface, `Spec`, capabilities, and the registry; one sub-package per target; `target/folder` is the only one (D-023) | — |
| `internal/importer` | the `Profile` interface: which files a given importer would have refused (decides *skipped*); `unknown` is the default and skips nothing | `source` |
| `internal/match` | the `Matcher` interface and `match.Default`: exact (SHA-256), content (payload hash), probable (name, size and EXIF capture time, D-031) | `source`, `target` |
| `internal/receipt` | the wire contract: Go types for `schema/receipt.v1.json`, `Encode`/`Decode`, schema validation per row, invariant checks, `Redact`, `Derive` (totals and verdict) | `schema` |
| `internal/render` | the `Renderer` interface, `Options` and registry; JSON and HTML renderers; the English message catalogue | `receipt` |
| `internal/fingerprint` | `Exact` (SHA-256 of all bytes) and `Content` (SHA-256 of the media payload, metadata excluded). Built by its own chip; this layer only calls it. | — |
| `schema` | `receipt.v1.json`, embedded with `go:embed` so the binary validates against the exact file in the repo | — |

Dependency direction is strictly downward in that table: `receipt` and `render` never import
`source`, `target`, `match` or `engine`. A test (`internal/arch_test.go`, later chip) will fail the
build if that changes.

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

Three classes, each with a defined landing place:

| Class | Example | Where it lands |
|---|---|---|
| **Per-entry** | a corrupt zip entry, a file that cannot be read, a target file that cannot be read | a receipt row with `status: "error"` and a reason code; the run continues |
| **Per-check** | a missing numbered zip part, sidecars with no media | a check with `status: "fail"`/`"warn"`; the run continues |
| **Fatal to the run** | no Takeout found at the path, target folder unreadable, cancellation | the engine returns a partial receipt **and** an error; the CLI writes the receipt with verdict `incomplete` and exits non-zero |

Errors are values. Packages return wrapped errors with `%w`; sentinel errors and typed errors
(`*source.EntryError`, `*target.AccessError`) carry the reason code that ends up in the receipt.
Raw error strings from the OS or a server are **not** copied into the receipt (they can contain
absolute paths); the receipt carries a reason code, and the CLI prints the full
error to stderr for the person running it.

CLI exit codes are derived from the verdict, never computed separately: `0` all accounted for,
`1` review needed, `2` items missing, `3` incomplete, `64` usage error (`RECEIPT-CODES.md` §4).

## Security

* **Filenames are untrusted.** A Takeout entry or folder name can contain `<script>`, RTL
  overrides or control characters. The HTML renderer uses `html/template` (contextual escaping)
  and never `text/template` or string concatenation. The report has no script at all, and a
  `Content-Security-Policy` meta tag (`default-src 'none'`, inline styles only) forbids every
  load. Control and bidi characters are shown as text (`[U+202E]`), so a name cannot reorder or
  hide the text around it. Tests feed hostile names through the renderer and assert there is no
  script, no URL and no external reference in the output.
* **No secrets.** The folder target takes a path and nothing else; the tool makes no network
  calls. `target.Secret` stays in the target interface for any later target that needs one.
* **No absolute paths** in the receipt or the report, ever (`RECEIPT-SPEC.md` §3); share mode also
  removes names, albums, dates, digests, sizes and target references, in the JSON and the HTML.
* **Zip safety.** Entry names are treated as data, never joined onto a filesystem path (nothing is
  extracted, so zip-slip cannot happen). Decompression is bounded by the entry's declared size and
  stops with an `error` row if the stream exceeds it (zip-bomb guard).

## Adding a target

A target is anything photos can be moved *to*. Adding one (PhotoPrism, a Synology Photos folder,
another server) is a new sub-package under `internal/target/` plus a registry line; nothing in
`match`, `receipt` or `render` changes.

A target registers a `target.Factory`: `Kind()`, `Spec()` (its input fields for any front end,
with `secret` flags), and `Open(ctx, values) (Target, error)`. The opened `target.Target` gives:

* `Describe()` — kind, a display name that holds no secret, the server version if any, and its
  **capabilities** as an open set of tokens (`RECEIPT-CODES.md` §3): which digests it reports
  without a download, whether it can stream bytes, whether it knows capture time, names, state.
* `Assets(ctx)` — stream every asset: ref, target path, name, size, capture time, state
  (`active`, `trashed`, `archived`, `offline`), and the digests it reports.
* `Open(ctx, ref)` — stream an asset's original bytes, if it declared `bytes`.

The matcher reads capabilities instead of switching on target kind, so a new target gets every
match level it can support. Whether a missing file was *skipped* is not a target property: the
same server can be filled by different importers. That is an `importer.Profile`, chosen by the user
(default `unknown`), recorded in the receipt with its rules version, its rules taken only from the
importer's public documentation with a citation per rule. A folder-layout variant (Synology's
`@eaDir` thumbnail folders) is an option of the folder target — an ignore list — not a new target.
A matched asset that is `trashed`, `archived` or `offline` sends the item to review.

## Adding a renderer

Implement `render.Renderer` (`Name`, `MediaType`, `FileExt`, `Render(ctx, w, *receipt.Receipt,
Options)`) and register it. `render.Options` carries `Locale`, `TimeZone` and `RowCap`. A renderer
receives an already-redacted receipt when the user asked for a shareable copy, so it cannot leak
what it never sees. Human-facing text comes from a message catalogue keyed by code and locale;
the wording rules and per-locale banned-phrase lists (`RECEIPT-CODES.md` §5) are tested against
every registered renderer. Because a renderer depends only on the receipt, any old receipt can
be re-rendered by a newer tool.

## Dependencies

The standard library covers zip, hashing, JSON, HTML templating and flag parsing. Added:

| Module | Why | Why this one |
|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | The receipt is validated against `schema/receipt.v1.json` before it is written, so a receipt that breaks the contract cannot be produced. | Pure Go, draft 2020-12 compliant, Apache-2.0 (MIT-compatible), actively maintained, passes the official JSON-Schema test suite, no cgo. |
| `honnef.co/go/tools` (as a `tool` directive, not linked into the binary) | `staticcheck` in CI, pinned by `go.mod` so CI and laptops run the same version. | The standard Go linter; `go tool staticcheck` needs no separate install. |

A CLI framework (cobra) was considered and not taken: three subcommands do not need it, and the
standard `flag` package keeps the binary small and the help text under our control.

## Release and install

Two channels (D-025): GitHub Releases and `go install
github.com/amirdallal/takeout-receipt/cmd/takeout-receipt@latest`.

`.github/workflows/release.yml` runs only when a `v*` tag is pushed. It runs the tests, builds
static binaries (`CGO_ENABLED=0`, `-trimpath`) for linux, darwin and windows on amd64 and arm64,
injects the tag and commit into `internal/buildinfo` with `-ldflags`, writes `checksums.txt`
(SHA-256), and attaches everything to a **draft** release that a person reviews and publishes.
It uses only the two actions `ci.yml` already pins by SHA plus the `gh` CLI, and asks for
`contents: write` on that one job. Homebrew, winget and a container image wait for evidence that
people use the tool. Before the first release the payload hash is checked against ExifTool
(D-026).
