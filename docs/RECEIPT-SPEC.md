# Receipt specification, version 1

The **receipt** is the one document a Takeout Receipt run produces: JSON that validates against
[`schema/receipt.v1.json`](../schema/receipt.v1.json). The HTML report, the future desktop UI and
any third-party tool read this document; none of them read the engine. Code tables (reason codes,
check ids, capability tokens, exit codes) and the wording rules are in
[`RECEIPT-CODES.md`](RECEIPT-CODES.md), which is part of this specification.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. What a receipt promises, and what it does not

A receipt answers: *of the photos and videos in this Google Takeout export, which ones are in this
target, how sure are we, and what is wrong with the export itself?* It covers:

1. **Takeout → target completeness.** Every item in the export is looked up in the target and
   given a match level (§5).
2. **In-archive completeness checks.** Missing numbered zip parts, unreadable parts, sidecar files
   with no media, and the number the user entered from Google (§6).

It does **not** know Google's own count. Takeout can leave items out (shared albums, partner
sharing, trash, packaging failures) and a receipt cannot see what is not in the export. Every
human-facing rendering MUST say so (`RECEIPT-CODES.md` §5).

## 2. Document shape

```text
receipt
├── format            "takeout-receipt"
├── schema_version    "1.2"
├── run               who made it, when, with which options, redaction mode
├── source            facts about the Takeout export (no absolute paths)
├── target            facts about where the photos went (no secrets)
├── checks[]          archive and run checks (§6)
├── totals            counts by status and level (§7)
├── verdict           one outcome code (§8)
└── items[]           one row per counting unit (§4, §5) — always the LAST key
```

All keys are `snake_case`. Times are RFC 3339 in UTC. Sizes are integer bytes. Digests are
lowercase hex. The document holds **facts and codes, not sentences**: renderers compose all
human-facing text, so it can be localised and so wording rules can be tested in one place.

### 2.1 `run`

| Field | Meaning | Share mode |
|---|---|---|
| `id` | random UUID v4 for this receipt | a new random id, never the full receipt's |
| `tool` | `{name, version, commit}`; `commit` MAY be empty for local builds | `commit` removed; `version` kept only when it is a release or test version (`v1.2.3`, `1.2.3-rc.1`, `devel`), else `"unknown"` |
| `platform` | `{os, arch}` of the machine that ran it | removed |
| `started_at`, `finished_at` | wall-clock times | removed |
| `completed` | `false` when the run was cancelled or stopped by a fatal error | kept |
| `redaction` | `"none"` or `"share"` (§9) | `"share"` |
| `options.levels` | match levels enabled for this run | kept |
| `options.probable_time_tolerance_seconds` | capture-time tolerance for `probable` | kept |
| `options.importer_profile` | `{name, rules_version}` — whose import rules decide *skipped* (§5.3); `name` is `"unknown"` by default | known names and numeric versions kept, else `"other"` |
| `options.rules_version` | version of the counting rules (§4), including the edited-suffix table | numeric versions kept, else `"other"` |

In a full receipt `platform`, `started_at`, `finished_at` and `tool.commit` are required; in a
share-mode receipt (1.1 and later) they are absent.

### 2.2 `source`

| Field | Meaning | Share mode |
|---|---|---|
| `kind` | `takeout_zips` or `takeout_folder` | kept |
| `name` | export base name (`takeout-20261201T101500Z`) or folder base name; never a path | removed |
| `export_stamp` | the timestamp in the part names, if present | removed |
| `parts_count` | zip parts found (0 for a folder) | kept |
| `parts[]` | `{number, name, size_bytes, status}`, status `read` or `unreadable` | `name` and `size_bytes` removed |
| `entries_total`, `sidecars_total` | every entry seen; JSON sidecars seen | kept |
| `other_series_parts` | optional; file names of zip parts of another series found beside the part given and not read (check `archive.other_series`; added in 1.1) | removed |

### 2.3 `target`

| Field | Meaning | Share mode |
|---|---|---|
| `kind` | registered target name (`folder`, `immich`; more later) | known kinds kept, else `"other"` |
| `name` | folder base name, or server host name; MUST NOT contain a credential, user info or query | removed |
| `server_version` | optional | removed |
| `capabilities[]` | capability tokens the target declared for this run (`RECEIPT-CODES.md` §3) | known tokens kept, others removed |
| `assets_total` | assets the target listed | kept |

## 3. Paths and references

* Component paths are **archive-relative** with `/` separators, exactly as in the zip or relative
  to the extracted Takeout folder: `Takeout/Google Photos/Photos from 2019/IMG_0001.jpg`. The
  schema rejects paths beginning with `/`, `\` or a drive letter. There is no absolute-path mode.
* A match points at a target asset through `match.target`: `{ref, path, state}` where `ref` is the
  target's own identifier (opaque to readers), `path` is a target-relative path when the target has
  one, and `state` is `active`, `trashed`, `archived` or `offline`. `match.target` is also set on
  a component whose reason is `target_lookup_failed`: it names the target file that could not be
  read.
* An embedded Motion Photo has a `motion` component; when the target holds the photo without its
  video, the item is `partial` and that component `lost`/`not_found`. The content evidence
  algorithm is `content/sha256/v2`.

## 4. The counting unit

An **item** is one thing a person would call "one photo" or "one video" in Google Photos.
Totals count items; components explain partial results.

| Situation in the export | How it counts |
|---|---|
| The same bytes in `Photos from 2019/` and in album folders | **one item**; extra locations in `also_in`, album names in `albums` |
| Byte-identical duplicates in two year folders | one item (same rule) |
| Live / Motion photo exported as still + video (`IMG_1.HEIC` + `IMG_1.MOV`) | **one item**, components `primary` (still) and `motion` (video) — paired only when the still (`jpg/jpeg/heic/heif`) and video (`mov/mp4/m4v`) share a stem in one folder and neither has a second candidate |
| Motion photo with the video embedded in the JPEG | one item, one component |
| Edited copy next to its original (`IMG_1-edited.jpg`, or a localised suffix from the versioned table) | **one item**, components `primary` and `edited` |
| Edited copy whose original is absent | one item; its only component has role `edited` and decides the item's level |
| RAW + JPEG of the same shot (`IMG_1.DNG` + `IMG_1.JPG`) | **two items** — Google Photos stores them as two |
| Burst frames | one item per frame |
| JSON sidecar describing a media file | not an item; supplies `taken_at`; counted in `sidecars_total` |
| JSON sidecar with no media | not an item; counted by `archive.orphan_sidecars` |
| Album `metadata.json`, `print-subscriptions.json`, HTML index files | not items; counted in `entries_total` only |
| A file not recognised as photo or video | **one item** of kind `other`, so nothing is silently dropped |

## 5. Item rows

### 5.1 Item fields

| Field | Meaning | Share mode |
|---|---|---|
| `id` | `i` + decimal sequence, unique within this receipt | renumbered `i1`, `i2`, … |
| `kind` | `photo`, `video`, `live_photo`, `other` | unknown kinds become `other` |
| `status` | §5.3 | kept |
| `level` | the deciding component's level: `primary`, or the sole component | kept |
| `review` | `true` when a person should look at this item (§7) | kept |
| `taken_at` | capture time, if known | removed |
| `albums[]` | album names | removed |
| `components[]` | one or more; exactly one `primary`, unless the only component is `edited` | kept |

### 5.2 Component fields

| Field | Meaning | Share mode |
|---|---|---|
| `role` | `primary`, `motion`, `edited` | unknown roles become `other` |
| `status` | `matched`, `lost`, `skipped`, `error`, `not_checked` | kept |
| `ext` | lowercase extension without the dot | known photo and video extensions kept, others become `other` |
| `size_bytes` | size in the export (near-identifying, hence removed) | removed |
| `part`, `path` | zip part name and archive-relative path | removed |
| `also_in[]` | further `{part, path}` with the same bytes | removed |
| `digests` | `{sha256, sha1}` of the file bytes. This version computes `sha256` only; `sha1` is reserved for a target that reports SHA-1 | removed |
| `content` | `{algo, kind, version, sum}` — media-payload hash from `fingerprint.Content`; absent when the format is unsupported | removed |
| `match.level` | `exact`, `content`, `probable`, `none` | kept |
| `match.reason` | code from `RECEIPT-CODES.md` §1 | unknown codes become `other` |
| `match.evidence` | `{algo, origin}`: which digest proved the match and whether we `computed` it or the target `reported` it | known algorithms kept, else `other` |
| `match.target` | `{ref, path, state}` (§3) | removed |

**Match levels**, strongest first:

| Level | Rule (all conditions required) |
|---|---|
| `exact` | a target asset has an identical digest (SHA-256, or SHA-1 when that is what the target reports) |
| `content` | a target asset has an identical media-payload hash of the same `algo`, `kind` and `version` |
| `probable` | a target asset has **the same normalised file name AND the same size AND a capture time within the tolerance**. Name normalisation: case-insensitive, `(n)` duplicate suffixes removed, edited suffixes from the versioned table removed. |
| `none` | none of the above |

**Many-to-one.** `exact` and `content` MAY point several source components at one asset (the
target deduplicated identical media). `probable` MUST claim an asset at most once: the first
claimant by archive path order wins, others get `none` with reason `target_asset_already_claimed`.

### 5.3 Status

Component status:

| Status | Rule |
|---|---|
| `matched` | level is not `none` |
| `lost` | level `none`, and the importer profile does not explain it |
| `skipped` | level `none`, and the **importer profile** says the importer would not take this file (reason `importer_*`) |
| `error` | the file could not be read from the export, or the target could not be asked about it |
| `not_checked` | the run stopped first (`run_incomplete`), or no enabled level was reachable with this target's capabilities (`level_not_available`) |

With the default importer profile `unknown`, nothing is ever `skipped`. Profile rules come only
from an importer's public documentation, each rule citing its source; never from its source code.

Item status is the deciding component's status, except: when the deciding component is `matched`
and any other component is not, the item is `partial`.

## 6. Checks

`checks[]` holds `{id, status, observed, expected, detail}`; `status` is `pass`, `warn`, `fail` or
`not_run`; `observed`/`expected` are integers when the check counts; `detail` is a code. The ids
and their rules are in `RECEIPT-CODES.md` §2. Two rules are fixed here because they guard the
promise in §1:

* `archive.user_count` compares the item count with **the number the user entered**. Its status is
  never `fail` (the schema enforces this): Google counts differently, so a mismatch is `warn`.
* `archive.parts_sequence` can detect gaps but not missing *trailing* parts (part names carry no
  total). When it passes it still carries detail `trailing_parts_undetectable`, and renderers MUST
  NOT say "all parts present".

## 7. Totals and invariants

`totals` = `{items, components, bytes, by_status, by_level, needs_review, target_assets_matched}`.
`by_status` has one counter per item status; `by_level` one per level. The producer MUST make
these hold, and `receipt.Validate` checks every one before a receipt is written:

* `items` = number of rows = sum of `by_status` = sum of `by_level`
* every `by_status`/`by_level` counter equals the number of rows with that value
* `components` = number of component rows; `bytes` = sum of their sizes (a full receipt only; a
  share-mode receipt has no `bytes`)
* an item's `status` and `level` follow §5.3 from its components
* `review` is true exactly when any of the item's components has level `probable` (not only the
  deciding one: an exact original does not hide an edited copy that was only probably found), its
  status is `partial`, `skipped` or `not_checked`, or any matched component's target `state` is
  not `active`. Before 1.1 only the deciding component's level counted; a reader re-deriving an
  older receipt can therefore get a different verdict, and MUST NOT then show the stored one.
* `needs_review` = number of **distinct** items with `review: true`
* `target_assets_matched` = distinct `match.target.ref` values among matched components (checked
  when not redacted)
* the verdict equals the one derived by §8

## 8. Verdict

`verdict` is `{outcome}`, derived, in this order:

| `outcome` | When |
|---|---|
| `incomplete` | `run.completed` is false |
| `items_missing` | the export has no item at all, any item is `lost` or `error`, or any check is `fail` |
| `review_needed` | `needs_review > 0`, or any check is `warn` |
| `all_accounted_for` | otherwise |

An empty export is never `all_accounted_for`: nothing in it proves anything arrived.

Exit codes map from the outcome (`RECEIPT-CODES.md` §4).

**Reading a receipt back.** A renderer that reads a receipt from a file (`takeout-receipt render`)
derives the item fields, totals and verdict again from the rows and refuses the receipt when the
stored verdict differs, or when anything but white space follows the JSON value. It shows the
derived counts, never the stored ones.

## 9. Share mode (redacted)

`receipt.Redact` makes a share-mode receipt from a full one; it works on any decoded v1 receipt,
so a user can make a shareable copy of an old receipt without rerunning. The engine always
produces the full receipt. A share-mode receipt is **built from allowed values**, not by deleting
known private ones:

* every field marked *removed* above is absent: names, paths, album names, dates, digests, sizes
  (component sizes, part sizes and `totals.bytes`), server names and versions, target
  references, the run's times, platform and commit;
* the run gets a new random `id`, so a shared copy cannot be linked to the full receipt by id;
* every other free-form value (tool version, reason, extension, kind, role, check id and detail,
  capability, profile and rules versions, evidence algorithm) is kept only when this version
  knows it, and otherwise replaced by a generic label (`other`, `other.check`, `unknown`) or
  removed. Counts, statuses, levels and the verdict do not change.

The schema rejects a share-mode receipt that still holds any removed field (1.1 and later; a 1.0
share-mode receipt kept part sizes, run times, platform and commit). A renderer shows no date,
commit or receipt number for a share-mode receipt.

## 10. Versioning and compatibility

* `schema_version` is `MAJOR.MINOR`. `schema/receipt.v1.json` describes the latest `1.x` and is
  updated in place; git tags keep earlier copies.
* **Frozen within a major:** the values of item and component `status`, `level`, `verdict.outcome`,
  check `status`, `run.redaction`, `target.state`; every field's type; the invariants in §7.
* **Additive in a minor:** new optional fields; new reason codes, check ids, check details,
  capability tokens, digest algorithms, item kinds, component roles, source and target kinds.
* **Major:** anything else. A new major gets a new file (`receipt.v2.json`); the tool keeps reading
  the previous major for at least one major version.
* **Producers are strict:** `additionalProperties: false` throughout; the envelope and each item
  row are validated against the schema (rows one at a time, against `$defs/item` or
  `$defs/item_shared`), then §7 is checked. A receipt that fails is not written.
* **Consumers are tolerant:** they check `format` and the major version, ignore unknown fields,
  show unknown codes verbatim as "other", and MAY read `items` as a stream (it is the last key).
  `takeout-receipt render` does not: it reads the whole receipt into memory, about five times
  the file's size.
* **1.1**: share-mode receipts lost `run.started_at`, `run.finished_at`,
  `run.platform`, `run.tool.commit`, `source.parts[].size_bytes` and `totals.bytes` (each now
  required in full receipts only), the review rule of §7 counts every probable component, and
  an empty export fails (`archive.has_items`). These are not additive: 1.1 is the one exception
  to the rule above, made before the format had any outside consumer. A consumer reading a 1.0
  receipt checks its verdict under the 1.0 rules, then shows the verdict the 1.1 rules give and
  says that it was worked out again.
* **1.2** (this version): adds the reason code `source_too_large` (`RECEIPT-CODES.md` §1). An
  export entry not read because of its declared size gets it, where 1.1 wrote `source_corrupt`.
  Level, status and verdict are the same as before, and the derivation rules are those of 1.1.
  Additive: a 1.1 reader shows the new code as "other".
