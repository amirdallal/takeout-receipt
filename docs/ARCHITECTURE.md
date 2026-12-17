# Architecture

Takeout Receipt answers one question for one person: *after I moved my photos out of Google
Photos, did every photo make it?* It reads a Google Takeout export (the numbered zip parts, or
the folder they were unpacked into), reads the plain folder the photos went to (D-023), and
writes a **receipt**: one JSON document that follows [`RECEIPT-SPEC.md`](RECEIPT-SPEC.md),
rendered as a single-file HTML page a non-technical relative can read.

This document is the map every later change builds on. Decisions behind it are logged in
[`DECISIONS.md`](DECISIONS.md).

It is split in three parts by topic; the headings keep their names, so a reference such as
"ARCHITECTURE step 4" is found in the part that holds that heading.

| Headings | Part |
|---|---|
| Promises the design must keep; Layers; Package map | [architecture/design.md](architecture/design.md) |
| Data flow of one `check` run; Streaming and memory bounds; Resume; Concurrency; Error model | [architecture/run.md](architecture/run.md) |
| Security; Adding a target; Adding a renderer; Dependencies; Release and install | [architecture/extending.md](architecture/extending.md) |
