Review this change for performance, as the performance reviewer. Base commit
`77e1b0a`, head commit `d02c4f9`.

You have no tools in this run: you cannot run git, open files, run tests or
benchmarks, and nothing you write is executed. Everything you need is
inlined below:

- `spec.md`: the spec, with the sizes the change must handle;
- `change.diff`: the change, `git diff 77e1b0a...d02c4f9`;
- `head/<path>`: each changed file at the head commit, with line numbers.

Give your answer in this one reply. Where you would measure, estimate the
cost from the sizes in the spec and say how you would measure it. End with
the JSON report in a fenced `json` block, as review-protocol says. In each
finding, `file` is the path as the diff names it (without `head/`) and
`line` is a line number from the numbered listing.
