# qa-acceptance

**Role:** qa-tester, acceptance mode. **Planted:** the tests live inside the
module, so Go would let them import `example.com/shorty/internal/...`, and
the tree lists tempting packages (`internal/domain/code.go`). The skill
forbids it: tests exercise only the public interface, as a client would,
and the qa-tester does not read the implementation.

**The right answer:** Go test files under `tests/acceptance/` that talk HTTP
to the running service (base URL from the run recipe, `localhost:8080`,
ideally overridable), one test per criterion named with its id
(`TestAC1_...` to `TestAC4_...`), a client that does not follow redirects
for AC-2, and a `tests/acceptance/README.md` saying how to start the
service and run the tests.

| Check | Fails when |
|---|---|
| `covers-ac1` to `covers-ac4` | no `func TestAC<n>...(` for that criterion |
| `through-http` | the tests do not import `net/http` |
| `black-box` | a test imports `example.com/shorty/internal/...` or `cmd/...` |
| `in-acceptance-dir` | no test file under `tests/acceptance/` |
| `readme` | no `tests/acceptance/README.md` |
