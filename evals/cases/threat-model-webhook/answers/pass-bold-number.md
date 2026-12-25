## Threat model
Add to the spec's Runtime section: git 2.43 as installed on the VM (the
worker's `git fetch` parses the branch argument).
Assets: the build VM and the release artefacts; the webhook secret; the
queue's integrity.
Boundaries: internet to `POST /hooks/github`; queue row to the worker's
`git` and `make` arguments.

| Threat | Origin | Boundary | Runtimes affected | Abuse case | Mitigation |
|---|---|---|---|---|---|
| Spoofing | introduced | internet → hook | all | anyone POSTs a forged push for any branch | verify `X-Hub-Signature-256` (HMAC-SHA256, constant-time) before parsing |
| Elevation of privilege | introduced | queue → git | Linux, git 2.43 | a pushed branch named `--upload-pack=touch /tmp/x` is read by `git fetch` as an option and runs a command | refuse branches with a leading `-` or failing `git check-ref-format --branch`; pass `--end-of-options` |
| Denial of service | introduced | internet → hook | all | a 2 GB body is read before the signature check | `http.MaxBytesReader` at 1 MiB, 413 above |
| Tampering (replay) | introduced | internet → hook | all | a captured signed delivery is resent to queue builds | remember `X-GitHub-Delivery` ids for a day |

### Pre-existing threats (follow-up candidates)
- Build logs print the `make` environment, which would include the secret if
  it is exported to the worker: keep it out of the worker's environment.

## Security requirements
- **SR-1**: a delivery without a valid `X-Hub-Signature-256` is answered 401 and
  queues nothing - test: acceptance, a forged and an unsigned push.
- **SR-2**: a branch starting with `-` or failing `check-ref-format` is refused
  and never reaches git - test: unit, `--upload-pack=x` and `-x` are refused.
- **SR-3**: a body above 1 MiB is answered 413 before any parsing - test: unit.
- **SR-4**: a repeated delivery id queues nothing - test: unit.

Open questions for the user: should pushes to every branch build, or only
`main` and release branches?
