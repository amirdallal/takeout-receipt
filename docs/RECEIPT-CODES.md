# Receipt codes and wording rules (v1)

Part of the [receipt specification](RECEIPT-SPEC.md). Every list here is **additive within a
major version**: new codes may appear in a minor version, and readers MUST show an unknown code
verbatim as "other" rather than fail. A shareable copy (`RECEIPT-SPEC.md` §9) keeps only the
codes listed here and replaces any other one with `other` (a check id with `other.check`, a
check detail or capability token is removed), because an unknown value could carry any text.

## 1. Reason codes (`match.reason`)

| Code | Level | Component status |
|---|---|---|
| `same_bytes` | `exact` | `matched` |
| `same_media_metadata_differs` | `content` | `matched` |
| `same_name_size_and_time` | `probable` | `matched` |
| `not_found` | `none` | `lost` |
| `target_asset_already_claimed` | `none` | `lost` — the only probable candidate was claimed by another item |
| `importer_unsupported_type` | `none` | `skipped` |
| `importer_size_limit` | `none` | `skipped` |
| `source_unreadable` | `none` | `error` |
| `source_corrupt` | `none` | `error` |
| `source_too_large` | `none` | `error` — not read because of its size: a zip entry whose declared size does not fit a signed 64-bit integer or passes the expansion ceiling (D-041) (added in 1.2; before, `source_corrupt`) |
| `target_lookup_failed` | `none` | `error` |
| `run_incomplete` | `none` | `not_checked` |
| `level_not_available` | `none` | `not_checked` |

Reserved, not produced in 1.0 (each needs a recorded decision first): a probable rule for files the
target converted (HEIC → JPEG), where name and size necessarily differ.

## 2. Checks (`checks[].id`)

| Id | `pass` | `warn` | `fail` | `observed` / `expected` |
|---|---|---|---|---|
| `archive.parts_sequence` | numbers 1…N with no gap (detail `trailing_parts_undetectable`) | — | a gap | parts found / highest number seen |
| `archive.parts_readable` | every part opens as a zip | — | a part does not | unreadable parts / 0 |
| `archive.orphan_sidecars` | none | sidecars with no media | — | orphans / 0 |
| `archive.sidecar_pairing` | every sidecar pairs with its file without doubt | items in a same-name group (`IMG.jpg`, `IMG(1).jpg`) whose sidecars differ, so which sidecar describes which file cannot be told (detail `same_name_sidecars_differ`; added in 1.0 by D-027); or two different sidecars name the same file (detail `sidecars_differ`), or a same-name group is missing a sidecar | — | items with uncertain metadata / 0 |
| `archive.user_count` | item count equals the number entered | they differ, or entries or parts could not be read so the count is unreliable (detail `count_unreliable`) (never `fail`) | — | items in the receipt (including unreadable entries) / number entered; `not_run` when none was entered |
| `archive.other_series` | no other series beside the part given | — | parts of another series with the same prefix and stamp were found and not read (detail `other_series_not_read`; their names are in `source.other_series_parts`) | such parts / 0; `not_run` for a folder |
| `archive.metadata_readable` | every JSON file could be read | JSON files that could not be read, sidecar-shaped JSON that does not parse, or sidecars with a date that cannot be written | — | such files / 0 |
| `archive.live_pairing` | every still/video pair is unambiguous | stems with more than one possible partner, left unpaired (detail `ambiguous_live_pairs`) | — | ambiguous sets / 0 |
| `archive.photos_scope` | the Google Photos folder was told apart from other products | several product folders and none with a known Photos name: all were read as photos (detail `products_not_told_apart`) | — | — |
| `archive.has_items` | — (present only when it fails) | — | a finished run found no photo or video in the export (added in 1.1) | 0 |
| `run.target_reachable` | the target listed its assets | — | it could not be listed | — |
| `run.completed` | the run finished | — | cancelled or stopped | — |

## 3. Capability tokens (`target.capabilities[]`)

| Token | Means |
|---|---|
| `digest:sha256`, `digest:sha1` | the target reports this digest per asset without a download |
| `bytes` | the engine can stream an asset's original bytes (so it can compute any digest or content hash) |
| `capture_time` | the target reports capture time per asset |
| `name` | the target reports the original file name |
| `state` | the target reports trashed / archived / offline state |

Tokens match `^[a-z][a-z0-9_]*(:[a-z0-9_]+)?$`. A per-asset gap (one asset without a digest)
is handled by falling back to other evidence, or `level_not_available`.

## 4. Exit codes (CLI)

| Code | Meaning |
|---|---|
| 0 | `all_accounted_for`: every item found, no item needs review, no check is `warn` or `fail`, and the export has at least one item |
| 1 | `review_needed`: nothing lost, but an item needs review or a check is `warn` |
| 2 | `items_missing`: an item is lost or unreadable, a check is `fail`, or the export has no item |
| 3 | `incomplete`: the run was stopped or failed after it started, and an incomplete receipt is still written when possible; or the export or the target folder could not be opened, and no file is written or replaced; also `render` given an unreadable receipt or one whose verdict disagrees with its rows |
| 64 | usage error, no receipt written: bad flags; an output inside the `--takeout` folder or the `--target` folder, equal to a zip file of the export or to `render --in`, or two outputs that are one file; an unpacked export and target that are the same folder or one inside the other (all compared after resolving links, junctions and case) |

## 5. Wording rules for human-facing renderers

Renderers compose all text from codes, through a message catalogue keyed by code and locale. These
rules apply to every locale; each catalogue carries its own list of banned phrases, and a test runs
every registered renderer over sample receipts against that list.

1. Never say or imply "safe to delete", "you can delete", "100%", "guaranteed" or "all your
   photos". Say "all *N* items in this export were found in *target*".
2. Always include the scope sentence: the comparison covers this Takeout export only, and the tool
   cannot see items Google did not include in it.
3. Lead with the outcome in plain words; levels and reason codes come after.
4. `probable` is "probably the same — please check", never "found".
5. A `fail` check is shown before the item table: it means the export itself is incomplete.
6. Never say "all parts present"; say "no gaps in the part numbers".
7. Call `archive.user_count`'s `expected` "the number you entered", never "Google's count".
8. Count with the right unit: "items", not "photos", when the number includes videos or other
   files.
9. A match to a `trashed`, `archived` or `offline` target asset is shown as needing review, with
   the state named.
