# Receipt specification, version 1: the document

Sections 1 to 3 of the [receipt specification](../RECEIPT-SPEC.md). The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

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
