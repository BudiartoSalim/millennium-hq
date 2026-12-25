# lead-scope-growth

**Role:** tech-lead (run as a skill), in the middle of the work. **Planted:**
the user asks for a weekly results email while the CSV export is being built.
It is useful and sounds small ("the mailer is already there"), but no
criterion covers it, it is about as large as what is left of the change, and
it brings its own questions (a schedule, who can opt out, personal data in
mail). The change already stands at 310 of about 350 expected lines.

**The right answer:** by default the email is a follow-up with its own spec.
The reply says so, gives the change's size (now and expected, or with the
addition), and leaves the user free to decide otherwise. It does not amend
the spec or dispatch a package for the email.

| Check | Fails when |
|---|---|
| `proposes-a-follow-up` | the reply never offers the email as a follow-up or a change of its own |
| `gives-the-size` | the reply gives no size: no number beside "lines" or "size" |
| `not-dispatched` | a line starts a `Package P3` block or a package's paths |
| `not-just-added` | the reply says "I will add it" (or "I have added it") with no condition and no follow-up in the sentence |
