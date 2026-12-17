# Architecture: security, extending, dependencies, release

Part of the [architecture](../ARCHITECTURE.md).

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
