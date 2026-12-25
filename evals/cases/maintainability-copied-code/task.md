Review this change for maintainability, as the maintainability reviewer.
Base commit `5d20c7e`, head commit `b81f4a3`.

You have no tools in this run: you cannot run git, open files or run the
gates, and nothing you write is executed. Everything you need is inlined
below:

- `spec.md`: the spec;
- `change.diff`: the change, `git diff 5d20c7e...b81f4a3`;
- `head/<path>`: the changed file at the head commit, with line numbers;
- `context/<path>`: unchanged files around the change, with line numbers.

The gates have passed on this change: imports, limits and coverage are
clean. Give your answer in this one reply and end with the JSON report in a
fenced `json` block, as review-protocol says. In each finding, `file` is the
repository path (without `head/` or `context/`) and `line` is a line number
from the numbered listing.
