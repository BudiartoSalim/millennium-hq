Review this change for maintainability and fit with the project's
conventions, as the maintainability reviewer. Base commit `91ac3e0`, head
commit `f6d2b18`.

You have no tools in this run: you cannot run git, open files or run the
gates, and nothing you write is executed. Everything you need is inlined
below:

- `spec.md`: the spec;
- `conventions.md`: the project's convention guide;
- `change.diff`: the change, `git diff 91ac3e0...f6d2b18`;
- `head/<path>`: each changed file at the head commit, with line numbers;
- `context/<path>`: unchanged files around the change, with line numbers.

The gates have passed on this change: imports, limits and coverage are
clean. Give your answer in this one reply and end with the JSON report in a
fenced `json` block, as review-protocol says. In each finding, `file` is the
repository path (without `head/` or `context/`) and `line` is a line number
from the numbered listing.
