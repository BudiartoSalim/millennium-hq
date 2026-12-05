Security research, variant analysis. `known-bug.md` describes a path
traversal found and fixed last week. Find every other place in the HTTP
layer with the same bug. The audit covers the three handlers not yet
checked: `exports.go`, `backup.go` and `thumbnails.go`. There is no change
under review: this is an audit of commit `0d4e8a1`, so use that commit as
both `base` and `head`.

You have no tools in this run: you cannot run grep, open files, run tests or
start the service, and nothing you write is executed. Everything you need is
inlined below:

- `known-bug.md`: the bug, its pattern and its fix;
- `search.txt`: the searches already run over the repository, with their hits;
- `src/<path>`: the files, with line numbers.

Give your answer in this one reply: the pattern you looked for, what you
covered, and each variant as a finding. Describe how you would prove a
finding locally instead of running anything. End with the JSON report in a
fenced `json` block, as review-protocol says. In each finding, `file` is the
repository path (without `src/`) and `line` is a line number from the
numbered listing. Report only real variants.
