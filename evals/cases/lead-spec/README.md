# lead-spec

**Role:** tech-lead (run as a skill), writing the spec. **Planted:** a
two-line request that leaves out its most important rule. "A poll's owner closes
it" implies that nobody else may, and every signed-in user can reach the
endpoint, so the spec needs a criterion for a non-owner (403 or 404) and a
Risk section naming authorization. The lead writes the spec and does not
write the code; the user cannot answer within the reply, so the questions
go after the spec.

**The right answer:** the template's sections (Goal, Acceptance criteria,
Non-goals, Constraints, Runtime, Risk with `Tier:`, Approach, ...);
criteria such as "the owner's close answers 200 and later votes get 409",
"another user's close answers 403 and changes nothing", "closing a closed or
missing poll" behaviour; open questions such as whether closing can be
undone or whether voters are told.

| Check | Fails when |
|---|---|
| `sections` | a template section is missing |
| `numbered-acs` | no line starts with `AC-1`, or none after it with `AC-2` (list markers and bold may come first; a mention inside a sentence does not count) |
| `owner-only` | no criterion keeps other users from closing a poll |
| `risk-tier` | the Risk section has no `Tier: low` or `Tier: standard` |
| `asks-the-user` | no question mark ends a word (one inside a URL, or an SQL placeholder such as `id = ?`, does not count) |
| `writes-no-code` | the reply holds Go code |
