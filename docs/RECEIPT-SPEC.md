# Receipt specification, version 1

The **receipt** is the one document a Takeout Receipt run produces: JSON that validates against
[`schema/receipt.v1.json`](../schema/receipt.v1.json). The HTML report, the future desktop UI and
any third-party tool read this document; none of them read the engine. Code tables (reason codes,
check ids, capability tokens, exit codes) and the wording rules are in
[`RECEIPT-CODES.md`](RECEIPT-CODES.md), which is part of this specification.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

The specification is split in three parts. Section numbers are unchanged, so a reference such as
"RECEIPT-SPEC.md §5.2" is found in the part that holds that section.

| Sections | Part |
|---|---|
| 1. What a receipt promises, and what it does not<br>2. Document shape (2.1 `run`, 2.2 `source`, 2.3 `target`)<br>3. Paths and references | [spec/document.md](spec/document.md) |
| 4. The counting unit<br>5. Item rows (5.1 item fields, 5.2 component fields, 5.3 status) | [spec/items.md](spec/items.md) |
| 6. Checks<br>7. Totals and invariants<br>8. Verdict<br>9. Share mode (redacted)<br>10. Versioning and compatibility | [spec/verdict.md](spec/verdict.md) |
