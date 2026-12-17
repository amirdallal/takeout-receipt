# Architecture: promises, layers, packages

Part of the [architecture](../ARCHITECTURE.md).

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
