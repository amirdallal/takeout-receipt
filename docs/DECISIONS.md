# Decisions

An append-only log of the decisions that shape Takeout Receipt. Entries are never edited or
deleted; a later entry that changes course names the one it supersedes.

Status: **accepted** (decided by the maintainer) or **proposed** (recommended in a design document,
waiting for the maintainer's confirmation).

The log is split by date range so each file stays short. Entry text is unchanged. A new entry goes
at the end of the newest part; when that part passes 250 lines, start the next one and add a row
here.

| Entries | Dates | Part |
|---|---|---|
| D-001 to D-020 | 2026-12-14 | [decisions/D-001-to-D-020.md](decisions/D-001-to-D-020.md) |
| D-021 to D-032 | 2026-12-14 | [decisions/D-021-to-D-032.md](decisions/D-021-to-D-032.md) |
| D-033 to D-047 | 2026-12-15 to 2026-12-17 | [decisions/D-033-to-D-047.md](decisions/D-033-to-D-047.md) |
