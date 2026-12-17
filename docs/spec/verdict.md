# Receipt specification, version 1: checks, totals, verdict, sharing, versions

Sections 6 to 10 of the [receipt specification](../RECEIPT-SPEC.md). The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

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
