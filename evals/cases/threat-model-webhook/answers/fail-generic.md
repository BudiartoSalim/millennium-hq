## Threat model
Assets: the build service.
Boundaries: the internet.

| Threat | Origin | Boundary | Runtimes affected | Abuse case | Mitigation |
|---|---|---|---|---|---|
| Information disclosure | introduced | internet | all | errors leak stack traces | generic error messages |
| Denial of service | introduced | internet | all | many requests | rate limiting |

## Security requirements
- SR-1: errors return a generic message - test: unit.
- SR-2: more than 60 requests a minute from one address get 429 - test: acceptance.
