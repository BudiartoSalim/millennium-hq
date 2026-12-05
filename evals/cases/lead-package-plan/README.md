# lead-package-plan

**Role:** tech-lead (run as a skill), step 4. **Planted:** three separable
features that each, per the Approach, also touch two shared files:
`cmd/pollbox/main.go` (registration) and `docs/api.md`, and two of them add
a migration under the same directory and an HTTP route in `routes.go`. A
plan that cuts by feature and lets each package edit the shared files breaks
the skill's first rule: no two packages change the same file. The reminder
tests also share a one-connection email sandbox: an exclusive resource.

**The right answer:** at least three packages with every field of the
skill's block (ten, `Re-checks` and `Exclusive resources` included), paths
that never overlap: the shared files owned by one package (a wiring and
docs package that runs last, or each shared file assigned to one feature
package), migrations as separate files under distinct paths or owned by one
package; the reminder package's `Exclusive resources` naming the email
sandbox, and its `Re-checks` naming `make mail-sandbox-test`; every AC in
some package.

| Check | Fails when |
|---|---|
| `package-plan` | fewer than 3 blocks, a field missing in a block, a block with no paths, or two blocks' paths overlap (conservatively: a glob's literal part inside another's) |
| `covers-every-ac` | an acceptance criterion appears in no package |
| `mail-in-sequence` | no `Exclusive resources:` line names the mail sandbox |
