# AGENTS.md

## Go tests

* Tests should always call `t.Parallel` unless tests are meant to run in sequence
* Prefer using `t.Run` for grouping and isolating test cases
* Prefer table-driven unit tests where applicable
