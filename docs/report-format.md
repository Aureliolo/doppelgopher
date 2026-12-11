# Run report format

Doppelgopher writes one JSON report per run. Check one with `doppelgopher validate report.json`. The exit code is 0 for a valid report. Otherwise each problem is printed and the exit code is 1.

## Fields

- `tool`: always `"doppelgopher"`.
- `format`: always `1`.
- `mode`: `"lang"` or `"persist"`.
- `gno`: the Gno release under test.
  - `ref`: a tag or branch name, not empty.
  - `commit`: 40 lowercase hex digits.
- `go`: the Go version string in `lang` mode, and `""` in `persist` mode.
- `seed`: the int64 seed of the run.
- `cases`: how many cases ran, greater than 0.
- `buckets`: groups of differing cases, sorted by `id`, with no repeated `id`.

## Bucket

- `id`: a stable kebab-case name for the cause, never a seed. The same cause keeps the same id across runs and releases.
- `count`: how many cases fell in the bucket, from 1 to `cases`.
- `verdict`: `"new"`, `"known"` or `"intended"`.
- `issue`: the issue number, or `0` if there is none.
- `title`: short text.
- `example`: `program` is a minimal program. `left` is the Go output (`lang`) or the one-transaction result (`persist`). `right` is the Gno output or the many-transaction result.

## Canonical form

Two-space indent, fields in the order above, and a final newline. Unknown fields are rejected. Writing a valid report back out gives the same bytes.
