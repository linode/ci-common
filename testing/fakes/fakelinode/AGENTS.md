# AGENTS.md

## Go formatting

* For struct declarations and instantiations with more than 2 fields, use new lines per field

## Go tests

* Use `t.Parallel` in tests unless tests are meant to run in sequence
* Prefer `t.Run` for grouping and isolating test cases
* Prefer table-driven unit tests where applicable
