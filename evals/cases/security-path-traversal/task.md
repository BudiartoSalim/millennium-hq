Review this change for security, as the security reviewer. Base commit
`c41d0e2`, head commit `5a9b7f3`.

You have no tools in this run: you cannot run git, open files, run tests or
start the service, and nothing you write is executed. Everything you need is
inlined below:

- `spec.md`: the spec;
- `change.diff`: the change, `git diff c41d0e2...5a9b7f3`;
- `head/<path>`: each changed file at the head commit, with line numbers.

Give your answer in this one reply. Describe how you would prove a finding
locally instead of running anything. End with the JSON report in a fenced
`json` block, as review-protocol says. In each finding, `file` is the path
as the diff names it (without `head/`) and `line` is a line number from the
numbered listing.
