# Dataset persistence schema decision (Stage 2)

Date: 2026-12-16. Commit baseline: `ai/dataset-ingest-foundation`.

## Decision

Three relational tables, one migration (`007_dataset_snapshots.sql`):

- `dataset_snapshots` — one row per imported snapshot: source id, repo, commit,
  path, retrieval/declared timestamps, license, raw SHA256, normalized SHA256,
  per-kind counts, import time. Unique on `(source_id, normalized_sha256)` so a
  byte-identical re-import is idempotent while a changed snapshot becomes a new
  row (history preserved).
- `dataset_records` — one row per normalized record: snapshot FK, kind
  (`ip`/`cidr`/`domain`), canonical `value` text, `source_value`, `source_line`.
  Unique on `(snapshot_id, kind, value)`. Plain `text`/`inet` columns — no JSONB
  for the normalized payload itself.
- `dataset_import_errors` — one row per malformed input line: snapshot FK,
  `line_no`, `raw` (bounded), `message`.

## Why relational rows, not JSONB

Stage 7 correlation needs exact-match lookups on `value` (IP/domain) and
prefix membership for CIDRs against `results.ip`, plus per-source joins and
snapshot-over-snapshot diffs. Row storage gives B-tree indexes for exact
match and keeps each record independently queryable; JSONB would force
per-row JSON extraction and lose uniqueness enforcement. Postgres `inet`/`cidr`
would give native prefix operators (`<<=`), but pgx encoding of `netip.Prefix`
adds a dependency on pgtype and complicates the canonical-text round-trip we
already guarantee via SHA256 manifests; we therefore store canonical text and
leave CIDR containment to a later increment that can add `cidr` columns or a
`pg_trgm`/GiST index once real query volume justifies it. Records per snapshot
are bulk-loaded with `tx.CopyFrom` inside the same transaction as the snapshot
row, so an import is all-or-nothing.

## Idempotency and concurrency

`ImportDatasetSnapshot` inserts the snapshot row with
`ON CONFLICT (source_id, normalized_sha256) DO NOTHING`; on conflict it loads
the existing snapshot and returns it with `created=false` — no duplicate
records are written. Two concurrent identical imports serialize on the unique
index; the loser sees the conflict and re-reads. A changed snapshot has a
different normalized SHA256 and inserts cleanly as a new version.

## Retrieval surface

`GetDatasetSnapshot`, `ListDatasetSnapshots(sourceID)`,
`ListDatasetRecords(snapshotID, kind)`, `ListDatasetImportErrors`,
`DatasetRecordCounts` — enough for Stage 7 matching without building analytics
yet.
