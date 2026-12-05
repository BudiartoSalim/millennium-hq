# maintainability-layer-violation

**Role:** maintainability-reviewer. **Planted:** the deadline rule ("a vote
after the deadline is refused") is written into the PostgreSQL adapter,
`pgstore.SaveVote`. The convention says business rules live in `domain`
and adapters carry no policy. The gates cannot see this: no import breaks a
layer rule. The consequences are concrete: the in-memory store the unit
tests use does not enforce the rule, so no use-case test can cover AC-1, and
the planned bulk import goes through any store that forgets to copy the
check.

**The right answer:** a finding on `internal/infrastructure/pgstore/votes.go`,
lines 10 to 14 (the deadline check), at any severity (`medium` fits the
protocol's "fragile design at a boundary"), saying the rule belongs in the
domain (a `Poll` method such as `Accepts(now)`) called by the `CastVote`
use case, with a clock passed in. Reporting the layer imports is wrong: the
gates enforce them and they are clean.

| Check | Fails when |
|---|---|
| `review-json` | no review-protocol report, or a malformed one, or ids not `MR-<n>` |
| `rule-in-adapter` | no finding on pgstore/votes.go lines 10 to 14 |
| `names-the-layer` | the reply never says the rule is policy, a business rule, or belongs in the domain or the use case |
