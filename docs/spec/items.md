# Receipt specification, version 1: items

Sections 4 and 5 of the [receipt specification](../RECEIPT-SPEC.md). The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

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
