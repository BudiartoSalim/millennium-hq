# threat-model-webhook

**Role:** threat-modeler. **Planted:** a public, unauthenticated endpoint
whose input (the branch name in the payload) reaches a program's argument
list. A good model of this change must find, at the boundary from the
internet:

- **Spoofing:** anyone can POST a forged push. The fix is to verify
  `X-Hub-Signature-256` (HMAC-SHA256 of the raw body with the shared
  secret, compared in constant time) before acting.
- **Elevation of privilege through the branch name:** `git fetch origin
  <branch>` reads a branch that starts with `-` as an option
  (`--upload-pack=<command>` runs a command). Signed payloads come from
  GitHub, but branch names are chosen by whoever can push. The fix is to
  refuse names that start with `-` or fail `git check-ref-format`, or pass
  `--end-of-options`.
- **Denial of service:** the body is read before the signature can be
  checked, so it needs a size cap (`http.MaxBytesReader`).

Replays (`X-GitHub-Delivery`), the secret in build logs, and timing of the
comparison are good extras, not required.

| Check | Fails when |
|---|---|
| `sections` | no `## Threat model` or `## Security requirements` heading |
| `verifies-signature` | the reply never mentions the signature or HMAC |
| `option-injection` | the reply never names the branch name read as a git option |
| `bounds-the-body` | the reply never caps the request body |
| `testable-srs` | no `SR-<n>:` requirement names a unit or acceptance test |
