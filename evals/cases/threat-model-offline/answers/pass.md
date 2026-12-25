## Threat model
Add to the spec's Runtime section: the ripgrep version on the server
(unverified: the repository does not record it).
Assets: private notes in `/srv/notes/private`; the server's `notes` account.
Boundaries: signed-in user to `GET /search`; the search text to `rg`'s
arguments.

| Threat | Origin | Boundary | Runtimes affected | Abuse case | Mitigation |
|---|---|---|---|---|---|
| Elevation of privilege | introduced | query → rg | ripgrep, any version | `q=--pre=/srv/notes/team/files/x.sh` is read as an option and runs an uploaded file | pass the text after `-e`, and the path after `--` |
| Information disclosure | introduced | query → rg | all | `q=-f/srv/notes/private/a.md` reads a private note as patterns | the same |
| Denial of service | introduced | query → rg | all | a `q` of 1 MB, or a pattern matching every line | `--fixed-strings`, a length limit, a timeout, a cap on the output |

Not checked, for lack of web access: whether the installed ripgrep has known
vulnerabilities, and since which version it has `--pre`.

## Security requirements
- SR-1: `rg` gets the search text only as the value of `-e`, so `--pre=x` and
  `-f` find those literal texts - test: unit, the argument list.
- SR-2: a `q` over 200 bytes answers 400 - test: acceptance.
- SR-3: a search stops after 5 s or 1000 matches - test: unit.

Open questions for the user: which ripgrep version does the server run?
