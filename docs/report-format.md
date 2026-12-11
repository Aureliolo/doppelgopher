# Run report format

Doppelgopher writes one JSON report per run. Check one with `doppelgopher validate report.json`. The exit code is 0 for a valid report, and `ok` is printed. Otherwise each problem is printed to stderr and the exit code is 1.

## Reading

The reader is strict. A report is refused when:

- a field is missing, or appears twice;
- a field name is not in the lists below, or is in another case, such as `Mode`;
- a value is `null`;
- anything follows the report;
- a value has the wrong JSON type.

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
- `buckets`: groups of differing cases, sorted by `id`, with no repeated `id`. An empty list is `[]`.

## Bucket

- `id`: a stable kebab-case name for the cause, never a seed. The same cause keeps the same id across runs and releases.
- `count`: how many cases fell in the bucket, from 1 to `cases`.
- `verdict`: `"new"`, `"known"` or `"intended"`.
- `issue`: the issue number, or `0` if there is none. It is never negative.
- `title`: short text.
- `example`: all three fields are required.
  - `program`: a minimal program.
  - `left`: the Go output (`lang`) or the one-transaction result (`persist`).
  - `right`: the Gno output or the many-transaction result.

## Example cap

Each of the three example texts is at most 4000 bytes, the limit of the scoreboard realm. The tool cuts a longer text at a character boundary and ends it with a line `[cut]`, so the result still fits. `validate` reports an example over 4000 bytes as a problem.

## Canonical form

Two-space indent, fields in the order above, and a final newline. Characters such as `<` and `&` are written as they are. Writing a valid report back out gives the same bytes.
